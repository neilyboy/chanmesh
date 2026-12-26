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
	if r.Finding == nil || r.Finding.Kind != "Different programs" || r.Finding.Left == "" || r.Finding.Right == "" {
		t.Fatal("missing source comparison")
	}
	held := build(other, shows, false)
	for _, test := range []struct {
		kind string
		want int
	}{{"Different+programs", 1}, {"Local+programming", 0}} {
		rec := httptest.NewRecorder()
		held.list(rec, httptest.NewRequest("GET", "/studio/list?view=directory&coverage=guide:held&hold="+test.kind, nil))
		if json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.Found != test.want || out.GuideCounts["reason:Different programs"] != 1 {
			t.Fatal("bad reason filter", rec.Body.String())
		}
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
	if r.Sources[0].Guide.Agreement != 2 || build(shows, shows, true).rows[0].Sources[0].Guide.Agreement != 1 {
		t.Fatal("provider votes not deduplicated")
	}
}

func TestHoldReasons(t *testing.T) {
	makeGuide := func(offset time.Duration, titles ...string) studioSignal {
		s := studioSignal{rawID: "private.guide", tvg: "privateguide"}
		for j, title := range titles {
			start := fixtureAt.Add(offset + time.Duration(j)*time.Hour)
			s.guide = append(s.guide, Programme{Title: title, Start: start, Stop: start.Add(time.Hour)})
		}
		return s
	}
	titles := []string{"Morning update", "Market news", "Weather outlook", "Afternoon desk"}
	left := makeGuide(0, titles...)
	check := func(a, b studioSignal, local bool, want string) {
		t.Helper()
		d := diagnosePair(a, b, fixtureAt, local)
		if d == nil || d.Kind != want || d.A.Title == "" || d.B.Title == "" {
			t.Fatalf("want %s got %+v", want, d)
		}
	}
	check(left, makeGuide(3*time.Hour, titles...), false, "Possible time shift")
	check(left, makeGuide(2*time.Minute, titles...), false, "Timing difference")
	check(left, makeGuide(0, "Morning update (HD)"), false, "Title formatting")
	check(left, makeGuide(0, "Local headlines"), true, "Local programming")
	check(left, makeGuide(0, "First", "Second", "Third", "Fourth"), false, "Check guide mapping")
	check(makeGuide(0, "The Show S01E01"), makeGuide(0, "The Show S01E02"), false, "Episode labels")
	repeats := makeGuide(0, "News", "News", "News", "News").guide
	if scheduleOffset(repeats, makeGuide(time.Hour, "News", "News", "News", "News").guide) != nil {
		t.Fatal("repeated title counted as independent evidence")
	}
	if scheduleOffset(left.guide, makeGuide(time.Hour, titles[:2]...).guide) != nil {
		t.Fatal("insufficient titles")
	}
}
