package main

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCategoryMergeFollowsProvidersAndCanBeUndone(t *testing.T) {
	now := time.Now()
	dir := t.TempDir()
	store, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { store.db.Close() }()
	if err := store.update(func(s *State) error {
		s.Providers["p"] = &Provider{ID: "p", Enabled: true, Streams: []Source{
			{ID: "p:1", Provider: "p", Group: "EN | Peacock Original 📺", Name: "Alpha Channel"},
			{ID: "p:2", Provider: "p", Group: "US | Peacock", Name: "Beta Channel"},
		}}
		rebuild(s, now)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	const source, target = "provider:peacock original", "provider:peacock"
	app := &App{store: store}
	change := func(method, body string) {
		t.Helper()
		w := httptest.NewRecorder()
		app.api(w, httptest.NewRequest(method, "/api/category-merges", strings.NewReader(body)))
		id := decodeAdminJob(t, w)
		waitAdminJob(t, app, id)
	}
	initial, _ := store.snapshot()
	suggested := categoryMergeSuggestions(initial)
	if len(suggested) != 1 || suggested[0].Target != target || len(suggested[0].Sources) != 1 || suggested[0].Sources[0] != source {
		t.Fatalf("unexpected merge suggestions: %+v", suggested)
	}
	change("POST", `{"Sources":["provider:peacock original"],"Target":"provider:peacock"}`)
	s, _ := store.snapshot()
	if len(s.Channels) != 2 {
		t.Fatalf("category merge changed the channel count: %d", len(s.Channels))
	}
	for i, ch := range s.Channels {
		if cat := newLineup(s, []string{source}, now).category(ch); initial.Channels[i].ID != ch.ID || cat == nil || cat.Key != target {
			t.Fatalf("merge did not preserve channel identity and selected device lineup: %+v", ch)
		}
	}
	if err := store.db.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	app = &App{store: store}
	if err := store.update(func(s *State) error {
		delete(s.Providers, "p")
		s.Providers["q"] = &Provider{ID: "q", Enabled: true, Streams: []Source{
			{ID: "q:1", Provider: "q", Group: "📺 EN | UK | Peacock Original!", Name: "Gamma Channel"},
		}}
		rebuild(s, now.Add(48*time.Hour))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s, _ = store.snapshot()
	if len(s.Channels) != 1 {
		t.Fatal("saved alias did not follow the equivalent group on a replacement provider")
	}
	if c := newLineup(s, nil, now).category(s.Channels[0]); c == nil || c.Key != target {
		t.Fatalf("replacement provider assigned to the wrong category: %+v", c)
	}
	change("DELETE", `{"Source":"provider:peacock original"}`)
	s, _ = store.snapshot()
	restored := newLineup(s, nil, now).category(s.Channels[0])
	if restored == nil || restored.Key != "provider:en uk peacock original" {
		t.Fatalf("unmerge did not restore the replacement provider category: %+v", restored)
	}
	change("POST", `{"Sources":["provider:en uk peacock original"],"Name":"⭐ Weekend Picks"}`)
	s, _ = store.snapshot()
	if c := newLineup(s, nil, now).category(s.Channels[0]); c == nil || c.Name != "⭐ Weekend Picks" {
		t.Fatalf("merge into a new emoji category failed: %+v", c)
	}
}
