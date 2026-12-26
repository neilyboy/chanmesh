package main

import (
	"net/http"
	"time"
)

// Status polls must not appear as TV activity or replace a viewer's last IP.
func (a *App) playerStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	s, _ := a.store.snapshot()
	user, _, ok := deviceAuth(s, r)
	if !ok || r.URL.RawQuery != "" || s.DeviceSubscriptions[user].status(time.Now()) != "Active" {
		http.Error(w, "Device login required", http.StatusUnauthorized)
		return
	}
	engine, ok := a.tuner.(*StreamEngine)
	if !ok {
		http.Error(w, "Playback status unavailable", http.StatusServiceUnavailable)
		return
	}
	engine.mu.Lock()
	streams := engine.deviceTotal(user, time.Now())
	engine.mu.Unlock()
	version := s.EditionNumber
	if s.Edition != nil && s.Edition.Account != "" && s.Edition.Account != user {
		version = 0
	}
	d := &a.deviceActivity
	d.mu.Lock()
	busy := len(d.requests[user]) > 0 || streams > 0
	checks := map[string]exportCheck{}
	for _, kind := range []string{"Guide", "Playlist"} {
		if v, ok := d.exports[user][kind]; ok {
			checks[kind] = v
		}
	}
	d.mu.Unlock()
	textJSON(w, 200, map[string]any{"Version": version, "Checks": checks, "Streams": streams, "Watching": busy, "Clock": user == s.clockScope && s.clockRows != nil, "Protocol": 1})
}
