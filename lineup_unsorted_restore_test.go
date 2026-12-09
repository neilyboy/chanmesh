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
