package main

import (
	"context"
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"testing"
)

func vodPlaybackFixture(t *testing.T, serve http.HandlerFunc) (*App, *State, *StreamEngine) {
	t.Helper()
	upstream := httptest.NewServer(serve)
	t.Cleanup(upstream.Close)
	s := newState()
	s.Devices["tv"] = sha256.Sum256([]byte("device-fixture"))
	s.Providers["p"] = &Provider{ID: "p", Kind: "xtream", Enabled: true, URL: upstream.URL, Priority: 10, Username: "primary", Password: "fixture"}
	engine := newStreamEngine(context.Background(), func() *State { return s })
	v := newVODLibrary()
	v.entries["42"] = vodEntry{id: "42", genre: "Action", sources: []vodSource{{"p", "42", "mp4", vodAccount(s.Providers["p"])}}}
	return &App{store: &Store{state: s}, tuner: engine, vod: v}, s, engine
}

func TestVODAllowsOnlyMediaResponses(t *testing.T) {
	for _, tc := range []struct {
		contentType string
		want        int
	}{
		{"text/html", 503}, {"image/svg+xml", 503}, {"application/xml", 503}, {"application/javascript", 503},
		{"video/mp4", 200}, {"audio/aac", 200}, {"application/octet-stream", 200},
	} {
		t.Run(tc.contentType, func(t *testing.T) {
			app, _, _ := vodPlaybackFixture(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tc.contentType)
				_, _ = w.Write([]byte("fixture"))
			})
			res := vodFixtureRequest(app, "")
			if res.Code != tc.want || res.Header().Get("X-Content-Type-Options") != "nosniff" || res.Header().Get("Content-Security-Policy") != "sandbox" {
				t.Fatalf("status=%d, headers=%v; want %d with sandbox and nosniff", res.Code, res.Header(), tc.want)
			}
		})
	}
}

func vodFixtureRequest(app *App, byteRange string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", "/movie/tv/device-fixture/42.mp4", nil)
	if byteRange != "" {
		r.Header.Set("Range", byteRange)
	}
	w := httptest.NewRecorder()
	app.handler().ServeHTTP(w, r)
	return w
}
