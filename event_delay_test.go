package main

import (
	"testing"
	"time"
)

func TestOffAirAtKickoffDoesNotRecoverLaterReplay(t *testing.T) {
	start := time.Date(2026, 1, 1, 13, 0, 0, 0, time.UTC)
	replay := start.Add(6 * time.Hour)
	s := newState()
	s.Providers["test"] = &Provider{ID: "test", Enabled: true,
		Streams: []Source{{ID: "named", Provider: "test", Name: "Fight Night 2026-01-01 13:00 UTC", Group: "US Events", TVG: "slot"}},
		Guide: map[string][]Programme{"slot": {
			{Start: start, Stop: start.Add(time.Hour), Title: "Off Air"},
			{Start: replay, Stop: replay.Add(time.Hour), Title: "Fight Night"},
		}},
	}
	rebuild(s, start)
	if out := newLineup(s, nil, start).channels(); len(out) != 1 || out[0].IdleSlot == nil || out[0].Event != nil {
		t.Fatalf("later replay incorrectly restored the event instead of leaving the slot idle: %+v", out)
	}
}

func TestOffAirAtKickoffDoesNotBecomeUntimedMatchup(t *testing.T) {
	start := time.Date(2026, 1, 1, 13, 0, 0, 0, time.UTC)
	s := newState()
	s.Providers["test"] = &Provider{ID: "test", Enabled: true,
		Streams: []Source{{ID: "named", Provider: "test", Name: "Hawks vs Owls (2026-01-01 13:00 UTC)", Group: "US Events", TVG: "slot"}},
		Guide:   map[string][]Programme{"slot": {{Start: start, Stop: start.Add(time.Hour), Title: "Off Air"}}},
	}
	rebuild(s, start)
	l := newLineup(s, nil, start)
	if out := l.channels(); len(out) != 1 || out[0].IdleSlot == nil || out[0].UntimedMatchup != "" {
		t.Fatal("off-air kickoff must remain an idle slot, not an untimed event")
	}
	l.hideIdleSlots = true
	if len(l.channels()) != 0 {
		t.Fatal("off-air slot bypassed the idle opt-out")
	}
}
