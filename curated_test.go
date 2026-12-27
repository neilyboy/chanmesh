package main

import (
	"maps"
	"strings"
	"testing"
	"time"
)

func TestCuratedInventory(t *testing.T) {
	s := newState()
	now := time.Now()
	for i, n := range []string{"OnePlay | Hulu Original", "EN✦ Hulu Original", "News 🗞️", "Unsorted", "adult"} {
		s.Categories[n] = &Category{Key: n, Name: n, Number: i + 1}
		s.Channels = append(s.Channels, Channel{ID: i + 1, Categories: []string{n}, Name: n, Sources: []Source{{Provider: "x"}}})
	}
	s.Channels[1].Guide = []Programme{{Start: now.Add(-time.Minute), Stop: now.Add(time.Hour), Title: "Current"}}
	s.Edition = &guideEdition{CompactLocals: true, Curated: true, Account: "pilot", Labels: map[int]editionLabel{}, Folders: map[string]*Category{}}
	original := deviceLineup(s, "other", now)
	pilot := deviceLineup(s, "pilot", now)
	pilot.setEdition(pilot.edition)
	if !maps.Equal(original.exportIDs(), pilot.exportIDs()) || len(pilot.exportIDs()) != 4 {
		t.Fatal("inventory mismatch")
	}
	if pilot.outputCategory(s.Channels[0]) != pilot.outputCategory(s.Channels[1]) || original.outputCategory(s.Channels[0]) == original.outputCategory(s.Channels[1]) {
		t.Fatal("wrong scope")
	}
	output := string(playlistPayload(pilot, "http://example.invalid", "test", "test", ".ts"))
	if strings.Count(output, "group-title=\"STREAMING | HULU\"") != 2 || strings.Index(output, "/2.ts") > strings.Index(output, "/1.ts") || strings.Index(output, "/3.ts") > strings.Index(output, "/2.ts") {
		t.Fatal(output)
	}
	s.ChannelOrder = map[int]int{1: 1}
	if pilot.groupedChannels()[pilot.outputCategory(s.Channels[0]).Key][0].ID != 1 {
		t.Fatal("manual order")
	}
	pilot.allowed = map[string]bool{"EN✦ Hulu Original": true}
	if ids := pilot.exportIDs(); len(ids) != 1 || ids[2] != 1 {
		t.Fatal("profile changed")
	}
}
func TestCuratedOther(t *testing.T) {
	for label, want := range map[string]string{"7MATE (MELBOURNE)": "Australia", "CBC News Calgary Channel": "Canada", "Plex: Local Now Manhattan": "STREAMING | PLEX", "NBC - DC - WASHINGTON (WRC)": nationalFolder + "NBC", "FOX - DC - WASHINGTON (WTTG)": nationalFolder + "FOX", "My (KCPN) Amarillo": nationalFolder + "OTHER", "10 (CHICAGO)": nationalFolder + "OTHER"} {
		folder, _ := refineOther(Channel{}, nationalFolder+"OTHER", "Unlocated | "+label)
		if folder != want {
			t.Errorf("%s => %s", label, folder)
		}
	}
}
func TestCuratedBackupVotes(t *testing.T) {
	l := lineup{state: newState(), now: time.Now()}
	rows := []Channel{{ID: 1, Sources: []Source{{Provider: "x"}, {Provider: "x"}}}, {ID: 2, Sources: []Source{{Provider: "x"}, {Provider: "y"}}}}
	l.rankChannels(rows)
	if rows[0].ID != 2 {
		t.Fatal("provider counted twice")
	}
}
