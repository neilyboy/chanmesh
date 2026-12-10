package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func generatedTS(t *testing.T) []byte {
	return generatedTSAt(t, "0")
}

func TestBroadcastJoinReplaysRecentBurstHistory(t *testing.T) {
	b := &broadcast{ctx: context.Background(), wake: make(chan struct{})}
	now := time.Now()
	for i, ago := range []time.Duration{14, 10, 6, 2} {
		b.publishAt([]byte{byte(i)}, "fixture", now.Add(-ago*time.Second))
	}
	seq := b.startAt()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, want := range []byte{1, 2, 3} {
		got, next, err := b.packet(ctx, seq)
		if err != nil || !bytes.Equal(got, []byte{want}) {
			t.Fatalf("recent data must be available without waiting for the next burst: got %v, want %d, err %v", got, want, err)
		}
		seq = next
	}
	if _, _, err := b.packet(ctx, seq); err != context.Canceled {
		t.Fatalf("expected to reach the live edge, got %v", err)
	}
}

func TestBroadcastHistoryBoundedByBytesAndChunks(t *testing.T) {
	for _, chunkSize := range []int{tsPacket, 128 * tsPacket} {
		b := &broadcast{ctx: context.Background(), wake: make(chan struct{})}
		now := time.Now()
		chunk := make([]byte, chunkSize)
		limit := min(ringSlots, ringMaxBytes/chunkSize)
		for range limit + 1 {
			b.publishAt(chunk, "fixture", now)
		}
		if got := b.startAt(); got != 1 || b.ringBytes != limit*chunkSize {
			t.Fatalf("chunk size %d: expected one eviction and %d bytes, got start %d and %d bytes", chunkSize, limit*chunkSize, got, b.ringBytes)
		}
	}
}

func TestBroadcastJoinReplaysOnlyCurrentSource(t *testing.T) {
	b := &broadcast{ctx: context.Background(), wake: make(chan struct{})}
	now := time.Now()
	b.publishAt([]byte("old"), "primary", now.Add(-2*time.Second))
	existing := b.startAt()
	b.source, b.sourceSince = "", time.Time{}
	if got := b.startAt(); got != 1 {
		t.Errorf("join while failover is pending must wait for new data, got sequence %d", got)
	}
	b.publishAt([]byte("new"), "backup", now.Add(-time.Second))
	b.publishAt([]byte("next"), "backup", now)
	for _, tc := range []struct {
		start uint64
		want  string
	}{{b.startAt(), "new"}, {existing, "old"}} {
		data, _, err := b.packet(b.ctx, tc.start)
		if err != nil || string(data) != tc.want {
			t.Errorf("start at %d: got %q, want %q (err %v)", tc.start, data, tc.want, err)
		}
	}
}

func generatedTSAt(t *testing.T, offset string) []byte {
	t.Helper()
	binary, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is required for generated MPEG-TS fixtures")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=size=160x96:rate=15", "-t", "12", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-threads", "1", "-preset", "ultrafast", "-g", "15", "-output_ts_offset", offset, "-f", "mpegts", "pipe:1")
	raw, err := cmd.Output()
	if err != nil {
		t.Fatalf("generate TS: %v", err)
	}
	if len(raw) < tsPacket*40 || len(raw)%tsPacket != 0 {
		t.Fatal("not enough aligned fixture data")
	}
	return raw
}

func mediaFixture(t *testing.T, raw []byte, marker byte, fail <-chan struct{}, stall bool) (*httptest.Server, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	hits, active := new(atomic.Int32), new(atomic.Int32)
	nullPacket := bytes.Repeat([]byte{marker}, tsPacket)
	copy(nullPacket, []byte{0x47, 0x1f, 0xff, 0x10})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		active.Add(1)
		defer active.Add(-1)
		w.Header().Set("Content-Type", "video/mp2t")
		if stall {
			select {
			case <-fail:
				<-r.Context().Done()
				return
			default:
			}
		}
		tick := time.NewTicker(12 * time.Millisecond)
		defer tick.Stop()
		for offset := 0; ; {
			select {
			case <-r.Context().Done():
				return
			case <-fail:
				if stall {
					<-r.Context().Done()
				} else if conn, _, err := http.NewResponseController(w).Hijack(); err == nil {
					_ = conn.Close()
				}
				return
			case <-tick.C:
				if offset == 0 {
					if _, err := w.Write(nullPacket); err != nil {
						return
					}
				}
				end := min(offset+tsPacket*16, len(raw))
				if _, err := w.Write(raw[offset:end]); err != nil {
					return
				}
				if err := http.NewResponseController(w).Flush(); err != nil {
					return
				}
				offset = end
				if offset == len(raw) {
					offset = 0
				}
			}
		}
	}))
	return srv, hits, active
}

