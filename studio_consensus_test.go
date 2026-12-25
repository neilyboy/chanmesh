package main

import (
	"fmt"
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
		return makeStudio(s, at, zipMarket("61548"))
	}
	for _, names := range [][]string{{"news", "drama", "drama"}, {"drama", "drama", "news"}, {"drama", "news", "drama"}} {
		idx := build(names)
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
}
