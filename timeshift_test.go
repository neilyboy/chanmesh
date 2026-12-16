package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestXMLTVMultiDayArchiveHistory(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)
	app, state, _ := vodPlaybackFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/player_api.php" && r.URL.Query().Get("action") == "" {
			fmt.Fprint(w, `{"user_info":{"auth":1,"status":"Active"}}`)
			return
		}
		switch r.URL.Query().Get("action") {
		case "get_live_categories":
			fmt.Fprint(w, `[{"category_id":"1","category_name":"US News"}]`)
		case "get_live_streams":
			fmt.Fprint(w, `[{"stream_id":17,"name":"US: Archive News","category_id":"1","epg_channel_id":"archive","tv_archive":1,"tv_archive_duration":2},{"stream_id":18,"name":"US: Other News","category_id":"1","epg_channel_id":"other"}]`)
		default:
			fmt.Fprint(w, "<tv>")
			for _, row := range []struct {
				id, title string
				age       time.Duration
			}{
				{"archive", "ArchiveTooOld", 60 * time.Hour},
				{"archive", "ArchiveYesterday", 25 * time.Hour},
				{"other", "NoneYesterday", 25 * time.Hour},
				{"other", "NoneRecent", time.Hour},
				{"other", "NoneCurrent", 0},
			} {
				start := now.Add(-row.age)
				fmt.Fprintf(w, `<programme channel="%s" start="%s" stop="%s"><title>%s</title></programme>`,
					row.id, start.Format("20060102150405 -0700"), start.Add(30*time.Minute).Format("20060102150405 -0700"), row.title)
			}
			fmt.Fprint(w, "</tv>")
		}
	})
	p := state.Providers["p"]
	if err := newFetcher().ingest(context.Background(), p, now); err != nil || p.GuideError != "" {
		t.Fatalf("ingest: %v, guide: %q", err, p.GuideError)
	}
	rebuild(state, now)
	w := httptest.NewRecorder()
	app.handler().ServeHTTP(w, httptest.NewRequest("GET", "/xmltv.php?username=tv&password=device-fixture", nil))
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "ArchiveYesterday") || !strings.Contains(body, "NoneRecent") ||
		strings.Contains(body, "ArchiveTooOld") || strings.Contains(body, "NoneYesterday") {
		t.Fatalf("XMLTV history: %d %s; archive guide after ingest: %v", w.Code, body, p.Guide["archive"])
	}
}

func TestMergedChannelExportsArchiveHistoryAndBestUpcomingGuide(t *testing.T) {
	app, state, _ := vodPlaybackFixture(t, http.NotFound)
	now := time.Now().UTC()
	archived := Programme{Start: now.Add(-25 * time.Hour), Stop: now.Add(-24 * time.Hour), Title: "FromArchive"}
	current := Programme{Start: now.Add(-time.Hour), Stop: now.Add(time.Hour), Title: "Now"}
	state.Providers["p"].Streams = []Source{{ID: "p:17", Provider: "p", Group: "US News", Name: "US: Archive News", TVG: "archive", ArchiveDays: 2}}
	state.Providers["p"].Guide = map[string][]Programme{"archive": {archived, current}}
	state.Providers["backup"] = &Provider{ID: "backup", Enabled: true, Kind: "xtream",
		Streams: []Source{{ID: "backup:18", Provider: "backup", Group: "US News", Name: "US: Archive News HD", TVG: "upcoming"}},
		Guide:   map[string][]Programme{"upcoming": {current, {Start: now.Add(time.Hour), Stop: now.Add(2 * time.Hour), Title: "FromBestUpcoming"}}}}
	state.Forced["p:17"], state.Forced["backup:18"] = 42, 42
	rebuild(state, now)
	ch := findChannel(state, 42)
	if ch == nil || len(ch.Sources) != 2 {
		t.Fatalf("expected a merged channel: %+v", ch)
	}
	for _, tc := range []struct{ path, past, upcoming string }{
		{"/xmltv.php?username=tv&password=device-fixture", "FromArchive", "FromBestUpcoming"},
		{"/player_api.php?username=tv&password=device-fixture&action=get_simple_data_table&stream_id=42",
			base64.StdEncoding.EncodeToString([]byte("FromArchive")), base64.StdEncoding.EncodeToString([]byte("FromBestUpcoming"))},
	} {
		w := httptest.NewRecorder()
		app.handler().ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		body := w.Body.String()
		past, upcoming := strings.Index(body, tc.past), strings.Index(body, tc.upcoming)
		if w.Code != 200 || past < 0 || upcoming <= past {
			t.Errorf("could not find archive and upcoming shows in order: %d %s", w.Code, body)
		}
	}
}

