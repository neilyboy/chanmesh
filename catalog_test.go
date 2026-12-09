package main

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestCatalog(t *testing.T) {
	now := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)
	s := newState()
	guide := []Programme{}
	for i, title := range []string{"Good Morning", "Local Weather", "Morning News", "A New Story"} {
		start := now.Add(time.Duration(i) * time.Hour)
		guide = append(guide, Programme{Start: start, Stop: start.Add(time.Hour), Title: title, Language: "en"})
	}
	s.Providers["a"] = &Provider{ID: "a", Enabled: true, Priority: 10, Guide: map[string][]Programme{"a.test": guide}, Streams: []Source{
		{ID: "a:1", Provider: "a", Name: "Northstar FHD", Group: "UK | Entertainment", TVG: "a.test"},
		{ID: "a:2", Provider: "a", Name: "Winter Channel", Group: "UK | Christmas Specials"},
		{ID: "a:3", Provider: "a", Name: "Unconfirmed", Group: "Mixed"},
		{ID: "a:4", Provider: "a", Name: "Hidden channel", Group: "Bulgaria"},
		{ID: "a:5", Provider: "a", Name: "Northstar +1", Group: "UK | Entertainment", TVG: "a.test"},
	}}
	s.Providers["b"] = &Provider{ID: "b", Enabled: true, Guide: map[string][]Programme{"b.test": guide}, Streams: []Source{
		{ID: "b:1", Provider: "b", Name: "Northern Originals", Group: "UK TV", TVG: "b.test"},
	}}
	rebuild(s, now)
	if len(s.Channels) != 3 || len(s.Reviews) != 1 {
		t.Fatalf("channels=%d reviews=%d", len(s.Channels), len(s.Reviews))
	}
	ch := s.Channels[0]
	if ch.Name != "Northstar" || len(ch.Sources) != 2 || ch.Sources[1].ID != "b:1" {
		t.Fatalf("unexpected schedule match: %+v", ch)
	}
	s.Providers["a"].Streams = s.Providers["a"].Streams[2:]
	rebuild(s, now.Add(time.Hour))
	if s.Channels[0].ID != ch.ID || s.Categories["provider:christmas specials"] == nil {
		t.Fatal("lost stable identity or 24h category grace")
	}
	rebuild(s, now.Add(25*time.Hour))
	if s.Categories["provider:christmas specials"] != nil {
		t.Fatal("category did not expire")
	}
}

func TestPrivateCatalog(t *testing.T) {
	dir := os.Getenv("CHANMESH_PRIVATE_SAMPLE")
	if dir == "" {
		t.Skip("set CHANMESH_PRIVATE_SAMPLE to enable local evaluation")
	}
	read := func(name string, fn func([]string)) {
		t.Helper()
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		r := csv.NewReader(f)
		if _, err = r.Read(); err != nil {
			t.Fatal(err)
		}
		for {
			row, err := r.Read()
			if err == io.EOF {
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			fn(row)
		}
	}
	// The sample lacks a mapping from provider accounts to guide sources.
	// Only use TVG IDs with a single guide source, so no arbitrary correlation wins.
	type guideEntry struct {
		source     string
		ambiguous  bool
		programmes []Programme
	}
	guides := map[string]*guideEntry{}
	now := time.Time{}
	read("programmes.csv", func(row []string) {
		key := strings.ToLower(strings.TrimSpace(row[1]))
		start, _ := time.Parse("2006-01-02 15:04:05-07", row[2])
		stop, _ := time.Parse("2006-01-02 15:04:05-07", row[3])
		if key == "" || start.IsZero() || stop.IsZero() {
			return
		}
		if now.IsZero() || start.Before(now) {
			now = start
		}
		g := guides[key]
		if g == nil {
			g = &guideEntry{source: row[0]}
			guides[key] = g
		}
		if row[0] != g.source {
			g.ambiguous = true
			g.programmes = nil
		}
		if !g.ambiguous {
			g.programmes = append(g.programmes, Programme{Start: start, Stop: stop, Title: row[4]})
		}
	})
	for _, g := range guides {
		sort.SliceStable(g.programmes, func(i, j int) bool { return g.programmes[i].Start.Before(g.programmes[j].Start) })
	}
	s := newState()
	count := map[string]int{}
	groupCount := map[string]int{}
	lines := 0
	read("streams.csv", func(row []string) {
		lines++
		p := s.Providers[row[0]]
		if p == nil {
			p = &Provider{Enabled: true, ID: row[0], Guide: map[string][]Programme{}}
			s.Providers[p.ID] = p
		}
		key := strings.ToLower(strings.TrimSpace(row[3]))
		if g := guides[key]; g != nil && !g.ambiguous {
			p.Guide[key] = g.programmes
		}
		st := Source{ID: strconv.Itoa(lines), Provider: p.ID, Group: row[1], Name: row[2], TVG: row[3]}
		p.Streams = append(p.Streams, st)
	})
	if lines == 0 || now.IsZero() {
		t.Fatal("sample is empty or its time format is unsupported")
	}
	rebuild(s, now)
	for _, p := range s.Providers {
		groups, decisions := providerLanguage(p, s.Rules, s.Settings.IncludeSpanish)
		for _, group := range groups {
			groupCount[group.Decision]++
		}
		for _, decision := range decisions {
			count[decision]++
		}
	}
	for i, review := range s.Reviews {
		t.Logf("review group %d: streams=%d english=%d non_english=%d", i+1, review.Count, review.English, review.NonEnglish)
	}
	merges := 0
	for _, c := range s.Channels {
		providers := map[string]bool{}
		for _, src := range c.Sources {
			providers[src.Provider] = true
		}
		if len(providers) < 2 {
			continue
		}
		merges++
		if merges <= 5 {
			ids, names := map[string]bool{}, map[string]bool{}
			for _, src := range c.Sources {
				ids[src.TVG] = true
				names[normal(streamName(src.Name))] = true
			}
			t.Logf("merge %d: %d sources, %d providers, %d distinct guide IDs, %d distinct normalized names", merges, len(c.Sources), len(providers), len(ids), len(names))
		}
	}
	t.Log(fmt.Sprintf("rows=%d keep=%d drop=%d review=%d canonical=%d cross-provider=%d", lines, count["keep"], count["drop"], count["review"], len(s.Channels), merges))
	t.Logf("groups keep=%d drop=%d review=%d", groupCount["keep"], groupCount["drop"], groupCount["review"])
}
