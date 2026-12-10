package main

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestVODCatalogStreamsGzipAndKeepsLastGoodList(t *testing.T) {
	var malformed atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("action") {
		case "get_vod_categories", "get_series_categories":
			fmt.Fprint(w, `[{"category_id":5,"category_name":"UK | Action"}]`)
		case "get_series":
			fmt.Fprint(w, `[]`)
		case "get_vod_streams":
			if r.Header.Get("If-None-Match") != "" {
				t.Error("bulk catalog should not depend on retained HTTP bodies")
			}
			w.Header().Set("ETag", `"catalog"`)
			z := gzip.NewWriter(w)
			defer z.Close()
			if malformed.Load() {
				fmt.Fprint(z, `[{"stream_id":2,"name":"Incomplete title","category_id":5}`)
			} else {
				fmt.Fprint(z, `[{"stream_id":1,"name":"Saved title","category_id":5}]`)
			}
		}
	}))
	defer upstream.Close()
	provider := &Provider{ID: "fixture", URL: upstream.URL}
	fetcher := newFetcher()
	var items []vodCandidate
	for _, truncate := range []bool{false, true} {
		malformed.Store(truncate)
		items = fetchVODCatalog(context.Background(), fetcher, provider, time.Now(), items)
		if len(items) != 1 || items[0].name != "Saved title" || fetcher.size != 0 {
			t.Fatalf("malformed=%t: got %d items, retained %d raw bytes", truncate, len(items), fetcher.size)
		}
	}
}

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
				fmt.Fprint(w, `[{"stream_id":1,"name":"UK | Flight (2025)","category_id":5,"tmdb_id":100,"stream_icon":"https://private.invalid/credential"},{"stream_id":2,"name":"Moon (2024)","category_id":5,"stream_icon":"https://image.tmdb.org/t/p/w500/poster.jpg"},{"stream_id":3,"name":"Foreign (2024)","category_id":9},{"stream_id":4,"name":"FR: Foreign (2025)","category_id":5},{"stream_id":5,"name":"Hidden (2025)","is_adult":true}]`)
			} else {
				fmt.Fprint(w, `[{"stream_id":30,"name":"Flight (2025)","category_id":5},{"stream_id":31,"name":"Alternate title","tmdb":100,"category_id":5},{"stream_id":32,"name":"MOON [FHD] (2024) [Multi-sub]","category_id":5},{"stream_id":33,"name":"Moon","year":2025,"category_id":5},{"stream_id":34,"name":"Untranslated","language":"fr","category_id":5}]`)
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
	if prior := v.entry(vodID("movie:provider:b:32")); prior.id != moon.id {
		t.Fatal("quality-tag deduplication broke the previously published provider-based ID")
	}
	series := v.entries[vodID("series:tmdb:100")]
	if flight.name != "Flight" || flight.genre != "Action" || len(flight.sources) != 3 ||
		len(moon.sources) != 2 || series.genre != "Drama" || len(series.sources) != 2 {
		t.Fatalf("unexpected merge: %s/%s (%d), moon (%d), series %s (%d)", flight.name, flight.genre, len(flight.sources), len(moon.sources), series.genre, len(series.sources))
	}
	if flight.poster != "https://private.invalid/credential" || moon.poster != "https://image.tmdb.org/t/p/w500/poster.jpg" {
		t.Fatal("provider and public TMDB poster URLs should both be retained internally")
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

func TestVODCatalogOrdering(t *testing.T) {
	app, _, _ := vodPlaybackFixture(t, func(http.ResponseWriter, *http.Request) {})
	sources := app.vod.entries["42"].sources
	year := time.Now().Year()
	for i, e := range []vodEntry{
		{name: "#Cult", added: 10, year: year},
		{name: "(Zebra)", added: 20, year: year},
		{name: "apple", added: 20, year: year - 1},
	} {
		e.id = fmt.Sprint(i + 42)
		e.genre, e.sources = "Comedy", sources
		app.vod.entries[e.id] = e
	}
	for category, want := range map[string][]string{
		"movie-new-releases": {"(Zebra)", "apple", "#Cult"},
		"movie-comedy":       {"apple", "#Cult", "(Zebra)"},
	} {
		w := httptest.NewRecorder()
		app.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet,
			"/player_api.php?username=tv&password=device-fixture&action=get_vod_streams&category_id="+category, nil))
		rows := decodeVODFixture[[]struct{ Name string }](t, w.Body.Bytes())
		if w.Code != 200 || len(rows) != len(want) {
			t.Fatalf("%s: bad catalog response: %d %s", category, w.Code, w.Body)
		}
		for i, name := range want {
			if rows[i].Name != name {
				t.Fatalf("%s: got %v, want %v", category, rows, want)
			}
		}
	}
}

