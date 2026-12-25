package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func sportsFixture() *State {
	s := newState()
	p := &Provider{ID: "a", Name: "Demo", Enabled: true}
	for j, v := range [][2]string{
		{"NFL 02 No event scheduled", "Sunday Ticket"},
		{"ESPN+ 120 College Basketball", "ESPN+"},
		{"NHL03", "Center Ice"},
		{"Marquee Sports Network", "US Regional Sports"},
		{"Unknown feed", "US Sports"},
		{"NFL 19", "Adult 18+"},
		{"Station", "Music Choice"},
		{"WTA 4", "Tennis"},
		{"WNBA 2", "Basketball"},
		{"Table Tennis", "Sports"},
		{"UEFA Champions League", "Soccer"},
		{"NBA 1", "NBA League Pass"},
		{"PGA 6", "Golf"},
		{"Game 3", "MLB Extra Innings"},
		{"Chicago vs Dallas", "NCAA Softball"},
		{"Studio feed", "Unsorted"},
	} {
		p.Streams = append(p.Streams, Source{ID: fmt.Sprint(j), Name: v[0], Group: v[1], Provider: p.ID})
	}
	s.Providers[p.ID] = p
	return s
}
func TestSportsHub(t *testing.T) {
	s := sportsFixture()
	idx := makeStudio(s, time.Now(), "")
	idx.draft.Manual = true
	idx.draft.Focus = 95
	check := func(tag, q string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		idx.list(w, httptest.NewRequest("GET", "/studio/list?view=guide&pack=All+sports&sport="+url.QueryEscape(tag)+q, nil))
		var res struct {
			Found  int
			Sports map[string]int
			Rows   []struct{ Name string }
		}
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil || res.Found != want {
			t.Errorf("filter %q %q want %d got %+v (%v)", tag, q, want, res, err)
		}
	}
	check("", "", 13)
	check("NFL", "&feedType=events&evidence=placeholder", 1)
	check("NFL", "&feedType=channels", 0)
	check("NFL", "&evidence=clean", 0)
	check("Regional networks", "&feedType=networks", 1)
	check("", "&feedType=multi", 0)
	check("Softball", "&evidence=useful&provider=a&coverage=single", 1)
	check("NFL", "", 1)
	check("NFL", "&coverage=no-empty", 0)
	check("NFL", "&coverage=schedule:placeholder", 1)
	check("Basketball", "&service=ESPN%2B", 1)
	check("College", "", 2)
	check("NBA", "", 1)
	check("Basketball", "", 3)
	check("Tennis", "", 1)
	check("Other sports", "", 2)
	for _, tag := range []string{"WNBA", "NHL", "Regional networks", "Soccer", "Table tennis", "Golf", "MLB", "Softball"} {
		check(tag, "", 1)
	}
	idx.draft.Routes[studioID("g", "a\x00Sunday Ticket")] = "Hidden"
	check("NFL", "", 0)
}