func streamFixtureApp(ctx context.Context, primary, backup string) (*App, *StreamEngine) {
	s := newState()
	s.Providers["p"] = &Provider{ID: "p", Enabled: true, Priority: 20, MaxConnections: 8, AccountMax: 1}
	s.Providers["q"] = &Provider{ID: "q", Enabled: true, MaxConnections: 1}
	s.Categories["entertainment"] = &Category{Key: "entertainment", Name: "Entertainment"}
	s.Channels = []Channel{
		{ID: 1, Name: "Generated source", Categories: []string{"entertainment"}, Sources: []Source{{ID: "p:1", Provider: "p", URL: primary}, {ID: "q:1", Provider: "q", URL: backup}}},
		{ID: 2, Name: "Budget test", Categories: []string{"entertainment"}, Sources: []Source{{ID: "p:2", Provider: "p", URL: primary}}},
	}
	for _, u := range []string{"one", "two", "three"} {
		s.Devices[u] = sha256.Sum256([]byte("fixture-only"))
	}
	store := &Store{state: s}
	engine := newStreamEngine(ctx, func() *State { return s })
	engine.startup, engine.stall = 3*time.Second, 500*time.Millisecond
	hls := newHLS(engine, false)
	hls.idle = 3 * time.Second
	return &App{store: store, tuner: engine, hls: hls}, engine
}

func TestMergedEventReservationSkipsExpiredSlot(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)
	start := now.Add(-time.Hour)
	s := newState()
	s.Providers["a"] = &Provider{ID: "a", Enabled: true, Priority: 10, Streams: []Source{
		{ID: "a1", Provider: "a", Name: "PPV 12", Group: "UK | PPV", TVG: "slot12", URL: "http://provider.test/a"},
	}, Guide: map[string][]Programme{"slot12": {
		{Title: "Fictional Awards", Start: start, Stop: now},
		{Title: "Fictional Conference", Start: now, Stop: now.Add(time.Hour)},
	}}}
	s.Providers["b"] = &Provider{ID: "b", Enabled: true, Streams: []Source{
		{ID: "b1", Provider: "b", Name: "PPV 13", Group: "UK | PPV", TVG: "slot13", URL: "http://provider.test/b"},
	}, Guide: map[string][]Programme{"slot13": {
		{Title: "Fictional Awards", Start: start, Stop: now.Add(time.Hour)},
	}}}
	rebuild(s, start)
	engine := newStreamEngine(context.Background(), func() *State { return s })
	for _, ch := range s.Channels {
		if ch.Name == "Fictional Awards" {
			if len(ch.Sources) != 2 || !newLineup(s, nil, now).playable(ch) {
				t.Fatalf("expected both event sources and a live channel: %+v", ch)
			}
			got, ok := engine.reserve(ch, nil)
			if !ok || got.Provider != "b" {
				t.Fatalf("expected live backup rather than expired preferred source: %+v, ok=%t", got, ok)
			}
			if _, ok := engine.reserve(ch, map[string]bool{got.ID: true}); ok {
				t.Fatal("expired source remained eligible for failover")
			}
			return
		}
	}
	t.Fatal("merged event not found")
}

