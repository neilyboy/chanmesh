package main

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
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

func TestLocalLineupUsesHomeMarketAndNationalNetworks(t *testing.T) {
	s := newState()
	s.Settings.ZIP = "61602"
	s.Categories["us-local:illinois:nbc"] = &Category{Key: "us-local:illinois:nbc"}
	p := &Provider{ID: "test", Enabled: true}
	for i, name := range []string{"NBC WEEK", "WEEK-TV HD", "ABC WHOI", "WABC", "KNBC", "ION KXYZ", "WXTV", "AZ | Peoria | ABC"} {
		p.Streams = append(p.Streams, Source{ID: fmt.Sprint(i), Provider: p.ID, Name: name, Group: "US Locals"})
	}
	s.Providers[p.ID] = p
	now := time.Now()
	counts := func() map[string]int {
		l := newLineup(s, nil, now)
		out := map[string]int{}
		for _, ch := range l.channels() {
			out[l.category(ch).Name]++
		}
		return out
	}
	rebuild(s, now)
	if got := counts(); got["Locals"] != 2 || got["National ABC"] != 2 || got["National NBC"] != 1 || got["National Other"] != 1 || len(got) != 4 {
		t.Fatalf("wrong local lineup: %v", got)
	}
	if s.Categories["us-local:illinois:nbc"] != nil {
		t.Fatal("obsolete state category remains")
	}
	p.Streams = append(p.Streams, Source{ID: "city", Provider: p.ID, Name: "US | IL | Bloomington | ABC", Group: "US Locals"})
	rebuild(s, now)
	if got := counts(); got["Locals"] != 2 {
		t.Fatalf("city-only duplicate did not merge with its home-market network: %v", got)
	}
	p.Streams = p.Streams[:len(p.Streams)-1]
	s.Settings.ZIP = ""
	rebuild(s, now)
	if got := counts(); s.Categories["locals"] != nil || got["National ABC"] != 3 || got["National NBC"] != 2 || got["National Other"] != 1 || len(got) != 3 {
		t.Fatalf("wrong lineup without a home market: %v", got)
	}
}

func TestLocalNetworkDoesNotMergeSubservice(t *testing.T) {
	s := newState()
	s.Settings.Market = "Peoria–Bloomington"
	s.Providers["p"] = &Provider{ID: "p", Enabled: true, Streams: []Source{
		{ID: "main", Provider: "p", Name: "PBS WTVP", Group: "US Locals"},
		{ID: "kids", Provider: "p", Name: "IL | Peoria | PBS Kids", Group: "US Locals"},
	}}
	rebuild(s, time.Now())
	if len(s.Channels) != 2 {
		t.Fatalf("PBS Kids merged into local PBS: %+v", s.Channels)
	}
}

func TestSharedCallsignDoesNotMergeDifferentNetworks(t *testing.T) {
	s := newState()
	s.Providers["p"] = &Provider{ID: "p", Enabled: true, Streams: []Source{
		{ID: "abc", Provider: "p", Name: "US ABC 25 (WEEK-DT2) Peoria", Group: "USA | ABC Locals", TVG: "ABCWEEKDT2.us"},
		{ID: "nbc", Provider: "p", Name: "US NBC 25 (WEEK) Peoria", Group: "USA | NBC Locals", TVG: "NBCWEEK.us"},
		{ID: "cw", Provider: "p", Name: "US CW (WEEK) Peoria", Group: "USA | CW Locals", TVG: "CWWEEKDT3.us"},
	}}
	rebuild(s, time.Now())
	if len(s.Channels) != 3 {
		t.Fatalf("shared WEEK callsign merged different networks: %+v", s.Channels)
	}
	for _, ch := range s.Channels {
		if len(ch.Sources) != 1 {
			t.Fatalf("network subchannel has %d sources in %+v", len(ch.Sources), ch)
		}
	}
}

