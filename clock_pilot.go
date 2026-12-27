package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"time"
)

// The release timestamp survives automatic extensions, not a new publication.
func (s *State) clockRelease() string {
	if s.Edition == nil || s.Edition.Account == "" || s.Edition.At.IsZero() {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(s.Edition.Account+"\x00"+s.Edition.At.UTC().Format(time.RFC3339Nano))))
}

func pinClockRelease(dir string, now time.Time, w io.Writer) bool {
	path := os.Getenv("CHANMESH_CLOCK_PIN_FILE")
	if path == "" {
		return false
	}
	s, err := rehearsalSnapshot(dir)
	if err != nil || s.clockRelease() == "" || s.EditionNumber == 0 || strconv.FormatUint(s.EditionNumber, 10) != os.Getenv("CHANMESH_CLOCK_EDITION") {
		return false
	}
	s.stableCatalog = true
	s.prepareClockWithPin(now, "")
	if s.clockScope == "" || !compareClock(s, now, w) {
		return false
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return false
	}
	_, err = f.WriteString(s.clockRelease())
	return f.Close() == nil && err == nil
}

func (s *State) prepareClock(now time.Time) {
	s.prepareClockWithPin(now, os.Getenv("CHANMESH_CLOCK_PIN_FILE"))
}
func (s *State) prepareClockWithPin(now time.Time, path string) {
	s.clockRows = nil
	s.clockScope = ""
	version, err := strconv.ParseUint(os.Getenv("CHANMESH_CLOCK_EDITION"), 10, 64)
	if err != nil || version == 0 || version > s.EditionNumber || s.Edition == nil || s.Edition.Account == "" {
		return
	}
	if path != "" {
		pin, e := os.ReadFile(path)
		if e != nil || len(pin) != 64 || string(pin) != s.clockRelease() {
			return
		}
	} else if version != s.EditionNumber {
		return
	}
	if _, ok := s.Devices[s.Edition.Account]; !ok {
		return
	}
	s.clockScope = s.Edition.Account
	s.clockRows = clockProjection(s, now)
}

func (s *State) forViewer(user string) *State {
	if user == "" || user != s.clockScope || s.clockRows == nil || s.Edition == nil || s.Edition.Account != user {
		return s
	}
	if _, ok := s.Devices[user]; !ok {
		return s
	}
	view := *s
	view.Channels = s.clockRows
	view.clockView = true
	return &view
}

func clockProjection(s *State, now time.Time) []Channel {
	rows := slices.Clone(s.Channels)
	// Never infer a second provider's assignment from a numbered slot.
	blocked := map[feedKey]bool{}
	for _, c := range rows {
		if c.IdleSlot != nil && (len(c.Sources) != 1 || len(c.IdleSlot.Events) != 1) {
			for _, v := range c.Sources {
				blocked[baseFeed(v)] = true
			}
		}
	}
	moved := map[feedKey]Programme{}
	for i := range rows {
		c := &rows[i]
		if c.Event == nil || c.EventFromGuide || len(c.Sources) != 1 || len(c.Guide) != 1 || len(c.EventWindows) != len(c.Sources) {
			continue
		}
		var next Programme
		windows := map[string]EventWindow{}
		variant := ""
		for j, src := range c.Sources {
			w, ok := c.EventWindows[src.ID]
			if !ok || blocked[baseFeed(src)] || w.FromGuide || w.LocalCutoff || w.Inferred || s.Forced[src.ID] != 0 || adultSource(src) {
				break
			}
			old := parseNamedEvent(src.Name, now, true)
			p := namedEvent(src.Name, now)
			if old.Start.IsZero() || p.Start.IsZero() || p.Start.Equal(old.Start) || !old.Start.Equal(w.Start) || !old.Stop.Equal(w.Stop) || !old.Start.Equal(c.Event.Start) || !old.Stop.Equal(c.Event.Stop) || eventTitleKey(p.Title) != eventTitleKey(c.Event.Title) {
				break
			}
			if j == 0 {
				next = p
				variant = broadcastVariant(src.Name)
			}
			if !p.Start.Equal(next.Start) || !p.Stop.Equal(next.Stop) || broadcastVariant(src.Name) != variant {
				break
			}
			w.Start, w.Stop = p.Start, p.Stop
			windows[src.ID] = w
		}
		if len(windows) != len(c.Sources) {
			continue
		}
		next.Title, next.Language = c.Event.Title, c.Event.Language
		c.Event = &next
		c.EventWindows = windows
		c.Guide = []Programme{next}
		c.pilotClock = true
		for _, v := range c.Sources {
			moved[baseFeed(v)] = next
		}
	}
	for i := range rows {
		c := &rows[i]
		if c.IdleSlot == nil || len(c.Sources) != 1 || len(c.IdleSlot.Events) != 1 {
			continue
		}
		if p, ok := moved[baseFeed(c.Sources[0])]; ok {
			slot := *c.IdleSlot
			slot.Events = []Programme{p}
			c.IdleSlot = &slot
			c.pilotClock = true
		}
	}
	return rows
}

func verifyClockPilot(dir string, now time.Time, w io.Writer) bool {
	s, err := rehearsalSnapshot(dir)
	if err != nil {
		return false
	}
	s.stableCatalog = true
	s.prepareClock(now)
	if s.clockScope == "" {
		return false
	}
	return compareClock(s, now, w)
}
func compareClock(s *State, now time.Time, w io.Writer) bool {
	view := s.forViewer(s.clockScope)
	d := pilotDelta(s, view, now)
	d["devices"] = len(s.Devices)
	d["edition"] = int(s.EditionNumber)
	for u := range s.Devices {
		selected := s.forViewer(u)
		if selected != s {
			d["pilot"]++
			continue
		}
		a := playlistPayload(deviceLineup(s, u, now), "https://example.invalid", "demo", "fixture", ".ts")
		b := playlistPayload(deviceLineup(selected, u, now), "https://example.invalid", "demo", "fixture", ".ts")
		if bytes.Equal(a, b) {
			d["unchanged"]++
		}
	}
	for i, c := range view.Channels {
		old := s.Channels[i]
		if !slices.Equal(c.Sources, old.Sources) || old.ID != c.ID || !slices.Equal(c.Categories, old.Categories) {
			d["identityChange"]++
		}
		if c.pilotClock && c.Event != nil {
			d["adjusted"]++
			if espnEvent(c) {
				d["espnAdjusted"]++
			}
		}
	}
	if json.NewEncoder(w).Encode(d) != nil {
		return false
	}
	return d["pilot"] == 1 && d["unchanged"]+1 == len(s.Devices) && d["lost"] == 0 && d["identityChange"] == 0 && d["linearRemoved"] == 0 && d["adjusted"] > 0
}
