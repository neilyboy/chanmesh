package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func directoryFixture() *State {
	s := newState()
	for n, list := range [][]Source{
		{{Name: "US | FOX SPORTS 1 FHD", Group: "USA SPORTS", TVG: "fs1.us"}, {Name: "NBC WEEK 25", Group: "IL Locals"}, {Name: "US: Movie Night", Group: "Hulu Entertainment"}, {Name: "Prime 01", Group: "Amazon Prime Video Events"}, {Name: "ABC WABC", Group: "NY Locals"}, {Name: "BBC America", Group: "Entertainment", TVG: "other"}},
		{{Name: "FS1 720p", Group: "Sports", TVG: "fs1.us"}, {Name: "WEEK-TV", Group: "NBC Locals"}, {Name: "ABC WLS-TV", Group: "USA Locals"}, {Name: "BBC America HD", Group: "Entertainment", TVG: "different"}},
	} {
		id := fmt.Sprint(n)
		for k := range list {
			list[k].Provider = id
			list[k].ID = fmt.Sprintf("%s-%d", id, k)
		}
		s.Providers[id] = &Provider{ID: id, Name: "Demo " + id, Enabled: true, Streams: list}
	}
	return s
}

func TestDirectoryNavigation(t *testing.T) {
	idx := makeStudio(directoryFixture(), time.Now(), stations["WEEK"].Name)
	if idx.raw != 10 || len(idx.rows) != 8 {
		t.Fatalf("raw=%d rows=%d", idx.raw, len(idx.rows))
	}
	for _, c := range idx.rows {
		t.Log(c.Name, c.Path, len(c.Sources), c.Review)
	}
	for query, want := range map[string]int{"path=LOCALS": 3, "path=LOCALS+%7C+ABC": 2, "path=LOCALS+%7C+NBC+%7C+IL": 1, "path=STREAMING": 2, "path=STREAMING+%7C+AMAZON": 1, "coverage=review": 2, "coverage=backups": 2, "scope=guide&path=STREAMING": 1} {
		w := httptest.NewRecorder()
		idx.list(w, httptest.NewRequest("GET", "/studio/list?view=directory&"+query, nil))
		var result struct{ Found int }
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.Found != want {
			t.Errorf("query %s got %d want %d error %v", query, result.Found, want, err)
		}
	}
}

func TestStudioPoolNoBridge(t *testing.T) {
	at := time.Now()
	a, b := studioSignal{tvg: "same"}, studioSignal{tvg: "same"}
	for k := 0; k < 5; k++ {
		start := at.Add(time.Duration(k) * time.Hour)
		a.guide = append(a.guide, Programme{Start: start, Title: fmt.Sprintf("Morning %d", k)})
		b.guide = append(b.guide, Programme{Start: start, Title: fmt.Sprintf("Night %d", k)})
	}
	empty := studioSignal{tvg: "same"}
	pool := &studioPool{signals: []studioSignal{empty, a}}
	if score, _ := pool.candidate(b, true, at); score >= 0 {
		t.Fatal("missing schedule bridged two conflicting schedules")
	}
	if winner, _ := pickPool([]*studioPool{pool, {signals: []studioSignal{b}}}, empty, true, at); winner != nil {
		t.Fatal("ambiguous signal resolved by input order")
	}
}

func TestStudioBoundaries(t *testing.T) {
	for _, pair := range [][2]string{{"ESPN", "ESPN+"}, {"HBO East", "HBO West"}, {"FOX Sports 1", "FOX Sports 2"}, {"HBO", "HBO 2"}, {"ABC WLS-TV", "ABC WABC"}, {"Discovery", "Discovery Life"}, {"US | CNN", "CA | CNN"}, {"USA Network", "Network"}} {
		key := func(n string) string {
			s := Source{Name: n, TVG: "same.us"}
			cat, _ := studioCategory(s, "")
			k, _, _ := studioIdentity(s, cat, "", nil, sourceFlags(s, nil, cat))
			return k
		}
		if key(pair[0]) == key(pair[1]) {
			t.Errorf("collapsed variants %v", pair)
		}
	}
	for raw, want := range map[string]string{"US | HBO WEST HD": "HBO · West", "US: USA Network 1080p": "USA Network", "US | FOX SPORTS 1 FHD": "FOX Sports 1", "ESPN+": "ESPN+", "UHD CNN": "CNN", "US | Disney Junior": "Disney Jr."} {
		if got := displayNetwork(raw); got != want {
			t.Errorf("%s: got %q want %q", raw, got, want)
		}
	}
}

func TestStudioProviderVotes(t *testing.T) {
	i := studioIndex{groups: map[string]*studioGroup{"x": {Provider: "A"}, "y": {Provider: "B"}, "z": {Provider: "C"}}}
	r := &studioChannel{}
	for _, k := range []string{"x", "x", "x", "x", "y", "z"} {
		cat := "News"
		if k == "x" {
			cat = "Sports"
		}
		r.Sources = append(r.Sources, studioSource{Group: k, Name: "Sample", Why: "Provider group", Suggestion: cat})
	}
	i.describe(r)
	if r.suggested != "News" || !strings.Contains(r.reason, "2 provider") {
		t.Fatal(r.reason, r.suggested)
	}
}
