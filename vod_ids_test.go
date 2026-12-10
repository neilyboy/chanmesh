package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestVODPreviouslyPublishedTitleIDStillPlaysAfterTMDBMatch(t *testing.T) {
	app, s, _ := vodPlaybackFixture(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write([]byte("film"))
	})
	v := app.vod
	item := vodCandidate{vodEntry: vodEntry{name: "Film", genre: "Drama"}, titleKey: "movie:title:film:2024",
		source: vodSource{"p", "42", "mp4", vodAccount(s.Providers["p"])}}
	v.providers["p"] = vodProvider{items: []vodCandidate{item}}
	v.rebuild(nil)
	id := vodID(item.titleKey)
	play := func() int {
		r := httptest.NewRequest("GET", "/movie/tv/device-fixture/"+id+".mp4", nil)
		w := httptest.NewRecorder()
		app.handler().ServeHTTP(w, r)
		return w.Code
	}
	if code := play(); code != 200 {
		t.Fatalf("initial title ID returned %d", code)
	}
	item.tmdb = "movie:tmdb:100"
	v.providers["q"] = vodProvider{items: []vodCandidate{item}}
	v.rebuild(nil)
	if len(v.entries) != 1 {
		t.Fatalf("want one canonical listing, got %d", len(v.entries))
	}
	if code := play(); code != 200 {
		t.Fatalf("published title ID returned %d after TMDB match", code)
	}
}
