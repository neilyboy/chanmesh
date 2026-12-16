package main

import (
	"crypto/sha256"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAnonymousM3UEventSlotsAreIngested(t *testing.T) {
	raw := []byte("#EXTM3U\n#EXTINF:-1 group-title=\"US NFHS Events\",\nhttp://fixture.test/idle\n#EXTINF:-1,\nhttp://fixture.test/unknown\n")
	got, _, err := parseM3U(raw, Provider{ID: "fixture"})
	if err != nil || len(got) != 1 || got[0].URL != "http://fixture.test/idle" {
		t.Fatalf("expected only the known anonymous event slot, got %+v (err %v)", got, err)
	}
}

func TestScheduledSlotKeepsIdlePlaybackID(t *testing.T) {
	start := time.Date(2026, 6, 2, 12, 0, 0, 0, time.UTC)
	for _, tc := range []string{"title", "XMLTV"} {
		t.Run(tc, func(t *testing.T) {
			s := newState()
			p := &Provider{ID: "a", Enabled: true, Streams: []Source{
				{ID: "slot", Provider: "a", Group: "US NFHS", Name: "NFHS 4", TVG: "slot"},
			}}
			s.Providers["a"] = p
			rebuild(s, start)
			id := s.Channels[0].ID
			if tc == "title" {
				p.Streams[0].Name = "NFHS 4: Hawks vs Owls (2026-06-02 12:00 UTC)"
			} else {
				p.Guide = map[string][]Programme{"slot": {{Start: start, Stop: start.Add(time.Hour), Title: "Hawks vs Owls"}}}
			}
			for range 2 {
				rebuild(s, start)
				ch := findChannel(s, id)
				if l := newLineup(s, nil, start); ch == nil || ch.Event == nil || !l.playable(*ch) {
					t.Fatalf("saved channel ID %d did not follow the active game", id)
				}
			}
		})
	}
}

func TestArchivedGuideDoesNotHideUntimedMatchup(t *testing.T) {
	now := time.Date(2026, 6, 2, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		live bool
	}{
		{"archive only", false},
		{"archive and live", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newState()
			guide := []Programme{{Start: now.Add(-24 * time.Hour), Stop: now.Add(-23 * time.Hour), Title: "Eagles vs Foxes"}}
			if tc.live {
				guide = append(guide, Programme{Start: now, Stop: now.Add(time.Hour), Title: "Hawks vs Owls"})
			}
			s.Providers["p"] = &Provider{ID: "p", Enabled: true, Kind: "xtream", Streams: []Source{
				{ID: "p:17", Provider: "p", Group: "US NFHS", Name: "NFHS 2: Hawks vs Owls", TVG: "slot", ArchiveDays: 2},
			}, Guide: map[string][]Programme{"slot": guide}}
			rebuild(s, now)
			channels := newLineup(s, nil, now).channels()
			if len(channels) != 1 || channels[0].IdleSlot != nil || !strings.Contains(channels[0].Name, "Hawks vs Owls") || (channels[0].Event != nil) != tc.live {
				t.Fatalf("expected one visible matchup (scheduled=%t), got %+v", tc.live, channels)
			}
		})
	}
}

func TestFinishedGuideMatchupDoesNotReturnAsUntimed(t *testing.T) {
	now := time.Date(2026, 6, 2, 12, 0, 0, 0, time.UTC)
	s := newState()
	s.Providers["p"] = &Provider{ID: "p", Enabled: true, Kind: "xtream", Streams: []Source{
		{ID: "p:17", Provider: "p", Group: "US NFHS", Name: "NFHS 2: Hawks vs Owls", TVG: "slot", ArchiveDays: 2},
	}, Guide: map[string][]Programme{"slot": {{Start: now, Stop: now.Add(time.Hour), Title: "Owls vs Hawks"}}}}
	rebuild(s, now)
	if channels := newLineup(s, nil, now).channels(); len(channels) != 1 || channels[0].Event == nil {
		t.Fatalf("expected the matchup to be live: %+v", channels)
	}
	now = now.Add(time.Hour)
	rebuild(s, now)
	for _, ch := range newLineup(s, nil, now).channels() {
		if ch.IdleSlot == nil {
			t.Fatalf("finished matchup resurfaced: %+v", ch)
		}
	}
}

