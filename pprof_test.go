package main

import (
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPprofRequiresAdminAuthentication(t *testing.T) {
	state := newState()
	state.Devices["fixture-box"] = sha256.Sum256([]byte("fixture-device"))
	app := &App{store: &Store{state: state}, admin: sha256.Sum256([]byte("fixture-admin"))}
	handler := app.handler()
	for _, path := range []string{"/debug/pprof/", "/debug/pprof/heap", "/debug/pprof/profile", "/debug/pprof/trace", "/debug/pprof/cmdline", "/debug/pprof/symbol"} {
		for _, user := range []string{"", "fixture-box"} {
			r := httptest.NewRequest(http.MethodGet, path, nil)
			if user != "" {
				r.SetBasicAuth(user, "fixture-device")
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != http.StatusUnauthorized {
				t.Fatalf("%s as %q returned %d, want 401", path, user, w.Code)
			}
		}
	}
	r := httptest.NewRequest(http.MethodGet, "/debug/pprof/heap", nil)
	r.SetBasicAuth("admin", "fixture-admin")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || w.Body.Len() == 0 {
		t.Fatalf("admin heap profile returned status %d, headers %v, body length %d", w.Code, w.Header(), w.Body.Len())
	}
}
