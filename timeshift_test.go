package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestXtreamArchiveProgrammeListings(t *testing.T) {
	app, state, _ := vodPlaybackFixture(t, http.NotFound)
	now := time.Now().UTC()
	state.Categories["news"] = &Category{Key: "news", Name: "News", Number: 8}
	state.Channels = []Channel{{ID: 28, Categories: []string{"news"},
		Sources: []Source{{ID: "p:17", Provider: "p", ArchiveDays: 2}},
		Guide: []Programme{
			{Start: now.Add(-72 * time.Hour), Stop: now.Add(-71 * time.Hour), Title: "Too old"},
			{Start: now.Add(-25 * time.Hour), Stop: now.Add(-24 * time.Hour), Title: "Archived"},
			{Start: now.Add(-time.Hour), Stop: now.Add(time.Hour), Title: "Current"},
			{Start: now.Add(time.Hour), Stop: now.Add(2 * time.Hour), Title: "Future"},
		}}}
	for _, tc := range []struct {
		action string
		want   []int
	}{
		{"get_simple_data_table", []int{1, 0, 0}},
		{"get_short_epg", []int{0, 0}},
	} {
		t.Run(tc.action, func(t *testing.T) {
			w := httptest.NewRecorder()
			r := httptest.NewRequest("GET", "/player_api.php?username=tv&password=device-fixture&stream_id=28&action="+tc.action, nil)
			app.handler().ServeHTTP(w, r)
			var response struct {
				Listings []struct {
					HasArchive int `json:"has_archive"`
				} `json:"epg_listings"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || w.Code != 200 || len(response.Listings) != len(tc.want) {
				t.Fatalf("status=%d body=%s error=%v", w.Code, w.Body.String(), err)
			}
			for i, want := range tc.want {
				if response.Listings[i].HasArchive != want {
					t.Fatalf("listing %d: has_archive=%d, want %d", i, response.Listings[i].HasArchive, want)
				}
			}
		})
	}
}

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

func TestXtreamVirtualSourcesArchivePlayback(t *testing.T) {
	start := time.Now().UTC().Add(-3 * time.Hour).Truncate(time.Minute)
	upstreamPath := "/timeshift/primary/fixture/30/" + start.Format(archiveTimeFormat) + "/17.ts"
	for _, suffix := range []string{":event:abc123", ":idle"} {
		t.Run(suffix, func(t *testing.T) {
			app, state, _ := vodPlaybackFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != upstreamPath {
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Type", "video/mp2t")
				fmt.Fprint(w, "archived programme")
			})
			state.Categories["sports"] = &Category{Key: "sports", Name: "Sports", Number: 8}
			state.Channels = []Channel{{ID: 28, Categories: []string{"sports"},
				Sources: []Source{{ID: "p:17" + suffix, Provider: "p", ArchiveDays: 2}}}}
			w := httptest.NewRecorder()
			r := httptest.NewRequest("GET", "/timeshift/tv/device-fixture/30/"+start.Format(archiveTimeFormat)+"/28.ts", nil)
			app.handler().ServeHTTP(w, r)
			if w.Code != 200 || w.Body.String() != "archived programme" {
				t.Fatalf("archive playback through %s: %d %s", suffix, w.Code, w.Body.String())
			}
		})
	}
}
