package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const maxMetadata = 96 << 20

type cachedMetadata struct {
	body           []byte
	etag, modified string
}

type Fetcher struct {
	client *http.Client
	cache  map[[32]byte]cachedMetadata
	guides map[string]guideValidator
	size   int
}

type guideValidator struct {
	key            [32]byte
	etag, modified string
}

func newFetcher() *Fetcher {
	return &Fetcher{
		client: &http.Client{Timeout: 90 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 4 || req.URL.Host != via[0].URL.Host || (via[0].URL.Scheme == "https" && req.URL.Scheme != "https") {
				return http.ErrUseLastResponse
			}
			return nil
		}},
		cache:  map[[32]byte]cachedMetadata{},
		guides: map[string]guideValidator{},
	}
}

func webURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Fragment != "" {
		return nil, errors.New("enter an HTTP(S) URL without userinfo or fragment")
	}
	return u, nil
}

func (f *Fetcher) requestMetadata(ctx context.Context, raw string, prev cachedMetadata) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, errors.New("invalid metadata URL")
	}
	req.Header.Set("User-Agent", "ChanMesh/0.1")
	if prev.etag != "" {
		req.Header.Set("If-None-Match", prev.etag)
	}
	if prev.modified != "" {
		req.Header.Set("If-Modified-Since", prev.modified)
	}
	resp, err := f.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("metadata connection failed or timed out")
	}
	return resp, nil
}

func metadataReader(body io.Reader) (io.Reader, func(), error) {
	buffered := bufio.NewReader(body)
	if magic, _ := buffered.Peek(2); bytes.Equal(magic, []byte{0x1f, 0x8b}) {
		zr, err := gzip.NewReader(buffered)
		if err != nil {
			return nil, nil, errors.New("invalid gzip metadata")
		}
		return zr, func() { _ = zr.Close() }, nil
	}
	return buffered, func() {}, nil
}

func (f *Fetcher) get(ctx context.Context, raw string) ([]byte, error) {
	key := sha256.Sum256([]byte(raw))
	prev, ok := f.cache[key]
	resp, err := f.requestMetadata(ctx, raw, prev)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified && ok {
		return prev.body, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, responseFailure("metadata", resp, time.Now())
	}
	r, closeReader, err := metadataReader(resp.Body)
	if err != nil {
		return nil, err
	}
	defer closeReader()
	body, err := io.ReadAll(io.LimitReader(r, maxMetadata+1))
	if err != nil {
		return nil, errors.New("metadata read failed")
	}
	if len(body) > maxMetadata {
		return nil, errors.New("metadata exceeds decompressed size limit")
	}
	if ok {
		delete(f.cache, key)
		f.size -= len(prev.body)
	}
	if etag, modified := resp.Header.Get("ETag"), resp.Header.Get("Last-Modified"); etag != "" || modified != "" {
		for k, v := range f.cache {
			if f.size+len(body) <= 2*maxMetadata {
				break
			}
			delete(f.cache, k)
			f.size -= len(v.body)
		}
		f.cache[key] = cachedMetadata{body, etag, modified}
		f.size += len(body)
	}
	return body, nil
}

type xtText string

func (x *xtText) UnmarshalJSON(raw []byte) error {
	if bytes.Equal(raw, []byte("null")) {
		return nil
	}
	if len(raw) > 0 && raw[0] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return err
		}
		*x = xtText(s)
	} else {
		*x = xtText(raw)
	}
	return nil
}

func (x xtText) number() int64 { v, _ := strconv.ParseInt(string(x), 10, 64); return v }

