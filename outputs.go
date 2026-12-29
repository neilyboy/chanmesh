package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type GuideCache struct {
	mu       sync.Mutex
	revision uint64
	bucket   time.Time
	payloads map[string]guidePayload
	bytes    int
}

type guidePayload struct {
	zipped     []byte
	rawSize    int
	rawETag    string
	zippedETag string
	until      time.Time
}

const maxGuideCacheBytes = 32 << 20

func tvgID(id int) string { return fmt.Sprintf("chanmesh.%d", id) }

type guideWriter struct {
	io.Writer
	size int
}

func (w *guideWriter) Write(p []byte) (int, error) {
	n, err := w.Writer.Write(p)
	w.size += n
	return n, err
}

func (g *GuideCache) guideFor(l lineup, profile []string) guidePayload {
	g.mu.Lock()
	defer g.mu.Unlock()
	s, now := l.state, l.now
	bucket := now.Truncate(15 * time.Minute)
	key := strings.Join(profile, "\x00")
	if s.clockView {
		key = "clock-pilot:" + key
	}
	if l.edition != nil {
		key = "edition:" + strconv.FormatUint(s.EditionNumber, 10) + ":" + key
	}
	if profile != nil {
		key = "\x00" + key
	}
	if l.includeAdult {
		key = "adult:" + key
	}
	if l.hideIdleSlots {
		key = "no-idle:" + key
	}
	current := g.payloads == nil || s.Revision >= g.revision
	if current && (g.payloads == nil || g.revision != s.Revision || !g.bucket.Equal(bucket)) {
		g.payloads, g.revision, g.bucket = make(map[string]guidePayload), s.Revision, bucket
		g.bytes = 0
	}
	if current {
		if cached, ok := g.payloads[key]; ok && now.Before(cached.until) {
			return cached
		}
	}
	var z bytes.Buffer
	zw := gzip.NewWriter(&z)
	hash := sha256.New()
	out := &guideWriter{Writer: io.MultiWriter(zw, hash)}
	b := bufio.NewWriterSize(out, 32<<10)
	b.WriteString(xml.Header)
	b.WriteString("<tv generator-info-name=\"ChanMesh\">")
	safe := func(text string) { _ = xml.EscapeText(b, []byte(text)) }
	channels := l.channels()
	for _, c := range channels {
		fmt.Fprintf(b, "<channel id=\"%s\"><display-name>", tvgID(c.ID))
		safe(l.display(c))
		b.WriteString("</display-name></channel>")
	}
	from, to := bucket.Add(-2*time.Hour), bucket.Add(time.Duration(s.Settings.GuideDays)*24*time.Hour)
	for _, c := range channels {
		history := from
		if days := archiveDays(s, c); days > 0 {
			history = bucket.Add(-time.Duration(days) * 24 * time.Hour)
		}
		seen := map[time.Time]bool{}
		for _, p := range l.programmes(c) {
			if c.Event == nil && (!p.Stop.After(history) || !p.Start.Before(to)) || seen[p.Start] {
				continue
			}
			seen[p.Start] = true
			fmt.Fprintf(b, "<programme start=\"%s\" stop=\"%s\" channel=\"%s\"><title", p.Start.UTC().Format("20060102150405 -0700"), p.Stop.UTC().Format("20060102150405 -0700"), tvgID(c.ID))
			if p.Language != "" {
				b.WriteString(" lang=\"")
				safe(p.Language)
				b.WriteByte('"')
			}
			b.WriteByte('>')
			safe(p.Title)
			b.WriteString("</title>")
			if p.Subtitle != "" {
				b.WriteString("<sub-title>")
				safe(p.Subtitle)
				b.WriteString("</sub-title>")
			}
			b.WriteString("</programme>")
		}
	}
	b.WriteString("</tv>")
	_ = b.Flush()
	_ = zw.Close()
	gzipHash := sha256.Sum256(z.Bytes())
	payload := guidePayload{zipped: z.Bytes(), rawSize: out.size, rawETag: payloadETag(hash.Sum(nil)), zippedETag: payloadETag(gzipHash[:])}
	if current && cap(payload.zipped) <= maxGuideCacheBytes {
		until := bucket.Add(15 * time.Minute)
		consider := func(p Programme) {
			for _, change := range []time.Time{p.Start.Add(-24 * time.Hour), p.Stop} {
				if change.After(now) && change.Before(until) {
					until = change
				}
			}
		}
		for _, c := range s.Channels {
			if c.Event != nil {
				consider(*c.Event)
			}
		}
		payload.until = until
		g.bytes -= cap(g.payloads[key].zipped)
		delete(g.payloads, key)
		for oldKey, old := range g.payloads {
			if g.bytes+cap(payload.zipped) <= maxGuideCacheBytes {
				break
			}
			g.bytes -= cap(old.zipped)
			delete(g.payloads, oldKey)
		}
		g.payloads[key] = payload
		g.bytes += cap(payload.zipped)
	}
	return payload
}