func TestMergedArchivePlaybackUsesGuideSource(t *testing.T) {
	start := time.Now().UTC().Add(-25 * time.Hour).Truncate(time.Minute)
	prefix := "/timeshift/primary/fixture/30/" + start.Format(archiveTimeFormat)
	for _, tc := range []struct {
		name         string
		backupStatus int
		wantStatus   int
		withoutGuide bool
	}{
		{"correct archive", 200, 200, false},
		{"correct archive unavailable", 404, 503, false},
		{"archive feed has no guide", 200, 200, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, state, _ := vodPlaybackFixture(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "video/mp2t")
				switch r.URL.Path {
				case prefix + "/17.ts":
					fmt.Fprint(w, "wrong show")
				case prefix + "/18.ts":
					w.WriteHeader(tc.backupStatus)
					fmt.Fprint(w, "requested show")
				default:
					http.NotFound(w, r)
				}
			})
			primary := state.Providers["p"]
			primary.Streams = []Source{{ID: "p:17", Provider: "p", Group: "US News", Name: "US: Archive News", TVG: "primary", ArchiveDays: 2}}
			primary.Guide = map[string][]Programme{"primary": {
				{Start: start.Add(-15 * time.Minute), Stop: start.Add(time.Hour), Title: "Wrong show"},
				{Start: time.Now(), Stop: time.Now().Add(time.Hour), Title: "Current"},
			}}
			state.Providers["backup"] = &Provider{ID: "backup", Enabled: true, Kind: "xtream", URL: primary.URL, Username: primary.Username, Password: primary.Password,
				Streams: []Source{{ID: "backup:18", Provider: "backup", Group: "US News", Name: "US: Archive News HD", TVG: "backup", ArchiveDays: 2}},
				Guide:   map[string][]Programme{"backup": {{Start: start, Stop: start.Add(30 * time.Minute), Title: "Requested show"}}}}
			if tc.withoutGuide {
				primary.Streams[0].ArchiveDays = 0
				primary.Guide["primary"][0] = state.Providers["backup"].Guide["backup"][0]
				state.Providers["backup"].Guide = nil
			}
			state.Forced["p:17"], state.Forced["backup:18"] = 42, 42
			rebuild(state, time.Now())
			ch := findChannel(state, 42)
			if ch == nil || len(ch.Sources) != 2 || ch.Sources[0].ID != "p:17" {
				t.Fatalf("expected merged channel with p:17 first: %+v", ch)
			}
			w := httptest.NewRecorder()
			r := httptest.NewRequest("GET", "/timeshift/tv/device-fixture/30/"+start.Format(archiveTimeFormat)+"/42.ts", nil)
			app.handler().ServeHTTP(w, r)
			if w.Code != tc.wantStatus || w.Code == 200 && w.Body.String() != "requested show" {
				t.Fatalf("archive playback: %d %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestMergedArchiveGuideDeduplicatesShiftedListings(t *testing.T) {
	for _, tc := range []struct {
		name               string
		primaryArchiveDays int
	}{
		{"only backup has archive", 0},
		{"primary recording unavailable", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testShiftedArchiveGuide(t, tc.primaryArchiveDays)
		})
	}
}

func testShiftedArchiveGuide(t *testing.T, primaryArchiveDays int) {
	t.Helper()
	start := time.Now().UTC().Truncate(time.Minute).Add(-25 * time.Hour)
	repeat := start.Add(2 * time.Hour)
	app, state, _ := vodPlaybackFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/timeshift/primary/fixture/30/"+start.Add(2*time.Minute).Format(archiveTimeFormat)+"/18.ts" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "video/mp2t")
		fmt.Fprint(w, "recording")
	})
	primary := state.Providers["p"]
	primary.Streams = []Source{{ID: "p:17", Provider: "p", Group: "US News", Name: "US: Archive News", TVG: "primary", ArchiveDays: primaryArchiveDays}}
	primary.Guide = map[string][]Programme{"primary": {
		{Start: start, Stop: start.Add(30 * time.Minute), Title: "Example Show"},
		{Start: time.Now(), Stop: time.Now().Add(time.Hour), Title: "Current"},
	}}
	state.Providers["backup"] = &Provider{ID: "backup", Enabled: true, Kind: "xtream", URL: primary.URL, Username: primary.Username, Password: primary.Password,
		Streams: []Source{{ID: "backup:18", Provider: "backup", Group: "US News", Name: "US: Archive News HD", TVG: "backup", ArchiveDays: 2}},
		Guide: map[string][]Programme{"backup": {
			{Start: start.Add(2 * time.Minute), Stop: start.Add(32 * time.Minute), Title: "Example Show"},
			{Start: repeat, Stop: repeat.Add(30 * time.Minute), Title: "Example Show"},
		}}}
	state.Forced["p:17"], state.Forced["backup:18"] = 42, 42
	rebuild(state, time.Now())
	ch := findChannel(state, 42)
	listingStart := start
	if primaryArchiveDays == 0 {
		listingStart = start.Add(2 * time.Minute)
	}
	if ch == nil || len(ch.Guide) != 3 || !ch.Guide[0].Start.Equal(listingStart) || !ch.Guide[1].Start.Equal(repeat) {
		t.Fatalf("want one playable archive listing, the later repeat and current show: %+v", ch)
	}
	w := httptest.NewRecorder()
	app.handler().ServeHTTP(w, httptest.NewRequest("GET", "/timeshift/tv/device-fixture/30/"+ch.Guide[0].Start.Format(archiveTimeFormat)+"/42.ts", nil))
	if w.Code != 200 || w.Body.String() != "recording" {
		t.Fatalf("merged archive playback: %d %s", w.Code, w.Body.String())
	}
}