func TestMergedEventReservationHonorsExplicitOffAirCutoff(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)
	start, end := now.Add(-time.Hour), now.Add(time.Hour)
	s := newState()
	s.Providers["a"] = &Provider{ID: "a", Enabled: true, Priority: 10, Streams: []Source{
		{ID: "a1", Provider: "a", Name: "Fictional Awards (" + start.Format("2006-01-02 15:04 UTC") + ")", Group: "UK | PPV", TVG: "dated", URL: "http://provider.test/a"},
	}, Guide: map[string][]Programme{"dated": {{Title: "Off Air", Start: now, Stop: end}}}}
	s.Providers["b"] = &Provider{ID: "b", Enabled: true, Streams: []Source{
		{ID: "b1", Provider: "b", Name: "PPV 13", Group: "UK | PPV", TVG: "slot", URL: "http://provider.test/b"},
	}, Guide: map[string][]Programme{"slot": {{Title: "Fictional Awards", Start: start, Stop: end}}}}
	rebuild(s, start)
	for _, ch := range s.Channels {
		if ch.Event == nil || len(ch.Sources) != 2 {
			continue
		}
		if !ch.Event.Stop.Equal(end) {
			t.Fatalf("merged listings should end with the backup: %+v", ch.Event)
		}
		engine := newStreamEngine(context.Background(), func() *State { return s })
		source, ok := engine.reserve(ch, nil)
		if !ok || source.Provider != "b" {
			t.Fatalf("reservation should skip explicitly off-air preferred source: %+v", source)
		}
		return
	}
	t.Fatal("expected both sources to merge")
}

func TestMergedEventReservationAllowsUndatedBackup(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)
	start := now.Add(-time.Hour)
	s := newState()
	s.NextChannel = 43
	s.Forced["a1"], s.Forced["b1"] = 42, 42
	s.Providers["a"] = &Provider{ID: "a", Enabled: true, Priority: 10, Streams: []Source{
		{ID: "a1", Provider: "a", Name: "Fictional Awards (" + start.Format("2006-01-02 15:04 UTC") + ")", Group: "UK | PPV", URL: "http://provider.test/a"},
	}}
	s.Providers["b"] = &Provider{ID: "b", Enabled: true, Streams: []Source{
		{ID: "b1", Provider: "b", Name: "PPV 12", Group: "UK | PPV", URL: "http://provider.test/b"},
	}}
	rebuild(s, now)
	ch := findChannel(s, 42)
	if ch == nil || len(ch.Sources) != 2 || len(ch.EventWindows) != 1 || !newLineup(s, nil, now).playable(*ch) {
		t.Fatalf("expected a live event with a manually merged undated backup: %+v", ch)
	}
	engine := newStreamEngine(context.Background(), func() *State { return s })
	tried := map[string]bool{"a1": true}
	backup, ok := engine.reserve(*ch, tried)
	if !ok || backup.ID != "b1" {
		t.Fatalf("expected the undated backup after the scheduled source failed: %+v, ok=%t", backup, ok)
	}
	delete(engine.inUse, backup.Provider)
	ch.Event.Stop = now
	if _, ok := engine.reserve(*ch, tried); ok {
		t.Fatal("undated backup remained eligible after the merged event ended")
	}
}

func TestMergedEventIsPlayableAtEarlierSourceStart(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)
	start, later := now.Add(-time.Minute), now.Add(time.Minute)
	s := newState()
	s.NextChannel = 43
	s.Forced["a1"], s.Forced["b1"] = 42, 42
	s.Providers["a"] = &Provider{ID: "a", Enabled: true, Streams: []Source{
		{ID: "a1", Provider: "a", Name: "Fictional Awards (" + start.Format("2006-01-02 15:04 UTC") + ")", Group: "UK | PPV", URL: "http://provider.test/a"},
	}}
	s.Providers["b"] = &Provider{ID: "b", Enabled: true, Priority: 10, Streams: []Source{
		{ID: "b1", Provider: "b", Name: "PPV 13", Group: "UK | PPV", TVG: "slot13", URL: "http://provider.test/b"},
	}, Guide: map[string][]Programme{"slot13": {{
		Title: "Fictional Awards", Start: later, Stop: now.Add(time.Hour),
	}}}}
	rebuild(s, now)
	ch := findChannel(s, 42)
	if ch == nil || len(ch.Sources) != 2 || !newLineup(s, nil, now).playable(*ch) ||
		!ch.Event.Start.Equal(start) || !ch.Guide[0].Start.Equal(start) {
		t.Fatalf("expected merged listing to start with the first feed: %+v", ch)
	}
	engine := newStreamEngine(context.Background(), func() *State { return s })
	got, ok := engine.reserve(*ch, nil)
	if !ok || got.Provider != "a" {
		t.Fatalf("expected the earlier source rather than the preferred future one: %+v, ok=%t", got, ok)
	}
}

