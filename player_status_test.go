package main

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLoginRelayScope(t *testing.T) {
	now := time.Now()
	b := &broadcast{ctx: context.Background(), channel: Channel{ID: 11}, devices: map[string]int{"one": 1}, lastTS: now.Add(-100 * time.Millisecond)}
	e := &StreamEngine{sessions: map[int]*broadcast{11: b}, hlsDevices: map[deviceHLSLease]time.Time{}}
	e.noteRelayIssue(b, relayIncident{At: now.Add(-8 * time.Second), Reason: "Packet timeout"})
	e.noteRelayIssue(b, relayIncident{At: now, Reason: "Matched game handoff"})
	r := e.loginRelay("one", 1, now)
	if r == nil || r.PacketMS != 100 || r.Issue != "timeout" || r.IssueSec != 8 || !r.Resumed {
		t.Fatal(r)
	}
	if e.loginRelay("one", 2, now) != nil || e.loginRelay("two", 1, now) != nil || e.loginRelay("one", 0, now) != nil {
		t.Fatal("unscoped relay")
	}
	b.devices["new"] = 1
	if e.loginRelay("new", 1, now).Issue != "" || e.loginRelay("one", 1, now.Add(6*time.Minute)).Issue != "" {
		t.Fatal("stale incident")
	}
	lease := deviceHLSLease{device: "hls", key: hlsKey{channel: 11}}
	e.hlsDevices[lease] = now.Add(time.Minute)
	e.noteRelayIssue(b, relayIncident{At: now, Reason: "private upstream details"})
	if r = e.loginRelay("hls", 1, now); r == nil || r.Issue != "interruption" || r.Resumed {
		t.Fatal(r)
	}
	if e.loginRelay("hls", 1, now.Add(time.Minute)) != nil {
		t.Fatal("expired lease")
	}
}

func TestScopedPlaybackStatus(t *testing.T) {
	s := clockFixture(t, time.Now())
	a := &App{store: &Store{state: s}, tuner: &StreamEngine{devices: map[string]int{"pilot": 1}}}
	h := a.handler()
	for _, row := range []struct {
		u, p string
		code int
		want string
	}{{"pilot", "fixture", 200, `"Watching":true`}, {"regular", "fixture", 200, `"Watching":false`}, {"pilot", "bad", 401, ""}} {
		r := httptest.NewRequest("GET", "/player/status", nil)
		r.SetBasicAuth(row.u, row.p)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != row.code || !strings.Contains(w.Body.String(), row.want) || strings.Contains(w.Body.String(), "pilot") || strings.Contains(w.Body.String(), "fixture") {
			t.Fatal("invalid status", w.Code)
		}
		if row.u == "regular" && !strings.Contains(w.Body.String(), `"Version":0`) {
			t.Fatal("wrong edition")
		}
	}
	if len(a.deviceActivity.seen) != 0 {
		t.Fatal("poll counted as viewing")
	}
}