func TestXtreamArchiveProgrammeListings(t *testing.T) {
	app, state, _ := vodPlaybackFixture(t, http.NotFound)
	now := time.Now().UTC()
	state.Categories["news"] = &Category{Key: "news", Name: "News", Number: 8}
	state.Channels = []Channel{{ID: 28, Categories: []string{"news"},
		Sources: []Source{{ID: "p:17", Provider: "p", ArchiveDays: 2}},
		Guide: []Programme{
			{Start: now.Add(-72 * time.Hour), Stop: now.Add(-71 * time.Hour), Title: "Too old"},
			{Start: now.Add(-36 * time.Hour), Stop: now.Add(-35 * time.Hour), Title: "Older archive"},
			{Start: now.Add(-25 * time.Hour), Stop: now.Add(-24 * time.Hour), Title: "Archived"},
			{Start: now.Add(-time.Hour), Stop: now.Add(time.Hour), Title: "Current"},
			{Start: now.Add(time.Hour), Stop: now.Add(2 * time.Hour), Title: "Future"},
		}}}
	for _, tc := range []struct {
		action string
		limit  string
		want   []string
	}{
		{"get_simple_data_table", "", []string{"Older archive", "Archived", "Current", "Future"}},
		{"get_short_epg", "", []string{"Current", "Future"}},
		{"get_simple_data_table", "&limit=2", []string{"Current", "Future"}},
		{"get_simple_data_table", "&limit=3", []string{"Archived", "Current", "Future"}},
	} {
		t.Run(tc.action, func(t *testing.T) {
			w := httptest.NewRecorder()
			r := httptest.NewRequest("GET", "/player_api.php?username=tv&password=device-fixture&stream_id=28&action="+tc.action+tc.limit, nil)
			app.handler().ServeHTTP(w, r)
			var response struct {
				Listings []struct {
					Title      string `json:"title"`
					HasArchive int    `json:"has_archive"`
				} `json:"epg_listings"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || w.Code != 200 || len(response.Listings) != len(tc.want) {
				t.Fatalf("status=%d body=%s error=%v", w.Code, w.Body.String(), err)
			}
			for i, want := range tc.want {
				row := response.Listings[i]
				archive := 0
				if want == "Archived" || want == "Older archive" {
					archive = 1
				}
				if row.Title != base64.StdEncoding.EncodeToString([]byte(want)) || row.HasArchive != archive {
					t.Fatalf("listing %d: %+v, want %q with has_archive=%d", i, row, want, archive)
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
