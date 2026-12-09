package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestPromotedEventDoesNotJoinIdleBroadcast(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)
	s := newState()
	for _, id := range []string{"a", "b"} {
		s.Providers[id] = &Provider{ID: id, Enabled: true, Streams: []Source{
			{ID: id + "4", Provider: id, Group: "US NFHS", Name: "NFHS 4: Off Air", TVG: "slot"},
		}}
	}
	rebuild(s, now)
	idle := s.Channels[0]
	if idle.IdleSlot == nil || len(idle.Sources) != 2 {
		t.Fatal("fixture did not merge the idle sources")
	}
	s.Providers["b"].Streams[0].Name = "NFHS 4"
	s.Providers["b"].Guide = map[string][]Programme{"slot": {{Start: now, Stop: now.Add(time.Hour), Title: "Hawks vs Owls"}}}
	rebuild(s, now)
	game := findChannel(s, idle.ID)
	if game == nil || game.Event == nil || len(game.Sources) != 1 || game.Sources[0].Provider != "b" {
		t.Fatal("fixture did not promote the idle ID to a game from just provider b")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	engine := newStreamEngine(context.Background(), func() *State { return s })
	oldCtx, stopOld := context.WithCancel(context.Background())
	defer stopOld()
	engine.sessions[idle.ID] = &broadcast{ctx: oldCtx, cancel: stopOld, channel: idle, source: "a4", done: make(chan struct{})}
	_, _, err := engine.attachSource(ctx, *game, "", "")
	if !errors.Is(err, context.Canceled) || oldCtx.Err() == nil {
		t.Error("game joined an idle broadcast rather than cancelling it")
	}
	h := newHLS(engine, false)
	hlsCtx, stopHLS := context.WithCancel(context.Background())
	defer stopHLS()
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	session := &hlsSession{ctx: hlsCtx, stop: stopHLS, done: make(chan struct{}), timer: timer, idleSlot: true}
	h.sessions[hlsKey{idle.ID, ""}] = session
	_, err = h.get(ctx, *game, "", "")
	if !errors.Is(err, context.Canceled) || hlsCtx.Err() == nil {
		t.Error("game did not invalidate the HLS session for the idle slot")
	}
}
