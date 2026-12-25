package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"
)

func TestGuideInheritance(t *testing.T) {
	var shows []Programme
	for j, title := range []string{"Early edition", "World report", "Weather outlook", "Local headlines", "Evening desk"} {
		start := fixtureAt.Add(time.Duration(j) * time.Hour)
		shows = append(shows, Programme{Title: title, Start: start, Stop: start.Add(time.Hour)})
	}
	build := func(target, second []Programme, duplicate bool) *studioIndex {
		s := newState()
		for j, guide := range [][]Programme{target, shows, second} {
			id := fmt.Sprint(j)
			if duplicate && j == 2 {
				id = "1"
			}
			p := s.Providers[id]
			if p == nil {
				p = &Provider{ID: id, Name: "Network " + id, Enabled: true, Guide: map[string][]Programme{"cnn.us": guide}}
				s.Providers[id] = p
			}
			p.Streams = append(p.Streams, Source{Provider: id, ID: fmt.Sprint(j), TVG: "cnn.us", Name: "CNN", Group: "US News"})
		}
		return makeStudio(s, fixtureAt, "")
	}
	i := build(nil, shows, false)
	if len(i.rows) != 1 || i.rows[0].GuideStatus != "filled" || len(i.rows[0].Sources[0].Guide.Fills) != 5 {
		t.Fatal("independent agreement not applied")
	}
	w := httptest.NewRecorder()
	i.list(w, httptest.NewRequest("GET", "/studio/list?view=directory&coverage=guide:filled", nil))
	var out struct {
		Found       int
		GuideCounts map[string]int
	}
	if json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Found != 1 || out.GuideCounts["filled"] != 1 {
		t.Fatal(w.Body.String())
	}
	r := build(nil, shows, true).rows[0]
	if r.GuideStatus != "gap" || len(r.Sources[0].Guide.Fills) != 0 {
		t.Fatal("same account voted twice")
	}
	r = build(shows[1:], shows, true).rows[0]
	if f := r.Sources[0].Guide.Fills; len(f) != 1 || f[0].Title != "Early edition" || r.Sources[0].Guide.Now != "" {
		t.Fatal("gap not projected independently", f)
	}
	other := append([]Programme(nil), shows...)
	other[0].Title = "Alternate local broadcast"
	r = build(other, shows, false).rows[0]
	if r.GuideStatus != "held" || len(r.Sources[0].Guide.Fills) > 0 {
		t.Fatal("conflict accepted")
	}
	other[0].Title = "TBA"
	r = build(other, shows, false).rows[0]
	if len(r.Sources[0].Guide.Fills) > 0 {
		t.Fatal("replaced existing slot")
	}
	r = build(shows, shows, false).rows[0]
	if r.GuideStatus != "aligned" {
		t.Fatal("aligned sources not detected")
	}
}
