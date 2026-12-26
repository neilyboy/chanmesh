package main

import (
	"maps"
	"strings"
	"testing"
	"time"
)

func TestESPNDirectory(t *testing.T) {
	now := time.Now()
	s := newState()
	const slot = "event-slots:espn-plus"
	for i, k := range []string{slot, "events", "sports"} {
		s.Categories[k] = &Category{Key: k, Name: k, Number: i + 1}
	}
	s.Channels = []Channel{
		{ID: 1, Name: "ESPN+ 100", Categories: []string{slot}, IdleSlot: &IdleEventSlot{Number: 100}},
		{ID: 2, Name: "ESPN+ 9", Categories: []string{slot}, IdleSlot: &IdleEventSlot{Number: 9}},
		{ID: 3, Name: "ESPN+ next", Categories: []string{"events"}, Event: &Programme{Start: now.Add(time.Hour), Stop: now.Add(2 * time.Hour)}},
		{ID: 4, Name: "ESPN+ now", Categories: []string{"events"}, Event: &Programme{Start: now.Add(-time.Minute), Stop: now.Add(time.Hour)}},
		{ID: 5, Name: "ESPN+ studio", Categories: []string{"sports"}},
		{ID: 6, Name: "ESPN", Categories: []string{"sports"}},
		{ID: 7, Name: "ESPN+ expired", Categories: []string{"events"}, Event: &Programme{Start: now.Add(-time.Hour), Stop: now.Add(-time.Minute)}},
	}
	k := "edition:" + espnFolder + " | SPORTS"
	e := &guideEdition{Curated: true, Concise: true, CompactLocals: true, ReviewOther: true, Account: "pilot", Folders: map[string]*Category{k: {Key: k, Name: espnFolder + " | SPORTS", Number: 90}}, Labels: map[int]editionLabel{5: {editionSignature(s.Channels[4]), "ESPN+ studio", k}}}
	s.Edition = e
	l := deviceLineup(s, "pilot", now)
	l.setEdition(e)
	ref := deviceLineup(s, "other", now)
	if !maps.Equal(l.exportIDs(), ref.exportIDs()) || len(l.exportIDs()) != 6 {
		t.Fatal("changed inventory")
	}
	rows := l.groupedChannels()[l.espn.Key]
	if len(rows) != 5 {
		t.Fatal(len(rows))
	}
	for i, id := range []int{4, 3, 5, 2, 1} {
		if rows[i].ID != id {
			t.Fatal(rows)
		}
	}
	p := string(playlistPayload(l, "http://example.invalid", "test", "test", ".ts"))
	if strings.Count(p, "group-title=\"STREAMING | ESPN+\"") != 5 {
		t.Fatal("playlist mismatch")
	}
	l.hideIdleSlots = true
	if len(l.groupedChannels()[l.espn.Key]) != 3 {
		t.Fatal("idle override")
	}
	l.allowed = map[string]bool{"sports": true}
	if len(l.groupedChannels()[l.espn.Key]) != 1 {
		t.Fatal("profile bypassed")
	}
}
