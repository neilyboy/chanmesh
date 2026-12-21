package main

import (
	"testing"
	"time"
)

func TestKickoffWithoutOpponentIsAnIdleSlot(t *testing.T) {
	now := time.Date(2026, 6, 2, 12, 0, 0, 0, time.UTC)
	s := newState()
	s.Providers["a"] = &Provider{ID: "a", Enabled: true, Streams: []Source{
		{ID: "a1", Provider: "a", Group: "US NFHS Events", Name: "NFHS 2: Varsity Basketball @ 7 PM ET"},
	}}
	rebuild(s, now)
	l := newLineup(s, nil, now)
	out := l.channels()
	if len(out) != 1 || out[0].IdleSlot == nil || l.category(out[0]).Name != "NFHS Events" {
		t.Fatalf("kickoff time passed as a team: %+v", out)
	}
}
