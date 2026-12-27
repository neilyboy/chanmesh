package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestVODRestartPreservesDeadline(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Query().Get("action") {
		case "get_vod_categories":
			fmt.Fprint(w, `[{"category_id":5,"category_name":"UK | Action"}]`)
		case "get_vod_streams":
			fmt.Fprint(w, `[{"stream_id":42,"name":"Mock cinema","category_id":5}]`)
		default:
			fmt.Fprint(w, "[]")
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	s, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.update(func(st *State) error {
		st.Providers["p"] = &Provider{ID: "p", Kind: "xtream", Enabled: true, URL: server.URL}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	v := newVODLibrary()
	v.refresh(context.Background(), s, newFetcher(), now)
	due := v.providers["p"].due
	if calls.Load() != 4 || len(v.entries) != 1 {
		t.Fatal("missing fixture")
	}
	if err = s.db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	v = newVODLibrary()
	v.restoreCatalog(s, now.Add(time.Hour))
	v.refresh(context.Background(), s, newFetcher(), now.Add(time.Hour))
	if calls.Load() != 4 || !due.Equal(v.providers["p"].due) || len(v.entries) != 1 {
		t.Fatal("restart changed catalog or repeated requests")
	}
	v.refresh(context.Background(), s, newFetcher(), due)
	if calls.Load() != 8 {
		t.Fatal("scheduled refresh missed")
	}
	c := v.providers["p"]
	for len(c.items) <= vodPageSize {
		c.items = append(c.items, c.items[0])
	}
	if err = s.saveCatalog("p", c); err != nil {
		t.Fatal(err)
	}
	st, _ := s.snapshot()
	p := st.Providers["p"]
	if got, ok := s.cachedCatalog("p", p, due); !ok || len(got.items) != len(c.items) {
		t.Fatal("paged restore failed")
	}
	changed := *p
	changed.Username = "different"
	if _, ok := s.cachedCatalog("p", &changed, due); ok {
		t.Fatal("cross-account reuse")
	}
	var n int
	if err = s.db.QueryRow("SELECT COUNT(*) FROM vod_cache WHERE instr(payload,'Mock cinema')>0").Scan(&n); err != nil || n != 0 {
		t.Fatal("unexpected cleartext")
	}
	if _, err = s.db.Exec("DELETE FROM vod_cache WHERE page=1"); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.cachedCatalog("p", p, due); ok {
		t.Fatal("partial restore")
	}
	if err = s.update(func(st *State) error { delete(st.Providers, "p"); return nil }); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow("SELECT COUNT(*) FROM vod_cache").Scan(&n); err != nil || n != 0 {
		t.Fatal("provider removal left pages")
	}
}
