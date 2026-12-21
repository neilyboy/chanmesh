package main

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHiddenIdleSlotDoesNotHidePromotedEvent(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	update := func(fn func(*State)) {
		t.Helper()
		if err := store.update(func(s *State) error { fn(s); rebuild(s, now); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	update(func(s *State) {
		s.Providers["p"] = &Provider{ID: "p", Enabled: true, Streams: []Source{
			{ID: "slot", Provider: "p", Group: "US NFHS", Name: "NFHS 4: Off Air", TVG: "slot"},
		}}
	})
	a := &App{store: store}
	s, _ := store.snapshot()
	id := s.Channels[0].ID
	setHidden := func(id int, hidden bool) {
		t.Helper()
		w := httptest.NewRecorder()
		a.api(w, httptest.NewRequest("PUT", fmt.Sprintf("/api/channels/%d", id),
			strings.NewReader(fmt.Sprintf(`{"Hidden":%t}`, hidden))))
		waitAdminJob(t, a, decodeAdminJob(t, w))
	}
	setHidden(id, true)
	s, _ = store.snapshot()
	if len(newLineup(s, nil, now).channels()) != 0 {
		t.Fatal("idle channel was not hidden")
	}
	update(func(s *State) {
		s.Providers["p"].Streams[0].Name = "NFHS 4"
		s.Providers["p"].Guide = map[string][]Programme{"slot": {{Start: now, Stop: now.Add(time.Hour), Title: "Hawks vs Owls"}}}
	})
	s, _ = store.snapshot()
	ch := findChannel(s, id)
	if ch == nil || ch.Event == nil {
		t.Fatal("fixture did not promote the idle channel ID")
	}
	if !newLineup(s, nil, now).playable(*ch) {
		t.Fatal("scheduled event inherited the idle slot's manual hide")
	}
	var idleID int
	for _, ch := range s.Channels {
		if ch.IdleSlot != nil {
			idleID = ch.ID
			if _, why := newLineup(s, nil, now.Add(time.Hour)).visibility(ch); why != "hidden-channel" {
				t.Fatalf("idle copy lost its manual hide: %q", why)
			}
		}
	}
	if idleID == 0 || idleID == id {
		t.Fatal("fixture did not get a separate idle copy")
	}
	setHidden(idleID, false)
	s, _ = store.snapshot()
	if _, why := newLineup(s, nil, now.Add(time.Hour)).visibility(*findChannel(s, idleID)); why != "" {
		t.Fatalf("idle copy was not restored: %q", why)
	}
}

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
