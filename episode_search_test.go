package main

import (
	"strings"
	"testing"
	"time"
)

func TestEpisodeTitleSurvivesGuideExport(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	raw := `<tv><programme channel="a" start="20261229120000 +0000" stop="20261229130000 +0000"><title lang="en">City</title><sub-title lang="fr">Ville</sub-title><sub-title lang="en">North &amp; South</sub-title></programme></tv>`
	guide, err := parseXMLTV(strings.NewReader(raw), map[string]bool{"a": true}, now, nil, nil)
	if err != nil || len(guide["a"]) != 1 || guide["a"][0].Title != "City" {
		t.Fatal("title changed", err)
	}
	s := newState()
	s.Categories["Test"] = &Category{Key: "Test", Name: "Test", Number: 1}
	s.Channels = []Channel{{ID: 1, Name: "City TV", Categories: []string{"Test"}, Sources: []Source{{Provider: "x"}}, Guide: guide["a"]}}
	data, _ := new(GuideCache).get(s, now, nil)
	if !strings.Contains(string(data), "<sub-title>North &amp; South</sub-title>") {
		t.Fatal(string(data))
	}
}
