package main

import (
	"net/http"
	"testing"
)

func TestVODRangeStaysOnChosenSource(t *testing.T) {
	app, s, engine := vodPlaybackFixture(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		if r.Header.Get("Range") != "" {
			w.Header().Set("Content-Range", "bytes 1-2/3")
			w.WriteHeader(206)
		}
		_, _ = w.Write([]byte(r.URL.Path))
	})
	p := s.Providers["p"]
	s.Providers["q"] = &Provider{ID: "q", Kind: "xtream", Enabled: true, URL: p.URL, Username: "backup", Password: "fixture"}
	e := app.vod.entries["42"]
	e.sources = append(e.sources, vodSource{"q", "43", "mp4", vodAccount(s.Providers["q"])})
	app.vod.entries["42"] = e
	if got := vodFixtureRequest(app, ""); got.Code != 200 || got.Body.String() != "/movie/primary/fixture/42.mp4" {
		t.Fatalf("initial play: %d %s", got.Code, got.Body)
	}
	engine.mu.Lock()
	engine.reserveProvider(p)
	engine.mu.Unlock()
	if got := vodFixtureRequest(app, "bytes=1-"); got.Code != 503 {
		t.Fatalf("busy pinned source should not switch: %d %s", got.Code, got.Body)
	}
	engine.mu.Lock()
	engine.releaseProvider(p.ID)
	engine.mu.Unlock()
	if got := vodFixtureRequest(app, "bytes=1-"); got.Code != 206 || got.Body.String() != "/movie/primary/fixture/42.mp4" {
		t.Fatalf("seek should resume primary: %d %s", got.Code, got.Body)
	}
}
