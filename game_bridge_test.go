package main

import (
	"bytes"
	"context"
	"testing"
	"time"
)

func bridgeFixture(ctx context.Context, first, second string) (*StreamEngine, *State) {
	_, e := streamFixtureApp(ctx, first, second)
	e.gameRoutes = parseGameRoutes("1:2")
	e.probe = ""
	s := e.state()
	s.Channels[0].Sources = s.Channels[0].Sources[:1]
	s.Channels[0].Name = "ABC East"
	s.Channels[1].Name = "ABC - Example"
	s.Channels[1].Sources = []Source{{ID: "q:2", Provider: "q", URL: second, TVG: "alt"}, {ID: "q:3", Provider: "q", URL: second + "/other"}}
	now := time.Now()
	p := Programme{Start: now.Add(-time.Hour), Stop: now.Add(time.Hour), Title: "College Football : Example Bowl: Red vs. Blue"}
	for i := range s.Channels {
		s.Channels[i].Guide = []Programme{p}
	}
	return e, s
}

func TestGameSafety(t *testing.T) {
	for _, raw := range []string{"", "1:1", "1:2,2:1", "1:2,2:3", "1:2,1:3", "-1:2", "1:bad"} {
		if len(parseGameRoutes(raw)) != 0 {
			t.Fatal(raw)
		}
	}
	for _, change := range []string{"ok", "generic", "wrong game", "delay", "expired", "hidden", "restricted", "network", "conflicting guide", "variant", "overlap", "single", "duplicate", "replay"} {
		t.Run(change, func(t *testing.T) {
			_, s := bridgeFixture(context.Background(), "https://one.invalid/a", "https://two.invalid/b")
			a, b := &s.Channels[0], &s.Channels[1]
			switch change {
			case "generic":
				a.Guide[0].Title = "Football"
				b.Guide[0] = a.Guide[0]
			case "wrong game":
				b.Guide[0].Title = "Football: Orange vs Green"
			case "delay":
				b.Guide[0].Start = b.Guide[0].Start.Add(time.Minute)
			case "expired":
				a.Guide[0].Stop = time.Now()
				b.Guide[0] = a.Guide[0]
			case "hidden":
				s.HiddenChannels[2] = true
			case "restricted":
				s.Categories["extra"] = &Category{Key: "extra"}
				b.Categories = []string{"extra"}
				s.DeviceProfiles["one"] = []string{"entertainment"}
			case "network":
				b.Name = "NBC East"
			case "conflicting guide":
				s.Providers["q"].Guide = map[string][]Programme{"alt": {{Start: b.Guide[0].Start, Stop: b.Guide[0].Stop, Title: "Local News"}}}
			case "variant":
				b.Name = "ABC Sky Cam"
			case "overlap":
				b.Guide = append(b.Guide, b.Guide[0])
			case "single":
				b.Sources = b.Sources[:1]
			case "duplicate":
				b.Sources[0].URL = a.Sources[0].URL
			case "replay":
				a.Guide[0].Title += " Replay"
				b.Guide[0] = a.Guide[0]
			}
			if _, _, ok := gamePair(s, 1, 2, a.Sources[0], time.Now()); ok != (change == "ok") {
				t.Fatal("incorrect decision")
			}
		})
	}
}

func TestSharedGameBridge(t *testing.T) {
	raw := bytes.Repeat(make([]byte, tsPacket), 16)
	for i := 0; i < len(raw); i += tsPacket {
		copy(raw[i:], []byte{0x47, 0x40, 0, 0x10})
	}
	for _, mode := range []string{"cold", "already playing", "pinned", "wrong guide"} {
		t.Run(mode, func(t *testing.T) {
			fail := make(chan struct{})
			p, hits, active := mediaFixture(t, raw, 0xe1, fail, true)
			defer p.Close()
			q, alternate, _ := mediaFixture(t, raw, 0xe2, nil, false)
			defer q.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			e, s := bridgeFixture(ctx, p.URL, q.URL)
			e.stall = 220 * time.Millisecond
			if mode == "wrong guide" {
				s.Channels[1].Guide[0].Title = "News"
			}
			pin := ""
			if mode == "pinned" {
				pin = "p:1"
			}
			if mode == "already playing" {
				existing, release, err := e.attach(ctx, s.Channels[1], "three")
				if err != nil {
					t.Fatal(err)
				}
				defer release()
				if _, _, err = existing.packet(ctx, 0); err != nil {
					t.Fatal(err)
				}
			}
			b, release, err := e.attachSource(ctx, s.Channels[0], "one", pin)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			joined, leave, err := e.attachSource(ctx, s.Channels[0], "two", "p:1")
			if err != nil {
				t.Fatal(err)
			}
			defer leave()
			if joined != b {
				t.Fatal("duplicate session")
			}
			_, seq, err := b.packet(ctx, 0)
			if err != nil {
				t.Fatal(err)
			}
			close(fail)
			if mode == "pinned" || mode == "wrong guide" {
				limit, stop := context.WithTimeout(ctx, 550*time.Millisecond)
				defer stop()
				for limit.Err() == nil {
					_, seq, err = b.packet(limit, seq)
					if err != nil {
						break
					}
				}
				if alternate.Load() != 0 {
					t.Fatal("unexpected switch")
				}
				return
			}
			for {
				packet, next, err := b.packet(ctx, seq)
				if err != nil {
					t.Fatal(err)
				}
				seq = next
				if bytes.Contains(packet, bytes.Repeat([]byte{0xe2}, 24)) {
					break
				}
			}
			if hits.Load() != 1 || active.Load() != 0 || alternate.Load() != 1 {
				t.Fatal("expected shared handoff", hits.Load(), active.Load(), alternate.Load())
			}
			other, done, err := e.attach(ctx, s.Channels[1], "three")
			if err != nil {
				t.Fatal(err)
			}
			defer done()
			if _, _, err = other.packet(ctx, other.startAt()); err != nil || alternate.Load() != 1 {
				t.Fatal("alternate not shared")
			}
		})
	}
}
