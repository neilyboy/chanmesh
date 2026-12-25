package main

import (
	"fmt"
	"testing"
	"time"
)

func TestStudioAffiliatePool(t *testing.T) {
	if studioCall("WHL 16: WHL Top 10 Plays of the Week: March 7, 2025") != "" || studioCall("WEEK (25)") != "WEEK" {
		t.Fatal("ambiguous call sign")
	}
	for _, n := range []string{"ABC WEEK", "ABC WEEK-DT2"} {
		key, _ := localIdentity(Source{Name: n}, stations["WEEK"].Name, nil)
		if key != "WEEK:ABC:2" {
			t.Fatal(key)
		}
	}
	s := newState()
	now := time.Now()
	for j, name := range []string{"NBC WEEK (25)", "WEEK-TV HD", "US NBC 25 (WEEK) Peoria", "IL | Peoria | NBC", "US ABC 25 (WEEK-DT2) Peoria", "US CW (WEEK) Peoria", "NBC WEEK 25.2", "NBC WEEK West", "NBC WEEK 25 backup"} {
		id := fmt.Sprint(j)
		p := &Provider{ID: id, Name: id, Enabled: true, Streams: []Source{{ID: id, Provider: id, Name: name, TVG: "id" + id}}, Guide: map[string][]Programme{}}
		if j == 1 || j == 8 {
			for k := 0; k < 4; k++ {
				p.Guide["id"+id] = append(p.Guide["id"+id], Programme{Start: now.Add(time.Duration(k) * time.Hour), Title: fmt.Sprintf("show %d %d", j, k)})
			}
		}
		s.Providers[id] = p
	}
	idx := makeStudio(s, now, stations["WEEK"].Name)
	for _, r := range idx.rows {
		t.Log(r.Name, len(r.Sources), r.Sources[0].Evidence)
	}
	if len(idx.rows) != 6 || len(idx.aliases) < 5 {
		t.Fatalf("unexpected pools: %d", len(idx.rows))
	}
	for _, r := range idx.rows {
		if len(r.Sources) == 4 {
			for j, src := range r.Sources {
				if idx.groups[src.Group].Provider != fmt.Sprint(j) {
					t.Fatalf("wrong source %s", src.Name)
				}
			}
			return
		}
	}
	t.Fatal("expected four sources on a single affiliate")
}

func TestStudioChoices(t *testing.T) {
	i := studioIndex{draft: studioDraft{Routes: map[string]string{}}}
	c := &studioChannel{ID: "c", Sources: []studioSource{{Group: "a", Suggestion: "News"}, {Group: "b", Suggestion: "News"}}}
	check := func(want string) {
		t.Helper()
		if got, _ := i.placement(c); got != want {
			t.Fatalf("got %s, want %s", got, want)
		}
	}
	check("News")
	i.draft.Manual = true
	check("Review")
	i.draft.Routes["a"] = "Favorites"
	check("Favorites")
	i.draft.Routes["b"] = "Sports"
	check("Review")
	i.draft.Routes["c"] = "Hidden"
	check("Hidden")
}

func TestStudioSuggestions(t *testing.T) {
	for name, want := range map[string]string{"CNN": "News", "ESPN": "Sports", "HBO": "Movies", "NFL 012": "Events", "Mystery Station": "Review"} {
		if got, _ := studioCategory(Source{Name: name}, ""); got != want {
			t.Errorf("%s: got %s want %s", name, got, want)
		}
	}
}
