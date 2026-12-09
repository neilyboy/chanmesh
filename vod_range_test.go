package main

import (
	"net/http"
	"testing"
)

func TestVODPassesUnsatisfiableRange(t *testing.T) {
	app, _, _ := vodPlaybackFixture(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Range", "bytes */123")
		http.Error(w, "upstream private diagnostic", 416)
	})
	if got := vodFixtureRequest(app, "bytes=999-"); got.Code != 416 || got.Header().Get("Content-Range") != "bytes */123" || got.Body.Len() != 0 {
		t.Fatalf("want sanitized 416 with range, got %d %v %q", got.Code, got.Header(), got.Body)
	}
}
