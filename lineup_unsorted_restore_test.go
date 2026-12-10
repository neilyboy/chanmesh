package main

import (
	"testing"
	"time"
)

func TestHiddenUnsortedGroupAllowsExplicitKeepOrMerge(t *testing.T) {
	for _, action := range []string{"keep", "merge"} {
		t.Run(action, func(t *testing.T) {
			s := newState()
			s.Providers["a"] = &Provider{ID: "a", Enabled: true, Streams: []Source{
				{ID: "hidden", Provider: "a", Name: "Unplaced Channel", Group: "US |"},
				{ID: "other", Provider: "a", Name: "Other Channel", Group: "US |"},
				{ID: "anchor", Provider: "a", Name: "Anchor Channel", Group: "US News"},
			}}
			s.Rules["unsorted:"+providerGroupID("a", "US |")] = "drop"
			now := time.Now()
			rebuild(s, now)
			if len(s.Channels) != 1 {
				t.Fatal("expected both Unsorted channels to start hidden")
			}
			target := s.Channels[0].ID
			if err := applyHiddenSourceAction(s, "hidden", action, "", target); err != nil {
				t.Fatal(err)
			}
			rebuild(s, now)
			id := s.Identities["source:hidden"]
			ch := findChannel(s, id)
			if ch == nil || (action == "merge" && (id != target || len(ch.Sources) != 2)) || s.Identities["source:other"] != 0 {
				t.Fatal("action did not restore only the chosen Unsorted source")
			}
		})
	}
}

func TestUnsortedReviewOnlyIncludesUnresolvedSources(t *testing.T) {
	s := newState()
	p := &Provider{ID: "a", Enabled: true, Streams: []Source{
		{ID: "one", Provider: "a", Name: "Unplaced Channel", Group: "US |"},
		{ID: "two", Provider: "a", Name: "Other Channel", Group: "US |"},
	}}
	reviewID := "unsorted:" + providerGroupID(p.ID, "US |")
	for i, source := range p.Streams {
		if err := saveLineupRule(s, lineupRule{Kind: "name", Pattern: source.Name, Decision: "keep"}); err != nil {
			t.Fatal(err)
		}
		groups, decisions := liveSourceDecisions(s, p, prepareLineupRules(s.LineupRules))
		if decisions[source.ID].action != "keep" {
			t.Fatal("explicit Keep did not keep the channel")
		}
		if g := groups[reviewID]; i == 0 && (g == nil || g.Count != 1) || i == 1 && g != nil {
			t.Fatalf("unexpected review after keeping %d sources: %+v", i+1, g)
		}
	}
}
