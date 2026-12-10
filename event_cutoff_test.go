package main

import (
	"testing"
	"time"
)

func TestOffAirCutoffDoesNotEndMatchingBackup(t *testing.T) {
	start := time.Date(2026, 1, 1, 13, 0, 0, 0, time.UTC)
	cutoff := start.Add(time.Hour)
	s := newState()
	for _, id := range []string{"a", "b"} {
		s.Providers[id] = &Provider{ID: id, Enabled: true, Streams: []Source{
			{ID: id, Provider: id, Name: "Fight Night 2026-01-01 13:00 UTC", Group: "US Events", TVG: "slot"},
		}}
	}
	s.Providers["a"].Guide = map[string][]Programme{"slot": {{Start: cutoff, Stop: cutoff.Add(time.Hour), Title: "Off Air"}}}
	for i := 0; i < 2; i++ {
		rebuild(s, start)
		out := newLineup(s, nil, cutoff).channels()
		if len(out) != 1 {
			t.Fatalf("guide-less backup should keep event listed after source cutoff, build %d", i)
		}
		if got := out[0]; !got.Event.Stop.Equal(start.Add(3*time.Hour)) || got.EventWindows["a"].covers(cutoff) || !got.EventWindows["b"].covers(cutoff) {
			t.Fatalf("wrong merged or source windows: %+v", got)
		}
	}
}
