package main

import (
	"context"
	"crypto/sha256"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestIntegratedStudioBusyRetry(t *testing.T) {
	db, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.db.Close()
	db.state = directoryFixture()
	a := App{store: db, preview: true, admin: sha256.Sum256([]byte("fixture-only"))}
	h := a.handler()
	request := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/studio/list?wait=short", nil)
		req.SetBasicAuth("admin", "fixture-only")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	tx, err := db.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	busy := request()
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if busy.Code != 202 || busy.Header().Get("Retry-After") != "3" {
		t.Fatal("cold index should report progress")
	}
	if w := request(); w.Code != 200 || !strings.Contains(w.Body.String(), `"raw":10`) {
		t.Fatal("retry did not finish")
	}
}

func TestIntegratedStudioIsolation(t *testing.T) {
	db, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.db.Close()
	db.state = directoryFixture()
	db.state.Providers["0"].Password = "PRIVATE-fixture"
	db.state.Providers["0"].Streams[0].URL = "https://example.invalid/PRIVATE-fixture"
	a := App{store: db, preview: true, admin: sha256.Sum256([]byte("fixture-only"))}
	h := a.handler()
	call := func(path, body string, auth bool, want int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if auth {
			req.SetBasicAuth("admin", "fixture-only")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want || strings.Contains(w.Body.String(), "PRIVATE-fixture") {
			t.Fatalf("unexpected status or private response for %s: %d", path, w.Code)
		}
		return w.Body.String()
	}
	call("/studio/list", "", false, 401)
	call("/studio/edit", `{"Action":"mode"}`, false, 401)
	if !strings.Contains(call("/studio/list?view=directory", "", true, 200), `"raw":10`) {
		t.Fatal("missing listings")
	}
	call("/studio/edit", `{"Action":"mode"}`, true, 200)
	if db.state.Revision != 0 {
		t.Fatal("draft modified live state")
	}
	h = a.handler()
	if !strings.Contains(call("/studio/list", "", true, 200), `"manual":true`) {
		t.Fatal("draft not restored")
	}
	if err := db.update(func(s *State) error { delete(s.Providers, "1"); return nil }); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(call("/studio/list", "", true, 200), `"raw":6`) {
		t.Fatal("removed provider still present")
	}
	call("/studio/edit", `{"Action":"mode","Revision":1}`, true, 409)
	if err := db.update(func(s *State) error { delete(s.Providers, "0"); return nil }); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(call("/studio/list", "", true, 200), `"raw":0`) {
		t.Fatal("empty catalog not reflected")
	}
}

func TestIdentityAccountingRejectsEqualCounts(t *testing.T) {
	s := directoryFixture()
	i := makeStudio(s, time.Now(), "")
	if !i.reconciles(s) {
		t.Fatal("valid inventory")
	}
	i.rows[0].Sources[0] = i.rows[1].Sources[0]
	if i.reconciles(s) {
		t.Fatal("substitution accepted")
	}
}

func TestRelayHistoryLifecycle(t *testing.T) {
	db, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.db.Close()
	_, e := streamFixtureApp(context.Background(), "https://primary.invalid/test", "https://backup.invalid/test")
	now := time.Now()
	if err := e.restoreHealth(db, now); err != nil {
		t.Fatal(err)
	}
	ch := e.state().Channels[0]
	src := ch.Sources[0]
	e.health[src.ID] = SourceHealth{identity: sourceFingerprint(src), provider: src.Provider, observed: now, credit: 120, Watched: 2 * time.Hour, Failures: 1, Stalls: 1, lastFailure: now, failureWeight: 1}
	if err := e.saveHealth(db, now); err != nil {
		t.Fatal(err)
	}
	restored := newStreamEngine(context.Background(), e.state)
	if err := restored.restoreHealth(db, now); err != nil {
		t.Fatal(err)
	}
	if got, ok := restored.reserve(ch, nil); !ok || got.Provider != "q" {
		t.Fatal("failure not applied after restart")
	}
	if restored.health[src.ID].minutes(now.Add(24*time.Hour)) != 60 {
		t.Fatal("credit did not decay")
	}
	if got := operations(e.state(), restored, now).Loads["p"]; got.RecentFailures != 1 || got.Stalls != 1 {
		t.Fatal("missing observations")
	}
	for _, age := range []time.Duration{evidenceTTL, 0} {
		if age == 0 {
			ch.Sources[0].URL = "https://example.invalid/replaced"
		}
		next := newStreamEngine(context.Background(), e.state)
		if err := next.restoreHealth(db, now.Add(age)); err != nil || len(next.health) != 0 {
			t.Fatal("stale evidence retained", err)
		}
	}
}