func TestPreviousDaysMatchupDoesNotHideRematch(t *testing.T) {
	now := time.Date(2026, 6, 2, 21, 0, 0, 0, time.UTC)
	s := newState()
	s.Providers["p"] = &Provider{ID: "p", Enabled: true, Kind: "xtream", Streams: []Source{
		{ID: "p:17", Provider: "p", Group: "US NFHS", Name: "NFHS 2: Hawks vs Owls 8:30 PM ET", TVG: "slot", ArchiveDays: 2},
	}, Guide: map[string][]Programme{"slot": {{
		Start: time.Date(2026, 6, 2, 0, 30, 0, 0, time.UTC),
		Stop:  time.Date(2026, 6, 2, 2, 30, 0, 0, time.UTC),
		Title: "Owls vs Hawks",
	}}}}
	rebuild(s, now)
	channels := newLineup(s, nil, now).channels()
	if len(channels) != 1 || channels[0].UntimedMatchup != "Hawks vs Owls" || channels[0].IdleSlot != nil {
		t.Fatalf("yesterday's 8:30 PM ET guide entry hid today's rematch: %+v", channels)
	}
}

func TestOvernightFinishedGuideMatchupDoesNotReturnAsUntimed(t *testing.T) {
	start := time.Date(2026, 6, 2, 3, 30, 0, 0, time.UTC) // 11:30 PM ET
	stop := start.Add(time.Hour)
	s := newState()
	s.Providers["p"] = &Provider{ID: "p", Enabled: true, Kind: "xtream", Streams: []Source{
		{ID: "p:17", Provider: "p", Group: "US NFHS", Name: "NFHS 2: Hawks vs Owls 11:30 PM ET", TVG: "slot", ArchiveDays: 2},
	}, Guide: map[string][]Programme{"slot": {{Start: start, Stop: stop, Title: "Owls vs Hawks"}}}}
	rebuild(s, stop)
	channels := newLineup(s, nil, stop).channels()
	if len(channels) != 1 || channels[0].IdleSlot == nil {
		t.Fatalf("matchup that finished after midnight resurfaced: %+v", channels)
	}
}

func TestOvernightGuideListingDoesNotHideNextRematch(t *testing.T) {
	start := time.Date(2026, 6, 2, 3, 30, 0, 0, time.UTC) // 11:30 PM ET on June 1
	now := time.Date(2026, 6, 3, 3, 0, 0, 0, time.UTC)    // 11:00 PM ET on June 2
	s := newState()
	s.Providers["p"] = &Provider{ID: "p", Enabled: true, Kind: "xtream", Streams: []Source{
		{ID: "p:17", Provider: "p", Group: "US NFHS", Name: "NFHS 2: Hawks vs Owls 11:30 PM ET", TVG: "slot", ArchiveDays: 2},
	}, Guide: map[string][]Programme{"slot": {{Start: start, Stop: start.Add(time.Hour), Title: "Owls vs Hawks"}}}}
	rebuild(s, now)
	channels := newLineup(s, nil, now).channels()
	if len(channels) != 1 || channels[0].UntimedMatchup != "Hawks vs Owls" || channels[0].IdleSlot != nil {
		t.Fatalf("the previous night's game hid today's rematch: %+v", channels)
	}
}

