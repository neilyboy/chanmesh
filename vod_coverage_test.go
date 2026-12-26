package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCachedLibraryCoverage(t *testing.T) {
	v := newVODLibrary()
	s := newState()
	for _, id := range []string{"a", "b"} {
		p := &Provider{Enabled: true, Kind: "xtream", ID: id, URL: "https://example.invalid/PRIVATE", Username: "PRIVATE"}
		s.Providers[id] = p
		var items []vodCandidate
		for _, key := range []string{"movie", "series", "series"} {
			if key == "movie" && id == "b" {
				continue
			}
			src := vodSource{id, key + "PRIVATE" + string(rune('a'+len(items))), "mp4", vodAccount(p)}
			items = append(items, vodCandidate{vodEntry: vodEntry{name: "Demo", series: key == "series"}, titleKey: key, source: src})
			if key == "series" {
				eps := map[vodEpisodeKey]vodEpisode{{1, 1}: {}}
				if id == "a" {
					eps[vodEpisodeKey{1, 3}] = vodEpisode{}
				}
				v.details[vodDetailKey{src, true}] = &vodCachedDetail{expiry: time.Now().Add(time.Hour), detail: vodDetail{episodes: eps}}
			}
		}
		v.providers[id] = vodProvider{items: items}
	}
	v.rebuild(nil)
	load := func(q string) libraryPage {
		return v.coverage(s, httptest.NewRequest("GET", "/api/library?"+q, nil), false)
	}
	p := load("provider=b&coverage=multi")
	raw, _ := json.Marshal(p)
	if p.Total != 1 || len(p.Items) != 1 || strings.Contains(string(raw), "PRIVATE") {
		t.Fatal("unsafe or wrong report")
	}
	row := p.Items[0]
	if row.Files != 4 || row.Episodes != 2 || row.AlternateEpisodes != 1 || row.NumberingGaps != 1 || len(row.Providers) != 2 {
		t.Fatal("duplicate provider inflated coverage")
	}
	if load("coverage=single").Total != 1 || load("kind=movie&provider=b").Total != 0 {
		t.Fatal("filter mismatch")
	}
	s.Providers["b"].Password = "changed"
	if load("coverage=multi").Total != 0 {
		t.Fatal("stale account included")
	}
	if load("kind=series").Items[0].AlternateEpisodes != 0 {
		t.Fatal("same provider counted twice")
	}
	v.details = nil
	if load("kind=series").Items[0].CachedFiles != 0 {
		t.Fatal("missing metadata should be unknown")
	}
}
