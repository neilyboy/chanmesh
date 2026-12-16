package main

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMergingHiddenIdleBackupLeavesTargetVisible(t *testing.T) {
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	now := time.Now()
	if err := store.update(func(s *State) error {
		for i, id := range []string{"a", "b"} {
			s.Providers[id] = &Provider{ID: id, Enabled: true, Streams: []Source{
				{ID: id, Provider: id, Group: "US NFHS", Name: fmt.Sprintf("NFHS %d: Off Air", i+1)},
			}}
		}
		rebuild(s, now)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s, _ := store.snapshot()
	target, other := s.Identities["source:a"], s.Identities["source:b"]
	if target == 0 || other == 0 || target == other {
		t.Fatal("fixture did not produce two idle channels")
	}
	a := &App{store: store}
	call := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		a.api(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w
	}
	waitAdminJob(t, a, decodeAdminJob(t, call("PUT", fmt.Sprintf("/api/channels/%d", other), `{"Hidden":true}`)))
	if w := call("POST", "/api/merge", fmt.Sprintf(`{"Target":%d,"Other":%d}`, target, other)); w.Code != 200 {
		t.Fatalf("merge failed: %s", w.Body)
	}
	s, _ = store.snapshot()
	ch := findChannel(s, target)
	if ch == nil || ch.IdleSlot == nil || len(ch.Sources) != 2 {
		t.Fatal("fixture did not merge the idle backup")
	}
	if _, reason := newLineup(s, nil, now).visibility(*ch); reason != "" {
		t.Fatalf("the hidden backup removed the visible target: %s", reason)
	}
}
