package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestChannelSourcesUsesPassiveQualityAndPrefersStableFeed(t *testing.T) {
	app, engine := streamFixtureApp(context.Background(), "https://primary.invalid/token", "https://backup.invalid/token")
	s := engine.state()
	s.Providers["p"].Name, s.Providers["q"].Name = "Picture", "Stable"
	engine.health["p:1"] = SourceHealth{Height: 1080, Failures: 2, lastFailure: time.Now(), failureWeight: 2}
	engine.health["q:1"] = SourceHealth{Height: 720, Watched: 2 * time.Hour}
	ch := s.Channels[0]
	got, ok := engine.reserve(ch, nil)
	if !ok || got.ID != "q:1" {
		t.Fatalf("stable feed was not preferred: %s", got.ID)
	}
	engine.releaseProvider(got.Provider)
	engine.sessions[ch.ID] = &broadcast{ctx: context.Background(), source: "p:1"}
	if _, _, err := engine.attachSource(context.Background(), ch, "one", "p:1"); !errors.Is(err, errSourceBusy) {
		t.Fatalf("a new pin must not change the shared playback session: %v", err)
	}
	got, _, ok = engine.reserveOrRetry(ch, nil, "p:1")
	if !ok || got.ID != "p:1" {
		t.Fatalf("valid pin was not honored: %s", got.ID)
	}
	engine.releaseProvider(got.Provider)
	req := func(query string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		app.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/channel-sources/1"+query, nil))
		return w
	}
	if w := req(""); w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated request: %d", w.Code)
	}
	w := req("?username=one&password=fixture-only")
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), ".invalid") || strings.Contains(w.Body.String(), "token") {
		t.Fatalf("unexpected source response: %d %s", w.Code, w.Body)
	}
	rows := decodeVODFixture[[]channelSourceInfo](t, w.Body.Bytes())
	if len(rows) != 2 || rows[1].WatchedSeconds != 7200 || rows[1].Provider != "Stable" {
		t.Fatalf("unexpected passive observations: %+v", rows)
	}
}
