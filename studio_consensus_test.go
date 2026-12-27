package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"
)

func TestStudioShowMarkers(t *testing.T) {
	for _, pair := range [][2]string{{"Jeopardy! ᴺᵉʷ", "Jeopardy!"}, {"Jeopardy!ᴺᴱᵂ", "Jeopardy!"}, {"WMBD News at 5pm [NEW]", "WMBD News at 5:00 PM"}, {"News at 5p.m.", "News at 5 PM"}, {"News at 5pm (New)", "News at 5PM"}} {
		if studioTitle(pair[0]) != studioTitle(pair[1]) {
			t.Errorf("%q vs %q", studioTitle(pair[0]), studioTitle(pair[1]))
		}
	}
	if studioTitle("25 News at 4pm") == studioTitle("The Steve Wilkos Show") || studioTitle("News at 5pm") == studioTitle("News at 6pm") {
		t.Fatal("distinct programs collapsed")
	}
}
func TestStudioLocalConsensus(t *testing.T) {
	at := time.Now()
	build := func(names []string) *studioIndex {
		s := newState()
		for k, name := range names {
			id := fmt.Sprint(k)
			p := &Provider{ID: id, Name: id, Enabled: true, Streams: []Source{{ID: id, Name: "CW WEEK 25", TVG: "cw.us"}}, Guide: map[string][]Programme{}}
			for n := 0; n < 6; n++ {
				p.Guide["cw.us"] = append(p.Guide["cw.us"], Programme{Start: at.Add(time.Duration(n) * time.Hour), Stop: at.Add(time.Duration(n+1) * time.Hour), Title: fmt.Sprintf("%s %d", name, n)})
			}
			s.Providers[id] = p
		}
		return makeStudio(s, at, stations["WEEK"].Name)
	}
	for _, names := range [][]string{{"news", "drama", "drama"}, {"drama", "drama", "news"}, {"drama", "news", "drama"}} {
		idx := build(names)
		w := httptest.NewRecorder()
		idx.list(w, httptest.NewRequest("GET", "/studio/list?view=guide&category=Local+TV", nil))
		var out struct {
			Found, Indexed int
			Rows           []studioChannel
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.Found != 1 || out.Indexed != 3 || out.Rows[0].Now != "drama 0" || len(out.Rows[0].Sources) != 3 || out.Rows[0].StationNote == "" {
			t.Fatal("bad station projection", err, w.Body.String())
		}
		if len(idx.games) != 0 {
			t.Fatal("synthetic guide generated games")
		}
		if len(idx.rows) != 2 {
			t.Fatal("held source was lost or merged")
		}
		for _, r := range idx.rows {
			cat, _ := idx.placement(r)
			if len(r.Sources) == 2 && (cat != "Local TV" || r.Held != 1) {
				t.Fatal("wrong primary")
			}
			if len(r.Sources) == 1 && (cat != "Review" || r.HoldReason == "") {
				t.Fatal("wrong alternate")
			}
		}
	}
	for _, r := range build([]string{"news", "drama"}).rows {
		if r.HoldReason != "" {
			t.Fatal("cannot break tie")
		}
	}
	tie := build([]string{"news", "drama"})
	if len(tie.stationBundles) != 1 {
		t.Fatal("expected station grouping")
	}
	for _, b := range tie.stationBundles {
		if b.display.Now != "" || b.display.Next != "" {
			t.Fatal("invented majority")
		}
		tie.draft.Routes[b.parts[0].ID] = "Hidden"
		if _, ok := tie.stationDisplay(b); ok {
			t.Fatal("overrode hidden source")
		}
		delete(tie.draft.Routes, b.parts[0].ID)
		tie.draft.Routes[b.parts[1].Sources[0].Group] = "Hidden"
		if _, ok := tie.stationDisplay(b); ok {
			t.Fatal("overrode hidden group")
		}
	}
}

func TestStationGuardrails(t *testing.T) {
	a := Programme{Start: fixtureAt, Stop: fixtureAt.Add(time.Hour), Title: "Local news"}
	b := a
	b.Title = "Movie"
	if _, n := stationVote(map[string][]Programme{"a": {a, a, a}, "b": {b}}, fixtureAt, false); n != 0 {
		t.Fatal("duplicate votes")
	}
	if _, n := stationVote(map[string][]Programme{"a": {a, b}, "b": {a}, "c": {b}}, fixtureAt, false); n != 0 {
		t.Fatal("conflicting provider broke tie")
	}
	for _, test := range []struct {
		name, id string
		delay    int
	}{{"NBC WEEK 25", "week.west", 0}, {"NBC WAND", "wand", 0}, {"NBC WEEK 25", "week", 2}, {"CW WEEK 25", "cw", 0}, {"ABC WEEK 25.2", "abc", 0}} {
		s := newState()
		for j, name := range []string{"NBC WEEK 25", test.name} {
			pid := fmt.Sprint(j)
			id := "week"
			if j == 1 {
				id = test.id
			}
			p := &Provider{ID: pid, Name: pid, Enabled: true, Streams: []Source{{ID: pid, Provider: pid, Name: name, TVG: id}}, Guide: map[string][]Programme{}}
			for n := 0; n < 8; n++ {
				start := fixtureAt.Add(time.Duration(n+j*test.delay) * time.Hour)
				title := fmt.Sprintf("Show number %d", n)
				if test.delay == 0 && j == 1 {
					title = "Different " + title
				}
				p.Guide[id] = append(p.Guide[id], Programme{Start: start, Stop: start.Add(time.Hour), Title: title})
			}
			s.Providers[pid] = p
		}
		if idx := makeStudio(s, fixtureAt, stations["WEEK"].Name); len(idx.stationBundles) != 0 {
			t.Fatalf("unsafe bundle %+v", test)
		}
	}
}