func xtURL(p Provider, file, action string) string {
	u, _ := url.Parse(p.URL)
	u.Path = strings.TrimRight(u.Path, "/") + "/" + file
	q := u.Query()
	q.Set("username", p.Username)
	q.Set("password", p.Password)
	if action != "" {
		q.Set("action", action)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func (f *Fetcher) xtream(ctx context.Context, p *Provider) ([]Source, error) {
	read := func(action string, out any) error {
		b, err := f.get(ctx, xtURL(*p, "player_api.php", action))
		if err != nil {
			return err
		}
		if len(b) == 0 || bytes.Equal(bytes.TrimSpace(b), []byte("null")) || json.Unmarshal(b, out) != nil {
			return errors.New("invalid Xtream metadata")
		}
		return nil
	}
	var account struct {
		User struct {
			Auth   xtText `json:"auth"`
			Status string `json:"status"`
			Expiry xtText `json:"exp_date"`
			Active xtText `json:"active_cons"`
			Max    xtText `json:"max_connections"`
			Trial  xtText `json:"is_trial"`
		} `json:"user_info"`
	}
	if err := read("", &account); err != nil {
		return nil, err
	}
	p.Expiry, p.Active, p.AccountMax = account.User.Expiry.number(), max(0, int(account.User.Active.number())), max(0, int(account.User.Max.number()))
	p.AccountChecked = time.Now()
	p.AccountStatus = strings.TrimSpace(account.User.Status)
	p.AccountTrial = account.User.Trial == "1" || account.User.Trial == "true"
	if account.User.Auth != "1" {
		return nil, &upstreamWait{"Xtream account rejected", time.Now().Add(24 * time.Hour)}
	}
	if p.AccountStatus != "" && !strings.EqualFold(p.AccountStatus, "active") {
		return nil, &upstreamWait{"Xtream account is not active", time.Now().Add(24 * time.Hour)}
	}
	var categories []struct {
		ID   xtText `json:"category_id"`
		Name string `json:"category_name"`
	}
	if err := read("get_live_categories", &categories); err != nil {
		return nil, err
	}
	names := map[xtText]string{}
	for _, c := range categories {
		names[c.ID] = c.Name
	}
	var streams []struct {
		ID              xtText `json:"stream_id"`
		Name            string `json:"name"`
		Category        xtText `json:"category_id"`
		TVG             string `json:"epg_channel_id"`
		Logo            string `json:"stream_icon"`
		Archive         xtText `json:"tv_archive"`
		ArchiveDuration xtText `json:"tv_archive_duration"`
	}
	if err := read("get_live_streams", &streams); err != nil {
		return nil, err
	}
	out := make([]Source, 0, len(streams))
	for _, s := range streams {
		if s.ID.number() <= 0 || strings.TrimSpace(s.Name) == "" {
			continue
		}
		u, _ := url.Parse(p.URL)
		u.Path = strings.TrimRight(u.Path, "/") + "/live/" + p.Username + "/" + p.Password + "/" + string(s.ID) + ".ts"
		base, _ := url.Parse(p.URL)
		u.RawPath = strings.TrimRight(base.EscapedPath(), "/") + "/live/" + url.PathEscape(p.Username) + "/" + url.PathEscape(p.Password) + "/" + string(s.ID) + ".ts"
		archiveDays := 0
		if s.Archive == "1" || s.Archive == "true" {
			archiveDays = int(max(0, min(s.ArchiveDuration.number(), 366)))
		}
		out = append(out, Source{ID: p.ID + ":" + string(s.ID), Provider: p.ID, Name: s.Name, Group: names[s.Category], TVG: s.TVG, URL: u.String(), Logo: s.Logo, ArchiveDays: archiveDays})
	}
	return out, nil
}

func accountAlert(p *Provider, now time.Time) string {
	if strings.EqualFold(p.AccountStatus, "expired") || p.Expiry > 0 && p.Expiry <= now.Unix() {
		return " subscription has expired"
	}
	if strings.EqualFold(p.AccountStatus, "disabled") || strings.EqualFold(p.AccountStatus, "banned") {
		return " subscription is disabled"
	}
	return ""
}

var m3uAttribute = regexp.MustCompile(`([\w-]+)\s*=\s*"([^"]*)"`)

func m3uSplit(line string) (string, string) {
	quoted := false
	for i, r := range line {
		if r == '"' {
			quoted = !quoted
		}
		if r == ',' && !quoted {
			return line[:i], line[i+1:]
		}
	}
	return line, ""
}

func parseM3U(raw []byte, p Provider) ([]Source, string, error) {
	b := bufio.NewScanner(bytes.NewReader(raw))
	b.Buffer(make([]byte, 64<<10), 1<<20)
	if !b.Scan() || !strings.HasPrefix(strings.TrimPrefix(b.Text(), "\ufeff"), "#EXTM3U") {
		return nil, "", errors.New("invalid M3U header")
	}
	epg := ""
	for _, m := range m3uAttribute.FindAllStringSubmatch(b.Text(), -1) {
		if m[1] == "x-tvg-url" || m[1] == "url-tvg" {
			if _, err := webURL(m[2]); err == nil {
				epg = m[2]
				break
			}
		}
	}
	var out []Source
	var pending *Source
	seen := map[string]bool{}
	for b.Scan() {
		line := strings.TrimSpace(b.Text())
		if strings.HasPrefix(line, "#EXTINF:") {
			attrs, name := m3uSplit(line)
			pending = &Source{Provider: p.ID, Name: strings.TrimSpace(name)}
			for _, m := range m3uAttribute.FindAllStringSubmatch(attrs, -1) {
				switch m[1] {
				case "tvg-id":
					pending.TVG = m[2]
				case "group-title":
					pending.Group = m[2]
				case "tvg-logo":
					pending.Logo = m[2]
				case "tvg-language":
					pending.Language = m[2]
				case "tvg-name":
					if pending.Name == "" {
						pending.Name = m[2]
					}
				}
			}
		} else if strings.HasPrefix(line, "#EXTGRP:") && pending != nil && pending.Group == "" {
			pending.Group = strings.TrimSpace(strings.TrimPrefix(line, "#EXTGRP:"))
		} else if pending != nil && line != "" && !strings.HasPrefix(line, "#") {
			if _, err := webURL(line); err == nil && (pending.Name != "" || isEvent(*pending) || eventSlotSource(*pending, serviceForSlot(*pending))) {
				pending.URL = line
				key := sha256.Sum256([]byte(line + "\x00" + pending.Group + "\x00" + pending.Name))
				pending.ID = fmt.Sprintf("%s:%x", p.ID, key[:12])
				if !seen[pending.ID] {
					seen[pending.ID] = true
					out = append(out, *pending)
				}
			}
			pending = nil
		}
	}
	if b.Err() != nil {
		return nil, "", errors.New("M3U exceeds line size limit")
	}
	byURL := make(map[string]Source, len(p.Streams))
	for _, old := range p.Streams {
		if _, duplicate := byURL[old.URL]; duplicate {
			byURL[old.URL] = Source{}
		} else {
			byURL[old.URL] = old
		}
	}
	urlCount := make(map[string]int, len(out))
	for _, source := range out {
		urlCount[source.URL]++
	}
	for i, source := range out {
		old := byURL[source.URL]
		if old.ID != "" && urlCount[source.URL] == 1 &&
			(isEvent(old) || eventSlotSource(old, serviceForSlot(old))) &&
			(isEvent(source) || eventSlotSource(source, serviceForSlot(source))) {
			out[i].ID = old.ID
		}
	}
	return out, epg, nil
}

func xmlTime(value string) time.Time {
	value = strings.TrimSpace(value)
	for _, format := range []string{"20060102150405 -0700", "20060102150405-0700", "20060102150405", time.RFC3339} {
		if t, err := time.Parse(format, value); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

func parseXMLTV(raw io.Reader, wanted map[string]bool, now time.Time, logos map[string]string, archiveHistory map[string]int) (map[string][]Programme, error) {
	d := xml.NewDecoder(raw)
	d.CharsetReader = func(charset string, r io.Reader) (io.Reader, error) {
		switch strings.ToLower(charset) {
		case "utf-8", "us-ascii":
			return r, nil
		default:
			return nil, errors.New("unsupported XMLTV charset")
		}
	}
	guide := map[string][]Programme{}
	root := false
	from, to := now.Add(-14*time.Hour), now.Add(7*24*time.Hour)
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errors.New("invalid XMLTV")
		}
		element, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		if !root {
			if element.Name.Local != "tv" {
				return nil, errors.New("expected XMLTV document")
			}
			root = true
			continue
		}
		if element.Name.Local == "channel" {
			var channel struct {
				ID    string `xml:"id,attr"`
				Icons []struct {
					Src string `xml:"src,attr"`
				} `xml:"icon"`
			}
			if d.DecodeElement(&channel, &element) != nil {
				return nil, errors.New("invalid XMLTV channel")
			}
			key := strings.ToLower(strings.TrimSpace(channel.ID))
			if wanted[key] && logos[key] == "" {
				for _, icon := range channel.Icons {
					if src := strings.TrimSpace(icon.Src); src != "" {
						logos[key] = src
						break
					}
				}
			}
			continue
		}
		if element.Name.Local != "programme" {
			continue
		}
		var key string
		var programme Programme
		for _, a := range element.Attr {
			switch a.Name.Local {
			case "channel":
				key = strings.ToLower(strings.TrimSpace(a.Value))
			case "start":
				programme.Start = xmlTime(a.Value)
			case "stop":
				programme.Stop = xmlTime(a.Value)
			}
		}
		history := from
		if days := archiveHistory[key]; days > 0 {
			history = now.Add(-time.Duration(days) * 24 * time.Hour)
		}
		if !wanted[key] || programme.Start.IsZero() || programme.Stop.IsZero() || !programme.Stop.After(programme.Start) || !programme.Stop.After(history) || !programme.Start.Before(to) {
			if d.Skip() != nil {
				return nil, errors.New("invalid XMLTV programme")
			}
			continue
		}
		var entry struct {
			Titles []struct {
				Text string `xml:",chardata"`
				Lang string `xml:"lang,attr"`
			} `xml:"title"`
			Subtitles []struct {
				Text string `xml:",chardata"`
				Lang string `xml:"lang,attr"`
			} `xml:"sub-title"`
		}
		if d.DecodeElement(&entry, &element) != nil {
			return nil, errors.New("invalid XMLTV title")
		}
		for _, title := range entry.Titles {
			if value := strings.TrimSpace(title.Text); value != "" {
				programme.Title, programme.Language = value, title.Lang
				if strings.HasPrefix(strings.ToLower(title.Lang), "en") {
					break
				}
			}
		}
		if programme.Title != "" {
			for _, sub := range entry.Subtitles {
				value := strings.TrimSpace(sub.Text)
				if value == "" {
					continue
				}
				if strings.EqualFold(sub.Lang, programme.Language) {
					programme.Subtitle = value
					break
				}
				if programme.Subtitle == "" || sub.Lang == "" {
					programme.Subtitle = value
				}
			}
			guide[key] = append(guide[key], programme)
		}
	}
	if !root {
		return nil, errors.New("empty XMLTV document")
	}
	for _, entries := range guide {
		sort.SliceStable(entries, func(i, j int) bool { return entries[i].Start.Before(entries[j].Start) })
	}
	return guide, nil
}

type guideRedirectError string

func (e guideRedirectError) Error() string { return string(e) }

func privateGuideAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast()
}

func publicGuideIPs(ctx context.Context, host string, lookup func(context.Context, string, string) ([]netip.Addr, error)) ([]netip.Addr, error) {
	ips, err := lookup(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	for _, ip := range ips {
		if privateGuideAddress(ip) {
			return nil, guideRedirectError("guide redirect resolves to a private or local address")
		}
	}
	if len(ips) == 0 {
		return nil, guideRedirectError("guide redirect has no usable address")
	}
	return ips, nil
}

func dialPublicGuide(ctx context.Context, network, address string, lookup func(context.Context, string, string) ([]netip.Addr, error), dial func(context.Context, string, string) (net.Conn, error)) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := publicGuideIPs(ctx, host, lookup)
	if err != nil {
		return nil, err
	}
	for _, ip := range ips {
		conn, dialErr := dial(ctx, network, net.JoinHostPort(ip.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		err = dialErr
	}
	return nil, err
}

func guideRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 4 {
		return guideRedirectError("guide redirect limit exceeded")
	}
	if _, err := webURL(req.URL.String()); err != nil {
		return guideRedirectError("guide redirect has an invalid destination")
	}
	previous := via[len(via)-1].URL
	if previous.Scheme == "https" && req.URL.Scheme != "https" {
		return guideRedirectError("guide redirect would downgrade HTTPS")
	}
	req.Header.Del("Referer")
	origin := via[0].URL
	query := req.URL.Query()
	first := origin.Query()
	if strings.EqualFold(req.URL.Hostname(), origin.Hostname()) {
		added := url.Values{}
		for _, key := range []string{"username", "password"} {
			if !query.Has(key) && first.Has(key) {
				added.Set(key, first.Get(key))
			}
		}
		if len(added) != 0 {
			if req.URL.RawQuery != "" {
				req.URL.RawQuery += "&"
			}
			req.URL.RawQuery += added.Encode()
		}
	} else {
		req.Header.Del("Authorization")
		req.Header.Del("Cookie")
		if first.Has("username") || first.Has("password") {
			for _, key := range []string{"username", "password"} {
				for _, value := range query[key] {
					if first.Has(key) && first.Get(key) == value {
						return guideRedirectError("guide redirect would send credentials to a different origin")
					}
				}
			}
		}
	}
	return nil
}

type guideRoundTripFunc func(*http.Request) (*http.Response, error)

func (f guideRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

type guideProxyKey struct{}

type guideCookies struct {
	host string
	jar  *cookiejar.Jar
}

func (c guideCookies) Cookies(u *url.URL) []*http.Cookie {
	if !strings.EqualFold(u.Hostname(), c.host) {
		return nil
	}
	return c.jar.Cookies(u)
}

func (c guideCookies) SetCookies(u *url.URL, cookies []*http.Cookie) {
	if strings.EqualFold(u.Hostname(), c.host) {
		c.jar.SetCookies(u, cookies)
	}
}

func guideRedirectStep(request *url.URL, response *http.Response) string {
	switch response.StatusCode {
	case 301, 302, 303, 307, 308:
	default:
		return ""
	}
	code := strconv.Itoa(response.StatusCode)
	location := response.Header.Get("Location")
	if location == "" {
		return code + " (no Location)"
	}
	target, err := request.Parse(location)
	if err != nil {
		return code + " (invalid Location)"
	}
	if _, err := webURL(target.String()); err != nil {
		return code + " (invalid destination)"
	}
	destination := target.Scheme + "://" + target.Host
	if len(destination) > 256 {
		destination = destination[:256] + "…"
	}
	return code + " → " + destination
}

func (f *Fetcher) getGuide(ctx context.Context, raw string, p *Provider, wanted map[string]bool, now time.Time) (result error) {
	archiveHistory := map[string]int{}
	if p.Kind == "xtream" {
		for _, stream := range p.Streams {
			if id := strings.ToLower(strings.TrimSpace(stream.TVG)); wanted[id] && stream.ArchiveDays > archiveHistory[id] {
				archiveHistory[id] = stream.ArchiveDays
			}
		}
	}
	ids := make([]string, 0, len(wanted))
	for id := range wanted {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var identity strings.Builder
	identity.WriteString(raw)
	for _, id := range ids {
		identity.WriteByte(0)
		identity.WriteString(id)
		identity.WriteByte(0)
		identity.WriteString(strconv.Itoa(archiveHistory[id]))
	}
	key := sha256.Sum256([]byte(identity.String()))
	prior := f.guides[p.ID]
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return errors.New("invalid guide URL")
	}
	req.Header.Set("User-Agent", "ChanMesh/0.1")
	if key == prior.key && p.Guide != nil && p.GuideLogos != nil {
		if prior.etag != "" {
			req.Header.Set("If-None-Match", prior.etag)
		}
		if prior.modified != "" {
			req.Header.Set("If-Modified-Since", prior.modified)
		}
	}
	client := *f.client
	client.CheckRedirect = guideRedirect
	jar, err := cookiejar.New(nil)
	if err != nil {
		return errors.New("could not initialize guide cookies")
	}
	client.Jar = guideCookies{host: req.URL.Hostname(), jar: jar}
	var chain []string
	defer func() {
		if result != nil && len(chain) != 0 {
			result = fmt.Errorf("%w (redirects: %s)", result, strings.Join(chain, " → "))
		}
	}()
	base := http.DefaultTransport.(*http.Transport)
	if configured, ok := client.Transport.(*http.Transport); ok {
		base = configured
	}
	direct := base.Clone()
	defer direct.CloseIdleConnections()
	direct.Proxy = nil
	dial := direct.DialContext
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	proxied := base.Clone()
	defer proxied.CloseIdleConnections()
	selectProxy := proxied.Proxy
	proxied.Proxy = func(r *http.Request) (*url.URL, error) {
		proxy, _ := r.Context().Value(guideProxyKey{}).(*url.URL)
		return proxy, nil
	}
	lookup := net.DefaultResolver.LookupNetIP
	var publicOrigin atomic.Bool
	var initialConnection sync.Once
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			initialConnection.Do(func() {
				addr, ok := info.Conn.RemoteAddr().(*net.TCPAddr)
				publicOrigin.Store(!ok || !privateGuideAddress(addr.AddrPort().Addr()))
			})
		},
	}))
	direct.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if !publicOrigin.Load() {
			return dial(ctx, network, address)
		}
		return dialPublicGuide(ctx, network, address, lookup, dial)
	}
	initialRequest := true
	client.Transport = guideRoundTripFunc(func(r *http.Request) (response *http.Response, err error) {
		defer func() {
			if response != nil {
				if step := guideRedirectStep(r.URL, response); step != "" {
					chain = append(chain, step)
				}
			}
		}()
		first := initialRequest
		initialRequest = false
		if selectProxy == nil {
			return direct.RoundTrip(r)
		}
		proxy, err := selectProxy(r)
		if err != nil {
			return nil, err
		}
		if proxy == nil {
			return direct.RoundTrip(r)
		}
		host := r.URL.Hostname()
		if first {
			ips, err := lookup(r.Context(), "ip", host)
			local := err == nil && len(ips) > 0
			for _, ip := range ips {
				local = local && privateGuideAddress(ip)
			}
			initialConnection.Do(func() { publicOrigin.Store(!local) })
		} else if publicOrigin.Load() {
			if _, err := publicGuideIPs(r.Context(), host, lookup); err != nil {
				return nil, err
			}
		}
		return proxied.RoundTrip(r.WithContext(context.WithValue(r.Context(), guideProxyKey{}, proxy)))
	})
	resp, err := client.Do(req)
	if err != nil {
		var blocked guideRedirectError
		if errors.As(err, &blocked) {
			return blocked
		}
		return errors.New("guide connection failed or timed out")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified && key == prior.key && p.Guide != nil {
		return nil
	}
	if resp.StatusCode != http.StatusOK {
		return responseFailure("guide", resp, time.Now())
	}
	buffer := bufio.NewReader(resp.Body)
	var reader io.Reader = buffer
	if magic, _ := buffer.Peek(2); bytes.Equal(magic, []byte{0x1f, 0x8b}) {
		z, err := gzip.NewReader(buffer)
		if err != nil {
			return errors.New("invalid gzip guide")
		}
		defer z.Close()
		reader = z
	}
	limit := &io.LimitedReader{R: reader, N: 512 << 20}
	logos := map[string]string{}
	guide, err := parseXMLTV(limit, wanted, now, logos, archiveHistory)
	if limit.N == 0 {
		return errors.New("guide exceeds decompressed size limit")
	}
	if err != nil {
		return err
	}
	logoBase := req.URL
	if resp.Request != nil {
		logoBase = resp.Request.URL
	}
	for id, icon := range logos {
		if u, err := logoBase.Parse(icon); err == nil && validArtworkDestination(u) {
			logos[id] = u.String()
		} else {
			delete(logos, id)
		}
	}
	if len(guide) == 0 && len(p.Guide) > 0 {
		return errors.New("empty guide; retained prior schedule")
	}
	p.Guide, p.GuideLogos = guide, logos
	f.guides[p.ID] = guideValidator{key: key, etag: resp.Header.Get("ETag"), modified: resp.Header.Get("Last-Modified")}
	return nil
}

