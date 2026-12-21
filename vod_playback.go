package main

import (
	"context"
	"crypto/sha256"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type vodPinKey struct {
	device, item string
	episode      vodEpisodeKey
}

type vodPin struct {
	file    [32]byte
	active  int
	expires time.Time
}

const vodPinTTL = 30 * time.Minute

func (e *StreamEngine) acceptVODFile(key vodPinKey, file [32]byte, ranged bool) (func(), bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	for k, pin := range e.vodPins {
		if pin.active == 0 && !now.Before(pin.expires) {
			delete(e.vodPins, k)
		}
	}
	pin := e.vodPins[key]
	if pin == nil || pin.file != file {
		if pin != nil && (ranged || pin.active != 0) {
			return nil, false
		}
		pin = &vodPin{file: file}
		e.vodPins[key] = pin
	}
	pin.active++
	return func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		pin.active--
		pin.expires = time.Now().Add(vodPinTTL)
	}, true
}

func (a *App) vodPlayback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox")
	s, _ := a.store.snapshot()
	user, _, status := a.authenticateDevice(s, r)
	if status != "Active" {
		rejectDevice(w, status)
		return
	}
	engine, ok := a.tuner.(*StreamEngine)
	if !ok || a.vod == nil {
		http.Error(w, "Playback unavailable", 503)
		return
	}
	kind := "movie"
	series := strings.HasPrefix(r.URL.Path, "/series/")
	if series {
		kind = "series"
	}
	id, _, _ := strings.Cut(r.PathValue("stream"), ".")
	var episode vodEpisodeKey
	if series {
		parts := strings.Split(id, "-")
		if len(parts) != 3 {
			http.NotFound(w, r)
			return
		}
		season, errS := strconv.Atoi(parts[1])
		number, errN := strconv.Atoi(parts[2])
		if errS != nil || errN != nil || season < 0 || number < 1 {
			http.NotFound(w, r)
			return
		}
		id, episode = parts[0], vodEpisodeKey{season, number}
	}
	entry := a.vod.entry(id)
	if entry.id == "" || entry.series != series || len(entry.categories(s.DeviceVOD[user], time.Now())) == 0 {
		http.NotFound(w, r)
		return
	}
	reconnect := ""
	if r.Method == http.MethodGet {
		reconnect = deviceReconnectKey(r, kind+":"+r.PathValue("stream"), r.Header.Get("Range"))
	}
	r, activity, finish := a.beginDeviceRequest(w, r, user, entry.name, reconnect)
	if r == nil {
		return
	}
	defer finish()
	if !engine.reserveDevice(user, s.DevicePlayback[user].MaxStreams) {
		writeDeviceLimit(w)
		return
	}
	a.deviceActivity.mu.Lock()
	activity.active = true
	a.deviceActivity.mu.Unlock()
	defer func() {
		engine.mu.Lock()
		defer engine.mu.Unlock()
		engine.releaseDevice(user)
	}()
	key := vodPinKey{user, id, episode}
	ranged := r.Header.Get("Range") != ""
	for _, source := range entry.available(s) {
		p := s.Providers[source.provider]
		itemID, ext := source.id, source.ext
		if series {
			ep, ok := a.vod.detail(r.Context(), p, source, true).episodes[episode]
			if !ok {
				continue
			}
			itemID, ext = string(ep.ID), vodExt(ep.Extension)
		}
		p = source.providerFor(engine.state())
		if p == nil || r.Context().Err() != nil {
			continue
		}
		u, err := webURL(p.URL)
		if err != nil {
			continue
		}
		u.RawPath = strings.TrimRight(u.EscapedPath(), "/") + "/" + kind + "/" + url.PathEscape(p.Username) + "/" + url.PathEscape(p.Password) + "/" + url.PathEscape(itemID) + "." + ext
		u.Path, err = url.PathUnescape(u.RawPath)
		if err != nil {
			continue
		}
		upstream := u.String()
		file := sha256.Sum256([]byte(p.ID + "\x00" + upstream))
		engine.mu.Lock()
		pin := engine.vodPins[key]
		mismatch := ranged && pin != nil && (pin.active != 0 || time.Now().Before(pin.expires)) && pin.file != file
		engine.mu.Unlock()
		if mismatch {
			continue
		}
		if engine.serveVOD(w, r, p, upstream, func() (func(), bool) {
			return engine.acceptVODFile(key, file, ranged)
		}, func(provider string) {
			a.deviceActivity.mu.Lock()
			defer a.deviceActivity.mu.Unlock()
			activity.provider = provider
		}) {
			return
		}
	}
	http.Error(w, "No VOD source available", 503)
}

func (e *StreamEngine) serveVOD(w http.ResponseWriter, r *http.Request, p *Provider, upstream string, accept func() (func(), bool), watching func(string)) bool {
	e.mu.Lock()
	ok := e.reserveProvider(p)
	e.mu.Unlock()
	if !ok {
		return false
	}
	watching(p.Name)
	defer watching("")
	defer func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.releaseProvider(p.ID)
	}()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, r.Method, upstream, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", "ChanMesh/0.2")
	if rangeHeader := r.Header.Get("Range"); rangeHeader != "" {
		req.Header.Set("Range", rangeHeader)
	}
	timer := time.AfterFunc(e.stall, cancel)
	defer timer.Stop()
	resp, err := e.client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if req.Header.Get("Range") != "" && resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		if value := resp.Header.Get("Content-Range"); value != "" {
			w.Header().Set("Content-Range", value)
		}
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return true
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return false
	}
	if value := req.Header.Get("Range"); value != "" && value != "bytes=0-" && resp.StatusCode != http.StatusPartialContent {
		return false
	}
	media, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || strings.Contains(media, "mpegurl") || strings.Contains(media, "xml") ||
		(!strings.HasPrefix(media, "video/") && !strings.HasPrefix(media, "audio/") &&
			media != "application/octet-stream" && media != "application/mp4") {
		return false
	}
	buf := make([]byte, 32*1024)
	n := 0
	if r.Method != http.MethodHead {
		n, err = resp.Body.Read(buf)
		if n == 0 {
			return false
		}
	}
	timer.Stop()
	release, ok := accept()
	if !ok {
		return false
	}
	defer release()
	for _, key := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges"} {
		if value := resp.Header.Get(key); value != "" {
			w.Header().Set(key, value)
		}
	}
	w.WriteHeader(resp.StatusCode)
	if r.Method == http.MethodHead {
		return true
	}
	controller := http.NewResponseController(w)
	for n > 0 {
		_ = controller.SetWriteDeadline(time.Now().Add(e.startup))
		if _, writeErr := w.Write(buf[:n]); writeErr != nil {
			break
		}
		if err != nil {
			break
		}
		timer.Reset(e.stall)
		n, err = resp.Body.Read(buf)
		timer.Stop()
	}
	_ = controller.SetWriteDeadline(time.Time{})
	return true
}