type lineup struct {
	espn          *Category
	history       map[string]SourceHealth
	shelves       map[string]*Category
	ordered       []*Category
	edition       *guideEdition
	state         *State
	allowed       map[string]bool
	now           time.Time
	includeAdult  bool
	hideIdleSlots bool
}

func deviceLineup(s *State, user string, now time.Time) lineup {
	l := newLineup(s, s.DeviceProfiles[user], now)
	if e := s.Edition; e != nil && (e.Account == "" || e.Account == user) {
		l.edition = e
	}
	l.includeAdult = s.DeviceAdult[user]
	l.hideIdleSlots = s.DeviceHideIdleSlots[user]
	return l
}

func newLineup(s *State, profile []string, now time.Time) lineup {
	l := lineup{state: s, now: now}
	if profile != nil {
		l.allowed = make(map[string]bool, len(profile))
		for _, key := range profile {
			l.allowed[key] = true
		}
		if len(s.CategoryAliases) != 0 {
			aliases := s.categoryAliasIndex()
			for _, key := range profile {
				l.allowed[aliases.target(key)] = true
			}
		}
	}
	return l
}

func (l lineup) category(c Channel) *Category {
	category, _ := l.visibility(c)
	return category
}

func (s *State) channelHidden(c Channel) bool {
	if c.IdleSlot == nil {
		return s.HiddenChannels[c.ID]
	}
	for _, source := range c.Sources {
		if !s.HiddenIdleSources[strings.TrimSuffix(source.ID, ":idle")] {
			return false
		}
	}
	return len(c.Sources) > 0
}

func (s *State) setChannelHidden(c Channel, hidden bool) {
	if c.IdleSlot == nil && hidden {
		s.HiddenChannels[c.ID] = true
		return
	}
	delete(s.HiddenChannels, c.ID)
	if c.IdleSlot != nil {
		for _, source := range c.Sources {
			key := strings.TrimSuffix(source.ID, ":idle")
			if hidden {
				s.HiddenIdleSources[key] = true
			} else {
				delete(s.HiddenIdleSources, key)
			}
		}
	}
}

func (l lineup) visibility(c Channel) (*Category, string) {
	if l.state.channelHidden(c) {
		return nil, "hidden-channel"
	}
	if c.Event != nil {
		if !c.Event.Stop.After(l.now) {
			return nil, "expired"
		}
		if !l.inWindow(*c.Event) {
			return nil, "scheduled"
		}
	}
	if c.IdleSlot != nil {
		if l.hideIdleSlots {
			return nil, "idle-toggle"
		}
		if slices.ContainsFunc(c.IdleSlot.Events, l.inWindow) {
			return nil, "active-slot"
		}
	}
	var best *Category
	for _, key := range c.Categories {
		if c.IdleSlot == nil && strings.HasPrefix(key, "event-slots:") {
			continue
		}
		cat := l.state.Categories[key]
		if key == "adult" {
			if l.includeAdult {
				return cat, ""
			}
			continue
		}
		if cat == nil || cat.Hidden {
			continue
		}
		if l.allowed != nil {
			if !l.allowed[key] {
				continue
			}
		} else if key == "247" && !l.state.Settings.Include247 {
			continue
		}
		if best == nil || cat.Order < best.Order || cat.Order == best.Order && cat.Number < best.Number {
			best = cat
		}
	}
	if best == nil {
		return nil, "category"
	}
	return best, ""
}