func (f *Fetcher) ingest(ctx context.Context, p *Provider, now time.Time) error {
	epg := p.EPG
	var streams []Source
	var err error
	if p.Kind == "xtream" {
		streams, err = f.xtream(ctx, p)
		if epg == "" {
			epg = xtURL(*p, "xmltv.php", "")
		}
	} else {
		var raw []byte
		raw, err = f.get(ctx, p.URL)
		if err == nil {
			var headerEPG string
			streams, headerEPG, err = parseM3U(raw, *p)
			// Only fetch guide URLs explicitly configured by the administrator.
			_ = headerEPG
		}
	}
	if err != nil {
		return err
	}
	sort.SliceStable(streams, func(i, j int) bool { return streams[i].ID < streams[j].ID })
	p.Streams = streams
	if epg == "" {
		p.Guide, p.GuideLogos = nil, nil
		p.GuideError = ""
		return nil
	}
	if now.Before(p.guideEligible()) {
		return nil
	}
	wanted := map[string]bool{}
	for _, s := range streams {
		if key := strings.ToLower(strings.TrimSpace(s.TVG)); key != "" {
			wanted[key] = true
		}
	}
	if len(wanted) == 0 {
		if len(p.Guide) > 0 {
			p.GuideError = "No guide IDs; retained prior schedule"
		}
		return nil
	}
	p.LastGuideAttempt = now
	err = f.getGuide(ctx, epg, p, wanted, now)
	p.GuideError = ""
	if err != nil {
		p.GuideError = err.Error()
		p.GuideFailures++
		p.honorWait(err)
	} else {
		p.LastGuideSuccess = now
		p.GuideFailures = 0
	}
	return nil
}

