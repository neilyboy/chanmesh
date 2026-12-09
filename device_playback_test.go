package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDevicePlaybackBudgetAcrossTransports(t *testing.T) {
	app, e := streamFixtureApp(context.Background(), "https://example.invalid/live", "")
	state := e.state()
	state.DevicePlayback["one"] = devicePlayback{MaxStreams: 1}
	lease := deviceHLSLease{"one", hlsKey{1, "copy"}}
	if !e.reserveHLSDevice(lease, 1, time.Minute) || !e.reserveHLSDevice(lease, 1, time.Minute) {
		t.Fatal("manifest and segment requests should share an HLS slot")
	}
	if n := e.deviceCount("one"); n != 1 {
		t.Fatalf("device has %d streams, want one", n)
	}
	if _, _, err := e.attach(context.Background(), state.Channels[0], "one"); !errors.Is(err, errDeviceLimit) {
		t.Fatalf("TS bypassed the HLS device slot: %v", err)
	}
	app.vod = newVODLibrary()
	app.vod.entries["42"] = vodEntry{id: "42", genre: "Action"}
	w := httptest.NewRecorder()
	app.handler().ServeHTTP(w, httptest.NewRequest("GET", "/movie/one/fixture-only/42.mp4", nil))
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("VOD bypassed the HLS device slot: %d", w.Code)
	}
	if !e.reserveHLSDevice(lease, 1, -time.Second) || !e.reserveDevice("one", 1) {
		t.Fatal("device slot did not recover when HLS polling stopped")
	}
	if e.reserveHLSDevice(lease, 1, time.Minute) {
		t.Fatal("HLS bypassed an occupied slot")
	}
}

func TestDeviceQualitySharesTranscodeAndUpstream(t *testing.T) {
	raw := generatedTS(t)
	p, hits, _ := mediaFixture(t, raw, 0xaa, nil, false)
	defer p.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 14*time.Second)
	defer cancel()
	app, e := streamFixtureApp(ctx, p.URL, "")
	e.state().DevicePlayback["one"] = devicePlayback{Quality: "480p"}
	e.state().DevicePlayback["two"] = devicePlayback{Quality: "480p"}
	service := httptest.NewServer(app.handler())
	defer service.Close()
	get := func(path string) (int, string) {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, service.URL+path, nil)
		res, err := service.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(data)
	}
	status, playlist := get("/output/m3u?username=one&password=fixture-only")
	if status != 200 || !strings.Contains(playlist, "/live/one/fixture-only/1.m3u8") {
		t.Fatal("quality policy did not advertise HLS playback")
	}
	for _, device := range []string{"one", "two"} {
		status, manifest := get("/live/" + device + "/fixture-only/1.m3u8")
		if status != 200 || !strings.Contains(manifest, "#EXTINF:") {
			t.Fatalf("transcoded playlist for %s returned %d: %s", device, status, manifest)
		}
	}
	app.hls.mu.Lock()
	transcodes := len(app.hls.sessions)
	app.hls.mu.Unlock()
	if transcodes != 1 || hits.Load() != 1 {
		t.Fatalf("two viewers opened %d transcodes and %d upstreams", transcodes, hits.Load())
	}
}