func TestEventCutoverReleasesProviderBudgetWithOldViewerConnected(t *testing.T) {
	raw := generatedTS(t)
	p, hits, _ := mediaFixture(t, raw, 0xf1, nil, false)
	defer p.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	app, _ := streamFixtureApp(ctx, p.URL, "")
	state, _ := app.store.snapshot()
	cutover := time.Now().Add(700 * time.Millisecond)
	state.Channels[0].Sources = state.Channels[0].Sources[:1]
	state.Channels[0].Event = &Programme{Start: cutover.Add(-time.Hour), Stop: cutover}
	state.Channels[1].Event = &Programme{Start: cutover, Stop: cutover.Add(time.Hour)}
	server := httptest.NewServer(app.handler())
	defer server.Close()
	get := func(path string) *http.Response {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+path, nil)
		res, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	old := get("/live/one/fixture-only/1.ts")
	defer old.Body.Close()
	if old.StatusCode != 200 {
		t.Fatalf("first event: HTTP %d", old.StatusCode)
	}
	<-time.After(time.Until(cutover))
	next := get("/live/two/fixture-only/2.ts")
	defer next.Body.Close()
	if next.StatusCode != 200 || hits.Load() != 2 {
		t.Fatalf("successor could not use provider budget: HTTP %d, upstream hits %d", next.StatusCode, hits.Load())
	}
}

func TestGuideExtensionKeepsActiveBroadcast(t *testing.T) {
	raw := generatedTS(t)
	p, hits, _ := mediaFixture(t, raw, 0xf1, nil, false)
	defer p.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	app, engine := streamFixtureApp(ctx, p.URL, "")
	initial, _ := app.store.snapshot()
	cutover := time.Now().Add(700 * time.Millisecond)
	initial.Channels[0].Event = &Programme{Title: "Fictional Awards", Start: cutover.Add(-time.Hour), Stop: cutover}
	var current atomic.Pointer[State]
	current.Store(initial)
	engine.state = current.Load
	b, release, err := engine.attach(ctx, initial.Channels[0], "one")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, _, err = b.packet(ctx, 0); err != nil {
		t.Fatal(err)
	}
	extended := *initial
	extended.Channels = append([]Channel(nil), initial.Channels...)
	event := *extended.Channels[0].Event
	event.Stop = cutover.Add(time.Hour)
	extended.Channels[0].Event = &event
	current.Store(&extended)
	<-time.After(time.Until(cutover.Add(50 * time.Millisecond)))
	unrelated, detach, err := engine.attach(ctx, extended.Channels[1], "two")
	if err != nil {
		t.Fatal(err)
	}
	defer detach()
	if _, _, err = unrelated.packet(ctx, 0); err != errUnavailable {
		t.Fatalf("unrelated tune should not displace the extended event: %v", err)
	}
	same, detachSame, err := engine.attach(ctx, extended.Channels[0], "three")
	if err != nil {
		t.Fatal(err)
	}
	defer detachSame()
	if same != b || b.ctx.Err() != nil || hits.Load() != 1 {
		t.Fatalf("guide extension did not keep the original upstream: hits=%d", hits.Load())
	}
}

func TestAutomaticProviderConnectionBudget(t *testing.T) {
	for _, tc := range []struct{ configured, reported, want int }{{0, 3, 3}, {2, 3, 2}, {5, 3, 3}, {0, 0, 1}} {
		_, engine := streamFixtureApp(context.Background(), "http://provider.test/live", "")
		s := engine.state()
		s.Providers["p"].MaxConnections, s.Providers["p"].AccountMax = tc.configured, tc.reported
		for i := 0; i <= tc.want; i++ {
			_, ok := engine.reserve(s.Channels[1], nil)
			if ok != (i < tc.want) {
				t.Fatalf("configured %d, reported %d: reservation %d, accepted=%t", tc.configured, tc.reported, i+1, ok)
			}
		}
	}
}

func TestSharedStreamBudgetAndFailover(t *testing.T) {
	raw := generatedTS(t)
	for _, scenario := range []struct {
		name  string
		stall bool
	}{{"connection killed", false}, {"stalled", true}} {
		t.Run(scenario.name, func(t *testing.T) { verifySharedFailover(t, raw, scenario.stall) })
	}
}