func TestSharedCallsignKeepsIDsWhenFirstAffiliateRenumbers(t *testing.T) {
	s := newState()
	p := &Provider{ID: "p", Enabled: true, Streams: []Source{
		{ID: "p:1", Provider: "p", Name: "US ABC 25 (WEEK-DT2) Peoria", Group: "USA | ABC Locals"},
		{ID: "p:2", Provider: "p", Name: "US NBC 25 (WEEK) Peoria", Group: "USA | NBC Locals"},
	}}
	s.Providers[p.ID] = p
	now := time.Now()
	rebuild(s, now)
	abc, nbc := s.Identities["source:p:1"], s.Identities["source:p:2"]
	if abc == 0 || nbc == 0 || abc == nbc {
		t.Fatalf("expected distinct affiliate IDs, got ABC=%d NBC=%d", abc, nbc)
	}
	// Preserve only the identity keys written by older builds.
	for key := range s.Identities {
		if strings.HasPrefix(key, "affiliate:") {
			delete(s.Identities, key)
		}
	}
	s.Identities["station:WEEK:::WEEK"] = nbc
	p.Streams[0].ID = "p:3"
	rebuild(s, now)
	if gotABC, gotNBC := s.Identities["source:p:3"], s.Identities["source:p:2"]; gotABC != abc || gotNBC != nbc {
		t.Fatalf("affiliate IDs changed after renumbering: ABC %d -> %d, NBC %d -> %d", abc, gotABC, nbc, gotNBC)
	}
}

func TestSubchannelWithoutNetworkMatchesExactTVGNotParentStation(t *testing.T) {
	s := newState()
	s.Providers["a"] = &Provider{ID: "a", Enabled: true, Priority: 10, Streams: []Source{
		{ID: "a:1", Provider: "a", Name: "US PBS WTVP Peoria", Group: "USA | PBS Locals", TVG: "WTVP.us"},
		{ID: "a:2", Provider: "a", Name: "US ABC (WTVP-DT2) Peoria", Group: "USA | ABC Locals", TVG: "WTVPDT2.us"},
	}}
	s.Providers["b"] = &Provider{ID: "b", Enabled: true, Streams: []Source{
		{ID: "b:1", Provider: "b", Name: "US WTVP-DT2 Peoria", Group: "USA | Locals", TVG: "WTVPDT2.us"},
		{ID: "b:2", Provider: "b", Name: "US WTVP-DT3 Peoria", Group: "USA | Locals"},
	}}
	rebuild(s, time.Now())
	parent, affiliate := s.Identities["source:a:1"], s.Identities["source:a:2"]
	backup, unrelated := s.Identities["source:b:1"], s.Identities["source:b:2"]
	if parent == 0 || affiliate == 0 || unrelated == 0 || backup != affiliate || affiliate == parent || unrelated == parent || unrelated == affiliate {
		t.Fatalf("expected only matching TVG sources to merge, got parent=%d affiliate=%d backup=%d unrelated=%d", parent, affiliate, backup, unrelated)
	}
}

func TestLegacySubchannelKeepsIDWhenSourceRenumbers(t *testing.T) {
	s := newState()
	src := Source{ID: "p:1", Provider: "p", Name: "US WTVP-DT2 Peoria", Group: "USA | Locals", TVG: "WTVPDT2.us"}
	const oldID, parentID = 37, 38
	parent := Source{ID: "p:2", Provider: "p", Name: "US PBS WTVP Peoria", Group: "USA | PBS Locals", TVG: "WTVP.us"}
	s.Channels = []Channel{{ID: oldID, Sources: []Source{src}}, {ID: parentID, Sources: []Source{parent}}}
	s.Identities = map[string]int{
		"source:p:1": oldID, "source:p:2": parentID,
		"tvg:wtvpdt2us:::WTVP": oldID, "station:WTVP:::WTVP": parentID,
	}
	s.NextChannel = parentID + 1
	s.HiddenChannels[oldID] = true
	s.Categories["reviewed"] = &Category{Key: "reviewed", Name: "Reviewed"}
	s.ChannelCategories[oldID] = "reviewed"
	src.ID = "p:3"
	s.Providers["p"] = &Provider{ID: "p", Enabled: true, Streams: []Source{src, parent}}

	rebuild(s, time.Now())
	ch := findChannel(s, oldID)
	if ch == nil || len(ch.Sources) != 1 || ch.Sources[0].ID != src.ID {
		t.Fatalf("legacy subchannel ID %d not retained; new source got %d", oldID, s.Identities["source:p:3"])
	}
	if !s.channelHidden(*ch) || !slices.Contains(ch.Categories, "reviewed") || s.Identities["source:p:2"] != parentID {
		t.Fatalf("saved placement or visibility was lost, or the parent ID changed: %+v", ch)
	}
}

