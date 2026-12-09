package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestVODCatalogRefreshAndDeduplication(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	var requests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		q := r.URL.Query()
		if r.URL.Path != "/player_api.php" || q.Get("password") != "fixture-pass" {
			t.Error("expected credentialed metadata only")
			http.NotFound(w, r)
			return
		}
		switch q.Get("action") {
		case "get_vod_categories":
			fmt.Fprint(w, `[{"category_id":"5","category_name":"UK | Action"},{"category_id":"9","category_name":"Spanish Movies"}]`)
		case "get_series_categories":
			fmt.Fprint(w, `[{"category_id":"5","category_name":"USA | Drama"}]`)
		case "get_vod_streams":
			if q.Get("username") == "a" {
				fmt.Fprint(w, `[{"stream_id":1,"name":"UK | Flight (2025)","category_id":5,"tmdb_id":100},{"stream_id":2,"name":"Moon (2024)","category_id":5},{"stream_id":3,"name":"Foreign (2024)","category_id":9},{"stream_id":4,"name":"FR: Foreign (2025)","category_id":5},{"stream_id":5,"name":"Hidden (2025)","is_adult":true}]`)
			} else {
				fmt.Fprint(w, `[{"stream_id":30,"name":"Flight (2025)","category_id":5},{"stream_id":31,"name":"Alternate title","tmdb":100,"category_id":5},{"stream_id":32,"name":"MOON","year":2024,"category_id":5},{"stream_id":33,"name":"Moon","year":2025,"category_id":5},{"stream_id":34,"name":"Untranslated","language":"fr","category_id":5}]`)
			}
		case "get_series":
			fmt.Fprint(w, `[{"series_id":89,"name":"The Series (2024)","category_id":5,"tmdb_id":100}]`)
		default:
			t.Error("unexpected bulk detail or playback request")
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	s := newState()
	for _, id := range []string{"a", "b"} {
		s.Providers[id] = &Provider{ID: id, Kind: "xtream", Enabled: true, URL: upstream.URL, Username: id, Password: "fixture-pass"}
	}
	v := newVODLibrary()
	store := &Store{state: s}
	f := newFetcher()
	v.refresh(context.Background(), store, f, now)
	v.refresh(context.Background(), store, f, now.Add(5*time.Hour))
	if got := requests.Load(); got != 8 {
		t.Fatalf("got %d upstream calls, want 8 list requests", got)
	}
	if len(v.entries) != 4 {
		t.Fatalf("expected three movies and one series, got %d entries", len(v.entries))
	}
	flight := v.entries[vodID("movie:tmdb:100")]
	moon := v.entries[vodID("movie:title:moon:2024")]
	series := v.entries[vodID("series:tmdb:100")]
	if flight.name != "Flight" || flight.genre != "Action" || len(flight.sources) != 3 ||
		len(moon.sources) != 2 || series.genre != "Drama" || len(series.sources) != 2 {
		t.Fatalf("unexpected merge: %s/%s (%d), moon (%d), series %s (%d)", flight.name, flight.genre, len(flight.sources), len(moon.sources), series.genre, len(series.sources))
	}
	for _, p := range v.providers {
		if delay := p.due.Sub(now); delay < 6*time.Hour || delay > 12*time.Hour {
			t.Fatalf("refresh delay outside 6–12 hours: %s", delay)
		}
	}
}

func decodeVODFixture[T any](t *testing.T, body []byte) T {
	t.Helper()
	var result T
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatal(err)
	}
	return result
}