func (l lineup) inWindow(event Programme) bool {
	return event.Stop.After(l.now) && !event.Start.After(l.now.Add(24*time.Hour))
}

func (l lineup) playable(c Channel) bool {
	return l.category(c) != nil && (c.Event == nil || !c.Event.Start.After(l.now))
}

func (l lineup) programmes(c Channel) []Programme {
	title := c.UntimedMatchup
	if c.IdleSlot != nil {
		title = c.Name
	}
	if title != "" {
		start := l.now.UTC().Truncate(24 * time.Hour)
		return []Programme{{Start: start, Stop: start.Add(24 * time.Hour), Title: title}}
	}
	return c.Guide
}

func (l lineup) channels() []Channel {
	var out []Channel
	for _, c := range l.state.Channels {
		if l.category(c) != nil {
			out = append(out, c)
		}
	}
	return out
}

func (l lineup) groupedChannels() map[string][]Channel {
	groups := map[string][]Channel{}
	for _, c := range l.state.Channels {
		if cat := l.outputCategory(c); cat != nil {
			c.Name = l.display(c)
			groups[cat.Key] = append(groups[cat.Key], c)
		}
	}
	for key, channels := range groups {
		if l.espn != nil && key == l.espn.Key {
			l.orderESPN(channels)
			continue
		}
		if l.edition != nil && l.edition.CompactLocals && strings.HasPrefix(key, "edition:LOCALS | ") {
			sort.SliceStable(channels, func(i, j int) bool { return channels[i].Name < channels[j].Name })
			continue
		}
		if !strings.HasPrefix(key, "event-slots:") {
			if l.edition != nil && l.edition.Curated && l.shelves[key] != nil && (rankedShelf(categoryName(l.shelves[key])) || l.edition.Concise && historyShelf(categoryName(l.shelves[key]))) {
				l.rankChannels(channels)
				continue
			}
			if len(l.state.ChannelOrder) != 0 {
				sort.SliceStable(channels, func(i, j int) bool { return channelOrder(l.state, channels[i]) < channelOrder(l.state, channels[j]) })
			}
			continue
		}
		sort.SliceStable(channels, func(i, j int) bool {
			a, b := channels[i].IdleSlot.Number, channels[j].IdleSlot.Number
			return a >= 0 && (b < 0 || a < b)
		})
	}
	return groups
}

func channelOrder(s *State, c Channel) int {
	if order, ok := s.ChannelOrder[c.ID]; ok {
		return order
	}
	return c.ID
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
	if c.Key == "adult" {
		return "Adult"
	}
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
	if preparePayload(w, r, contentType, encoding, payloadETag(sum[:]), len(data)) {
		_, _ = w.Write(data)
	}
}

func payloadETag(sum []byte) string { return fmt.Sprintf("\"%x\"", sum[:16]) }

func preparePayload(w http.ResponseWriter, r *http.Request, contentType, encoding, etag string, length int) bool {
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
			return false
		}
	}
	w.Header().Set("Content-Length", strconv.Itoa(length))
	return r.Method != http.MethodHead
}