func TestIdleSlotsExportAndDeviceOptOut(t *testing.T) {
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	if err := store.update(func(s *State) error {
		for _, user := range []string{"living-room", "other"} {
			s.Devices[user] = sha256.Sum256([]byte("fixture-device"))
		}
		s.Providers["a"] = &Provider{ID: "a", Enabled: true, Priority: 10, Streams: []Source{
			{ID: "a1", Provider: "a", Group: "US NFHS", Name: "NFHS Event 12: Off Air"},
			{ID: "a2", Provider: "a", Group: "US NFHS", Name: "NFHS 2"},
			{ID: "a3", Provider: "a", Group: "US ESPN+ Events", Name: "ESPN+ 3: Event has ended"},
			{ID: "a4", Provider: "a", Group: "US Peacock Events", Name: "Feed 4"},
			{ID: "a5", Provider: "a", Group: "US Paramount+", Name: "TBA"},
			{ID: "a6", Provider: "a", Group: "US PPV Events", Name: "PPV 12"},
			{ID: "a7", Provider: "a", Group: "US Events", Name: "No event"},
			{ID: "a8", Provider: "a", Group: "France Events", Name: "No game scheduled", Language: "fra"},
		}}
		s.Providers["b"] = &Provider{ID: "b", Enabled: true, Streams: []Source{
			{ID: "b1", Provider: "b", Group: "US NFHS", Name: "NFHS 012: No event"},
			{ID: "b6", Provider: "b", Group: "US PPV Events", Name: "PPV 12"},
			{ID: "b7", Provider: "b", Group: "US Events", Name: "No event"},
		}}
		rebuild(s, time.Now())
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	app := &App{store: store, admin: sha256.Sum256([]byte("fixture-admin"))}
	h := app.handler()
	request := func(method, path, body string) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if method == "PUT" {
			r.SetBasicAuth("admin", "fixture-admin")
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	credentials := "username=living-room&password=fixture-device"
	m3u := request("GET", "/output/m3u?"+credentials, "")
	for _, group := range []string{"ESPN+ Events", "NFHS Events", "PPV Events", "Peacock Events", "Paramount+ Events", "Other Events"} {
		if !strings.Contains(m3u, `group-title="`+group+`" chanmesh-idle="1"`) {
			t.Errorf("missing service group %s", group)
		}
	}
	if strings.Count(m3u, "#EXTINF") != 9 || strings.Index(m3u, `,NFHS 2`) >= strings.Index(m3u, `,NFHS Event 12: Off Air`) {
		t.Fatalf("slots incorrectly sorted, deduplicated, or language-filtered: %s", m3u)
	}
	x := request("GET", "/player_api.php?action=get_live_streams&"+credentials, "")
	if first, last := strings.Index(x, `"name":"NFHS 2"`), strings.Index(x, `"name":"NFHS Event 12: Off Air"`); first < 0 || last <= first {
		t.Fatalf("Xtream did not sort slots: %s", x)
	}
	checkGuide := func(user string, want bool) {
		t.Helper()
		xml := request("GET", "/output/epg?username="+user+"&password=fixture-device", "")
		if strings.Contains(xml, "<title>NFHS Event 12: Off Air</title>") != want {
			t.Errorf("idle placeholder for %s: want %v; got %s", user, want, xml)
		}
	}
	checkGuide("living-room", true)
	request("PUT", "/api/devices/living-room/idle-slots", `{"IncludeIdleEventSlots":false}`)
	checkGuide("living-room", false)
	checkGuide("other", true)
	request("PUT", "/api/devices/living-room/idle-slots", `{"IncludeIdleEventSlots":true}`)
	checkGuide("living-room", true)

	if err := store.update(func(s *State) error {
		s.Providers["a"].Streams[1].Name = "NFHS 2: Hawks vs Owls"
		rebuild(s, time.Now())
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	m3u = request("GET", "/output/m3u?"+credentials, "")
	if !strings.Contains(m3u, `group-title="PPV / Events",NFHS: Hawks vs Owls`) || strings.Contains(m3u, `chanmesh-idle="1",NFHS 2`) {
		t.Fatalf("renamed slot did not move into Events: %s", m3u)
	}
}

func TestSyntheticIdleSlotHonorsMergeAndSplitAssignments(t *testing.T) {
	start := time.Date(2026, 6, 2, 12, 0, 0, 0, time.UTC)
	s := newState()
	s.Providers["a"] = &Provider{ID: "a", Enabled: true, Streams: []Source{
		{ID: "a4", Provider: "a", Group: "US NFHS", Name: "NFHS 4: Hawks vs Owls (2026-06-02 12:00 UTC)"},
		{ID: "a5", Provider: "a", Group: "US NFHS", Name: "NFHS 5: Jays vs Eagles (2026-06-02 12:00 UTC)"},
	}}
	rebuild(s, start)
	target := s.Identities["source:a4:idle"]
	active := s.Identities["source:a4"]
	s.Forced["a4:idle"], s.Forced["a5:idle"] = target, target
	rebuild(s, start)
	if ch := findChannel(s, target); ch == nil || ch.IdleSlot == nil || len(ch.Sources) != 2 {
		t.Fatal("synthetic idle merge assignment was ignored")
	}
	split := s.NextChannel
	s.NextChannel++
	s.Forced["a5:idle"] = split
	rebuild(s, start)
	if ch := findChannel(s, split); ch == nil || ch.IdleSlot == nil || len(ch.Sources) != 1 || ch.Sources[0].ID != "a5:idle" {
		t.Fatal("synthetic idle split assignment was ignored")
	}
	if ch := findChannel(s, active); ch == nil || ch.Event == nil || len(ch.Sources) != 1 || ch.Sources[0].ID != "a4" {
		t.Fatal("idle assignments changed the scheduled event")
	}
}