func TestUnlabeledSubchannelNameFormatsMerge(t *testing.T) {
	s := newState()
	s.Providers["a"] = &Provider{ID: "a", Enabled: true, Streams: []Source{
		{ID: "a:1", Provider: "a", Name: "US WTVP-DT2 Peoria", Group: "USA | Locals"},
	}}
	s.Providers["b"] = &Provider{ID: "b", Enabled: true, Streams: []Source{
		{ID: "b:1", Provider: "b", Name: "US WTVP.2 Peoria", Group: "USA | Locals"},
	}}
	now := time.Now()
	rebuild(s, now)
	if len(s.Channels) != 1 || len(s.Channels[0].Sources) != 2 {
		t.Fatalf("expected one channel with two sources, got %d channels", len(s.Channels))
	}
	id := s.Channels[0].ID
	s.Providers["b"].Streams = append(s.Providers["b"].Streams,
		Source{ID: "b:2", Provider: "b", Name: "US WTVP Peoria", Group: "USA | Locals"},
		Source{ID: "b:3", Provider: "b", Name: "US WTVP-DT3 Peoria", Group: "USA | Locals"},
	)
	rebuild(s, now)
	ch := findChannel(s, id)
	if len(s.Channels) != 3 || ch == nil || len(ch.Sources) != 2 {
		t.Fatalf("expected subchannel 2 to remain separate from the parent and subchannel 3; got %+v", s.Channels)
	}
}

func TestUntimedMatchupsInEvents(t *testing.T) {
	now := time.Date(2026, 6, 2, 15, 0, 0, 0, time.UTC)
	s := newState()
	s.Providers["a"] = &Provider{ID: "a", Enabled: true, Priority: 10, Streams: []Source{
		{ID: "a1", Provider: "a", Name: "US|NFHS Live 19:30 - Rivér Hawks vs. West High FHD", Group: "US NFHS"},
		{ID: "a2", Provider: "a", Name: "NFHS 2: No event scheduled", Group: "US Events"},
		{ID: "a3", Provider: "a", Name: "NFHS 3", Group: "US Events"},
		{ID: "a4", Provider: "a", Name: "NFHS 4: TBA vs. TBD", Group: "US Events"},
		{ID: "a5", Provider: "a", Name: "NFHS 5: Eagles vs. Owls 2026-06-02 10:00 UTC", Group: "US Events"},
		{ID: "a6", Provider: "a", Name: "NFHS 6: Varsity Basketball @ 19:30 ET", Group: "US Events"},
	}}
	s.Providers["b"] = &Provider{ID: "b", Enabled: true, Streams: []Source{
		{ID: "b1", Provider: "b", Name: "PPV 123: West High versus River Hawks", Group: "US PPV"},
		{ID: "b2", Provider: "b", Name: "PPV 124: West High @ River Hawks | 19:30 ET", Group: "US PPV"},
	}}
	rebuild(s, now)
	l := newLineup(s, nil, now)
	l.hideIdleSlots = true
	got := l.channels()
	if len(got) != 1 {
		t.Fatalf("expected only the named matchup, got %+v", got)
	}
	c := got[0]
	if c.Name != "NFHS: Rivér Hawks vs West High" || c.Event != nil || len(c.Sources) != 3 || !l.playable(c) || l.category(c).Key != "events" {
		t.Fatalf("unexpected matchup or missing backup: %+v", c)
	}
	if len(newLineup(s, []string{}, now).channels()) != 0 {
		t.Fatal("matchup bypassed device category selection")
	}
	m3u := string(playlistPayload(l, "http://chanmesh.test", "fixture", "fixture-only", ".ts"))
	if strings.Count(m3u, "#EXTINF:") != 1 || !strings.Contains(m3u, c.Name) || !strings.Contains(m3u, `group-title="PPV / Events"`) {
		t.Fatalf("unexpected matchup playlist: %s", m3u)
	}
	var cache GuideCache
	for _, date := range []string{"20260602", "20260603"} {
		raw, _ := cache.get(s, now, nil)
		next := now.AddDate(0, 0, 1).Format("20060102")
		want := fmt.Sprintf(`<programme start="%s000000 +0000" stop="%s000000 +0000" channel="%s"><title>Rivér Hawks vs West High</title></programme>`, date, next, tvgID(c.ID))
		if !strings.Contains(string(raw), want) {
			t.Fatalf("missing all-day team placeholder: %s", raw)
		}
		now = now.AddDate(0, 0, 1)
	}
	s.Providers["a"].Streams[0].Name = "NFHS 81: Rivér Hawks vs. West High 2026-06-04 19:30 UTC"
	s.Providers["b"].Streams = nil
	rebuild(s, now)
	l.now = now
	got = l.channels()
	if len(got) != 1 || got[0].ID != c.ID || got[0].Event == nil || got[0].UntimedMatchup != "" || got[0].Name != "NFHS: Rivér Hawks vs. West High" {
		t.Fatalf("provider rename did not replace the placeholder with the scheduled event: %+v", got)
	}
}

