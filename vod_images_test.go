package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestVODArtworkUsesPrivateCachedRoute(t *testing.T) {
	app, s, _ := vodPlaybackFixture(t, func(http.ResponseWriter, *http.Request) {})
	const providerPoster = "https://private.invalid/user/key.png?token=upstream-token"
	const tmdb = "https://image.tmdb.org/t/p/w500/poster.jpg"
	v := app.vod
	item := vodCandidate{vodEntry: vodEntry{name: "Movie", poster: providerPoster, genre: "Comedy"}, titleKey: "movie", source: v.entries["42"].sources[0]}
	duplicate := item
	duplicate.poster = tmdb
	v.providers["p"] = vodProvider{items: []vodCandidate{item, duplicate}}
	v.rebuild(nil)
	if got := v.entries[vodID("movie")].poster; got != tmdb {
		t.Fatalf("public artwork preference: %s", got)
	}
	v.providers["p"] = vodProvider{items: []vodCandidate{item}}
	v.rebuild(nil)
	body := []byte("\x89PNG\r\n\x1a\nfixture")
	hits := 0
	v.images.client = &http.Client{Transport: guideRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		hits++
		if req.URL.String() != providerPoster || req.Header.Get("Authorization") != "" {
			t.Fatal("incorrect upstream artwork request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body))}, nil
	})}
	h := app.handler()
	get := func(target string) *httptest.ResponseRecorder {
		res := httptest.NewRecorder()
		h.ServeHTTP(res, httptest.NewRequest(http.MethodGet, target, nil))
		return res
	}
	res := get("/player_api.php?username=tv&password=device-fixture&action=get_vod_streams")
	if res.Code != 200 || strings.Contains(res.Body.String(), "private.invalid") || strings.Contains(res.Body.String(), "upstream-token") {
		t.Fatalf("catalog leaked upstream artwork: %s", res.Body)
	}
	items := decodeVODFixture[[]map[string]any](t, res.Body.Bytes())
	link, err := url.Parse(items[0]["stream_icon"].(string))
	if err != nil || !strings.HasPrefix(link.Path, "/img/") {
		t.Fatalf("invalid image link: %s", link)
	}
	if res := get(link.Path); res.Code != 401 || hits != 0 {
		t.Fatalf("unauthenticated proxy returned %d, upstream hits %d", res.Code, hits)
	}
	for i := 0; i < 2; i++ {
		res := get(link.RequestURI())
		if res.Code != 200 || !bytes.Equal(res.Body.Bytes(), body) || res.Header().Get("Content-Type") != "image/png" {
			t.Fatalf("bad proxy response: %d", res.Code)
		}
	}
	if hits != 1 {
		t.Fatalf("artwork was fetched %d times", hits)
	}
	s.DeviceVOD["tv"] = vodProfile{Hidden: []string{"movie-comedy"}}
	if res := get(link.RequestURI()); res.Code != 404 || hits != 1 {
		t.Errorf("hidden catalog artwork returned %d, upstream hits %d", res.Code, hits)
	}
	if !s.Providers["p"].Enabled {
		t.Fatal("fixture provider should be enabled")
	}
}

func TestVODArtworkFollowsSeriesProfile(t *testing.T) {
	app, s, _ := vodPlaybackFixture(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"episodes":{"1":[{"id":"7","episode_num":1,"info":{"movie_image":"https://private.invalid/still"}}]}}`)
	})
	e := app.vod.entries["42"]
	e.series, e.genre = true, "Drama"
	app.vod.entries[e.id] = e
	hits := 0
	app.vod.images.client = &http.Client{Transport: guideRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		hits++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("\x89PNG\r\n\x1a\nfixture"))}, nil
	})}
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		app.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	res := get("/player_api.php?username=tv&password=device-fixture&action=get_series_info&series_id=42")
	if res.Code != 200 {
		t.Fatalf("series info returned %d", res.Code)
	}
	series := decodeVODFixture[struct {
		Episodes map[string][]struct{ Info vodDescription }
	}](t, res.Body.Bytes())
	if len(series.Episodes["1"]) != 1 {
		t.Fatal("missing fixture episode")
	}
	link, err := url.Parse(series.Episodes["1"][0].Info.Image)
	if err != nil || !strings.HasPrefix(link.Path, "/img/") {
		t.Fatalf("invalid still link: %v", link)
	}
	s.DeviceVOD["tv"] = vodProfile{Hidden: []string{"series-drama"}}
	if res := get(link.RequestURI()); res.Code != 404 || hits != 0 {
		t.Errorf("hidden episode still returned %d, upstream hits %d", res.Code, hits)
	}
	delete(s.DeviceVOD, "tv")
	if res := get(link.RequestURI()); res.Code != 200 {
		t.Errorf("visible episode still returned %d", res.Code)
	}
}

func TestVODArtworkRejectsLocalDestinations(t *testing.T) {
	v := newVODImages()
	for _, host := range []string{"127.0.0.1", "[::1]", "169.254.169.254", "100.64.0.1"} {
		if got := v.fetch(context.Background(), "http://"+host+"/cover.jpg"); got.body != nil {
			t.Fatalf("accepted local artwork destination %s", host)
		}
	}
}
