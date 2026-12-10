package main

import (
	"crypto/sha256"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const archiveTimeFormat = "2006-01-02:15-04"

func archiveProvider(s *State, source Source) *Provider {
	p := s.Providers[source.Provider]
	if p == nil || !p.Enabled || p.Kind != "xtream" || source.ArchiveDays <= 0 {
		return nil
	}
	return p
}

func archiveDays(s *State, ch Channel) int {
	days := 0
	for _, source := range ch.Sources {
		if archiveProvider(s, source) != nil {
			days = max(days, source.ArchiveDays)
		}
	}
	return days
}

func archiveProgrammeAt(guide []Programme, start time.Time) *Programme {
	i := sort.Search(len(guide), func(i int) bool { return !guide[i].Start.Before(start) })
	if i < len(guide) && guide[i].Start.Before(start.Add(time.Minute)) {
		return &guide[i]
	}
	return nil
}

type archiveTune struct {
	source   Source
	provider *Provider
}

func archiveTunes(s *State, ch *Channel, start, now time.Time) []archiveTune {
	var listing *Programme
	if len(ch.Sources) > 1 && ch.Event == nil && ch.IdleSlot == nil && ch.UntimedMatchup == "" {
		listing = archiveProgrammeAt(ch.Guide, start)
	}
	var matches, noGuide []archiveTune
	for _, source := range ch.Sources {
		p := archiveProvider(s, source)
		if p == nil || now.Sub(start) > time.Duration(source.ArchiveDays)*24*time.Hour {
			continue
		}
		tune := archiveTune{source, p}
		if listing != nil {
			guide := p.Guide[strings.ToLower(strings.TrimSpace(source.TVG))]
			if len(guide) == 0 {
				noGuide = append(noGuide, tune)
				continue
			}
			show := archiveProgrammeAt(guide, start)
			if show == nil || normal(fold(show.Title)) != normal(fold(listing.Title)) {
				continue
			}
		}
		matches = append(matches, tune)
	}
	return append(matches, noGuide...)
}

func (a *App) timeshift(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox")
	s, _ := a.store.snapshot()
	user, _, status := a.authenticateDevice(s, r)
	if status != "Active" {
		rejectDevice(w, status)
		return
	}
	duration := r.PathValue("duration")
	minutes, err := strconv.Atoi(duration)
	start, dateErr := time.Parse(archiveTimeFormat, r.PathValue("start"))
	stream := r.PathValue("stream")
	id, idErr := strconv.Atoi(strings.TrimSuffix(stream, ".ts"))
	now := time.Now()
	if err != nil || minutes < 1 || minutes > 1440 || dateErr != nil || !start.Before(now) || idErr != nil || id < 1 {
		http.Error(w, "Invalid catch-up window", http.StatusBadRequest)
		return
	}
	ch := findChannel(s, id)
	if ch == nil || deviceLineup(s, user, now).category(*ch) == nil || archiveDays(s, *ch) == 0 {
		http.NotFound(w, r)
		return
	}
	engine, ok := a.tuner.(*StreamEngine)
	if !ok {
		http.Error(w, "Playback unavailable", http.StatusServiceUnavailable)
		return
	}
	item := "archive:" + strconv.Itoa(id) + ":" + start.Format(archiveTimeFormat) + ":" + strconv.Itoa(minutes)
	r, activity, finish := a.beginDeviceRequest(w, r, user, ch.Name, deviceReconnectKey(r, item, r.Header.Get("Range")))
	if r == nil {
		return
	}
	defer finish()
	if !engine.reserveDevice(user, s.DevicePlayback[user].MaxStreams) {
		writeDeviceLimit(w)
		return
	}
	defer func() {
		engine.mu.Lock()
		defer engine.mu.Unlock()
		engine.releaseDevice(user)
	}()
	a.deviceActivity.mu.Lock()
	activity.active = true
	a.deviceActivity.mu.Unlock()
	ranged := r.Header.Get("Range") != ""
	for _, tune := range archiveTunes(s, ch, start, now) {
		if r.Context().Err() != nil {
			break
		}
		source, p := tune.source, tune.provider
		upstreamID, ok := strings.CutPrefix(source.ID, p.ID+":")
		if !ok {
			continue
		}
		upstreamID, _, _ = strings.Cut(upstreamID, ":event:")
		upstreamID = strings.TrimSuffix(upstreamID, ":idle")
		if number, err := strconv.ParseInt(upstreamID, 10, 64); err != nil || number <= 0 {
			continue
		}
		u, err := webURL(p.URL)
		if err != nil {
			continue
		}
		u.RawPath = strings.TrimRight(u.EscapedPath(), "/") + "/timeshift/" + url.PathEscape(p.Username) + "/" + url.PathEscape(p.Password) + "/" + strconv.Itoa(minutes) + "/" + start.Format(archiveTimeFormat) + "/" + upstreamID + ".ts"
		u.Path, err = url.PathUnescape(u.RawPath)
		if err != nil {
			continue
		}
		upstream := u.String()
		file := sha256.Sum256([]byte(p.ID + "\x00" + upstream))
		if engine.serveVOD(w, r, p, upstream, func() (func(), bool) {
			return engine.acceptVODFile(vodPinKey{device: user, item: item}, file, ranged)
		}, func(provider string) {
			a.deviceActivity.mu.Lock()
			defer a.deviceActivity.mu.Unlock()
			activity.provider = provider
		}) {
			return
		}
	}
	http.Error(w, "No catch-up source available for this time", http.StatusServiceUnavailable)
}
