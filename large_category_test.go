package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSportsCategoryExportsMoreThanSixThousandChannels(t *testing.T) {
	const count = 6250
	var fixture strings.Builder
	fixture.WriteString("#EXTM3U\n")
	for i := 1; i <= count; i++ {
		fmt.Fprintf(&fixture, "#EXTINF:-1 group-title=\"US Sports\",Stadium Feed S%d\nhttp://fixture.test/live/%d.ts\n", i, i)
	}
	provider := Provider{ID: "fixture", Enabled: true}
	streams, _, err := parseM3U([]byte(fixture.String()), provider)
	if err != nil || len(streams) != count {
		t.Fatalf("ingested %d of %d rows: %v", len(streams), count, err)
	}
	provider.Streams = streams
	s := newState()
	s.Providers[provider.ID] = &provider
	s.Devices["fixture"] = sha256.Sum256([]byte("test-password"))
	rebuild(s, time.Now())
	sports := s.Categories["sports"]
	if sports == nil || len(s.Channels) != count {
		t.Fatalf("catalog contains %d of %d distinct Sports feeds", len(s.Channels), count)
	}
	h := (&App{store: &Store{state: s}}).handler()
	get := func(path string) string {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("unexpected response status: %d", w.Code)
		}
		return w.Body.String()
	}
	const device = "username=fixture&password=test-password"
	m3u := get("/get.php?" + device)
	if n := strings.Count(m3u, `group-title="Sports"`); n != count || !strings.Contains(m3u, ",Stadium Feed S6250\n") {
		t.Fatalf("M3U exported %d Sports channels; expected all %d including the last feed", n, count)
	}
	body := get("/player_api.php?" + device + "&action=get_live_streams&category_id=" + strconv.Itoa(sports.Number))
	var live []struct {
		ID int `json:"stream_id"`
	}
	if err := json.Unmarshal([]byte(body), &live); err != nil {
		t.Fatal(err)
	}
	if len(live) != count || live[count-1].ID != count {
		t.Fatalf("Xtream exported %d Sports channels; expected all %d including the last feed", len(live), count)
	}
}
