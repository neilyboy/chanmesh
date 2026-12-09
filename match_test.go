package main

import (
	"testing"
	"time"
)

func TestCatalogEventAndNameIdentity(t *testing.T) {
	state := newState()
	state.Providers["a"] = &Provider{ID: "a", Enabled: true, Priority: 10, Streams: []Source{
		{ID: "a1", Provider: "a", Group: "UK | News", Name: "★ UK | Météo ᶠᴴᴰ HEVC"},
		{ID: "a2", Provider: "a", Group: "UK | News", Name: "UK | Meteo +1 HD"},
		{ID: "a3", Provider: "a", Group: "USA | Events", Name: "Circuit 22: No event"},
		{ID: "a4", Provider: "a", Group: "USA | Events", Name: "Circuit 23"},
		{ID: "a5", Provider: "a", Group: "USA | Events", Name: "Circuit 25: Tridents vs Bullfrogs (2026-06-02 15:00:15)"},
	}}
	state.Providers["b"] = &Provider{ID: "b", Enabled: true, Streams: []Source{
		{ID: "b1", Provider: "b", Group: "UK | News", Name: "Meteo"},
		{ID: "b2", Provider: "b", Group: "USA | Events", Name: "Circuit 23"},
		{ID: "b3", Provider: "b", Group: "USA | Events", Name: "Game Network: Tridents versus Bullfrogs (2026-06-02 15:00)"},
		{ID: "b4", Provider: "b", Group: "USA | Events", Name: "Game Network: Tridents versus Bullfrogs (2026-06-03 15:00)"},
	}}
	rebuild(state, time.Now())
	var clusters, singles int
	for _, ch := range state.Channels {
		if len(ch.Sources) == 2 {
			clusters++
		} else if len(ch.Sources) == 1 {
			singles++
		}
		for _, src := range ch.Sources {
			if src.ID == "a3" {
				t.Fatal("idle event appeared in channel output")
			}
		}
	}
	if clusters != 2 || singles != 4 {
		t.Fatalf("got %d matches and %d singles", clusters, singles)
	}
}

func TestGuideFingerprintSkipsDuplicateRowsAndMinorClockSkew(t *testing.T) {
	now := time.Date(2026, 4, 5, 13, 0, 0, 0, time.UTC)
	var a, b []Programme
	for i, name := range []string{"Old and New", "Match Preview", "National Headlines", "Evening Report"} {
		start := now.Add(time.Duration(i) * time.Hour)
		a = append(a, Programme{Start: start, Title: name})
		b = append(b, Programme{Start: start.Add(-time.Minute), Title: name + " (New)"})
		if i == 1 {
			b = append(b, b[len(b)-1])
		}
	}
	keys := map[string]bool{}
	for _, key := range guideKeys(a, now) {
		keys[key] = true
	}
	for _, key := range guideKeys(b, now) {
		if keys[key] {
			return
		}
	}
	t.Fatal("equivalent programme schedule did not produce an overlapping key")
}
