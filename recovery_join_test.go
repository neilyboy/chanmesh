package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"
)

func TestSharedLoginCancelledJoinAndThreeRetries(t *testing.T) {
	raw := generatedTS(t)
	gate := make(chan struct{})
	var opens atomic.Int32
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		opens.Add(1)
		w.Header().Set("Content-Type", "video/mp2t")
		// Give the first room packets but withhold the next program table.
		pad := bytes.Repeat([]byte{0xff}, tsPacket)
		copy(pad, []byte{0x47, 0x1f, 0xff, 0x10})
		_, _ = w.Write(bytes.Repeat(pad, 8))
		_ = http.NewResponseController(w).Flush()
		select {
		case <-r.Context().Done():
			return
		case <-gate:
		}
		tick := time.NewTicker(12 * time.Millisecond)
		defer tick.Stop()
		for offset := 0; ; {
			select {
			case <-r.Context().Done():
				return
			case <-tick.C:
				end := min(offset+16*tsPacket, len(raw))
				if _, err := w.Write(raw[offset:end]); err != nil {
					return
				}
				_ = http.NewResponseController(w).Flush()
				offset = end % len(raw)
			}
		}
	}))
	defer primary.Close()
	backup, other, _ := mediaFixture(t, raw, 0x6e, nil, false)
	defer backup.Close()
	ctx, stop := context.WithTimeout(context.Background(), 15*time.Second)
	app, engine := streamFixtureApp(ctx, primary.URL, backup.URL)
	engine.stall = 5 * time.Second
	engine.state().DevicePlayback["one"] = devicePlayback{MaxStreams: 2}
	srv := httptest.NewServer(app.handler())
	defer srv.Close()
	defer stop()
	client := srv.Client()
	client.Timeout = 10 * time.Second
	url := srv.URL + "/live/one/fixture-only/1.ts"
	room, err := client.Get(url + "?source=p%3A1")
	if err != nil {
		t.Fatal(err)
	}
	defer room.Body.Close()
	if _, err := io.CopyN(io.Discard, room.Body, 8*tsPacket); err != nil {
		t.Fatal(err)
	}
	await := func(n int) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for engine.deviceCount("one") != n {
			if time.Now().After(deadline) {
				t.Fatalf("expected %d shared viewer slots", n)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	retry := url + "?source=q%3A1&cm_join=fresh"
	wait, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(wait, http.MethodGet, retry, nil)
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		res, err := client.Do(req)
		if res != nil {
			res.Body.Close()
		}
		result <- err
	}()
	await(2)
	cancel()
	if <-result == nil {
		t.Fatal("fresh join returned before a program table arrived")
	}
	await(1)
	close(gate)
	for i := 0; i < 3; i++ {
		res, err := client.Get(retry)
		if err != nil {
			t.Fatal(err)
		}
		var start [2 * tsPacket]byte
		_, err = io.ReadFull(res.Body, start[:])
		res.Body.Close()
		if err != nil || res.StatusCode != 200 || start[5] != 0x80 || start[tsPacket+1]&0x5f != 0x40 || start[tsPacket+2] != 0 {
			t.Fatalf("retry %d missed clean boundary", i+1)
		}
		await(1)
		if _, err := io.CopyN(io.Discard, room.Body, tsPacket*16); err != nil {
			t.Fatal("original room stopped receiving video")
		}
	}
	if opens.Load() != 1 || other.Load() != 0 {
		t.Fatal("recovery opened an additional feed")
	}
	room.Body.Close()
	await(0)
}

func TestFreshDecoderJoinDoesNotDisturbRoom(t *testing.T) {
	raw := generatedTS(t)
	fail := make(chan struct{})
	primary, hits, _ := mediaFixture(t, raw, 0x5d, fail, false)
	defer primary.Close()
	backup, other, _ := mediaFixture(t, raw, 0x6e, fail, false)
	defer backup.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	app, _ := streamFixtureApp(ctx, primary.URL, backup.URL)
	srv := httptest.NewServer(app.handler())
	defer srv.Close()
	defer cancel()
	client := srv.Client()
	client.Timeout = 8 * time.Second
	open := func(user, query string) io.ReadCloser {
		res, err := client.Get(srv.URL + "/live/" + user + "/fixture-only/1.ts" + query)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != 200 {
			res.Body.Close()
			t.Fatal(res.StatusCode)
		}
		return res.Body
	}
	first := open("one", "")
	defer first.Close()
	marker := make([]byte, tsPacket)
	if _, err := io.ReadFull(first, marker); err != nil || marker[5] != 0x5d {
		t.Fatal("primary marker missing")
	}
	retry := open("two", "?source=q%3A1&cm_join=fresh")
	defer retry.Close()
	data := make([]byte, tsPacket*240)
	if _, err := io.ReadFull(retry, data); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(data[:tsPacket], marker) || data[5] != 0x80 || data[tsPacket+1]&0x5f != 0x40 || data[tsPacket+2] != 0 {
		t.Fatal("retry did not start at a fresh PAT")
	}
	normal := open("three", "")
	defer normal.Close()
	again := make([]byte, tsPacket)
	if _, err := io.ReadFull(normal, again); err != nil || !bytes.Equal(marker, again) {
		t.Fatal("history changed for normal joins")
	}
	if _, err := io.ReadFull(first, again); err != nil || hits.Load() != 1 || other.Load() != 0 {
		t.Fatal("shared source interrupted or replaced")
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-loglevel", "quiet", "-f", "mpegts", "-i", "pipe:0", "-frames:v", "1", "-f", "rawvideo", "-pix_fmt", "yuv420p", "pipe:1")
	cmd.Stdin = bytes.NewReader(data)
	frame, err := cmd.Output()
	if err != nil || len(frame) != 160*96*3/2 {
		t.Fatal("no decoded video on fresh join")
	}
}
