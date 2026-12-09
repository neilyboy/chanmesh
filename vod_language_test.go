package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestVODLanguageReviewRules(t *testing.T) {
	app, fixture, _ := vodPlaybackFixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("action") {
		case "get_vod_categories":
			_, _ = io.WriteString(w, `[{"category_id":1,"category_name":"Action"},{"category_id":2,"category_name":"[TEL] Drama"},{"category_id":3,"category_name":"Comedy","language":"de"},{"category_id":4,"category_name":"Action"}]`)
		case "get_vod_streams":
			_, _ = io.WriteString(w, `[
				{"stream_id":1,"category_id":1,"name":"Viral Prapancham"},
				{"stream_id":2,"category_id":1,"name":"(K)einen Ton sagen"},
				{"stream_id":3,"category_id":1,"name":"Different Name","original_language":"te"},
				{"stream_id":4,"category_id":2,"name":"Translated Title"},
				{"stream_id":5,"category_id":3,"name":"Another Translated Title"},
				{"stream_id":6,"category_id":1,"name":"English Film","original_language":"en"},
				{"stream_id":7,"category_id":1,"name":"A Generic Film"},
				{"stream_id":8,"category_id":4,"name":"Viral Prapancham 2"}
			]`)
		case "get_series_categories", "get_series":
			_, _ = io.WriteString(w, "[]")
		default:
			t.Errorf("unexpected upstream request: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	})
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	if err := store.update(func(s *State) error {
		s.Providers, s.Devices = fixture.Providers, fixture.Devices
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	app.store = store
	app.admin = sha256.Sum256([]byte("fictional-admin-key"))
	app.vod.refresh(context.Background(), store, newFetcher(), time.Now())
	h := app.handler()
	request := func(method, path, body string, want int) []byte {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.SetBasicAuth("admin", "fictional-admin-key")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, want, w.Body)
		}
		return w.Body.Bytes()
	}
	checkMovies := func(want ...string) {
		t.Helper()
		rows := decodeVODFixture[[]struct{ Name string }](t, request("GET",
			"/player_api.php?username=tv&password=device-fixture&action=get_vod_streams", "", 200))
		var names []string
		for _, row := range rows {
			names = append(names, row.Name)
		}
		slices.Sort(names)
		slices.Sort(want)
		if !slices.Equal(names, want) {
			t.Fatalf("got movies %v, want %v", names, want)
		}
	}
	getReviews := func() []Review {
		t.Helper()
		return decodeVODFixture[struct{ Items []Review }](t, request("GET", "/api/review", "", 200)).Items
	}
	checkMovies("A Generic Film", "English Film")
	items := getReviews()
	if len(items) != 2 {
		t.Fatalf("same-name provider categories need separate reviews: %+v", items)
	}
	other := items[0]
	if other.Count == 2 {
		other = items[1]
	}
	request("POST", "/api/rules", fmt.Sprintf(`{"ID":%q,"Decision":"drop"}`, other.ID), 200)
	items = getReviews()
	if len(items) != 1 || items[0].Group != "Movies · Action" || items[0].Count != 2 {
		t.Fatalf("unexpected VOD review groups: %+v", items)
	}
	id := items[0].ID
	request("POST", "/api/rules", fmt.Sprintf(`{"ID":%q,"Decision":"drop"}`, id), 200)
	if items := getReviews(); len(items) != 0 {
		t.Fatalf("review did not clear after Hide: %+v", items)
	}
	checkMovies("A Generic Film", "English Film")
	request("DELETE", "/api/rules?key="+url.QueryEscape(id), "", 200)
	if items := getReviews(); len(items) != 1 {
		t.Fatalf("review did not return after deleting rule: %+v", items)
	}
	sources := decodeVODFixture[struct{ Items []reviewSourceView }](t, request("GET", "/api/review/sources?id="+url.QueryEscape(id)+"&q=Viral", "", 200))
	if len(sources.Items) != 1 || sources.Items[0].Name != "Viral Prapancham" {
		t.Fatalf("unexpected filtered VOD sources: %+v", sources.Items)
	}
	job := decodeVODFixture[struct{ Job string }](t, request("POST", "/api/review/source",
		fmt.Sprintf(`{"Review":%q,"Source":%q,"Action":"keep"}`, id, sources.Items[0].ID), 202))
	waitAdminJob(t, app, job.Job)
	checkMovies("A Generic Film", "English Film", "Viral Prapancham")
	if remaining := getReviews(); len(remaining) != 1 || remaining[0].Count != 1 {
		t.Fatalf("individual Keep affected another title: %+v", remaining)
	}
	request("DELETE", "/api/rules?key="+url.QueryEscape(sources.Items[0].ID), "", 200)
	checkMovies("A Generic Film", "English Film")
	request("POST", "/api/rules", fmt.Sprintf(`{"ID":%q,"Decision":"keep"}`, id), 200)
	checkMovies("A Generic Film", "English Film", "Viral Prapancham", "(K)einen Ton sagen")

	legacy := vodReviewPrefix + providerGroupID(items[0].Provider, "Movies · Action")
	for _, test := range []struct {
		decision string
		movies   []string
	}{
		{"keep", []string{"A Generic Film", "English Film", "Viral Prapancham", "(K)einen Ton sagen"}},
		{"drop", []string{"A Generic Film", "English Film"}},
	} {
		if err := store.update(func(s *State) error {
			delete(s.Rules, id)
			s.Rules[legacy] = test.decision
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		s, _ := store.snapshot()
		app.vod.rebuild(s.Rules)
		checkMovies(test.movies...)
		if items := getReviews(); len(items) != 0 {
			t.Fatalf("legacy %s decision should resolve the review: %+v", test.decision, items)
		}
		request("POST", "/api/rules", fmt.Sprintf(`{"ID":%q,"Decision":"keep"}`, id), 404)
	}
	request("DELETE", "/api/rules?key="+url.QueryEscape(legacy), "", 200)
	if items := getReviews(); len(items) != 1 || items[0].ID != id {
		t.Fatalf("deleting the legacy rule should reopen only the category without a scoped rule: %+v", items)
	}
}

func TestVODSourceReviewDecisionSurvivesAddedReleaseYear(t *testing.T) {
	var dated atomic.Bool
	app, state, _ := vodPlaybackFixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("action") {
		case "get_vod_categories":
			_, _ = io.WriteString(w, `[{"category_id":1,"category_name":"Action"}]`)
		case "get_vod_streams":
			if dated.Load() {
				_, _ = io.WriteString(w, `[{"stream_id":1,"category_id":1,"name":"Viral Prapancham (2024)"}]`)
			} else {
				_, _ = io.WriteString(w, `[{"stream_id":1,"category_id":1,"name":"Viral Prapancham"}]`)
			}
		case "get_series_categories", "get_series":
			_, _ = io.WriteString(w, "[]")
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	})
	now := time.Now()
	p := state.Providers["p"]
	read := func() vodCandidate {
		t.Helper()
		items := fetchVODCatalog(context.Background(), newFetcher(), p, now, nil)
		if len(items) != 1 || items[0].review == "" {
			t.Fatalf("expected one title in language review: %+v", items)
		}
		return items[0]
	}
	original := read()
	legacy := "vod-source:" + providerGroupID("p", "1\x00"+original.titleKey)
	dated.Store(true)
	updated := read()
	if updated.year != 2024 || updated.titleKey == original.titleKey {
		t.Fatal("fixture did not add release-year metadata to the catalog identity")
	}
	v := app.vod
	v.providers["p"] = vodProvider{items: []vodCandidate{updated}, account: vodAccount(p)}
	legacyDated := "vod-source:" + providerGroupID("p", "1\x00"+updated.titleKey)
	for _, key := range []string{original.reviewSourceRule(), legacy, legacyDated} {
		for _, decision := range []string{"keep", "drop"} {
			state.Rules = map[string]string{key: decision}
			v.rebuild(state.Rules)
			if len(v.pendingReviews(state)) != 0 || (len(v.entries) != 0) != (decision == "keep") {
				t.Errorf("the saved %s was not applied after release-year metadata was added (rule %s)", decision, key)
			}
		}
	}
}

func TestVODReviewRemovalPreservesTMDBLink(t *testing.T) {
	const title = "movie:title:example:2024"
	const tmdb = "movie:tmdb:42"
	v := newVODLibrary()
	v.providers["p"] = vodProvider{items: []vodCandidate{
		{titleKey: title, tmdb: tmdb, review: "Movies · Drama", source: vodSource{provider: "p", id: "1"}},
	}}
	v.providers["q"] = vodProvider{items: []vodCandidate{
		{titleKey: title, source: vodSource{provider: "q", id: "2"}},
	}}
	v.rebuild(nil)
	var reviewID string
	for id := range v.reviews {
		reviewID = id
	}
	v.rebuild(map[string]string{reviewID: "keep"})
	link := vodID(tmdb)
	if e := v.entry(link); e.id != link || len(e.sources) != 2 {
		t.Fatalf("expected published TMDB link with both sources, got %+v", e)
	}
	v.rebuild(nil)
	e := v.entry(link)
	if e.id != vodID(title) || len(e.sources) != 1 || e.sources[0].provider != "q" {
		t.Fatalf("saved TMDB link should resolve to the surviving source only, got %+v", e)
	}
}