func TestSharedStreamRetriesSoloSourceAfterFailure(t *testing.T) {
	raw := generatedTS(t)
	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(raw)
		_ = http.NewResponseController(w).Flush()
		if hits.Add(1) != 1 {
			<-r.Context().Done()
		}
	}))
	defer upstream.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	app, engine := streamFixtureApp(ctx, upstream.URL, "")
	engine.stall = 5 * time.Second
	service := httptest.NewServer(app.handler())
	defer service.Close()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, service.URL+"/live/one/fixture-only/2.ts", nil)
	res, err := service.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if _, err := io.ReadFull(res.Body, make([]byte, len(raw)+tsPacket)); err != nil {
		t.Fatalf("shared response did not survive retry: %v", err)
	}
	if hits.Load() != 2 {
		t.Fatalf("upstream requests = %d; want 2", hits.Load())
	}
}

func TestSharedStreamSurvivesQuietGap(t *testing.T) {
	raw := generatedTS(t)
	firstBatch := tsPacket * 12
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(raw[:firstBatch])
		_ = http.NewResponseController(w).Flush()
		timer := time.NewTimer(5500 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-r.Context().Done():
		case <-timer.C:
			_, _ = w.Write(raw[firstBatch:])
		}
	}))
	defer upstream.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	app, engine := streamFixtureApp(ctx, upstream.URL, "")
	engine.stall = newStreamEngine(ctx, engine.state).stall
	service := httptest.NewServer(app.handler())
	defer service.Close()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, service.URL+"/live/one/fixture-only/2.ts", nil)
	res, err := service.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if _, err := io.ReadFull(res.Body, make([]byte, len(raw))); err != nil {
		t.Fatalf("client disconnected during brief upstream pause: %v", err)
	}
}

func verifySharedFailover(t *testing.T, raw []byte, stall bool) {
	t.Helper()
	failure := make(chan struct{})
	p, primaryHits, primaryActive := mediaFixture(t, raw, 0xf1, failure, stall)
	q, backupHits, backupActive := mediaFixture(t, generatedTSAt(t, "27"), 0xf2, nil, false)
	defer p.Close()
	defer q.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	app, engine := streamFixtureApp(ctx, p.URL, q.URL)
	service := httptest.NewServer(app.handler())
	defer service.Close()
	client := service.Client()
	get := func(path string) *http.Response {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, service.URL+path, nil)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	var viewers []*http.Response
	for _, u := range []string{"one", "two", "three"} {
		viewer := get("/live/" + u + "/fixture-only/1.ts")
		defer viewer.Body.Close()
		if viewer.StatusCode != 200 {
			t.Fatalf("viewer %s: %d", u, viewer.StatusCode)
		}
		viewers = append(viewers, viewer)
	}
	if primaryHits.Load() != 1 || primaryActive.Load() != 1 {
		t.Fatalf("viewers did not share one upstream: hits=%d active=%d", primaryHits.Load(), primaryActive.Load())
	}
	if engine.deviceCount("one") != 1 {
		t.Fatal("missing per-device activity")
	}
	limited := get("/live/two/fixture-only/2.ts")
	if limited.StatusCode != 503 || primaryHits.Load() != 1 {
		t.Fatalf("provider budget not applied globally: %d", limited.StatusCode)
	}
	limited.Body.Close()
	for _, viewer := range viewers {
		if _, err := io.ReadFull(viewer.Body, make([]byte, tsPacket*65)); err != nil {
			t.Fatal(err)
		}
	}
	close(failure)
	for _, viewer := range viewers {
		packet := make([]byte, tsPacket)
		discontinuity := false
		for {
			if _, err := io.ReadFull(viewer.Body, packet); err != nil {
				t.Fatalf("client interrupted during failover: %v", err)
			}
			if packet[0] != 0x47 {
				t.Fatal("lost packet alignment during failover")
			}
			if bytes.Equal(packet[1:3], []byte{0, 0}) && packet[3]&0x30 == 0x20 && packet[4] == 183 && packet[5]&0x80 != 0 {
				discontinuity = true
			}
			if bytes.Equal(packet[1:5], []byte{0x1f, 0xff, 0x10, 0xf2}) {
				break
			}
		}
		if !discontinuity {
			t.Fatal("backup TS did not signal a discontinuity before restarting its PAT")
		}
	}
	if backupHits.Load() != 1 || backupActive.Load() != 1 {
		t.Fatalf("failover did not share the backup: hits=%d active=%d", backupHits.Load(), backupActive.Load())
	}
	deadline := time.Now().Add(4 * time.Second)
	for {
		engine.mu.Lock()
		demoted := engine.health["p:1"].RetryAt.After(time.Now())
		health := engine.health["p:1"]
		engine.mu.Unlock()
		if demoted && (health.Stalls > 0) == stall && primaryActive.Load() == 0 && (engine.probe == "" || health.Width == 160) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("primary did not close, demote and measure as expected: active=%d quality=%+v", primaryActive.Load(), health)
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Log("3 device clients used 1 upstream, budget rejected a second channel, then all saw the same backup without reconnecting")
	for _, viewer := range viewers {
		viewer.Body.Close()
	}
	deadline = time.Now().Add(2 * time.Second)
	for backupActive.Load() != 0 && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}
	if backupActive.Load() != 0 {
		t.Fatal("backup not closed after the last viewer disconnected")
	}
}

