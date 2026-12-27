package main

import (
	"maps"
	"testing"
	"time"
)

func TestConciseLayout(t *testing.T) {
	s := newState()
	now := time.Now()
	for i, n := range []string{"STREAMING | AMAZON", "STREAMING | AMAZON | SPORTS", "NEWS | GENERAL", "NEWS | WEATHER", "AHL", "WHL", "SPORTS | HOCKEY", "MUSIC | RADIO", "MUSIC", "event-slots:1", "LOCALS | HOME", "LOCALS | NATIONALS | ABC"} {
		title := n
		if i == 9 {
			title = "AHL"
		}
		s.Categories[n] = &Category{Key: n, Name: title, Number: i + 1}
		c := Channel{ID: i + 1, Categories: []string{n}, Name: n}
		if i == 9 {
			c.IdleSlot = &IdleEventSlot{Number: 1}
		}
		s.Channels = append(s.Channels, c)
	}
	l := deviceLineup(s, "demo", now)
	old := l.exportIDs()
	l.setEdition(&guideEdition{CompactLocals: true, Curated: true, Concise: true})
	if !maps.Equal(old, l.exportIDs()) || len(old) != 12 {
		t.Fatal("inventory mismatch")
	}
	for idx, want := range []string{"STREAMING | AMAZON", "STREAMING | AMAZON", "NEWS", "NEWS", "SPORTS | HOCKEY", "SPORTS | HOCKEY", "SPORTS | HOCKEY", "MUSIC | RADIO", "MUSIC", "AHL", "LOCALS | HOME", "LOCALS | NATIONALS | ABC"} {
		if got := categoryName(l.outputCategory(s.Channels[idx])); got != want {
			t.Errorf("%d: %s != %s", idx, got, want)
		}
	}
	l.setEdition(&guideEdition{Curated: true})
	if l.outputCategory(s.Channels[0]) == l.outputCategory(s.Channels[1]) {
		t.Fatal("v3 changed")
	}
}
func TestConciseEvidence(t *testing.T) {
	now := time.Now()
	stable := Source{ID: "1", Provider: "a", Name: "stable"}
	bad := Source{ID: "2", Provider: "b", Name: "bad"}
	unknown := Source{ID: "3", Provider: "a", Name: "new"}
	engine := &StreamEngine{health: map[string]SourceHealth{
		"1": {observed: now, identity: sourceFingerprint(stable), credit: 60},
		"2": {observed: now, identity: sourceFingerprint(bad), credit: 60, lastFailure: now, failureWeight: 2},
	}}
	a := App{tuner: engine}
	l := lineup{state: newState(), now: now, edition: &guideEdition{Curated: true}}
	a.attachHistory(&l)
	if l.history != nil {
		t.Fatal("unrequested history")
	}
	l.edition.Concise = true
	a.attachHistory(&l)
	delete(engine.health, "1")
	rows := []Channel{{ID: 1, Name: "A", Sources: []Source{bad}}, {ID: 2, Name: "B", Sources: []Source{unknown}}, {ID: 3, Name: "C", Sources: []Source{stable}}}
	l.rankChannels(rows)
	if rows[0].ID != 3 || rows[1].ID != 2 || rows[2].ID != 1 {
		t.Fatal("incorrect rank")
	}
	if l.historyAdjustment(Channel{Sources: []Source{bad, stable}}) != 2 || l.historyAdjustment(Channel{Sources: []Source{bad, unknown}}) != 0 {
		t.Fatal("fallback")
	}
	stable.Name = "replacement"
	if l.historyAdjustment(Channel{Sources: []Source{stable}}) != 0 {
		t.Fatal("reused feed")
	}
	l.now = now.Add(evidenceTTL)
	if l.historyAdjustment(rows[0]) != 0 || l.historyAdjustment(rows[2]) != 0 {
		t.Fatal("expired evidence")
	}
}
