package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func clockFixture(t *testing.T, now time.Time) *State {
	t.Helper()
	t.Setenv("CHANMESH_CLOCK_EDITION", "6")
	s := newState()
	s.stableCatalog = true
	s.Edition = &guideEdition{Account: "pilot"}
	s.EditionNumber = 6
	for _, u := range []string{"pilot", "regular"} {
		s.Devices[u] = sha256.Sum256([]byte("fixture"))
	}
	label := "ESPN+ 12: Red Team vs Blue Team @ " + now.In(mustEastern(t)).Format("Jan 2 3:04PM") + " ET"
	s.Providers["a"] = &Provider{ID: "a", Enabled: true, Streams: []Source{{Provider: "a", ID: "a:12", Name: label, Group: "US ESPN+ Events", URL: "https://example.invalid/test"}}}
	rebuild(s, now)
	s.prepareClock(now)
	return s
}
func mustEastern(t *testing.T) *time.Location {
	l, e := time.LoadLocation("America/New_York")
	if e != nil {
		t.Fatal(e)
	}
	return l
}
func TestClockPinSurvivesOnlyAutomaticExtensions(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)
	s := clockFixture(t, now)
	s.Edition.At = now
	path := t.TempDir() + "/scope"
	t.Setenv("CHANMESH_CLOCK_PIN_FILE", path)
	check := func(expect bool) {
		t.Helper()
		s.prepareClock(now)
		if (s.clockScope != "") != expect {
			t.Fatal("wrong scope")
		}
	}
	check(false)
	if err := os.WriteFile(path, []byte(s.clockRelease()), 0600); err != nil {
		t.Fatal(err)
	}
	check(true)
	s.EditionNumber++
	check(true)
	s.Edition.Account = "regular"
	check(false)
	s.Edition.Account = "pilot"
	s.Edition.At = now.Add(time.Minute)
	check(false)
	s.Edition.At = now
	delete(s.Devices, "pilot")
	check(false)
}

func TestClockPilotEndpoints(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)
	s := clockFixture(t, now)
	view := s.forViewer("pilot")
	if view == s || s.forViewer("regular") != s {
		t.Fatal("scope")
	}
	var event, slot Channel
	for _, c := range view.Channels {
		if c.Event != nil {
			event = c
		} else {
			slot = c
		}
	}
	if event.Event == nil || !event.pilotClock || !event.Event.Start.Equal(now) || !slot.pilotClock || findChannel(s, event.ID).Event.Start.Equal(now) {
		t.Fatal("clock projection not isolated")
	}
	a := &App{store: &Store{state: s}, tuner: DisabledTuner{}}
	h := a.handler()
	for _, u := range []string{"regular", "pilot", "regular"} {
		for _, path := range []string{"/output/m3u", "/output/epg", "/player_api.php?action=get_live_streams"} {
			r := httptest.NewRequest("GET", path, nil)
			r.SetBasicAuth(u, "fixture")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != 200 || bytes.Contains(w.Body.Bytes(), []byte(tvgID(event.ID)+"\"")) != (u == "pilot") {
				t.Fatalf("wrong account output %s %d", path, w.Code)
			}
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("HEAD", fmt.Sprintf("/live/%s/fixture/%d.ts", u, event.ID), nil))
		if (w.Code == 204) != (u == "pilot") {
			t.Fatal("playability", w.Code)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e := newStreamEngine(ctx, func() *State { return s })
	if _, ok := e.reserve(event, nil); !ok {
		t.Fatal("clock routing ignored")
	}
	active := &broadcast{channel: event, ctx: ctx, cancel: cancel, viewers: 1}
	e.sessions[event.ID] = active
	idle := *findChannel(s, slot.ID)
	b, release, err := e.attachSource(ctx, idle, "regular", idle.Sources[0].ID)
	if err != nil || b != active || len(e.sessions) != 1 {
		t.Fatal("did not share cross-edition source")
	}
	release()
	s.EditionNumber++
	s.prepareClock(now)
	if s.forViewer("pilot") != s {
		t.Fatal("latch remained enabled after edition change")
	}
}
func TestClockSharedSlotHeld(t *testing.T) {
	now := time.Date(2026, 12, 25, 17, 0, 0, 0, time.UTC)
	s := clockFixture(t, now)
	s.Providers["b"] = &Provider{ID: "b", Enabled: true, Streams: []Source{{Provider: "b", ID: "b:12", Name: "ESPN+ 12", Group: "US ESPN+ Events"}}}
	rebuild(s, now)
	s.prepareClock(now)
	for _, c := range s.clockRows {
		if c.pilotClock {
			t.Fatal("ambiguous slot should stay unchanged")
		}
	}
}
