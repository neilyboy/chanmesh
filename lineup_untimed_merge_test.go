package main

import (
	"testing"
	"time"
)

func TestHiddenSourceCannotMergeIntoUntimedGame(t *testing.T) {
	s := newState()
	s.Providers["a"] = &Provider{ID: "a", Enabled: true, Streams: []Source{
		{ID: "game", Provider: "a", Group: "US NFHS", Name: "NFHS 4: Hawks vs Owls"},
		{ID: "hidden", Provider: "a", Group: "France", Name: "Unrelated Channel"},
	}}
	rebuild(s, time.Now())
	if len(s.Channels) != 1 || s.Channels[0].UntimedMatchup == "" {
		t.Fatal("expected one untimed game")
	}
	if err := applyHiddenSourceAction(s, "hidden", "merge", "", s.Channels[0].ID); err == nil {
		t.Fatal("an unrelated source was accepted for an untimed game")
	}
}
