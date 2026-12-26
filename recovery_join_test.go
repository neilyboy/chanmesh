package main

import (
	"bytes"
	"context"
	"io"
	"net/http/httptest"
	"os/exec"
	"testing"
	"time"
)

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
