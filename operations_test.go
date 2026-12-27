package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGuideCorroborationAndVeto(t *testing.T) {
	now := time.Now()
	s := newState()
	for _, id := range []string{"a", "b", "c"} {
		p := &Provider{ID: id, Enabled: true, Guide: map[string][]Programme{}, Streams: []Source{{ID: id + ":1", Provider: id, TVG: "shared", Name: "Northstar", Group: "UK | Entertainment"}}}
		s.Providers[id] = p
		if id == "a" {
			continue
		} // no guide must not bridge divergent schedules
		for i, title := range []string{"Early Light", "News Today", "Lunch Hour", "Mountain Life", "Final Call"} {
			at := now.Add(time.Duration(i) * time.Hour)
			if id == "c" {
				title = "Different " + title
				at = at.Add(4 * time.Minute)
			}
			p.Guide["shared"] = append(p.Guide["shared"], Programme{Title: title, Start: at, Stop: at.Add(time.Hour), Language: "en"})
		}
	}
	a, b := s.Providers["b"].Guide["shared"], s.Providers["c"].Guide["shared"]
	if compareGuides(a, b[:3], now).conflict() || !compareGuides(a, b, now).conflict() {
		t.Fatal("bad schedule threshold")
	}
	rebuild(s, now)
	if len(s.Channels) != 2 || len(s.GuideConflicts) != 1 {
		t.Fatalf("expected two stations and one blocked match: %d %+v", len(s.Channels), s.GuideConflicts)
	}
	for i := range b {
		b[i].Title = a[i].Title
	}
	if c := compareGuides(a, b, now); c.Same != 5 {
		t.Fatalf("four-minute offset: %+v", c)
	}
	rebuild(s, now)
	if len(s.Channels) != 1 || len(s.GuideConflicts) != 0 {
		t.Fatal("aligned stations should rejoin")
	}
}

func TestOperationsRoutingAndTraffic(t *testing.T) {
	s := newState()
	s.Categories["tv"] = &Category{Key: "tv"}
	ch := Channel{ID: 1, Name: "Fixture", Categories: []string{"tv"}}
	for _, id := range []string{"a", "b"} {
		s.Providers[id] = &Provider{ID: id, Enabled: true, MaxConnections: 4}
		ch.Sources = append(ch.Sources, Source{ID: id, Provider: id, URL: "http://example.test/private-token"})
	}
	s.Providers["a"].AccountMax = 2
	s.Providers["a"].Priority = 99
	s.Channels = []Channel{ch}
	e := newStreamEngine(context.Background(), func() *State { return s })
	e.inUse["a"], e.inUse["b"] = 1, 1
	s.LiveRouting = "balanced"
	if got, ok := e.reserve(ch, nil); !ok || got.ID != "b" {
		t.Fatalf("expected lower utilization: %v", got)
	}
	s.LiveRouting = "priority"
	if got, ok := e.reserve(ch, nil); !ok || got.ID != "a" {
		t.Fatal("priority not honored")
	}
	s.Providers["b"].Draining = true
	if _, ok := e.reserve(ch, nil); ok {
		t.Fatal("exceeded cap or used draining provider")
	}
	if providerImpact(s, "a").Unique != 1 {
		t.Fatal("drain is not a backup")
	}
	now := time.Now()
	e.sessions[1] = &broadcast{ctx: context.Background(), channel: ch, providerID: "a", devices: map[string]int{"first": 1}}
	e.hlsDevices[deviceHLSLease{device: "second", key: hlsKey{channel: 1}}] = now.Add(time.Minute)
	e.hlsDevices[deviceHLSLease{device: "expired", key: hlsKey{channel: 1}}] = now.Add(-time.Minute)
	v := operations(s, e, now)
	raw, _ := json.Marshal(v)
	if v.Feeds != 1 || v.Clients != 2 || v.Shared != 1 || strings.Contains(string(raw), "private-token") {
		t.Fatal(string(raw))
	}
}

func opsRequest(t *testing.T, a *App, path string, body any, status int) {
	t.Helper()
	payload, _ := json.Marshal(body)
	r := httptest.NewRequest("POST", path, strings.NewReader(string(payload)))
	w := httptest.NewRecorder()
	a.api(w, r)
	if w.Code != status {
		t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
	}
}