func TestDeviceVODAPIAndPlayback(t *testing.T) {
	var primary, backup atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/player_api.php" {
			switch r.URL.Query().Get("action") {
			case "get_series_info":
				fmt.Fprint(w, `{"info":{"name":"Fixture","plot":"A show","cover":"https://private.invalid/token"},"episodes":{"1":[{"id":"93","season":1,"episode_num":2,"title":"Second","container_extension":"mp4","info":{"movie_image":"https://private.invalid/still?token=upstream-token"},"direct_source":"https://private.invalid/token"}]}}`)
			case "get_vod_info":
				if r.URL.Query().Get("vod_id") == "41" {
					fmt.Fprint(w, `{"info":{"movie_image":"https://private.invalid/poster"}}`)
				} else {
					fmt.Fprint(w, `{"info":{"plot":"A film","rating":"8.0","duration":"1:30:00","direct_source":"https://private.invalid/token"}}`)
				}
			default:
				http.NotFound(w, r)
			}
			return
		}
		switch r.URL.Path {
		case "/movie/first/upstream-token/41.mp4":
			primary.Add(1)
			http.Redirect(w, r, "/not-a-file/upstream-token", http.StatusFound)
		case "/movie/second/upstream-token/82.mp4", "/series/second/upstream-token/93.mp4":
			backup.Add(1)
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Content-Length", "3")
			if r.Header.Get("Range") == "bytes=2-4" {
				w.Header().Set("Content-Range", "bytes 2-4/6")
				w.WriteHeader(http.StatusPartialContent)
			}
			fmt.Fprint(w, "vid")
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	const password = "device-fixture"
	const admin = "admin-fixture"
	if err := store.update(func(s *State) error {
		s.Devices["tv"] = sha256.Sum256([]byte(password))
		s.Providers["p"] = &Provider{ID: "p", Kind: "xtream", Enabled: true, URL: upstream.URL, Username: "first", Password: "upstream-token", Priority: 20, AccountMax: 1}
		s.Providers["q"] = &Provider{ID: "q", Kind: "xtream", Enabled: true, URL: upstream.URL, Username: "second", Password: "upstream-token", AccountMax: 1}
		s.Categories["live"] = &Category{Key: "live", Name: "Live"}
		s.Channels = []Channel{{ID: 1, Categories: []string{"live"}, Sources: []Source{{ID: "live", Provider: "p", URL: upstream.URL}}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	state := func() *State { s, _ := store.snapshot(); return s }
	engine := newStreamEngine(context.Background(), state)
	v := newVODLibrary()
	src := func(provider, id string) vodSource {
		return vodSource{provider, id, "mp4", vodAccount(state().Providers[provider])}
	}
	v.entries["42"] = vodEntry{id: "42", name: "Film", genre: "Action", year: time.Now().Year(), sources: []vodSource{src("p", "41"), src("q", "82")}}
	v.entries["63"] = vodEntry{id: "63", name: "Series", genre: "Drama", series: true, sources: []vodSource{src("q", "72")}}
	handler := (&App{store: store, tuner: engine, vod: v, admin: sha256.Sum256([]byte(admin))}).handler()
	request := func(method, path, body, bytes string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if method == http.MethodPut {
			req.SetBasicAuth("admin", admin)
			req.Header.Set("Content-Type", "application/json")
		}
		if bytes != "" {
			req.Header.Set("Range", bytes)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != status || strings.Contains(w.Body.String(), "upstream-token") || strings.Contains(w.Body.String(), "private.invalid") || w.Header().Get("Location") != "" {
			t.Fatalf("unexpected VOD response: HTTP %d (%s)", w.Code, w.Body)
		}
		return w
	}
	const api = "/player_api.php?username=tv&password=" + password + "&action="
	request("GET", "/player_api.php?action=get_vod_streams", "", "", 401)
	request("GET", "/movie/tv/wrong/42.mp4", "", "", 401)
	cats := decodeVODFixture[[]map[string]any](t, request("GET", api+"get_vod_categories", "", "", 200).Body.Bytes())
	if len(cats) != 2 || cats[0]["category_name"] != vodNew || cats[1]["category_name"] != "Action" {
		t.Fatalf("unexpected movie categories: %v", cats)
	}
	films := decodeVODFixture[[]map[string]any](t, request("GET", api+"get_vod_streams&category_id="+cats[1]["category_id"].(string), "", "", 200).Body.Bytes())
	if len(films) != 1 || films[0]["stream_id"] != "42" || films[0]["container_extension"] != "mp4" {
		t.Fatalf("unexpected movie list: %v", films)
	}
	detail := decodeVODFixture[struct{ Info vodDescription }](t, request("GET", api+"get_vod_info&vod_id=42", "", "", 200).Body.Bytes())
	if got := detail.Info; got.Plot != "A film" || got.Rating != "8.0" || got.Duration != "1:30:00" || !strings.Contains(got.Image, "/img/") {
		t.Fatalf("expected preferred poster with backup metadata, got %+v", got)
	}
	request("GET", api+"get_series_categories", "", "", 200)
	request("GET", api+"get_series", "", "", 200)
	series := decodeVODFixture[struct {
		Episodes map[string][]struct{ ID string }
	}](t, request("GET", api+"get_series_info&series_id=63", "", "", 200).Body.Bytes())
	episodes := series.Episodes["1"]
	if len(episodes) != 1 || episodes[0].ID != "63-1-2" {
		t.Fatalf("unexpected episodes: %v", episodes)
	}
	w := request("GET", "/series/tv/"+password+"/"+episodes[0].ID+".mp4", "", "bytes=2-4", 206)
	if w.Body.String() != "vid" || w.Header().Get("Content-Range") != "bytes 2-4/6" {
		t.Fatal("series byte-range playback failed")
	}
	const movie = "/movie/tv/" + password + "/42.mp4"
	request("GET", movie, "", "", 200)
	if primary.Load() != 1 || backup.Load() != 2 {
		t.Fatal("expected movie failover")
	}
	channel := state().Channels[0]
	if _, ok := engine.reserve(channel, nil); !ok {
		t.Fatal("live reservation failed")
	}
	request("GET", movie, "", "", 200)
	if primary.Load() != 1 || backup.Load() != 3 || engine.deviceCount("tv") != 0 {
		t.Fatal("VOD did not honor the live connection budget or leaked a reservation")
	}
	request("PUT", "/api/devices/tv/vod", `{"Hidden":["movie-action","series-drama"]}`, "", 200)
	request("GET", movie, "", "", 404)
	request("GET", api+"get_vod_info&vod_id=42", "", "", 404)
	request("GET", api+"get_series_info&series_id=63", "", "", 404)
}
