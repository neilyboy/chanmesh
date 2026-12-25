package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func collectionFixture() *State {
	s := newState()
	p := &Provider{ID: "one", Name: "Demo", Enabled: true}
	for k, labels := range [][2]string{{"ESPN+ 401", "US | ESPN+ Events"}, {"Stream 003", "Hulu"}, {"The Bridge", "US | SiriusXM Radio"}, {"Channel 02", "18+ Premium"}, {"MTV Live", "Music"}, {"FOX Sports 1", "US Sports"}, {"Movie Classics", "24/7 Movies"}, {"Hits", "Music Choice"}, {"Test Channel", "Amazon Prime Video"}} {
		p.Streams = append(p.Streams, Source{ID: fmt.Sprint(k), Provider: p.ID, Name: labels[0], Group: labels[1]})
	}
	s.Providers[p.ID] = p
	s.Providers["off"] = &Provider{ID: "off", Name: "Offline", Streams: []Source{{ID: "off1", Provider: "off", Name: "Hulu", Group: "Streaming"}}}
	return s
}
func TestStudioCollections(t *testing.T) {
	idx := makeStudio(collectionFixture(), time.Now(), "")
	idx.draft.Focus = 95
	check := func(pack, extra string, n int) {
		t.Helper()
		w := httptest.NewRecorder()
		idx.list(w, httptest.NewRequest("GET", "/studio/list?view=guide&pack="+url.QueryEscape(pack)+extra, nil))
		var res struct {
			Found int
			Rows  []struct{ Name, Service string }
		}
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil || res.Found != n {
			t.Errorf("%s %s wanted %d got %+v (%v)", pack, extra, n, res, err)
		}
		for _, r := range res.Rows {
			if pack != privateTV && r.Name == "Channel 02" {
				t.Error("private listing outside restricted collection")
			}
		}
	}
	check("", "", 0)
	check("full", "", 8)
	check(streaming, "", 3)
	check(extraSports, "&service=ESPN%2B", 1)
	check(streaming, "&service=ESPN%2B", 1)
	check(audioStations, "", 3)
	check(audioStations, "&coverage=audio", 2)
	check(audioStations, "&service=SiriusXM", 1)
	check(audioStations, "&group="+studioID("g", "one\x00Music Choice"), 1)
	check(streaming, "&provider=off", 0)
	if restrictedStudio(Source{Name: "Adult Swim"}) {
		t.Error("misclassified Adult Swim")
	}
	check(privateTV, "", 1)
	check(loops, "", 1)
	idx.draft.Manual = true
	check(streaming, "", 3)
	idx.draft.Routes[studioID("g", "one\x00Hulu")] = "Hidden"
	check(streaming, "", 2)
	check("full", "", 7)
}
