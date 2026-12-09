package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

func vodArtworkURL(p *Provider, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 4096 {
		return ""
	}
	base, err := webURL(p.URL)
	if err != nil {
		return ""
	}
	u, err := base.Parse(raw)
	if err != nil {
		return ""
	}
	if _, err := webURL(u.String()); err != nil {
		return ""
	}
	return u.String()
}

func betterVODArtwork(a, b string) string {
	if a == "" || publicVODPoster.MatchString(b) && !publicVODPoster.MatchString(a) {
		return b
	}
	return a
}

func vodArtworkID(entryID, raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return entryID + "-" + hex.EncodeToString(sum[:16])
}

type vodImageEntry struct {
	body   []byte
	mime   string
	expiry time.Time
}

type vodImages struct {
	mu      sync.Mutex
	details map[string]string
	order   []string
	cache   map[string]vodImageEntry
	slots   chan struct{}
	client  *http.Client
}

func newVODImages() *vodImages {
	dialer := &net.Dialer{Timeout: 4 * time.Second}
	return &vodImages{
		details: map[string]string{}, cache: map[string]vodImageEntry{}, slots: make(chan struct{}, 8),
		client: &http.Client{
			Timeout: 8 * time.Second,
			Transport: &http.Transport{
				DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
					return dialPublicGuide(ctx, network, address, vodPublicLookup, dialer.DialContext)
				},
				IdleConnTimeout: 30 * time.Second,
			},
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 4 || !validArtworkDestination(req.URL) ||
					(via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme != "https") {
					return http.ErrUseLastResponse
				}
				req.Header.Del("Referer")
				return nil
			},
		},
	}
}

var vodCarrierNAT = netip.MustParsePrefix("100.64.0.0/10")
var vodReserved = netip.MustParsePrefix("240.0.0.0/4")
var vodProtocol = netip.MustParsePrefix("192.0.0.0/24")

func vodPublicLookup(ctx context.Context, network, host string) ([]netip.Addr, error) {
	ips, err := net.DefaultResolver.LookupNetIP(ctx, network, host)
	for _, ip := range ips {
		ip = ip.Unmap()
		if !ip.IsGlobalUnicast() || vodCarrierNAT.Contains(ip) || vodReserved.Contains(ip) || vodProtocol.Contains(ip) {
			return nil, nil
		}
	}
	return ips, err
}

func validArtworkDestination(u *url.URL) bool {
	_, err := webURL(u.String())
	return err == nil
}

func (v *vodImages) link(entryID, raw string, render func(string) string) string {
	if raw != "" && !publicVODPoster.MatchString(raw) {
		id := vodArtworkID(entryID, raw)
		v.mu.Lock()
		if _, ok := v.details[id]; !ok {
			if len(v.order) >= 4096 {
				delete(v.details, v.order[0])
				v.order = v.order[1:]
			}
			v.order = append(v.order, id)
			v.details[id] = raw
		}
		v.mu.Unlock()
	}
	return render(raw)
}

func (v *vodImages) fetch(ctx context.Context, raw string) vodImageEntry {
	entry := vodImageEntry{expiry: time.Now().Add(time.Minute)}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil || !validArtworkDestination(req.URL) {
		return entry
	}
	resp, err := v.client.Do(req)
	if err != nil {
		return entry
	}
	defer resp.Body.Close()
	const maxImage = 2 << 20
	if resp.StatusCode != 200 || resp.ContentLength > maxImage {
		return entry
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxImage+1))
	if err != nil || len(body) > maxImage {
		return entry
	}
	switch mime := http.DetectContentType(body); mime {
	case "image/jpeg", "image/png", "image/webp", "image/gif":
		return vodImageEntry{body: body, mime: mime, expiry: time.Now().Add(6 * time.Hour)}
	default:
		return entry
	}
}

func (a *App) vodImage(w http.ResponseWriter, r *http.Request) {
	s, _ := a.store.snapshot()
	user, _, ok := deviceAuth(s, r)
	if !ok {
		http.Error(w, "Invalid device credentials", http.StatusUnauthorized)
		return
	}
	if a.vod == nil {
		http.NotFound(w, r)
		return
	}
	id := r.PathValue("id")
	entryID, _, ok := strings.Cut(id, "-")
	if !ok {
		http.NotFound(w, r)
		return
	}
	item := a.vod.entry(entryID)
	if item.id != entryID || entryID == "" || len(item.categories(s.DeviceVOD[user], time.Now())) == 0 ||
		!slices.ContainsFunc(item.sources, func(source vodSource) bool { return source.providerFor(s) != nil }) {
		http.NotFound(w, r)
		return
	}
	v := a.vod.images
	raw := ""
	if item.poster != "" && !publicVODPoster.MatchString(item.poster) && id == vodArtworkID(entryID, item.poster) {
		raw = item.poster
	}
	v.mu.Lock()
	if raw == "" {
		raw = v.details[id]
	}
	v.mu.Unlock()
	if raw == "" {
		http.NotFound(w, r)
		return
	}
	entry, ok := v.cached(r.Context(), id, raw)
	if !ok {
		http.Error(w, "Artwork busy", http.StatusServiceUnavailable)
		return
	}
	if entry.mime == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Security-Policy", "sandbox")
	servePayload(w, r, entry.mime, "", entry.body)
}

func (v *vodImages) cached(ctx context.Context, id, raw string) (vodImageEntry, bool) {
	v.mu.Lock()
	entry := v.cache[id]
	v.mu.Unlock()
	if time.Now().Before(entry.expiry) {
		return entry, true
	}
	select {
	case v.slots <- struct{}{}:
		defer func() { <-v.slots }()
	default:
		return vodImageEntry{}, false
	}
	entry = v.fetch(ctx, raw)
	if ctx.Err() == nil {
		v.mu.Lock()
		if len(v.cache) >= 64 {
			var oldest string
			for key, value := range v.cache {
				if oldest == "" || value.expiry.Before(v.cache[oldest].expiry) {
					oldest = key
				}
			}
			delete(v.cache, oldest)
		}
		v.cache[id] = entry
		v.mu.Unlock()
	}
	return entry, true
}
