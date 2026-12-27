package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestCadenceBoundedAndLocal(t *testing.T) {
	now := time.Now()
	var c packetCadence
	const base, ceiling = 5 * time.Second, 10 * time.Second
	check := func(want time.Duration) {
		t.Helper()
		if got := c.budget(now, base, ceiling); got != want {
			t.Fatalf("got %v want %v", got, want)
		}
	}
	c.recovered(now.Add(-12*time.Second), 3500*time.Millisecond)
	c.recovered(now.Add(-6*time.Second), 5500*time.Millisecond)
	check(base)
	c.recovered(now, 6200*time.Millisecond)
	check(7700 * time.Millisecond)
	if c.budget(now, ceiling, ceiling) != ceiling {
		t.Fatal("shortened a protected timeout")
	}
	c.recovered(now, 9300*time.Millisecond)
	check(ceiling)
	now = now.Add(61 * time.Second)
	check(base)
	c.recovered(now, 6*time.Second)
	check(base)
}

func TestBurstyFeedKeepsSingleReservation(t *testing.T) {
	raw := generatedTS(t)
	var hits, backups atomic.Int32
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		for _, delay := range []time.Duration{0, 4600 * time.Millisecond, 4800 * time.Millisecond, 5500 * time.Millisecond} {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(delay):
			}
			if _, err := w.Write(raw); err != nil {
				return
			}
			_ = http.NewResponseController(w).Flush()
		}
		<-r.Context().Done()
	}))
	defer primary.Close()
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		backups.Add(1)
		http.Error(w, "unexpected fallback", 503)
	}))
	defer fallback.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 24*time.Second)
	app, engine := streamFixtureApp(ctx, primary.URL, fallback.URL)
	engine.stall = 10 * time.Second
	server := httptest.NewServer(app.handler())
	defer server.Close()
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", server.URL+"/live/one/fixture-only/1.ts", nil)
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if _, err = io.CopyN(io.Discard, res.Body, int64(3*len(raw)+tsPacket)); err != nil {
		t.Fatal(err)
	}
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if hits.Load() != 1 || backups.Load() != 0 || engine.inUse["p"] != 1 || engine.inUse["q"] != 0 || engine.health["p:1"].Gaps < 3 {
		t.Fatal("recovered cadence must not open or reserve a backup")
	}
}
