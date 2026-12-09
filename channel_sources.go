package main

import (
	"net/http"
	"strconv"
	"time"
)

func hasChannelSource(ch Channel, id string) bool {
	for _, source := range ch.Sources {
		if source.ID == id {
			return true
		}
	}
	return false
}

type channelSourceInfo struct {
	ID, Provider, Codec             string
	Width, Height, Failures, Stalls int
	FPS                             float64
	Bitrate, WatchedSeconds         int64
	Measured, Primary               bool
}

func (a *App) channelSources(w http.ResponseWriter, r *http.Request) {
	s, _ := a.store.snapshot()
	user, _, valid := deviceAuth(s, r)
	w.Header().Set("Cache-Control", "no-store")
	if !valid {
		http.Error(w, "Invalid device credentials", http.StatusUnauthorized)
		return
	}
	id, _ := strconv.Atoi(r.PathValue("id"))
	ch := findChannel(s, id)
	if ch == nil || newLineup(s, s.DeviceProfiles[user], time.Now()).category(*ch) == nil {
		http.NotFound(w, r)
		return
	}
	out := []channelSourceInfo{}
	engine, _ := a.tuner.(*StreamEngine)
	var primary string
	var activeSeconds int64
	if engine != nil {
		engine.mu.Lock()
		if b := engine.sessions[id]; b != nil {
			b.mu.Lock()
			primary = b.source
			if !b.sourceSince.IsZero() {
				activeSeconds = int64(b.lastTS.Sub(b.sourceSince).Seconds())
			}
			b.mu.Unlock()
		}
	}
	for _, source := range ch.Sources {
		provider := s.Providers[source.Provider]
		if provider == nil || !provider.Enabled {
			continue
		}
		var health SourceHealth
		if engine != nil {
			health = engine.health[source.ID]
		}
		info := channelSourceInfo{
			ID: source.ID, Provider: provider.Name, Codec: health.Codec, Width: health.Width, Height: health.Height,
			FPS: health.FPS, Bitrate: health.Bitrate, WatchedSeconds: int64(health.Watched.Seconds()),
			Failures: health.Failures, Stalls: health.Stalls, Primary: primary == source.ID,
			Measured: health.Height > 0 || health.Bitrate > 0,
		}
		if info.Primary {
			info.WatchedSeconds += activeSeconds
		}
		out = append(out, info)
	}
	if engine != nil {
		engine.mu.Unlock()
	}
	textJSON(w, http.StatusOK, out)
}
