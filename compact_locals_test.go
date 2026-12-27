package main

import (
	"maps"
	"strings"
	"testing"
	"time"
)

func TestCompactStationLabels(t *testing.T) {
	for _, v := range [][3]string{
		{"NBC WEEK 25", homeFolder, "NBC · 25 WEEK"},
		{"ABC WEEK 25.2", homeFolder, "ABC · 25.2 WEEK"},
		{"CW WEEK-DT3", homeFolder, "CW · 25.3 WEEK"},
		{"IL | Chicago | NBC WMAQ 5", nationalFolder + "NBC", "IL | Chicago · WMAQ 5"},
		{"AL | Birmingham | PBS WBIQ", nationalFolder + "PBS", "AL | Birmingham · WBIQ"},
		{"Amazon US: PBS Retro", "STREAMING | AMAZON", "PBS Retro"},
		{"PBS", nationalFolder + "PBS", "Unlocated | PBS"},
	} {
		f, n := compactLocal(Channel{Name: v[0], Sources: []Source{{Name: v[0]}}}, "Peoria–Bloomington", "")
		if f != v[1] || n != v[2] {
			t.Errorf("%s => %s / %s", v[0], f, n)
		}
	}
}
func TestCompactLineup(t *testing.T) {
	s := newState()
	s.Settings.Market = "Peoria–Bloomington"
	s.Categories["locals"] = &Category{Key: "locals", Name: "Locals", Number: 1}
	for i, n := range []string{"NBC WMAQ 5", "ABC WEEK 25.2", "NBC WMAQ 5", "NBC KUSA 9"} {
		s.Channels = append(s.Channels, Channel{ID: i + 1, Name: n, Categories: []string{"locals"}, Sources: []Source{{Name: n}}})
	}
	old := &guideEdition{Account: "pilot", Labels: map[int]editionLabel{}, Folders: map[string]*Category{}}
	s.Edition = compactEdition(s, old)
	s.extendEdition()
	if s.EditionNumber != 0 || len(old.Labels) != 0 || !maps.Equal(s.Edition.Labels, compactEdition(s, s.Edition).Labels) {
		t.Fatal("unstable update")
	}
	for _, user := range []string{"pilot", "other"} {
		p := string(playlistPayload(deviceLineup(s, user, time.Now()), "http://example.invalid", user, "test", ".ts"))
		if strings.Count(p, "#EXTINF") != 4 || strings.Contains(p, homeFolder) != (user == "pilot") {
			t.Fatal(p)
		}
		if user == "pilot" && !(strings.Index(p, homeFolder) < strings.Index(p, "CO | Denver") && strings.Index(p, "CO | Denver") < strings.Index(p, "IL | Chicago") && strings.Count(p, "Feed ") == 4) {
			t.Fatal(p)
		}
	}
}
func TestVerifiedHomeStation(t *testing.T) {
	s := newState()
	s.Settings.Market = "Peoria–Bloomington"
	c := Channel{ID: 10, Name: "FOX - IL - BLOOMINGTON (WYZZ)", Sources: []Source{{Name: "FOX WYZZ 43"}, {Name: "FOX WYZZ 47"}}}
	s.Channels = []Channel{c}
	e := &guideEdition{Labels: map[int]editionLabel{10: {editionSignature(c), "FOX · WYZZ 43 · Peoria–Bloomington", "edition:LOCALS | FOX | IL"}}, Folders: map[string]*Category{}}
	for range 3 {
		e = compactEdition(s, e)
		if v := e.Labels[10]; v.Name != "FOX · 43 WYZZ" || v.Folder != "edition:"+homeFolder {
			t.Fatal(v)
		}
	}
}
