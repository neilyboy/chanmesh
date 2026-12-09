package main

import (
	"testing"
	"time"
)

func TestProviderGroupLanguage(t *testing.T) {
	p := &Provider{ID: "a", Enabled: true, Streams: []Source{
		{ID: "1", Group: "Unclear", Name: "Lumen"},
		{ID: "2", Group: "Unclear", Name: "Nimbus"},
		{ID: "3", Group: "Bulgaria", Name: "Sports feed"},
		{ID: "4", Group: "Live | USA Basics", Name: "Nimbus"},
		{ID: "5", Group: "Live | USA Basics", Name: "Россия"},
		{ID: "6", Group: "Special", Name: "Plain", TVG: "detail.fr"},
		{ID: "7", Group: "Special", Name: "Plain", Language: "fr-CA"},
		{ID: "8", Group: "UK | Network", Name: "Sky"},
	}}
	state := newState()
	state.Providers[p.ID] = p
	rebuild(state, time.Now())
	if len(state.Reviews) != 1 || state.Reviews[0].Count != 2 {
		t.Fatalf("expected one group review: %#v", state.Reviews)
	}
	_, decisions := providerLanguage(p, nil, false)
	for id, want := range map[string]string{"1": "review", "2": "review", "3": "drop", "4": "keep", "5": "drop", "6": "drop", "7": "drop", "8": "keep"} {
		if decisions[id] != want {
			t.Fatalf("source %s: got %s want %s", id, decisions[id], want)
		}
	}
	state.Rules[state.Reviews[0].ID] = "keep"
	b := &Provider{ID: "b", Enabled: true, Streams: []Source{{ID: "9", Group: "Unclear", Name: "Aurora"}}}
	state.Providers[b.ID] = b
	rebuild(state, time.Now())
	if len(state.Reviews) != 1 || state.Reviews[0].Provider != "b" {
		t.Fatalf("group rule crossed providers: %#v", state.Reviews)
	}
}

func TestSpanishGuideFiltersChannelsWithoutDroppingTheirEnglishGroup(t *testing.T) {
	p := &Provider{ID: "a", Enabled: true, Guide: map[string][]Programme{
		"spanish": {{Title: "Fútbol Picante"}, {Title: "Sports Desk", Language: "es-MX"}, {Title: "Game feed"}},
		"english": {{Title: "Fútbol Picante"}, {Title: "Nightly News", Language: "en"}, {Title: "Weather"}},
		"mixed":   {{Title: "Fútbol Picante"}, {Title: "Nightly News", Language: "en"}},
	}}
	for _, id := range []string{"spanish", "english", "mixed"} {
		p.Streams = append(p.Streams, Source{ID: id, Group: "US | ESPN", Name: "Feed " + id, TVG: id})
	}
	groups, decisions := providerLanguage(p, nil, false)
	id := "guide-spanish:" + providerGroupID(p.ID, "US | ESPN")
	if decisions["spanish"] != "drop" || decisions["english"] != "keep" || decisions["mixed"] != "review" ||
		groups[id] == nil || groups[id].Count != 1 {
		t.Fatalf("unexpected Spanish guide classification: %v %v", decisions, groups)
	}
	_, accepted := providerLanguage(p, map[string]string{id: "keep"}, false)
	if accepted["mixed"] != "keep" || accepted["spanish"] != "drop" {
		t.Fatalf("guide review override changed unrelated channels: %v", accepted)
	}
}
