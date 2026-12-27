package main

import (
	"context"
	"testing"
	"time"
)

func TestGameGuardSourceReservation(t *testing.T) {
	now := time.Now()
	for _, tt := range []struct {
		title string
		allow bool
	}{
		{"Local news", false}, {"A Football Life: Profile", false}, {"NFL Football: Red at Gold", false},
		{"NFL Football: Red at Blue (Replay)", false}, {"", false}, {"NFL Football: Red vs. Blue", true},
		{"Red @ Blue", true}, {"NFL Football Red at Blue", true},
	} {
		t.Run(tt.title, func(t *testing.T) {
			_, engine := streamFixtureApp(context.Background(), "http://one.invalid/a", "http://two.invalid/b")
			s := engine.state()
			ch := &s.Channels[0]
			p := Programme{Title: "NFL Football : Red at Blue ᴸᶦᵛᵉ", Start: now.Add(-time.Hour), Stop: now.Add(time.Hour)}
			ch.Guide = []Programme{p}
			ch.Sources[0].TVG = "primary"
			ch.Sources[1].TVG = "backup"
			s.Providers["p"].Guide = map[string][]Programme{"primary": {p}}
			other := p
			other.Title = tt.title
			if tt.title != "" {
				s.Providers["q"].Guide = map[string][]Programme{"backup": {other}}
			}
			// A failing primary cannot send the room to the wrong backup.
			src, ok := engine.reserve(*ch, map[string]bool{"p:1": true})
			if ok != tt.allow || ok && src.ID != "q:1" {
				t.Fatalf("reservation allowed=%v", ok)
			}
			if !ok && engine.inUse["q"] != 0 {
				t.Fatal("blocked route consumed capacity")
			}
			if !ok {
				if _, _, ok := engine.reserveOrRetry(*ch, nil, "q:1"); ok {
					t.Fatal("pin bypassed live matchup guard")
				}
			}
		})
	}
}

func TestGameGuardContradictoryPrimaryAndOrdinaryTV(t *testing.T) {
	_, e := streamFixtureApp(context.Background(), "http://one.invalid/a", "http://two.invalid/b")
	s := e.state()
	ch := &s.Channels[0]
	now := time.Now()
	p := Programme{Title: "NFL Football: Red at Blue", Start: now.Add(-time.Hour), Stop: now.Add(time.Hour)}
	ch.Guide = []Programme{p}
	ch.Sources[0].TVG = "a"
	ch.Sources[1].TVG = "b"
	news := p
	news.Title = "Local news"
	s.Providers["p"].Guide = map[string][]Programme{"a": {news}}
	s.Providers["q"].Guide = map[string][]Programme{"b": {p}}
	if src, ok := e.reserve(*ch, nil); !ok || src.ID != "q:1" {
		t.Fatal("provider priority beat programme evidence")
	}
	ch.Guide = []Programme{p, news}
	if len(gameSafeSources(s, *ch, now)) > 1 {
		t.Fatal("ambiguous schedule allowed rotation")
	}
	p.Title = "Red vs Blue"
	ch.Guide = []Programme{p}
	if got := gameSafeSources(s, *ch, now); len(got) != 1 || got[0].ID != "q:1" {
		t.Fatal("explicit matchup without league not protected")
	}
	ch.Guide = []Programme{news}
	if len(gameSafeSources(s, *ch, now)) != 2 {
		t.Fatal("ordinary channel affected")
	}
}
