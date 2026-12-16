package main

import (
	"testing"
	"time"
)

func TestUntimedSimulcastInheritsTheTimedEventWindow(t *testing.T) {
	now := time.Date(2026, 6, 2, 12, 0, 0, 0, time.UTC)
	s := newState()
	s.Providers["a"] = &Provider{ID: "a", Enabled: true, Streams: []Source{
		{ID: "a1", Provider: "a", Group: "US Events", Name: "Hawks vs Owls (2026-06-02 12:00 UTC)"},
	}}
	s.Providers["b"] = &Provider{ID: "b", Enabled: true, Streams: []Source{
		{ID: "b1", Provider: "b", Group: "US NFHS Events", Name: "NFHS 2: Owls vs Hawks"},
	}}
	rebuild(s, now)
	out := newLineup(s, nil, now).channels()
	if len(out) != 1 || out[0].Event == nil || len(out[0].Sources) != 2 {
		t.Fatalf("expected one scheduled event with both sources, got %+v", out)
	}
	after := newLineup(s, nil, out[0].Event.Stop).channels()
	if len(after) != 2 || after[0].IdleSlot == nil || after[1].IdleSlot == nil {
		t.Fatalf("expected reusable slots only after expiry, got %+v", after)
	}
}

func TestUntimedSimulcastDoesNotBridgeTwoTimedGames(t *testing.T) {
	now := time.Date(2026, 6, 2, 12, 0, 0, 0, time.UTC)
	s := newState()
	s.Providers["a"] = &Provider{ID: "a", Enabled: true, Streams: []Source{
		{ID: "a1", Provider: "a", Group: "US Events", Name: "Hawks vs Owls (2026-06-02 12:00 UTC)"},
		{ID: "a2", Provider: "a", Group: "US Events", Name: "Hawks vs Owls (2026-06-02 17:00 UTC)"},
	}}
	s.Providers["b"] = &Provider{ID: "b", Enabled: true, Streams: []Source{
		{ID: "b1", Provider: "b", Group: "US Events", Name: "Owls vs Hawks"},
	}}
	rebuild(s, now)
	l := newLineup(s, nil, now)
	out := l.channels()
	if len(out) != 3 {
		t.Fatalf("indeterminate same-team feed bridged two separate games: %+v", out)
	}
	for _, c := range out {
		if len(c.Sources) != 1 {
			t.Fatalf("indeterminate source assigned to a game: %+v", c)
		}
	}
}

func TestUntimedSimulcastChecksXMLTVKickoff(t *testing.T) {
	start := time.Date(2026, 6, 2, 22, 0, 0, 0, time.UTC)
	s := newState()
	s.Providers["a"] = &Provider{ID: "a", Enabled: true,
		Streams: []Source{{ID: "a1", Provider: "a", Group: "US Events", Name: "Feed 1", TVG: "slot"}},
		Guide:   map[string][]Programme{"slot": {{Start: start, Stop: start.Add(time.Hour), Title: "Hawks vs Owls"}}},
	}
	for _, tc := range []struct {
		clock string
		want  int
	}{{"6 PM ET", 1}, {"8 PM ET", 2}, {"22:00 UTC", 1}, {"22:00 GMT", 1}, {"22:00 +0000", 1}, {"23:00 BST", 1}} {
		t.Run(tc.clock, func(t *testing.T) {
			s.Providers["b"] = &Provider{ID: "b", Enabled: true, Streams: []Source{
				{ID: "b1", Provider: "b", Group: "US Events", Name: "Owls vs Hawks @ " + tc.clock},
			}}
			rebuild(s, start)
			if out := newLineup(s, nil, start).channels(); len(out) != tc.want {
				t.Fatalf("got %d channels, want %d", len(out), tc.want)
			}
		})
	}
}
