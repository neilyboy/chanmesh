package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestCoverageRowsAndEvidence(t *testing.T) {
	s := newState()
	now := time.Now()
	a := Source{ID: "a", Provider: "a", TVG: "a", Name: "News Desk", Group: "News"}
	b := Source{ID: "b", Provider: "b", TVG: "b", Name: "News Desk", Group: "News"}
	for _, src := range []Source{a, b} {
		p := &Provider{Enabled: true, ID: src.Provider, Streams: []Source{src}, Guide: map[string][]Programme{}}
		for _, title := range []string{"Morning weather", "Midday report", "Evening bulletin", "Late feature"} {
			start := now.Add(time.Duration(len(p.Guide[src.TVG])) * time.Hour)
			p.Guide[src.TVG] = append(p.Guide[src.TVG], Programme{Title: title + " " + map[string]string{"a": "Chicago", "b": "Boston"}[src.Provider], Start: start, Stop: start.Add(time.Hour)})
		}
		s.Providers[p.ID] = p
	}
	copyA := a
	copyA.ID += ":event:2"
	s.Channels = []Channel{{ID: 1, Sources: []Source{a, b}}, {ID: 2, Sources: []Source{copyA}}}
	r := providerContribution(s, s.Providers["a"], now)
	if r.Mapped != 1 || r.SharedFirst != 1 || r.Exclusive != 1 || r.Conflict != 1 {
		t.Fatalf("bad rows: %+v", r)
	}
	if !coverageMatch(s, s.Channels[0], "b", "alternate", now) || !coverageMatch(s, s.Channels[0], "a", "conflict", now) || coverageMatch(s, s.Channels[1], "b", "shared", now) {
		t.Fatal("wrong provider scope")
	}
	s.Providers["b"].Guide = nil
	if coverageMatch(s, s.Channels[0], "a", "conflict", now) {
		t.Fatal("absence is not conflict")
	}
}

func TestVisibilityAtomicAndVersioned(t *testing.T) {
	s := newState()
	s.Revision = 3
	s.Channels = []Channel{{ID: 1}, {ID: 2}, {ID: 3, Event: &Programme{}}}
	hide := true
	for _, f := range []visibilityEdit{{2, []int{1}, &hide}, {3, []int{1, 3}, &hide}, {3, []int{1, 1}, &hide}, {3, []int{1, 42}, &hide}, {3, []int{1}, nil}} {
		if f.apply(s) == nil || len(s.HiddenChannels) != 0 {
			t.Fatal("invalid batch wrote data")
		}
	}
	f := visibilityEdit{3, []int{1, 2}, &hide}
	if f.apply(s) != nil || len(s.HiddenChannels) != 2 {
		t.Fatal("not hidden")
	}
	hide = false
	if f.apply(s) != nil || len(s.HiddenChannels) != 0 {
		t.Fatal("not restored")
	}
}

func TestActivityIsBoundedAndDoesNotStoreConfig(t *testing.T) {
	s := newState()
	for range 302 {
		s.recordChange("/api/settings/private-fixture", "PUT")
	}
	n := s.copyForUpdate()
	n.recordSync(&Provider{ID: "demo", Name: "private-fixture", Error: "private-fixture"}, true, true)
	b, _ := json.Marshal(n.Journal)
	if len(n.Journal) != 300 || strings.Contains(string(b), "private-fixture") || s.Journal[299].Warning || !n.Journal[299].Warning {
		t.Fatal("journal isolation or redaction")
	}
}