func (a *App) playlist(w http.ResponseWriter, r *http.Request) {
	s, _ := a.store.snapshot()
	name, pass, status := a.authenticateDevice(s, r)
	if status != "Active" {
		rejectDevice(w, status)
		return
	}
	s = s.forViewer(name)
	extension := ".ts"
	if (s.DevicePlayback[name].hlsProfile() != "" || r.URL.Query().Get("output") == "m3u8") && a.hls != nil && a.hls.ffmpeg != "" {
		extension = ".m3u8"
	}
	a.exportRequested(w, r, s, name, "Playlist")
	l := deviceLineup(s, name, time.Now())
	a.attachHistory(&l)
	data := playlistPayload(l, baseURL(s, r), name, pass, extension)
	servePayload(w, r, "audio/x-mpegurl; charset=utf-8", "", data)
}

func playlistPayload(l lineup, base, name, pass, extension string) []byte {
	l.setEdition(l.edition)
	q := url.Values{"username": {name}, "password": {pass}}.Encode()
	var out strings.Builder
	fmt.Fprintf(&out, "#EXTM3U x-tvg-url=\"%s/output/epg?%s\" url-tvg=\"%s/output/epg?%s\"\n", tag(base), q, tag(base), q)
	groups := l.groupedChannels()
	for _, cat := range l.outputCategories() {
		for _, c := range groups[cat.Key] {
			idle := ""
			if c.IdleSlot != nil {
				idle = " chanmesh-idle=\"1\""
			}
			if days := archiveDays(l.state, c); days > 0 {
				idle += fmt.Sprintf(" catchup=\"default\" catchup-days=\"%d\" catchup-source=\"%s/timeshift/%s/%s/{duration:60}/{utc:yyyy-MM-dd:HH-mm}/%d.ts\"",
					days, tag(base), url.PathEscape(name), url.PathEscape(pass), c.ID)
			}
			fmt.Fprintf(&out, "#EXTINF:-1 tvg-id=\"%s\" tvg-chno=\"%d\" tvg-name=\"%s\" tvg-logo=\"%s/logo/%d?%s\" group-title=\"%s\"%s,%s\n%s/live/%s/%s/%d%s\n",
				tvgID(c.ID), c.ID, tag(c.Name), tag(base), c.ID, q, tag(categoryName(cat)), idle, tag(c.Name), base, url.PathEscape(name), url.PathEscape(pass), c.ID, extension)
		}
	}
	return []byte(out.String())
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
	user, _, status := a.authenticateDevice(s, r)
	if status != "Active" {
		rejectDevice(w, status)
		return
	}
	s = s.forViewer(user)
	a.exportRequested(w, r, s, user, "Guide")
	payload := a.exports.guideFor(deviceLineup(s, user, time.Now()), s.DeviceProfiles[user])
	w.Header().Set("Vary", "Accept-Encoding")
	const contentType = "application/xml; charset=utf-8"
	if acceptsGzip(r.Header.Get("Accept-Encoding")) {
		if preparePayload(w, r, contentType, "gzip", payload.zippedETag, len(payload.zipped)) {
			_, _ = w.Write(payload.zipped)
		}
		return
	}
	if preparePayload(w, r, contentType, "", payload.rawETag, payload.rawSize) {
		zr, err := gzip.NewReader(bytes.NewReader(payload.zipped))
		if err == nil {
			defer zr.Close()
			_, _ = io.Copy(w, zr)
		}
	}
}