func TestDiscoveryRoutingAndNewContent(t *testing.T) {
	dir := t.TempDir()
	db, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := &App{store: db}
	if err = db.update(func(s *State) error {
		s.Categories["tidy"] = &Category{Key: "tidy", Name: "Essentials", Number: 50}
		s.Providers["one"] = &Provider{ID: "one", Enabled: true, Streams: []Source{{ID: "one:1", Provider: "one", Name: "Northstar", Group: "UK | Entertainment"}, {ID: "one:2", Provider: "one", Name: "Filtered", Group: "Bulgaria"}}}
		rebuild(s, time.Now())
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s, _ := db.snapshot()
	if len(s.Discoveries) != 2 {
		t.Fatal("filtered groups should be discoverable")
	}
	g := s.Discoveries[1]
	body := map[string]any{"Versions": map[string]string{g.ID: g.Version}, "Route": "tidy"}
	opsRequest(t, a, "/api/discovery", body, 200)
	if err = db.update(func(s *State) error {
		p := s.Providers["one"]
		p.Streams = append(p.Streams, Source{ID: "one:3", Name: "Late Edition", Provider: p.ID, Group: g.Group})
		rebuild(s, time.Now())
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	opsRequest(t, a, "/api/discovery", body, 400)
	db.db.Close()
	db, err = openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.db.Close()
	s, _ = db.snapshot()
	if len(s.Channels) != 2 || s.GroupReceipts[g.ID] == s.Discoveries[1].Version {
		t.Fatal("missing newly discovered channel")
	}
	rows, added, removed := s.groupContents(g.ID, "")
	if added != 1 || removed != 0 || len(rows) != 2 || rows[0].Name != "Late Edition" || rows[1].Added {
		t.Fatalf("unexpected changes %v %d %d", rows, added, removed)
	}
	for _, c := range s.Channels {
		if c.Categories[0] != "tidy" {
			t.Fatal("new channel ignored route")
		}
	}
}

func TestCatalogShrinkApproval(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "#EXTM3U\n#EXTINF:-1 group-title=\"UK | Entertainment\",Northstar\nhttp://example.test/1\n")
	}))
	defer server.Close()
	db, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.db.Close()
	if err = db.update(func(s *State) error {
		s.Providers["one"] = &Provider{ID: "one", Enabled: true, Kind: "m3u", URL: server.URL, Streams: make([]Source, 20)}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	scheduler := &Scheduler{store: db, fetcher: newFetcher()}
	if err = scheduler.refresh(context.Background(), "one", true); err == nil {
		t.Fatal("expected shrink warning")
	}
	s, _ := db.snapshot()
	p := s.Providers["one"]
	if len(p.Streams) != 20 || len(p.PendingStreams) != 1 {
		t.Fatalf("shrink not held: %s", p.Error)
	}
	a := &App{store: db}
	opsRequest(t, a, "/api/accept-catalog/one", map[string]string{"Version": "stale"}, 400)
	opsRequest(t, a, "/api/accept-catalog/one", map[string]string{"Version": p.PendingVersion}, 200)
	s, _ = db.snapshot()
	if len(s.Providers["one"].Streams) != 1 || s.Providers["one"].PendingVersion != "" {
		t.Fatal("approval failed")
	}
}

func TestOverlapRecommendations(t *testing.T) {
	s := newState()
	for _, key := range []string{"a", "b", "adult"} {
		s.Categories[key] = &Category{Key: key, Name: key}
	}
	for i := 1; i <= 4; i++ {
		s.Channels = append(s.Channels, Channel{ID: i, Categories: []string{"a", "b", "b", "adult"}})
	}
	s.Channels = append(s.Channels, Channel{ID: 5, Categories: []string{"a"}}, Channel{ID: 6, Categories: []string{"b"}}, Channel{ID: 7, Categories: []string{"b"}})
	got := categoryOverlap(s)
	if len(got) != 1 || got[0] != (overlapSuggestion{"a", "b", 4, 5, 7}) {
		t.Fatalf("bad suggestion: %+v", got)
	}
	s.HiddenChannels[1] = true
	if len(categoryOverlap(s)) != 0 {
		t.Fatal("should not recommend below 80%")
	}
}

func TestSnapshotPreviewBoundaries(t *testing.T) {
	h := (&App{preview: true}).handler()
	for path, want := range map[string]int{"/healthz": 200, "/get.php": 404, "/live/a/b/1.ts": 404, "/api/refresh/one": 403, "/api/catalog/logo": 403, "/debug/pprof/": 404} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want {
			t.Fatalf("%s returned %d", path, w.Code)
		}
	}
}

func TestCopyAccessOnly(t *testing.T) {
	db, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.db.Close()
	a := &App{store: db}
	if _, err = a.createDevice(createDeviceForm{Name: "One", Username: "one", MaxStreams: 6}); err != nil {
		t.Fatal(err)
	}
	if err = db.updateDevices(func(s *State) error {
		s.DeviceProfiles["one"] = []string{"news"}
		s.DeviceAdult["one"] = true
		s.DeviceVOD["one"] = vodProfile{Hidden: []string{"movies"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = a.createDevice(createDeviceForm{Name: "Two", Username: "two", MaxStreams: 1, CopyAccessFrom: "one"}); err != nil {
		t.Fatal(err)
	}
	s, _ := db.snapshot()
	if s.Devices["one"] == s.Devices["two"] || s.DeviceAdult["two"] || s.DevicePlayback["two"].MaxStreams != 1 || s.DeviceProfiles["two"][0] != "news" || s.DeviceVOD["two"].Hidden[0] != "movies" {
		t.Fatal("access not isolated")
	}
}
