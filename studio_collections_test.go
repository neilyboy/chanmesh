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

func TestStudioInventoryBalance(t *testing.T) {
	s := collectionFixture()
	p := s.Providers["one"]
	p.Streams = append(p.Streams, Source{ID: "mystery", Name: "Mystery Feed Alpha", Group: "Unsorted", Provider: p.ID})
	idx := makeStudio(s, time.Now(), "")
	idx.draft.Manual = true
	idx.draft.Routes[studioID("g", "one\x00Hulu")] = "Hidden"
	w := httptest.NewRecorder()
	idx.list(w, httptest.NewRequest("GET", "/studio/list?view=guide&pack="+url.QueryEscape(outsideFull), nil))
	var res struct {
		Indexed, Raw, Full, Found, Stations      int
		Counts, Collections, Services, Originals map[string]int
		Rows                                     []struct{ Name string }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Indexed != 11 || res.Indexed != res.Raw || res.Full+res.Found+res.Counts["Hidden"] != res.Stations || res.Found != res.Collections[outsideFull] || res.Counts["Hidden"] != 3 || res.Services["Review"] != 1 || res.Originals[studioID("g", "one\x00Unsorted")] != 1 || len(res.Rows) != 1 || res.Rows[0].Name != "Mystery Feed Alpha" {
		t.Fatalf("%+v", res)
	}
}

func TestStudioAudioEvidence(t *testing.T) {
	if listingSchedule(&studioChannel{Now: "No event scheduled", Next: "College Basketball"}) != "scheduled" || listingSchedule(&studioChannel{Now: "Off air"}) != "placeholder" || listingSchedule(&studioChannel{}) != "unknown" || listingSchedule(&studioChannel{Sources: []studioSource{{Name: "Chicago vs Dallas"}}}) != "named" {
		t.Error("incorrect schedule classification")
	}
	makePair := func(name, group, id1, id2 string) *studioIndex {
		s := newState()
		for k, v := range []Source{{Name: "SiriusXM 007 | The Bridge", Group: "SiriusXM Radio", TVG: id1}, {Name: name, Group: group, TVG: id2}} {
			v.Provider = fmt.Sprint(k)
			v.ID = "one"
			s.Providers[v.Provider] = &Provider{Enabled: true, ID: v.Provider, Streams: []Source{v}}
		}
		return makeStudio(s, time.Now(), "")
	}
	idx := makePair("SXM Ch 7 - The Bridge", "Sirius XM", "", "")
	if len(idx.rows) != 1 || len(idx.rows[0].Sources) != 2 || idx.rows[0].Sources[1].Evidence != audioEvidence {
		t.Fatalf("audio evidence missing: %+v", idx.rows[0])
	}
	for _, name := range []string{"7", "007 Other Station", "008 The Bridge", "7 The Bridge Live", "7 The Bridge +1", "7 The Bridge West", "The Bridge"} {
		if len(makePair(name, "Sirius XM", "", "").rows) != 2 {
			t.Errorf("unsafe match %q", name)
		}
	}
	if len(makePair("7 The Bridge", "Music Choice", "", "").rows) != 2 || len(makePair("7 The Bridge", "Sirius XM", "one.us", "two.us").rows) != 2 {
		t.Error("ignored service or guide mismatch")
	}
}
