package main

import (
	"testing"
	"time"
)

func TestM3UKickoffRenameKeepsPlaybackID(t *testing.T) {
	now := time.Date(2026, 6, 2, 12, 0, 0, 0, time.UTC)
	s := newState()
	p := &Provider{ID: "a", Kind: "m3u", Enabled: true}
	s.Providers[p.ID] = p
	parse := func(name string) {
		t.Helper()
		feeds, _, err := parseM3U([]byte("#EXTM3U\n#EXTINF:-1 group-title=\"US Events\","+name+"\nhttp://fixture.test/slot/4\n"), *p)
		if err != nil || len(feeds) != 1 {
			t.Fatalf("fixture stream not parsed: %d (err %v)", len(feeds), err)
		}
		p.Streams = feeds
		rebuild(s, now)
	}
	parse("Hawks vs Owls")
	out := newLineup(s, nil, now).channels()
	if len(out) != 1 || out[0].UntimedMatchup == "" {
		t.Fatalf("expected initially untimed fixture: %+v", out)
	}
	id := out[0].ID
	parse("Hawks vs Owls (2026-06-02 12:00 UTC)")
	ch := findChannel(s, id)
	if l := newLineup(s, nil, now); ch == nil || ch.Event == nil || !l.playable(*ch) {
		t.Fatalf("existing playback ID %d did not resolve to the renamed event: %+v", id, ch)
	}
}
