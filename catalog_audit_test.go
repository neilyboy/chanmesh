package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestAuditScopeAndVariant(t *testing.T) {
	if broadcastVariant("Sky Cam") != broadcastVariant("SkyCam") || broadcastVariant("Above the Rim") == broadcastVariant("Standard") || broadcastVariant("Away Feed") == broadcastVariant("Home Feed") {
		t.Fatal("broadcast identity")
	}
	s := newState()
	name := "ESPN+ 02: Above the Rim: Red Team vs. Blue Team @ Dec 25 12:00PM ET"
	group := "Sports | ESPN+"
	for _, id := range []string{"a", "b"} {
		s.Providers[id] = &Provider{ID: id, Enabled: true, Streams: []Source{{ID: id + ":1", Provider: id, Name: name, Group: group}}}
	}
	for scope, want := range map[string]int{"": 2, "a": 1, "b": 1} {
		t.Setenv("CHANMESH_FIXTURE_PROVIDER", scope)
		r := auditResult{Counts: map[string]int{}}
		err := r.checkFixtures(s, []fixtureInput{{"2026-12-25", "11:00", "Blue Team vs Red Team", [][]string{{name, group}}}})
		if err != nil || len(r.Links) != 1 || r.Links[0].ExactSources != want || !r.Links[0].TimeMatch || !r.Links[0].TeamsMatch || r.Links[0].Slot != 2 {
			t.Fatal(err, r.Links)
		}
	}
}
func TestAuditGuideBridge(t *testing.T) {
	now := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)
	s := newState()
	p := &Provider{ID: "a", Enabled: true, Guide: map[string][]Programme{}}
	s.Providers["a"] = p
	for i, shows := range [][]string{{"Morning News", "Local Sports", "Weather Today", "Market Watch", "Later Today"}, {"Morning News", "Local Sports", "Music Tonight", "Movie Night"}, {"Daily Review", "Animal World", "Music Tonight", "Movie Night"}} {
		id := fmt.Sprintf("a:%d", i)
		p.Streams = append(p.Streams, Source{ID: id, Provider: "a", TVG: id, Name: "Northstar HD", Group: "UK | Entertainment"})
		for j, title := range shows {
			at := now.Add(time.Duration(j) * time.Hour)
			p.Guide[id] = append(p.Guide[id], Programme{Title: title, Start: at, Stop: at.Add(time.Hour)})
		}
	}
	rebuild(s, now)
	if len(s.Channels) != 2 || len(s.Channels[0].Sources)+len(s.Channels[1].Sources) != 3 {
		t.Fatal("bridge must split without discarding a source", len(s.Channels))
	}
}

func TestAuditRegionalTime(t *testing.T) {
	for _, tc := range []struct {
		date string
		hour int
	}{{"Dec 25 12:00PM ET", 17}, {"Jul 25 12:00PM ET", 16}, {"Jul 25 12:00PM CT", 17}, {"Jul 25 12:00PM MT", 18}, {"Jul 25 12:00PM PT", 19}} {
		now := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
		name := "ESPN+ 02: Above the Rim: Red Team vs. Blue Team @ " + tc.date
		a := namedEvent(name, now).Start
		b, ok := zonedListing(name, now)
		if !ok || !a.Equal(b) || a.UTC().Hour() != tc.hour || !listedTeams("Blue Team vs Red Team", name) || listedTeams("Blue Team vs Gray Team", name) {
			t.Fatal(tc, a, b)
		}
	}
	for _, d := range []string{"2026-03-08 02:30 ET", "2026-11-01 01:30 ET"} {
		if !namedEvent("League Game "+d, time.Now()).Start.IsZero() {
			t.Fatal(d)
		}
	}
}
func TestAuditNoSourceData(t *testing.T) {
	s := &State{Channels: []Channel{{ID: 10, Sources: []Source{{Provider: "private", Name: "WABC-TV ABC", URL: "private"}, {Provider: "private", Name: "WNBC-TV NBC"}}}}}
	r := auditInventory(s, time.Now())
	b, err := json.Marshal(r)
	if err != nil || strings.Contains(string(b), "private") || r.Reasons["differentCallsigns"] != 1 {
		t.Fatal(r.Counts, r.Reasons)
	}
}
