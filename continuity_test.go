package main

import (
	"context"
	"testing"
	"time"
)

func TestPacketBudgetAndGapRanking(t *testing.T) {
	_, e := streamFixtureApp(context.Background(), "http://one.test/live", "http://two.test/live")
	e.stall = 10 * time.Second
	b := &broadcast{channel: e.state().Channels[0]}
	now := time.Now()
	src, ok := e.reserve(b.channel, nil)
	if !ok || src.Provider != "p" {
		t.Fatal("primary")
	}
	check := func(seconds time.Duration) {
		t.Helper()
		if got := e.packetTimeout(b, src, now); got != seconds*time.Second {
			t.Fatalf("got %v, want %ds", got, seconds)
		}
	}
	check(7)
	b.pin = src.ID
	check(10)
	b.pin = ""
	e.inUse["q"] = 1
	check(10)
	delete(e.inUse, "q")
	e.state().Providers["q"].Draining = true
	check(10)
	e.state().Providers["q"].Draining = false
	e.noteGap(b, src, now.Add(-time.Minute))
	e.noteGap(b, src, now)
	check(5)
	h := e.health[src.ID]
	if h.Gaps != 2 || h.Failures != 0 || h.gapPenalty(now.Add(24*time.Hour)) > .01 || e.inUse["p"] != 1 || len(e.inUse) != 1 {
		t.Fatal("unexpected evidence or reservation")
	}
	e.releaseProvider("p")
	next, ok := e.reserve(b.channel, nil)
	if !ok || next.Provider != "q" {
		t.Fatal("gap history must affect stability ranking")
	}
}
