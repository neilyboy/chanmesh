package main

import (
	"context"
	"io"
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
	existing := &broadcast{ctx: context.Background(), source: "p:1", viewers: 1}
	engine.sessions[ch.ID] = existing
	for _, pin := range []string{"p:1", "q:1", ""} {
		joined, release, err := engine.attachSource(context.Background(), ch, "one", pin)
		if err != nil || joined != existing || joined.pin != "" || joined.source != "p:1" || joined.viewers != 2 {
			t.Fatal("a later selection must join without switching the automatic session")
		}
		release()
		if existing.viewers != 1 {
			t.Fatal("original viewer detached")
		}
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
	if !rows[0].Verified || !rows[1].Verified || rows[0].Recent < 1.9 || rows[1].Recent != 0 {
		t.Fatalf("ordinary sources must count as backups with recent failures reported: %+v", rows)
	}
	// During a listed live matchup only sources whose own guide agrees count.
	now := time.Now()
	game := Programme{Title: "NFL Football: Red at Blue", Start: now.Add(-time.Hour), Stop: now.Add(time.Hour)}
	news := game
	news.Title = "Local news"
	live := &s.Channels[0]
	live.Guide = []Programme{game}
	live.Sources[0].TVG, live.Sources[1].TVG = "a", "b"
	s.Providers["p"].Guide = map[string][]Programme{"a": {news}}
	s.Providers["q"].Guide = map[string][]Programme{"b": {game}}
	rows = decodeVODFixture[[]channelSourceInfo](t, req("?username=one&password=fixture-only").Body.Bytes())
	if len(rows) != 2 || rows[0].Verified || !rows[1].Verified {
		t.Fatalf("contradicting source counted as a game backup: %+v", rows)
	}
}

func TestSimultaneousSharedLoginPinsOpenOneUpstream(t *testing.T) {
	raw := generatedTS(t)
	p, ph, _ := mediaFixture(t, raw, 0xaa, nil, false)
	defer p.Close()
	q, qh, _ := mediaFixture(t, raw, 0xbb, nil, false)
	defer q.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	app, engine := streamFixtureApp(ctx, p.URL, q.URL)
	engine.stall = 5 * time.Second
	server := httptest.NewServer(app.handler())
	defer server.Close()
	defer cancel()
	start := make(chan struct{})
	const viewers = 6
	results := make(chan bool, viewers)
	for i := 0; i < viewers; i++ {
		go func(pin string) {
			<-start
			req, _ := http.NewRequestWithContext(ctx, "GET", server.URL+"/live/one/fixture-only/1.ts?source="+pin, nil)
			res, err := server.Client().Do(req)
			if err != nil {
				results <- false
				return
			}
			defer res.Body.Close()
			var packet [188]byte
			_, err = io.ReadFull(res.Body, packet[:])
			results <- res.StatusCode == 200 && err == nil && packet[0] == 0x47
			<-ctx.Done()
		}([]string{"p:1", "q:1", ""}[i%3])
	}
	close(start)
	for i := 0; i < viewers; i++ {
		if !<-results {
			t.Fatal("shared viewer did not receive transport packets")
		}
	}
	engine.mu.Lock()
	defer engine.mu.Unlock()
	b := engine.sessions[1]
	if b == nil || b.viewers != viewers || ph.Load()+qh.Load() != 1 || engine.inUse["p"]+engine.inUse["q"] != 1 {
		t.Fatalf("expected one upstream for six simultaneous viewers; requests: %d + %d", ph.Load(), qh.Load())
	}
}

func TestLiveSourceSelectionJoinsOpenFeed(t *testing.T) {
	raw := generatedTS(t)
	for _, first := range []string{"ts", "m3u8"} {
		t.Run(first, func(t *testing.T) {
			p, ph, _ := mediaFixture(t, raw, 0xaa, nil, false)
			defer p.Close()
			q, qh, _ := mediaFixture(t, raw, 0xbb, nil, false)
			defer q.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			app, engine := streamFixtureApp(ctx, p.URL, q.URL)
			server := httptest.NewServer(app.handler())
			defer server.Close()
			defer cancel()
			play := func(user, ext, pin string, want int) {
				t.Helper()
				req, _ := http.NewRequestWithContext(ctx, "GET", server.URL+"/live/"+user+"/fixture-only/1."+ext+"?source="+pin, nil)
				res, err := server.Client().Do(req)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { res.Body.Close() })
				if res.StatusCode != want {
					t.Fatalf("%s: got HTTP %d, want %d", ext, res.StatusCode, want)
				}
				if want != 200 {
					return
				}
				if ext == "ts" {
					buf := make([]byte, 188)
					if _, err := io.ReadFull(res.Body, buf); err != nil || buf[0] != 0x47 {
						t.Fatal("missing transport packets")
					}
				} else {
					buf, err := io.ReadAll(res.Body)
					if err != nil || !strings.Contains(string(buf), "#EXTM3U") {
						t.Fatal("invalid shared HLS manifest")
					}
				}
			}
			play("one", first, "q:1", 200)
			play("two", first, "p:1", 200)
			other := "ts"
			if first == "ts" {
				other = "m3u8"
			}
			play("three", other, "p:1", 200)
			play("two", first, "not-a-channel-source", 404)
			engine.mu.Lock()
			defer engine.mu.Unlock()
			b := engine.sessions[1]
			if b == nil || b.pin != "q:1" || ph.Load() != 0 || qh.Load() != 1 || engine.inUse["q"] != 1 || engine.inUse["p"] != 0 {
				t.Fatalf("shared choice changed: primary requests=%d, selected requests=%d", ph.Load(), qh.Load())
			}
		})
	}
}
