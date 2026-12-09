package main

import (
	"errors"
	"net/http"
	"strconv"
	"time"
)

type devicePlayback struct {
	MaxStreams          int
	Quality             string
	NormalizeTimestamps bool
}

func (p devicePlayback) hlsProfile() string {
	if qualityHeight(p.Quality) > 0 {
		return p.Quality
	}
	if p.NormalizeTimestamps {
		return "copy"
	}
	return ""
}

func (e *StreamEngine) adaptiveProfile(ch int, device, from string, now time.Time) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	b := e.sessions[ch]
	if b == nil || b.ctx.Err() != nil {
		return ""
	}
	peer := false
	for name, count := range b.devices {
		if name != device && count > 0 {
			peer = true
			break
		}
	}
	if !peer {
		for lease, expiry := range e.hlsDevices {
			if lease.key.channel == ch && lease.device != device && now.Before(expiry) {
				peer = true
				break
			}
		}
	}
	if !peer {
		return ""
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.source == "" || b.lastTS.Sub(b.sourceSince) < 15*time.Second || now.Sub(b.lastTS) >= e.stall/2 {
		return ""
	}
	height := e.health[b.source].Height
	if from != "" {
		if prior := qualityHeight(from); prior > 0 && prior < height {
			height = prior
		}
	}
	switch {
	case height > 1080:
		return "1080p"
	case height > 720:
		return "720p"
	case height > 480:
		return "480p"
	default:
		return ""
	}
}

func (e *StreamEngine) hasHLSLease(lease deviceHLSLease, now time.Time) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return now.Before(e.hlsDevices[lease])
}

func (a *App) adaptiveQuality(w http.ResponseWriter, r *http.Request) {
	s, _ := a.store.snapshot()
	user, _, ok := deviceAuth(s, r)
	w.Header().Set("Cache-Control", "no-store")
	if !ok {
		http.Error(w, "Invalid device credentials", http.StatusUnauthorized)
		return
	}
	id, _ := strconv.Atoi(r.PathValue("id"))
	ch := findChannel(s, id)
	now := time.Now()
	if ch == nil || !newLineup(s, s.DeviceProfiles[user], now).playable(*ch) {
		http.NotFound(w, r)
		return
	}
	profile := ""
	if s.DevicePlayback[user].Quality == "" && a.hls != nil && a.hls.ffmpeg != "" {
		profile = a.hls.engine.adaptiveProfile(id, user, r.URL.Query().Get("from"), now)
	}
	textJSON(w, 200, map[string]string{"quality": profile})
}

func qualityHeight(profile string) int {
	switch profile {
	case "1080p":
		return 1080
	case "720p":
		return 720
	case "480p":
		return 480
	}
	return 0
}

var errDeviceLimit = errors.New("device stream limit reached")

func writeDeviceLimit(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	http.Error(w, "Device stream limit reached. Stop another stream and try again.", http.StatusTooManyRequests)
}

type deviceHLSLease struct {
	device string
	key    hlsKey
}

func (e *StreamEngine) deviceTotal(device string, now time.Time) int {
	total := e.devices[device]
	for lease, expires := range e.hlsDevices {
		if !now.Before(expires) {
			delete(e.hlsDevices, lease)
		} else if lease.device == device {
			total++
		}
	}
	return total
}

func (e *StreamEngine) deviceHasCapacity(device string, limit int) bool {
	return limit == 0 || e.deviceTotal(device, time.Now()) < limit
}

func (e *StreamEngine) reserveDevice(device string, limit int) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.deviceHasCapacity(device, limit) {
		return false
	}
	e.devices[device]++
	return true
}

func (e *StreamEngine) releaseDevice(device string) {
	if e.devices[device] <= 1 {
		delete(e.devices, device)
	} else {
		e.devices[device]--
	}
}

func (e *StreamEngine) reserveHLSDevice(lease deviceHLSLease, limit int, ttl time.Duration) bool {
	return e.switchHLSDevice(lease, limit, ttl, false)
}

func (e *StreamEngine) refreshHLSSegment(lease deviceHLSLease, limit int, ttl time.Duration, adaptive bool) bool {
	if !adaptive {
		return e.reserveHLSDevice(lease, limit, ttl)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	if !now.Before(e.hlsDevices[lease]) {
		return false
	}
	e.hlsDevices[lease] = now.Add(ttl)
	return true
}

func (e *StreamEngine) switchHLSDevice(lease deviceHLSLease, limit int, ttl time.Duration, replace bool) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	total := e.deviceTotal(lease.device, now)
	if replace {
		for prior := range e.hlsDevices {
			if prior != lease && prior.device == lease.device && prior.key.channel == lease.key.channel {
				delete(e.hlsDevices, prior)
				total--
			}
		}
	}
	if _, active := e.hlsDevices[lease]; !active && limit > 0 && total >= limit {
		return false
	}
	e.hlsDevices[lease] = now.Add(ttl)
	return true
}