type Scheduler struct {
	refreshing atomic.Pointer[string]
	store      *Store
	fetcher    *Fetcher
	wake       chan struct{}
	mu         sync.Mutex
}

func (s *Scheduler) notify() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Scheduler) run(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		now := time.Now()
		data, _ := s.store.snapshot()
		var due []*Provider
		for _, p := range data.Providers {
			if p.Enabled && !p.Next.After(now) {
				due = append(due, p)
			}
		}
		sort.Slice(due, func(i, j int) bool { return due[i].Next.Before(due[j].Next) })
		for _, p := range due {
			_ = s.refresh(ctx, p.ID, false)
		}
		data, _ = s.store.snapshot()
		if categorySweepDue(data, now) {
			_ = s.store.update(func(state *State) error {
				if !categorySweepDue(state, now) {
					return errors.New("category sweep superseded")
				}
				rebuild(state, now)
				return nil
			})
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.wake:
		}
	}
}

func (s *Scheduler) refresh(ctx context.Context, id string, manual bool) error {
	s.store.metadata.Lock()
	defer s.store.metadata.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	snapshot, _ := s.store.snapshot()
	before := snapshot.Providers[id]
	if before == nil || !before.Enabled {
		return errors.New("enabled provider not found")
	}
	now := time.Now()
	if now.Before(before.MetadataPause) {
		if manual {
			return errors.New("provider metadata pause is still in effect")
		}
		return nil
	}
	if manual && now.Before(before.manualEligible()) {
		return errors.New("provider cooldown is still in effect")
	}
	if !manual && now.Before(before.Next) {
		return nil
	}
	s.refreshing.Store(&id)
	defer s.refreshing.Store(nil)
	next := *before
	next.LastAttempt = now
	err := s.fetcher.ingest(ctx, &next, now)
	if err == nil {
		next.PendingStreams, next.PendingVersion = nil, ""
		if len(before.Streams) >= 20 && len(next.Streams)*2 <= len(before.Streams) {
			next.PendingStreams, next.PendingVersion = next.Streams, randomID(12)
			next.Streams, next.Guide, next.GuideLogos = before.Streams, before.Guide, before.GuideLogos
			next.LastGuideSuccess = before.LastGuideSuccess
			delete(s.fetcher.guides, next.ID)
			err = fmt.Errorf("Catalog held for review: %d → %d sources", len(before.Streams), len(next.PendingStreams))
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		if before.PendingVersion != "" && next.PendingVersion == before.PendingVersion {
			next.PendingVersion, next.PendingStreams = "", nil
		}
		next.Failures++
		next.Error = err.Error()
		backoff := max(before.RefreshMinutes, 30) * (1 << min(next.Failures, 5))
		next.Next = now.Add(time.Duration(max(before.RefreshMinutes, min(backoff, 12*60))) * time.Minute)
		next.honorWait(err)
	} else {
		next.Failures = 0
		next.AwaitingCatalog = false
		next.Error = ""
		next.LastSuccess = now
		next.Next = now.Add(time.Duration(max(30, next.RefreshMinutes)+rand.IntN(11)) * time.Minute)
	}
	next.Next = maxTime(next.Next, next.MetadataPause)
	if saveErr := s.store.update(func(state *State) error {
		current := state.Providers[id]
		if current == nil || current.PendingVersion != before.PendingVersion || !current.Enabled || current.Kind != before.Kind || current.URL != before.URL || current.EPG != before.EPG ||
			current.Username != before.Username || current.Password != before.Password {
			return errors.New("provider changed during refresh")
		}
		next.Draining = current.Draining
		next.SettingsSaved = current.SettingsSaved
		next.Name, next.Priority, next.RefreshMinutes, next.MaxConnections = current.Name, current.Priority, current.RefreshMinutes, current.MaxConnections
		if before.Error != next.Error && next.Error != "" {
			state.alert(now, next.Name+": "+next.Error)
		}
		if before.GuideError != next.GuideError && next.GuideError != "" {
			state.alert(now, next.Name+" guide: "+next.GuideError)
		}
		if alert := accountAlert(&next, now); alert != "" && alert != accountAlert(before, before.LastAttempt) {
			state.alert(now, next.Name+alert)
		}
		if next.Expiry > now.Unix() && next.Expiry < now.Add(7*24*time.Hour).Unix() && (before.Expiry != next.Expiry || before.LastAttempt.Before(time.Unix(next.Expiry, 0).Add(-7*24*time.Hour))) {
			state.alert(now, next.Name+" expires within seven days")
		}
		state.Providers[id] = &next
		state.recordSync(&next, manual, err != nil)
		if err == nil {
			previousReview := len(state.Reviews)
			rebuild(state, now)
			if len(state.Reviews) > previousReview {
				state.alert(now, fmt.Sprintf("Provider groups awaiting a language decision: %d", len(state.Reviews)))
			}
		}
		return nil
	}); saveErr != nil {
		return saveErr
	}
	if manual {
		return err
	}
	return nil
}
