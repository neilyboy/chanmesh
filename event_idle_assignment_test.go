package main

import (
	"testing"
	"time"
)

func TestSyntheticIdleAssignmentSurvivesOffAirRename(t *testing.T) {
	now := time.Date(2026, 6, 2, 22, 0, 0, 0, time.UTC)
	s := newState()
	p := &Provider{ID: "a", Enabled: true, Streams: []Source{
		{ID: "a4", Provider: "a", Group: "US NFHS", Name: "NFHS 4: Hawks vs Owls (2026-06-02 22:00 UTC)"},
	}}
	s.Providers["a"] = p
	rebuild(s, now)
	id := s.NextChannel
	s.NextChannel++
	s.Forced["a4:idle"] = id
	p.Streams[0].Name = "NFHS 4: Off Air"
	rebuild(s, now)
	if c := findChannel(s, id); c == nil || c.IdleSlot == nil || c.Sources[0].ID != "a4:idle" {
		t.Fatal("off-air rename discarded the synthetic idle split")
	}
}
