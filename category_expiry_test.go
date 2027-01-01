package main

import (
	"testing"
	"time"
)

func TestCategorySweepProtectedAndOrphaned(t *testing.T) {
	now := time.Unix(1800000000, 0)
	s := &State{
		Categories:        map[string]*Category{},
		SourceCategories:  map[string]string{"s": "source"},
		ChannelCategories: map[int]string{3: "channel"},
		GroupRoutes:       map[string]string{"g": "group"},
		CategoryAliases:   []categoryAlias{{Source: "old", Target: "new"}},
		LineupRules:       []lineupRule{{Kind: "name", Pattern: "Example", Category: "rule"}},
	}
	for _, key := range []string{"source", "channel", "group", "old", "new", "rule"} {
		s.Categories[key] = &Category{Key: key, Dynamic: true, LastSeen: now.Add(-72 * time.Hour)}
		if categorySweepDue(s, now) {
			t.Fatalf("protected category %s caused rewrite", key)
		}
	}
	s.Categories["fixed"] = &Category{}
	s.Categories["newly-seen"] = &Category{Dynamic: true, LastSeen: now.Add(-24*time.Hour + time.Second)}
	if categorySweepDue(s, now) {
		t.Fatal("premature expiration")
	}
	if !categorySweepDue(s, now.Add(time.Second)) {
		t.Fatal("orphan not scheduled at 24h")
	}
	delete(s.Categories, "newly-seen")
	delete(s.GroupRoutes, "g")
	if !categorySweepDue(s, now) {
		t.Fatal("removed route must allow expiry")
	}
}
