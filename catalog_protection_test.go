package main

import (
	"testing"
	"time"
)

func TestPilotScopedProjection(t *testing.T) {
	s := newState()
	next := newState()
	s.Devices["one"] = [32]byte{}
	s.Devices["two"] = [32]byte{}
	s.Edition = &guideEdition{Account: "one"}
	if previewState(s, next, "one") != next || previewState(s, next, "two") != s {
		t.Fatal("pilot leaked")
	}
	s.Edition.Account = ""
	if previewState(s, next, "two") != s || previewState(s, next, "") != s {
		t.Fatal("missing scope must fail closed")
	}
}
func TestFavoriteSafety(t *testing.T) {
	a, b := Source{ID: "a"}, Source{ID: "b"}
	old := []Channel{{ID: 4, Name: "Station", Sources: []Source{a, b}}}
	dst := []Channel{{ID: 5, Name: "Station", Sources: []Source{a, b}}}
	if plan, _ := favoritePlan(old, dst, time.Now()); plan[4] != 5 {
		t.Fatal("missing continuity proposal")
	}
	dst[0].Sources = []Source{a}
	dst = append(dst, Channel{ID: 6, Sources: []Source{b}})
	if plan, _ := favoritePlan(old, dst, time.Now()); len(plan) != 0 {
		t.Fatal("unsafe redirect to split pool")
	}
}
func TestSlotSchedulesNeverHideOtherProvider(t *testing.T) {
	now := time.Date(2026, 12, 25, 17, 0, 0, 0, time.UTC)
	s := newState()
	for _, id := range []string{"a", "b"} {
		name := "ESPN+ 02"
		if id == "a" {
			name += ": Red Team vs Blue Team @ Dec 25 12:00PM ET"
		}
		s.Providers[id] = &Provider{ID: id, Enabled: true, Streams: []Source{{Provider: id, ID: id + ":2", Name: name, Group: "US ESPN+ Events"}}}
	}
	rebuild(s, now)
	rows := newLineup(s, nil, now).channels()
	if len(rows) != 2 {
		t.Fatalf("expected active and unrelated idle feed, got %d", len(rows))
	}
	for _, c := range rows {
		if len(c.Sources) != 1 {
			t.Fatal("mixed source pool")
		}
	}
}
func TestIDFollowsOriginalFeed(t *testing.T) {
	s := newState()
	now := time.Now()
	p := &Provider{ID: "a", Enabled: true, Streams: []Source{{ID: "a:1", Provider: "a", Name: "Northstar HD", Group: "UK | Entertainment"}}}
	s.Providers["a"] = p
	rebuild(s, now)
	id := s.Channels[0].ID
	p.Streams[0].Name = "Updated Northstar"
	p.Streams = append([]Source{{ID: "a:2", Provider: "a", Name: "Northstar HD", Group: "UK | Entertainment"}}, p.Streams...)
	rebuild(s, now)
	if c := findChannel(s, id); c == nil || c.Sources[0].ID != "a:1" {
		t.Fatal("alias stole favorite")
	}
}
