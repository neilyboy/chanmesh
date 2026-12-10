package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestXtreamArchiveExportAndPlayback(t *testing.T) {
	start := time.Now().UTC().Add(-3 * time.Hour).Truncate(time.Minute)
	upstreamPath := "/timeshift/primary/fixture/30/" + start.Format(archiveTimeFormat) + "/17.ts"
	app, state, _ := vodPlaybackFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != upstreamPath {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "video/mp2t")
		fmt.Fprint(w, "archived programme")
	})
	state.Categories["news"] = &Category{Key: "news", Name: "News", Number: 8}
	state.Channels = []Channel{{ID: 28, Name: "News fixture", Categories: []string{"news"},
		Sources: []Source{{ID: "p:17", Provider: "p", ArchiveDays: 2}},
		Guide:   []Programme{{Start: start, Stop: start.Add(30 * time.Minute), Title: "archived programme"}}}}
	get := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		w := httptest.NewRecorder()
		app.handler().ServeHTTP(w, r)
		return w
	}
	if w := get("/player_api.php?username=tv&password=device-fixture&action=get_live_streams"); w.Code != 200 || !strings.Contains(w.Body.String(), `"tv_archive_duration":2`) {
		t.Fatalf("Xtream archive metadata: %d %s", w.Code, w.Body.String())
	}
	if w := get("/get.php?username=tv&password=device-fixture"); w.Code != 200 || !strings.Contains(w.Body.String(), `catchup-days="2"`) {
		t.Fatalf("M3U archive metadata: %d %s", w.Code, w.Body.String())
	}
	if w := get("/xmltv.php?username=tv&password=device-fixture"); w.Code != 200 || !strings.Contains(w.Body.String(), "archived programme") {
		t.Fatalf("guide history: %d %s", w.Code, w.Body.String())
	}
	path := "/timeshift/tv/device-fixture/30/" + start.Format(archiveTimeFormat) + "/28.ts"
	if w := get(path); w.Code != 200 || w.Body.String() != "archived programme" {
		t.Fatalf("archive playback: %d %s", w.Code, w.Body.String())
	}
	if w := get(strings.Replace(path, "device-fixture", "wrong", 1)); w.Code != 401 {
		t.Fatalf("archive requires credentials: %d", w.Code)
	}
}
