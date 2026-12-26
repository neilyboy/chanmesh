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
	now := time.Now()
	streams := engine.deviceTotal(user, now)
	relay := engine.loginRelay(user, streams, now)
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
	textJSON(w, 200, map[string]any{"Version": version, "Checks": checks, "Streams": streams, "Watching": busy, "Clock": user == s.clockScope && s.clockRows != nil, "Protocol": 1, "Relay": relay})
}

type relayIssue struct {
	at      time.Time
	kind    string
	viewers map[string]bool
}

type loginRelaySnapshot struct {
	PacketMS int64
	Issue    string
	IssueSec int64
	Resumed  bool
}

// Caller holds engine.mu. Never forward upstream status text, identifiers,
// source names, guide titles or activity for another login.
func (e *StreamEngine) noteRelayIssue(b *broadcast, item relayIncident) {
	kind := "interruption"
	switch item.Reason {
	case "Matched game handoff":
		return
	case "Packet timeout":
		kind = "timeout"
	case "Recovered packet gap":
		kind = "gap"
	case "Stream ended":
		kind = "ended"
	case "Connect or header timeout":
		kind = "connect"
	}
	viewers := map[string]bool{}
	for name, n := range b.devices {
		if name != "" && n > 0 {
			viewers[name] = true
		}
	}
	for l, end := range e.hlsDevices {
		if l.key.channel == b.channel.ID && item.At.Before(end) {
			viewers[l.device] = true
		}
	}
	b.lastIssue = relayIssue{item.At, kind, viewers}
}

// Only one active TS viewer or unexpired HLS lease can be attributed to
// a login. Even then it is not proof of which physical TV is watching.
func (e *StreamEngine) loginRelay(user string, streams int, now time.Time) *loginRelaySnapshot {
	if streams != 1 || user == "" {
		return nil
	}
	var active *broadcast
	for _, b := range e.sessions {
		if b.devices[user] > 0 {
			if active != nil {
				return nil
			}
			active = b
		}
	}
	for l, end := range e.hlsDevices {
		if l.device != user || !now.Before(end) {
			continue
		}
		if active != nil {
			return nil
		}
		active = e.sessions[l.key.channel]
	}
	if active == nil || active.ctx.Err() != nil {
		return nil
	}
	active.mu.Lock()
	last := active.lastTS
	active.mu.Unlock()
	r := &loginRelaySnapshot{PacketMS: -1}
	if !last.IsZero() {
		r.PacketMS = max(0, now.Sub(last).Milliseconds())
	}
	issue := active.lastIssue
	if issue.viewers[user] && now.Sub(issue.at) >= 0 && now.Sub(issue.at) <= 5*time.Minute {
		r.Issue = issue.kind
		r.IssueSec = int64(now.Sub(issue.at) / time.Second)
		r.Resumed = last.After(issue.at)
	}
	return r
}
