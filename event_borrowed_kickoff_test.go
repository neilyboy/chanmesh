package main

import (
	"testing"
	"time"
)

func TestBorrowedKickoffKeepsAdvertisedZone(t *testing.T) {
	start := time.Date(2026, 6, 2, 22, 0, 0, 0, time.UTC)
	s := newState()
	for id, name := range map[string]string{"a": "Hawks vs Owls (2026-06-02 22:00 UTC)", "b": "Owls vs Hawks @ 6 PM ET", "c": "Hawks vs Owls"} {
		s.Providers[id] = &Provider{ID: id, Enabled: true, Streams: []Source{{ID: id + "1", Provider: id, Group: "US Events", Name: name}}}
	}
	rebuild(s, start)
	if channels := newLineup(s, nil, start).channels(); len(channels) != 1 || channels[0].Event == nil || len(channels[0].Sources) != 3 {
		t.Fatal("three simulcasts did not resolve to one kickoff")
	}
}

func TestBorrowedKickoffAcceptsEquivalentZoneLabels(t *testing.T) {
	start := time.Date(2026, 6, 2, 18, 0, 0, 0, time.UTC)
	s := newState()
	for id, name := range map[string]string{
		"a": "Hawks vs Owls (2026-06-02 18:00 UTC)",
		"b": "Hawks vs Owls (2026-06-02 22:00 UTC)",
		"c": "Hawks vs Owls @ 6 PM UTC",
		"d": "Hawks vs Owls @ 6 PM GMT",
		"e": "Hawks vs Owls",
	} {
		s.Providers[id] = &Provider{ID: id, Enabled: true, Streams: []Source{{ID: id + "1", Provider: id, Group: "US Events", Name: name}}}
	}
	rebuild(s, start)
	ch := findChannel(s, s.Identities["source:e1"])
	if ch == nil || ch.Event == nil || !ch.Event.Start.Equal(start) || len(ch.Sources) != 4 {
		t.Fatal("the clockless feed did not join the earlier game with both equivalent zone labels")
	}
}
