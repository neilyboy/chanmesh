package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type GuideCache struct {
	mu          sync.Mutex
	revision    uint64
	bucket      time.Time
	raw, zipped []byte
}

func tvgID(id int) string { return fmt.Sprintf("chanmesh.%d", id) }

func (g *GuideCache) get(s *State, now time.Time) ([]byte, []byte) {
	g.mu.Lock()
	defer g.mu.Unlock()
	bucket := now.Truncate(15 * time.Minute)
	if g.raw != nil && g.revision == s.Revision && g.bucket.Equal(bucket) {
		return g.raw, g.zipped
	}
	var b, z bytes.Buffer
	b.WriteString(xml.Header)
	b.WriteString("<tv generator-info-name=\"ChanMesh\">")
	safe := func(text string) { _ = xml.EscapeText(&b, []byte(text)) }
	channels := visibleChannels(s)
	for _, c := range channels {
		fmt.Fprintf(&b, "<channel id=\"%s\"><display-name>", tvgID(c.ID))
		safe(c.Name)
		b.WriteString("</display-name></channel>")
	}
	from, to := bucket.Add(-2*time.Hour), bucket.Add(time.Duration(s.Settings.GuideDays)*24*time.Hour)
	for _, c := range channels {
		seen := map[time.Time]bool{}
		for _, p := range c.Guide {
			if !p.Stop.After(from) || !p.Start.Before(to) || seen[p.Start] {
				continue
			}
			seen[p.Start] = true
			fmt.Fprintf(&b, "<programme start=\"%s\" stop=\"%s\" channel=\"%s\"><title", p.Start.UTC().Format("20060102150405 -0700"), p.Stop.UTC().Format("20060102150405 -0700"), tvgID(c.ID))
			if p.Language != "" {
				b.WriteString(" lang=\"")
				safe(p.Language)
				b.WriteByte('"')
			}
			b.WriteByte('>')
			safe(p.Title)
			b.WriteString("</title></programme>")
		}
	}
	b.WriteString("</tv>")
	zw := gzip.NewWriter(&z)
	_, _ = zw.Write(b.Bytes())
	_ = zw.Close()
	if g.raw == nil || s.Revision >= g.revision {
		g.raw, g.zipped, g.revision, g.bucket = b.Bytes(), z.Bytes(), s.Revision, bucket
	}
	return b.Bytes(), z.Bytes()
}

func visibleChannels(s *State) []Channel {
	var out []Channel
	for _, c := range s.Channels {
		if primaryCategory(s, c) != nil {
			out = append(out, c)
		}
	}
	return out
}

func primaryCategory(s *State, c Channel) *Category {
	var best *Category
	for _, key := range c.Categories {
		cat := s.Categories[key]
		if cat == nil || cat.Hidden {
			continue
		}
		if best == nil || cat.Order < best.Order || (cat.Order == best.Order && cat.Number < best.Number) {
			best = cat
		}
	}
	return best
}

func categoryName(c *Category) string {
	if c.Override != "" {
		return c.Override
	}
	return c.Name
}

func sortedCategories(s *State) []*Category {
	out := make([]*Category, 0, len(s.Categories))
	for _, c := range s.Categories {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Order != b.Order {
			return a.Order < b.Order
		}
		if categoryName(a) != categoryName(b) {
			return categoryName(a) < categoryName(b)
		}
		return a.Number < b.Number
	})
	return out
}

func deviceAuth(s *State, r *http.Request) (string, string, bool) {
	username, password := r.URL.Query().Get("username"), r.URL.Query().Get("password")
	if v := r.PathValue("user"); v != "" {
		username, password = v, r.PathValue("pass")
	}
	if username == "" {
		username, password, _ = r.BasicAuth()
	}
	secret, ok := s.Devices[username]
	provided := sha256.Sum256([]byte(password))
	return username, password, ok && subtle.ConstantTimeCompare(secret[:], provided[:]) == 1
}

