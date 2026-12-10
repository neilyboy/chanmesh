package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestChannelLogosUseRasterProxyAndGuideFallback(t *testing.T) {
	a, engine := streamFixtureApp(context.Background(), "https://example.invalid/live", "")
	s := engine.state()
	p := s.Providers["p"]
	p.URL = "https://fixture.invalid"
	s.Channels[0].Sources[0].Logo = "/private/logo?token=fixture"
	s.Channels[0].Sources[0].TVG = "fixture"
	logos := map[string]string{}
	_, err := parseXMLTV(strings.NewReader(`<tv><channel id="Fixture"><icon src="https://guide.invalid/logo.png"/></channel></tv>`), map[string]bool{"fixture": true}, time.Now(), logos, nil)
	if err != nil || logos["fixture"] == "" {
		t.Fatalf("XMLTV icon missing: %v", err)
	}
	p.GuideLogos = logos
	body := []byte("\x89PNG\r\n\x1a\nguide fixture")
	var hits []string
	a.logos().client.Transport = guideRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		hits = append(hits, r.URL.Host)
		if r.URL.Host == "fixture.invalid" {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("<svg/>"))}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body))}, nil
	})
	get := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	auth := "?username=one&password=fixture-only"
	if w := get("/output/m3u" + auth); w.Code != 200 || !strings.Contains(w.Body.String(), "/logo/1?") || strings.Contains(w.Body.String(), "token=fixture") {
		t.Fatal("playlist must expose only the device-authenticated logo URL")
	}
	if w := get("/logo/1"); w.Code != 401 || len(hits) != 0 {
		t.Fatalf("unauthenticated logo: status %d, %d upstream hits", w.Code, len(hits))
	}
	for range 2 {
		w := get("/logo/1" + auth)
		if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || !bytes.Equal(w.Body.Bytes(), body) {
			t.Fatalf("guide logo fallback returned %d %s", w.Code, w.Header().Get("Content-Type"))
		}
	}
	if strings.Join(hits, ",") != "fixture.invalid,guide.invalid" {
		t.Fatalf("expected one fetch per URL, got %v", hits)
	}
	if w := get("/logo/2" + auth); w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || !bytes.Equal(w.Body.Bytes(), channelPlaceholder) {
		t.Fatalf("missing PNG placeholder: %d", w.Code)
	}
}
