package main

import (
	"math"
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
	// Verified is false when this source's own guide does not show the live
	// matchup listed for the channel, so players can count real backups.
	Verified bool
	// Recent weighs failures from the last day; older ones fade out.
	Recent float64
}

func (a *App) channelSources(w http.ResponseWriter, r *http.Request) {
	s, _ := a.store.snapshot()
	user, _, status := a.authenticateDevice(s, r)
	w.Header().Set("Cache-Control", "no-store")
	if status != "Active" {
		rejectDevice(w, status)
		return
	}
	id, _ := strconv.Atoi(r.PathValue("id"))
	s = s.forViewer(user)
	ch := findChannel(s, id)
	if ch == nil || deviceLineup(s, user, time.Now()).category(*ch) == nil {
		http.NotFound(w, r)
		return
	}
	out := []channelSourceInfo{}
	now := time.Now()
	safe := map[string]bool{}
	for _, source := range gameSafeSources(s, *ch, now) {
		safe[source.ID] = true
	}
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
			Verified: safe[source.ID], Recent: math.Round(health.recentFailures(now)*100) / 100,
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