func baseURL(s *State, r *http.Request) string {
	if s.Settings.PublicURL != "" {
		return strings.TrimRight(s.Settings.PublicURL, "/")
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return (&url.URL{Scheme: scheme, Host: r.Host}).String()
}

func tag(s string) string {
	return strings.NewReplacer("\r", " ", "\n", " ", "\"", "'", "\x00", "").Replace(s)
}

func servePayload(w http.ResponseWriter, r *http.Request, contentType, encoding string, data []byte) {
	sum := sha256.Sum256(data)
	etag := fmt.Sprintf("\"%x\"", sum[:16])
	w.Header().Set("ETag", etag)
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, max-age=0, must-revalidate")
	if encoding != "" {
		w.Header().Set("Content-Encoding", encoding)
	}
	for _, value := range strings.Split(r.Header.Get("If-None-Match"), ",") {
		v := strings.TrimSpace(value)
		if v == "*" || strings.TrimPrefix(v, "W/") == etag {
			w.WriteHeader(304)
			return
		}
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	if r.Method != "HEAD" {
		_, _ = w.Write(data)
	}
}

func (a *App) playlist(w http.ResponseWriter, r *http.Request) {
	s, _ := a.store.snapshot()
	name, pass, ok := deviceAuth(s, r)
	if !ok {
		http.Error(w, "Invalid device credentials", 401)
		return
	}
	base := baseURL(s, r)
	q := url.Values{"username": {name}, "password": {pass}}.Encode()
	var out strings.Builder
	fmt.Fprintf(&out, "#EXTM3U x-tvg-url=\"%s/output/epg?%s\" url-tvg=\"%s/output/epg?%s\"\n", tag(base), q, tag(base), q)
	groups := map[string][]Channel{}
	for _, c := range visibleChannels(s) {
		primary := primaryCategory(s, c)
		for _, key := range c.Categories {
			if cat := s.Categories[key]; cat != nil && !cat.Hidden && (cat.Key == primary.Key || cat.Dynamic || cat.Key == "locals" || strings.HasPrefix(cat.Key, "sports:") || strings.HasPrefix(cat.Key, "us-local:")) {
				groups[key] = append(groups[key], c)
			}
		}
	}
	for _, cat := range sortedCategories(s) {
		for _, c := range groups[cat.Key] {
			fmt.Fprintf(&out, "#EXTINF:-1 tvg-id=\"%s\" tvg-chno=\"%d\" tvg-name=\"%s\" tvg-logo=\"%s/logo/%d?%s\" group-title=\"%s\",%s\n%s/live/%s/%s/%d.ts\n",
				tvgID(c.ID), c.ID, tag(c.Name), tag(base), c.ID, q, tag(categoryName(cat)), tag(c.Name), base, url.PathEscape(name), url.PathEscape(pass), c.ID)
		}
	}
	servePayload(w, r, "audio/x-mpegurl; charset=utf-8", "", []byte(out.String()))
}

func acceptsGzip(header string) bool {
	for _, token := range strings.Split(header, ",") {
		fields := strings.Split(token, ";")
		if !strings.EqualFold(strings.TrimSpace(fields[0]), "gzip") {
			continue
		}
		for _, f := range fields[1:] {
			if k, v, ok := strings.Cut(strings.TrimSpace(f), "="); ok && k == "q" {
				q, _ := strconv.ParseFloat(v, 64)
				return q > 0
			}
		}
		return true
	}
	return false
}

func (a *App) epg(w http.ResponseWriter, r *http.Request) {
	s, _ := a.store.snapshot()
	if _, _, ok := deviceAuth(s, r); !ok {
		http.Error(w, "Invalid device credentials", 401)
		return
	}
	raw, gz := a.exports.get(s, time.Now())
	w.Header().Set("Vary", "Accept-Encoding")
	if acceptsGzip(r.Header.Get("Accept-Encoding")) {
		servePayload(w, r, "application/xml; charset=utf-8", "gzip", gz)
	} else {
		servePayload(w, r, "application/xml; charset=utf-8", "", raw)
	}
}

func (a *App) xtream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	s, _ := a.store.snapshot()
	user, pass, ok := deviceAuth(s, r)
	if !ok {
		textJSON(w, 401, map[string]any{"user_info": map[string]int{"auth": 0}})
		return
	}
	q := r.URL.Query()
	action := q.Get("action")
	if action == "" {
		u, _ := url.Parse(baseURL(s, r))
		port := u.Port()
		if port == "" {
			if u.Scheme == "https" {
				port = "443"
			} else {
				port = "80"
			}
		}
		textJSON(w, 200, map[string]any{
			"user_info":   map[string]any{"username": user, "password": pass, "auth": 1, "status": "Active", "exp_date": nil, "is_trial": "0", "active_cons": "0", "max_connections": "0", "allowed_output_formats": []string{"ts"}},
			"server_info": map[string]any{"url": u.Hostname(), "port": port, "https_port": "443", "server_protocol": u.Scheme, "timezone": "UTC", "timestamp_now": time.Now().Unix()},
		})
		return
	}
	result := make([]map[string]any, 0)
	switch action {
	case "get_live_categories":
		for _, c := range sortedCategories(s) {
			if !c.Hidden {
				result = append(result, map[string]any{"category_id": strconv.Itoa(c.Number), "category_name": categoryName(c), "parent_id": 0})
			}
		}
	case "get_live_streams":
		filter := q.Get("category_id")
		query := url.Values{"username": {user}, "password": {pass}}.Encode()
		base := baseURL(s, r)
		for _, c := range visibleChannels(s) {
			cat := primaryCategory(s, c)
			var ids []int
			for _, k := range c.Categories {
				if v := s.Categories[k]; v != nil && !v.Hidden {
					ids = append(ids, v.Number)
					if strconv.Itoa(v.Number) == filter {
						cat = v
					}
				}
			}
			if filter != "" && strconv.Itoa(cat.Number) != filter {
				continue
			}
			result = append(result, map[string]any{"num": c.ID, "stream_id": c.ID, "name": c.Name, "stream_type": "live", "category_id": strconv.Itoa(cat.Number), "category_ids": ids, "epg_channel_id": tvgID(c.ID), "stream_icon": fmt.Sprintf("%s/logo/%d?%s", base, c.ID, query), "tv_archive": 0, "direct_source": "", "added": "0"})
		}
	case "get_short_epg", "get_simple_data_table":
		id, _ := strconv.Atoi(q.Get("stream_id"))
		lim, _ := strconv.Atoi(q.Get("limit"))
		if lim <= 0 {
			if action == "get_short_epg" {
				lim = 4
			} else {
				lim = 500
			}
		}
		lim = min(lim, 500)
		if c := findChannel(s, id); c != nil && primaryCategory(s, *c) != nil {
			now := time.Now()
			for _, p := range c.Guide {
				if !p.Stop.After(now) || p.Start.After(now.Add(time.Duration(s.Settings.GuideDays)*24*time.Hour)) {
					continue
				}
				result = append(result, map[string]any{"id": fmt.Sprintf("%d-%d", id, p.Start.Unix()), "epg_id": tvgID(id), "channel_id": tvgID(id), "title": base64.StdEncoding.EncodeToString([]byte(p.Title)), "description": "", "lang": p.Language, "start": p.Start.UTC().Format("2006-01-02 15:04:05"), "end": p.Stop.UTC().Format("2006-01-02 15:04:05"), "start_timestamp": strconv.FormatInt(p.Start.Unix(), 10), "stop_timestamp": strconv.FormatInt(p.Stop.Unix(), 10)})
				if len(result) >= lim {
					break
				}
			}
		}
		textJSON(w, 200, map[string]any{"epg_listings": result})
		return
	}
	textJSON(w, 200, result)
}

func findChannel(s *State, id int) *Channel {
	i := sort.Search(len(s.Channels), func(i int) bool { return s.Channels[i].ID >= id })
	if i == len(s.Channels) || s.Channels[i].ID != id {
		return nil
	}
	return &s.Channels[i]
}

func (a *App) logo(w http.ResponseWriter, r *http.Request) {
	s, _ := a.store.snapshot()
	if _, _, ok := deviceAuth(s, r); !ok {
		http.Error(w, "Invalid device credentials", 401)
		return
	}
	id, _ := strconv.Atoi(r.PathValue("id"))
	c := findChannel(s, id)
	if c == nil || primaryCategory(s, *c) == nil {
		http.NotFound(w, r)
		return
	}
	var initials strings.Builder
	for _, part := range words.FindAllString(c.Name, 3) {
		for _, letter := range strings.ToUpper(part) {
			initials.WriteRune(letter)
			break
		}
	}
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 128 84"><rect width="128" height="84" rx="15" fill="#163326"/><text x="64" y="53" text-anchor="middle" fill="#9cf5c4" font-family="sans-serif" font-weight="700" font-size="32">%s</text></svg>`, initials.String())
	servePayload(w, r, "image/svg+xml", "", []byte(svg))
}

type Tuner interface {
	ServeChannel(http.ResponseWriter, *http.Request, Channel)
}
type DisabledTuner struct{}

func (DisabledTuner) ServeChannel(w http.ResponseWriter, r *http.Request, c Channel) {
	http.Error(w, "Streaming is not enabled in this ChanMesh instance", 503)
}

type RedirectTuner struct{}

func (RedirectTuner) ServeChannel(w http.ResponseWriter, r *http.Request, c Channel) {
	w.Header().Set("Cache-Control", "no-store")
	if len(c.Sources) == 0 {
		http.NotFound(w, r)
		return
	}
	if _, err := webURL(c.Sources[0].URL); err != nil {
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, c.Sources[0].URL, http.StatusTemporaryRedirect)
}

func (a *App) live(w http.ResponseWriter, r *http.Request) {
	s, _ := a.store.snapshot()
	if _, _, ok := deviceAuth(s, r); !ok {
		http.Error(w, "Invalid device credentials", 401)
		return
	}
	id, _ := strconv.Atoi(strings.TrimSuffix(r.PathValue("stream"), ".ts"))
	c := findChannel(s, id)
	if c == nil || primaryCategory(s, *c) == nil {
		http.NotFound(w, r)
		return
	}
	a.tuner.ServeChannel(w, r, *c)
}