func (a *App) xtream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	s, _ := a.store.snapshot()
	user, pass, status := a.authenticateDevice(s, r)
	if status == "" {
		textJSON(w, 401, map[string]any{"user_info": map[string]int{"auth": 0}})
		return
	}
	sub := s.DeviceSubscriptions[user]
	if status != "Active" {
		xtreamStatus := status
		if status != "Expired" {
			xtreamStatus = "Disabled"
		}
		textJSON(w, 200, map[string]any{"user_info": map[string]any{"username": user, "auth": 0, "status": xtreamStatus,
			"message": "Device subscription: " + status, "exp_date": sub.xtreamExpiry(), "max_connections": strconv.Itoa(s.DevicePlayback[user].MaxStreams)}})
		return
	}
	q := r.URL.Query()
	action := q.Get("action")
	if action == "" {
		active := 0
		if engine, ok := a.tuner.(*StreamEngine); ok {
			active = engine.deviceCount(user)
		}
		formats := []string{"ts"}
		if a.hls != nil && a.hls.ffmpeg != "" {
			formats = append(formats, "m3u8")
		}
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
			"user_info":   map[string]any{"username": user, "password": pass, "auth": 1, "status": "Active", "exp_date": sub.xtreamExpiry(), "is_trial": "0", "active_cons": strconv.Itoa(active), "max_connections": strconv.Itoa(s.DevicePlayback[user].MaxStreams), "allowed_output_formats": formats},
			"server_info": map[string]any{"url": u.Hostname(), "port": port, "https_port": "443", "server_protocol": u.Scheme, "timezone": "UTC", "timestamp_now": time.Now().Unix()},
		})
		return
	}
	if a.vodAPI(w, r, s, user, pass, action) {
		return
	}
	result := make([]map[string]any, 0)
	s = s.forViewer(user)
	lineup := deviceLineup(s, user, time.Now())
	lineup.setEdition(lineup.edition)
	switch action {
	case "get_live_categories":
		a.exportRequested(w, r, s, user, "Categories")
		used := map[string]bool{}
		for _, stream := range s.Channels {
			if c := lineup.outputCategory(stream); c != nil {
				used[c.Key] = true
			}
		}
		for _, c := range lineup.outputCategories() {
			if used[c.Key] {
				result = append(result, map[string]any{"category_id": strconv.Itoa(c.Number), "category_name": categoryName(c), "parent_id": 0})
			}
		}
	case "get_live_streams":
		a.attachHistory(&lineup)
		filter := q.Get("category_id")
		if filter == "" {
			a.exportRequested(w, r, s, user, "Playlist")
		} else {
			a.exportRequested(w, r, s, user, "Partial")
		}
		query := url.Values{"username": {user}, "password": {pass}}.Encode()
		base := baseURL(s, r)
		groups := lineup.groupedChannels()
		for _, cat := range lineup.outputCategories() {
			if filter != "" && strconv.Itoa(cat.Number) != filter {
				continue
			}
			for _, c := range groups[cat.Key] {
				days := archiveDays(s, c)
				archive := 0
				if days > 0 {
					archive = 1
				}
				result = append(result, map[string]any{"num": c.ID, "stream_id": c.ID, "name": c.Name, "stream_type": "live", "category_id": strconv.Itoa(cat.Number), "category_ids": []int{cat.Number}, "epg_channel_id": tvgID(c.ID), "stream_icon": fmt.Sprintf("%s/logo/%d?%s", base, c.ID, query), "tv_archive": archive, "tv_archive_duration": days, "direct_source": "", "added": "0"})
			}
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
		if c := findChannel(s, id); c != nil && lineup.category(*c) != nil {
			now := lineup.now
			to := now.Add(time.Duration(s.Settings.GuideDays) * 24 * time.Hour)
			var earliest time.Time
			if action == "get_simple_data_table" {
				if days := archiveDays(s, *c); days > 0 {
					earliest = now.Add(-time.Duration(days) * 24 * time.Hour)
				}
			}
			programmes := lineup.programmes(*c)
			appendListing := func(p Programme, archived bool) {
				entry := map[string]any{"id": fmt.Sprintf("%d-%d", id, p.Start.Unix()), "epg_id": tvgID(id), "channel_id": tvgID(id), "title": base64.StdEncoding.EncodeToString([]byte(p.Title)), "description": "", "lang": p.Language, "start": p.Start.UTC().Format("2006-01-02 15:04:05"), "end": p.Stop.UTC().Format("2006-01-02 15:04:05"), "start_timestamp": strconv.FormatInt(p.Start.Unix(), 10), "stop_timestamp": strconv.FormatInt(p.Stop.Unix(), 10)}
				if action == "get_simple_data_table" {
					entry["has_archive"] = 0
					if archived {
						entry["has_archive"] = 1
					}
				}
				result = append(result, entry)
			}
			for _, p := range programmes {
				if p.Stop.After(now) && !p.Start.After(to) {
					appendListing(p, false)
				}
				if len(result) >= lim {
					break
				}
			}
			if !earliest.IsZero() && len(result) < lim {
				live := len(result)
				for i := len(programmes) - 1; i >= 0 && len(result) < lim; i-- {
					p := programmes[i]
					if p.Start.Truncate(time.Minute).Before(earliest) {
						break
					}
					if !p.Stop.After(now) && !p.Start.After(to) {
						appendListing(p, true)
					}
				}
				slices.Reverse(result)
				slices.Reverse(result[len(result)-live:])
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

type Tuner interface {
	ServeChannel(http.ResponseWriter, *http.Request, Channel)
}
type DisabledTuner struct{}

func (DisabledTuner) ServeChannel(w http.ResponseWriter, r *http.Request, c Channel) {
	http.Error(w, "Streaming is not enabled in this ChanMesh instance", 503)
}

func (a *App) live(w http.ResponseWriter, r *http.Request) {
	s, _ := a.store.snapshot()
	user, pass, status := a.authenticateDevice(s, r)
	if status != "Active" {
		rejectDevice(w, status)
		return
	}
	s = s.forViewer(user)
	stream := r.PathValue("stream")
	id, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimSuffix(stream, ".ts"), ".m3u8"))
	c := findChannel(s, id)
	if c == nil || !deviceLineup(s, user, time.Now()).playable(*c) {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	policy := s.DevicePlayback[user]
	profile := policy.hlsProfile()
	query := r.URL.Query()
	if next := query.Get("adaptive"); policy.Quality == "" && qualityHeight(next) > 0 {
		profile = next
	}
	if profile != "" || strings.HasSuffix(stream, ".m3u8") {
		if a.hls == nil || a.hls.ffmpeg == "" {
			http.Error(w, "HLS unavailable", 503)
			return
		}
		if profile == "" {
			profile = "copy"
			if query.Get("profile") == "nvenc" && a.hls.nvenc {
				profile = "nvenc"
			}
		}
		path := fmt.Sprintf("/hls/%s/%s/%d/%s/index.m3u8", url.PathEscape(user), url.PathEscape(pass), id, profile)
		params := url.Values{}
		if pin := query.Get("source"); pin != "" {
			params.Set("source", pin)
		}
		if profile == query.Get("adaptive") {
			params.Set("from", query.Get("from"))
		}
		if len(params) > 0 {
			path += "?" + params.Encode()
		}
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, path, http.StatusTemporaryRedirect)
		return
	}
	reconnect := deviceReconnectKey(r, "live:"+strconv.Itoa(c.ID), query.Get("source"))
	r, _, finish := a.beginDeviceRequest(w, r, user, "", reconnect)
	if r != nil {
		defer finish()
		a.tuner.ServeChannel(w, r, *c)
	}
}

func (a *App) hlsOutput(w http.ResponseWriter, r *http.Request) {
	s, _ := a.store.snapshot()
	user, _, status := a.authenticateDevice(s, r)
	if status != "Active" {
		rejectDevice(w, status)
		return
	}
	s = s.forViewer(user)
	id, _ := strconv.Atoi(r.PathValue("channel"))
	c := findChannel(s, id)
	if c == nil || !deviceLineup(s, user, time.Now()).playable(*c) || a.hls == nil {
		http.NotFound(w, r)
		return
	}
	r, _, finish := a.beginDeviceRequest(w, r, user, "", "")
	if r != nil {
		defer finish()
		a.hls.serve(w, r, *c, user, s.DevicePlayback[user])
	}
}