func TestHLSRemuxSharesActiveTSUpstream(t *testing.T) {
	raw := generatedTS(t)
	p, hits, _ := mediaFixture(t, raw, 0xaa, nil, false)
	defer p.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
	defer cancel()
	app, _ := streamFixtureApp(ctx, p.URL, "")
	service := httptest.NewServer(app.handler())
	defer service.Close()
	get := func(path string) *http.Response {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, "GET", service.URL+path, nil)
		res, err := service.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	ts := get("/live/one/fixture-only/1.ts")
	defer ts.Body.Close()
	if ts.StatusCode != 200 {
		t.Fatal(ts.StatusCode)
	}
	hls := get("/live/two/fixture-only/1.m3u8")
	defer hls.Body.Close()
	if hls.StatusCode != 200 {
		msg, _ := io.ReadAll(hls.Body)
		t.Fatalf("manifest: %d %s", hls.StatusCode, msg)
	}
	read := bufio.NewScanner(hls.Body)
	if !read.Scan() || read.Text() != "#EXTM3U" {
		t.Fatal("invalid HLS")
	}
	found := ""
	for read.Scan() {
		if strings.HasPrefix(read.Text(), "segment-") {
			found = read.Text()
			break
		}
	}
	if found == "" {
		t.Fatal("missing segment URI")
	}
	res := get(fmt.Sprintf("/hls/two/fixture-only/1/copy/%s", found))
	defer res.Body.Close()
	packet := make([]byte, tsPacket)
	if _, err := io.ReadFull(res.Body, packet); res.StatusCode != 200 || err != nil || packet[0] != 0x47 {
		t.Fatalf("segment: status %d, err %v", res.StatusCode, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("HLS opened a second upstream: %d", hits.Load())
	}
	t.Log("HLS manifest and TS segment were remuxed from the same upstream used by an active TS device")
}

func TestHLSPollingDoesNotKeepStalePlaylistAfterUpstreamOutage(t *testing.T) {
	raw := generatedTS(t)
	fail := make(chan struct{})
	primary, hits, _ := mediaFixture(t, raw, 0xaa, fail, true)
	defer primary.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	app, engine := streamFixtureApp(ctx, primary.URL, "")
	engine.outageTimeout = 3200 * time.Millisecond
	app.hls.idle = 750 * time.Millisecond
	service := httptest.NewServer(app.handler())
	defer service.Close()

	poll := func() int {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, service.URL+"/hls/one/fixture-only/1/copy/index.m3u8", nil)
		res, err := service.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		_, _ = io.Copy(io.Discard, res.Body)
		return res.StatusCode
	}
	if status := poll(); status != 200 {
		t.Fatalf("healthy playlist returned %d", status)
	}
	close(fail)
	engine.mu.Lock()
	b := engine.sessions[1]
	engine.mu.Unlock()
	if b == nil {
		t.Fatal("no broadcast for HLS")
	}
	deadline := time.Now().Add(4500 * time.Millisecond)
	for time.Now().Before(deadline) {
		status := poll()
		if status == http.StatusServiceUnavailable {
			select {
			case <-b.done:
			case <-time.After(time.Second):
				t.Fatal("playlist unavailable without closing the exhausted broadcast")
			}
			if hits.Load() < 2 {
				t.Fatal("upstream was never retried before the outage deadline")
			}
			return
		}
		if status != http.StatusOK {
			t.Fatalf("unexpected playlist status %d", status)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("HLS polling still returns 200 after the upstream outage exceeded the retry window")
}