func loadPrivateCatalog(t *testing.T) (*State, time.Time, int) {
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
	return s, now, lines
}

func TestPrivateCatalog(t *testing.T) {
	s, now, lines := loadPrivateCatalog(t)
	count := map[string]int{}
	groupCount := map[string]int{}
	idle, unnamedEvent := 0, 0
	untimedCandidates, untimedWithoutTeams := 0, 0
	rebuild(s, now)
	for _, p := range s.Providers {
		groups, decisions := providerLanguage(p, s.Rules, s.Settings.IncludeSpanish)
		for _, group := range groups {
			groupCount[group.Decision]++
		}
		for _, decision := range decisions {
			count[decision]++
		}
		for _, src := range p.Streams {
			if decisions[src.ID] == "keep" && isEvent(src) && len(p.Guide[strings.ToLower(strings.TrimSpace(src.TVG))]) == 0 {
				if emptyEvent.MatchString(src.Name) {
					idle++
				} else if numberedEvent.MatchString(src.Name) && namedEvent(src.Name, now).Start.IsZero() {
					unnamedEvent++
				}
				if !alwaysOn(src) && !emptyEvent.MatchString(src.Name) && matchup.MatchString(src.Name) && namedEvent(src.Name, now).Start.IsZero() {
					untimedCandidates++
					if _, key := untimedMatchup(src.Name); key == "" {
						untimedWithoutTeams++
					}
				}
			}
		}
	}
	for i, review := range s.Reviews {
		t.Logf("review group %d: streams=%d english=%d non_english=%d (%s)", i+1, review.Count, review.English, review.NonEnglish, review.Reason)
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
	t.Logf("event inputs: explicit_idle=%d unidentified_numbered_slots=%d", idle, unnamedEvent)
	t.Logf("untimed matchup inputs: candidates=%d without_two_named_teams=%d", untimedCandidates, untimedWithoutTeams)
	type bucket struct{ Channels, Singleton, NoGuide int }
	totals := map[string]bucket{}
	exported := newLineup(s, nil, now)
	exportedTotals := map[string]int{}
	untimedChannels, untimedSources := 0, 0
	otherGroups := map[string]bool{}
	for _, c := range s.Channels {
		primary := primaryCategory(s, c)
		key := "hidden"
		if primary != nil {
			key = primary.Key
		}
		switch {
		case localCategory(key):
			key = "us-local"
		case strings.HasPrefix(key, "provider:"):
			otherGroups[key] = true
			key = "other provider groups"
		case strings.HasPrefix(key, "sports:"):
			key = "sports"
		}
		v := totals[key]
		v.Channels++
		if len(c.Sources) == 1 {
			v.Singleton++
		}
		if len(c.Guide) == 0 {
			v.NoGuide++
		}
		totals[key] = v
		if cat := exported.category(c); cat != nil {
			if c.UntimedMatchup != "" {
				untimedChannels++
				untimedSources += len(c.Sources)
			}
			k := cat.Key
			switch {
			case localCategory(k):
				k = "us-local"
			case strings.HasPrefix(k, "provider:"):
				k = "other provider groups"
			case strings.HasPrefix(k, "sports:"):
				k = "sports"
			}
			exportedTotals[k]++
		}
	}
	t.Logf("default untimed matchups: channels=%d sources=%d", untimedChannels, untimedSources)
	keys := make([]string, 0, len(totals))
	for key := range totals {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		v := totals[key]
		t.Logf("category %s: channels=%d singleton=%d no_guide=%d", key, v.Channels, v.Singleton, v.NoGuide)
		t.Logf("default category %s: channels=%d", key, exportedTotals[key])
	}
	t.Logf("remaining provider-defined categories=%d", len(otherGroups))
	out := playlistPayload(exported, "http://chanmesh.test", "fixture", "fixture-preview-password", ".ts")
	var cache GuideCache
	raw, gzip := cache.get(s, now, nil)
	t.Logf("exports: m3u_bytes=%d playlist_rows=%d xmltv_bytes=%d xmltv_gzip_bytes=%d programmes=%d", len(out), strings.Count(string(out), "#EXTINF:"), len(raw), len(gzip), strings.Count(string(raw), "<programme "))
}
