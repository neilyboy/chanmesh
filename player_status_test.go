package main

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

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
