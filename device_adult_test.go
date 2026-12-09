package main

import (
	"crypto/sha256"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDeviceAdultLineup(t *testing.T) {
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	if err := store.update(func(s *State) error {
		for _, user := range []string{"living-room", "other"} {
			s.Devices[user] = sha256.Sum256([]byte("fixture-device"))
		}
		s.Providers["p"] = &Provider{ID: "p", Enabled: true, Streams: []Source{
			{ID: "p:1", Provider: "p", Name: "Fixture channel", Group: "UK | Adult"},
		}}
		rebuild(s, time.Now())
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	app := &App{store: store, admin: sha256.Sum256([]byte("fixture-admin"))}
	h := app.handler()
	check := func(user string, want bool) {
		t.Helper()
		for _, test := range []struct{ path, needle string }{
			{"/output/m3u?", `group-title="Adult"`},
			{"/output/epg?", "<display-name>Fixture channel</display-name>"},
			{"/player_api.php?action=get_live_categories&", `"category_name":"Adult"`},
		} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", test.path+"username="+user+"&password=fixture-device", nil))
			if w.Code != 200 || strings.Contains(w.Body.String(), test.needle) != want {
				t.Errorf("%s for %s: status %d, want adult=%v; got %s", test.path, user, w.Code, want, w.Body.String())
			}
		}
	}
	check("living-room", false)
	r := httptest.NewRequest("PUT", "/api/devices/living-room/adult", strings.NewReader(`{"IncludeAdult":true}`))
	r.SetBasicAuth("admin", "fixture-admin")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("enable adult: %d %s", w.Code, w.Body.String())
	}
	check("living-room", true)
	check("other", false)
}
