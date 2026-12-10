package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestAdultFeedsDoNotEnterDeviceLineup(t *testing.T) {
	now := time.Date(2026, 6, 2, 14, 0, 0, 0, time.UTC)
	s := newState()
	s.Settings.Include247 = true
	s.Providers["a"] = &Provider{ID: "a", Enabled: true, Streams: []Source{
		{ID: "a1", Provider: "a", Group: "UK | Adult 24/7", Name: "Endless Stories"},
		{ID: "a2", Provider: "a", Group: "UK | 18+ PPV", Name: "Fictional Awards (2026-06-02 14:00 UTC)"},
		{ID: "a3", Provider: "a", Group: "UK | 24/7", Name: "Endless Stories"},
	}}
	rebuild(s, now)
	got := newLineup(s, []string{"247", "events"}, now).channels()
	if len(got) != 1 || len(got[0].Sources) != 1 || got[0].Sources[0].ID != "a3" {
		t.Fatalf("expected only the non-adult 24/7 feed, got %+v", got)
	}
}

func TestExplicitlyIdleSourcesAreRetainedRegardlessOfGroupOrGuide(t *testing.T) {
	now := time.Date(2026, 6, 2, 14, 0, 0, 0, time.UTC)
	s := newState()
	s.Providers["a"] = &Provider{ID: "a", Enabled: true, Streams: []Source{
		{ID: "a1", Provider: "a", Group: "UK | DAZN", Name: "DAZN 01: Off Air"},
		{ID: "a2", Provider: "a", Group: "UK | Sports", Name: "Feed 4 - Placeholder", TVG: "feed4"},
		{ID: "a3", Provider: "a", Group: "UK | DAZN", Name: "DAZN 2"},
	}, Guide: map[string][]Programme{"feed4": {{Title: "Cycling roundup", Start: now, Stop: now.Add(time.Hour)}}}}
	rebuild(s, now)
	if len(s.Channels) != 3 || s.Channels[0].IdleSlot == nil || s.Channels[1].IdleSlot == nil || s.Channels[2].Name != "DAZN 2" || s.Channels[2].IdleSlot != nil {
		t.Fatalf("explicit placeholders should stay separate from regular channels: %+v", s.Channels)
	}
}

func TestSportsBrandAloneDoesNotCreateAnEvent(t *testing.T) {
	now := time.Date(2026, 6, 2, 14, 0, 0, 0, time.UTC)
	s := newState()
	s.Providers["a"] = &Provider{ID: "a", Enabled: true, Streams: []Source{
		{ID: "a1", Provider: "a", Group: "UK | DAZN", Name: "DAZN 1"},
		{ID: "a2", Provider: "a", Group: "UK | DAZN", Name: "DAZN 2", TVG: "dazn2"},
		{ID: "a3", Provider: "a", Group: "UK | DAZN", Name: "DAZN PPV 3"},
	}, Guide: map[string][]Programme{"dazn2": {{Title: "Cycling roundup", Start: now, Stop: now.Add(time.Hour)}}}}
	rebuild(s, now)
	got := newLineup(s, nil, now.Add(2*time.Hour)).channels()
	if len(got) != 3 || got[0].Name != "DAZN 1" || got[1].Name != "DAZN 2" || len(got[1].Guide) != 1 || got[2].IdleSlot == nil {
		t.Fatalf("expected both continuous channels and the separate PPV slot, got %+v", got)
	}
}

func TestUnnamedEventSlotAdvancesWithoutRebuild(t *testing.T) {
	now := time.Date(2026, 6, 2, 14, 0, 0, 0, time.UTC)
	cutover := now.Add(5 * time.Minute)
	stop := now.Add(10 * time.Minute)
	s := newState()
	s.Providers["a"] = &Provider{ID: "a", Enabled: true, Streams: []Source{
		{ID: "a1", Provider: "a", Group: "UK | PPV", Name: "PPV 12", TVG: "slot12"},
	}, Guide: map[string][]Programme{"slot12": {
		{Title: "Fictional Awards", Start: now, Stop: cutover},
		{Title: "Fictional Conference", Start: cutover, Stop: stop},
	}}}
	rebuild(s, now)
	var cache GuideCache
	for _, tc := range []struct {
		at    time.Time
		title string
	}{{now, "Fictional Awards"}, {cutover, "Fictional Conference"}, {stop, ""}} {
		l := newLineup(s, nil, tc.at)
		m3u := string(playlistPayload(l, "http://chanmesh.test", "fixture", "fixture", ".ts"))
		xmltv, _ := cache.get(s, tc.at, nil)
		if tc.title == "" {
			if !strings.Contains(m3u, `chanmesh-idle="1",PPV 12`) || !strings.Contains(string(xmltv), "<title>PPV 12</title>") || strings.Contains(string(xmltv), "Fictional") {
				t.Fatal("expected the idle slot instead of the expired game")
			}
		} else if !strings.Contains(m3u, tc.title) || strings.Count(string(xmltv), tc.title) != 2 {
			t.Fatalf("expected %q in both lineup and guide", tc.title)
		}
	}
}

func TestRotatingSlotDedupeKeepsTheNextEventSeparate(t *testing.T) {
	now := time.Date(2026, 6, 2, 14, 0, 0, 0, time.UTC)
	next, stop := now.Add(time.Hour), now.Add(2*time.Hour)
	s := newState()
	s.Providers["a"] = &Provider{ID: "a", Enabled: true, Streams: []Source{
		{ID: "a1", Provider: "a", Group: "UK | PPV", Name: "PPV 12", TVG: "slot12"},
	}, Guide: map[string][]Programme{"slot12": {
		{Title: "Fictional Awards", Start: now, Stop: next},
		{Title: "Fictional Conference", Start: next, Stop: stop},
	}}}
	s.Providers["b"] = &Provider{ID: "b", Enabled: true, Streams: []Source{
		{ID: "b1", Provider: "b", Group: "UK | PPV", Name: "Fictional Awards (2026-06-02 14:00 UTC)"},
	}}
	rebuild(s, now)
	l := newLineup(s, nil, now)
	got := l.channels()
	if len(got) != 2 || got[0].Name != "Fictional Awards" || len(got[0].Sources) != 2 || got[1].Name != "Fictional Conference" || len(got[1].Sources) != 1 {
		t.Fatalf("expected one combined event and one separate event, got %+v", got)
	}
	if !l.playable(got[0]) || l.playable(got[1]) {
		t.Fatal("only the active event should be playable")
	}
	l = newLineup(s, nil, next)
	l.hideIdleSlots = true
	if active := l.channels(); len(active) != 1 || active[0].ID != got[1].ID || !l.playable(active[0]) {
		t.Fatalf("wrong event after cutover: %+v", active)
	}
}

func TestEventTitlePrefixKeepsDistinctEventsSeparate(t *testing.T) {
	now := time.Date(2026, 6, 2, 14, 0, 0, 0, time.UTC)
	s := newState()
	for id, title := range map[string]string{"a": "Boxing: Main Event", "b": "MMA: Main Event"} {
		s.Providers[id] = &Provider{ID: id, Enabled: true, Streams: []Source{
			{ID: id + "1", Provider: id, Group: "UK | PPV", Name: title + " (2026-06-02 14:00 UTC)"},
		}}
	}
	rebuild(s, now)
	got := newLineup(s, nil, now).channels()
	if len(got) != 2 || got[0].Name != "Boxing: Main Event" || got[1].Name != "MMA: Main Event" {
		t.Fatalf("distinct events collapsed: %+v", got)
	}
}

func TestRotatingSlotHonorsExistingAssignments(t *testing.T) {
	now := time.Date(2026, 6, 2, 14, 0, 0, 0, time.UTC)
	next := now.Add(time.Hour)
	for _, tc := range []struct {
		name         string
		slotID       int
		liveChannels int
	}{{"merge", 42, 1}, {"split", 43, 2}} {
		t.Run(tc.name, func(t *testing.T) {
			s := newState()
			s.NextChannel = 44
			s.Forced["a1"], s.Forced["b1"] = tc.slotID, 42
			s.Providers["a"] = &Provider{ID: "a", Enabled: true, Streams: []Source{
				{ID: "a1", Provider: "a", Group: "UK | PPV", Name: "PPV 12", TVG: "slot12"},
			}, Guide: map[string][]Programme{"slot12": {
				{Title: "Fictional Awards", Start: now, Stop: next},
				{Title: "Fictional Conference", Start: next, Stop: next.Add(time.Hour)},
			}}}
			s.Providers["b"] = &Provider{ID: "b", Enabled: true, Streams: []Source{
				{ID: "b1", Provider: "b", Group: "UK | PPV", Name: "Fictional Awards (2026-06-02 14:00 UTC)"},
			}}
			rebuild(s, now)
			l := newLineup(s, nil, now)
			live := 0
			for _, ch := range l.channels() {
				if l.playable(ch) {
					live++
				} else if ch.Name != "Fictional Conference" || ch.ID == tc.slotID {
					t.Fatalf("future listing was merged into the active one: %+v", ch)
				}
			}
			ch := findChannel(s, tc.slotID)
			if live != tc.liveChannels || ch == nil || ch.Sources[0].Provider != "a" {
				t.Fatalf("saved assignment not applied: %d playable channels, assigned channel %+v", live, ch)
			}
			if tc.name == "merge" {
				s.Providers["b"].Priority = 10
				successor := l.channels()[1].ID
				rebuild(s, next)
				l = newLineup(s, nil, next)
				l.hideIdleSlots = true
				got := l.channels()
				if len(got) != 1 || got[0].ID != successor || got[0].Name != "Fictional Conference" ||
					len(got[0].Sources) != 1 || got[0].Sources[0].Provider != "a" || !l.playable(got[0]) {
					t.Fatalf("expired dated source displaced the live successor: %+v", got)
				}
			}
		})
	}
}

func TestSavedSlotMergeOverridesEventKeys(t *testing.T) {
	now := time.Date(2026, 6, 2, 14, 0, 0, 0, time.UTC)
	next := now.Add(time.Hour)
	for _, name := range []string{
		"Fictional Awards (2026-06-02 13:55 UTC)",
		"Fictional Awards Live (2026-06-02 14:00 UTC)",
	} {
		t.Run(name, func(t *testing.T) {
			s := newState()
			s.NextChannel = 43
			s.Forced["a1"], s.Forced["b1"] = 42, 42
			s.Providers["a"] = &Provider{ID: "a", Enabled: true, Streams: []Source{
				{ID: "a1", Provider: "a", Group: "UK | PPV", Name: "PPV 12", TVG: "slot12"},
			}, Guide: map[string][]Programme{"slot12": {
				{Title: "Fictional Awards", Start: now, Stop: next},
				{Title: "Fictional Conference", Start: next, Stop: next.Add(time.Hour)},
			}}}
			s.Providers["b"] = &Provider{ID: "b", Enabled: true, Streams: []Source{
				{ID: "b1", Provider: "b", Group: "UK | PPV", Name: name},
			}}
			rebuild(s, now)
			l := newLineup(s, nil, now)
			got := l.channels()
			merged := findChannel(s, 42)
			if len(got) != 2 || merged == nil || len(merged.Sources) != 2 || !l.playable(*merged) {
				t.Fatalf("expected one manually merged live event and its upcoming successor, got %+v", got)
			}
			if s.Forced["a1"] != 0 || s.Forced[merged.Sources[0].ID] != 42 {
				t.Fatal("slot assignment was not pinned to the merged occurrence")
			}
			// Simulate upgrading a catalog that still stores the legacy source-wide assignment.
			delete(s.Forced, merged.Sources[0].ID)
			s.Forced["a1"] = 42
			rebuild(s, next)
			successor := findChannel(s, got[1].ID)
			if successor == nil || successor.Name != "Fictional Conference" || len(successor.Sources) != 1 ||
				!newLineup(s, nil, next).playable(*successor) {
				t.Fatalf("slot successor inherited the previous manual merge: %+v", successor)
			}
		})
	}
}

func TestPPVLabelDoesNotPreventMatchingItsGuide(t *testing.T) {
	start := time.Date(2026, 6, 2, 14, 0, 0, 0, time.UTC)
	stop := start.Add(5 * time.Hour)
	source := Source{Name: "PPV: Fictional Awards (2026-06-02 14:00 UTC)"}
	event, _, fromGuide, _, _ := scheduledEvent(source, []Programme{{Title: "Fictional Awards", Start: start, Stop: stop}}, start)
	if !fromGuide || event.Title != "Fictional Awards" || !event.Stop.Equal(stop) {
		t.Fatalf("generic PPV label prevented authoritative timing: %+v", event)
	}
}

func TestMergedEventPrefersGuideOverEstimatedEnd(t *testing.T) {
	start := time.Date(2026, 6, 2, 14, 0, 0, 0, time.UTC)
	stop := start.Add(5 * time.Hour)
	s := newState()
	s.Providers["a"] = &Provider{ID: "a", Enabled: true, Priority: 10, Streams: []Source{
		{ID: "a1", Provider: "a", Group: "UK | PPV", Name: "Fictional Awards (2026-06-02 14:00 UTC)"},
	}}
	s.Providers["b"] = &Provider{ID: "b", Enabled: true, Streams: []Source{
		{ID: "b1", Provider: "b", Group: "UK | PPV", Name: "PPV 12", TVG: "slot12"},
	}, Guide: map[string][]Programme{"slot12": {{Title: "Fictional Awards", Start: start, Stop: stop}}}}
	rebuild(s, start)
	got := newLineup(s, nil, start.Add(4*time.Hour)).channels()
	if len(got) != 1 || len(got[0].Sources) != 2 || got[0].Sources[0].ID != "a1" || len(got[0].Guide) != 1 || !got[0].Guide[0].Stop.Equal(stop) {
		t.Fatalf("expected the preferred source and authoritative event time, got %+v", got)
	}
	got = newLineup(s, nil, stop).channels()
	if len(got) != 2 || got[0].IdleSlot == nil || got[1].IdleSlot == nil {
		t.Fatal("ended event did not return to its reusable slots")
	}
}

func TestManualMergeUsesLatestGuideEndAcrossDifferentKeys(t *testing.T) {
	start := time.Date(2026, 6, 2, 14, 0, 0, 0, time.UTC)
	stop := start.Add(5 * time.Hour)
	s := newState()
	s.NextChannel = 43
	s.Providers["a"] = &Provider{ID: "a", Enabled: true, Priority: 10, Streams: []Source{
		{ID: "a1", Provider: "a", Group: "UK | PPV", Name: "Fictional Awards (2026-06-02 14:00 UTC)"},
	}}
	for i, id := range []string{"b", "c"} {
		s.Providers[id] = &Provider{ID: id, Enabled: true, Streams: []Source{
			{ID: id + "1", Provider: id, Group: "UK | PPV", Name: "PPV 12", TVG: "slot12"},
		}, Guide: map[string][]Programme{"slot12": {{
			Title: "Awards Live", Start: start.Add(-5 * time.Minute), Stop: stop.Add(time.Duration(i-1) * time.Hour),
		}}}}
		s.Forced[id+"1"] = 42
	}
	s.Forced["a1"] = 42
	rebuild(s, start)
	l := newLineup(s, nil, stop.Add(-30*time.Minute))
	got := l.channels()
	if len(got) != 1 || len(got[0].Sources) != 3 || !l.playable(got[0]) ||
		len(got[0].Guide) != 1 || !got[0].Guide[0].Stop.Equal(stop) {
		t.Fatalf("manual merge did not use the latest authoritative end: %+v", got)
	}
}

func TestGuideRefreshDoesNotResurrectEndedEvent(t *testing.T) {
	start := time.Date(2026, 6, 2, 14, 0, 0, 0, time.UTC)
	stop := start.Add(time.Hour)
	s := newState()
	s.Providers["a"] = &Provider{ID: "a", Enabled: true, Streams: []Source{
		{ID: "a1", Provider: "a", Group: "UK | PPV", Name: "Fictional Awards (2026-06-02 14:00 UTC)"},
	}}
	s.Providers["b"] = &Provider{ID: "b", Enabled: true, Streams: []Source{
		{ID: "b1", Provider: "b", Group: "UK | PPV", Name: "PPV 12", TVG: "slot12"},
	}, Guide: map[string][]Programme{"slot12": {{Title: "Fictional Awards", Start: start, Stop: stop}}}}
	rebuild(s, start)
	if got := newLineup(s, nil, start).channels(); len(got) != 1 || !got[0].Event.Stop.Equal(stop) {
		t.Fatalf("expected authoritative initial guide, got %+v", got)
	}
	s.Providers["b"].Guide = nil
	rebuild(s, stop)
	for _, got := range newLineup(s, nil, stop).channels() {
		if got.Event != nil || got.IdleSlot == nil {
			t.Fatalf("ended event came back as active after guide refresh: %+v", got)
		}
	}
}

func TestIdleEventGuideKeepsSlotsSeparate(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	s := newState()
	p := &Provider{ID: "test", Enabled: true, Guide: map[string][]Programme{}}
	for i, title := range []string{"TODAYS EVENT HAS ENDED", "Event ended", "No event"} {
		id := fmt.Sprint(i)
		p.Streams = append(p.Streams, Source{ID: id, Provider: p.ID, Name: "ESPN+ EVENT 11" + id, Group: "US Events", TVG: id})
		p.Guide[id] = []Programme{{Start: now, Stop: now.Add(time.Hour), Title: title}}
	}
	p.Streams = append(p.Streams, Source{ID: "dated", Provider: p.ID, Name: "Fight Night 2026-01-01 11:00 UTC", Group: "US Events", TVG: "0"})
	p.Guide["2"] = append(p.Guide["2"], Programme{Start: now.Add(time.Hour), Stop: now.Add(2 * time.Hour), Title: "A vs B"})
	s.Providers[p.ID] = p
	rebuild(s, now)
	out := newLineup(s, nil, now).channels()
	if len(out) != 4 || out[0].IdleSlot == nil || out[1].IdleSlot == nil || out[2].Name != "A vs B" || out[3].IdleSlot == nil {
		t.Fatalf("expected the idle slots and the real upcoming event, got %+v", out)
	}
}

func TestUpcomingNamedEventAfterIdleGuideWindow(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	s := newState()
	s.Providers["test"] = &Provider{ID: "test", Enabled: true,
		Streams: []Source{{ID: "named", Provider: "test", Name: "Fight Night 2026-01-01 14:00 UTC", Group: "US Events", TVG: "slot"}},
		Guide:   map[string][]Programme{"slot": {{Start: now.Add(-time.Hour), Stop: now.Add(2 * time.Hour), Title: "No event"}}},
	}
	rebuild(s, now)
	out := newLineup(s, nil, now).channels()
	if len(out) != 1 || out[0].Name != "Fight Night" || !out[0].Event.Start.Equal(now.Add(2*time.Hour)) {
		t.Fatalf("expected the named event at the end of the idle window, got %+v", out)
	}
}

func TestNamedEventDelayedPastOffAirAtKickoff(t *testing.T) {
	start := time.Date(2026, 1, 1, 13, 0, 0, 0, time.UTC)
	delayed := start.Add(37 * time.Minute)
	got, _, fromGuide, _, _ := scheduledEvent(Source{Name: "Fight Night 2026-01-01 13:00 UTC"}, []Programme{
		{Start: start, Stop: delayed, Title: "Off Air"},
		{Start: delayed, Stop: delayed.Add(time.Minute), Title: "Other Event"},
		{Start: delayed.Add(time.Minute), Stop: delayed.Add(time.Hour), Title: "Fight Night"},
	}, start)
	if !fromGuide || !got.Start.Equal(delayed.Add(time.Minute)) {
		t.Fatalf("delayed event not restored: %+v", got)
	}
}

func TestNamedEventEndsAtFirstOffAirGuideMarker(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	kickoff, ended := now.Add(time.Hour), now.Add(2*time.Hour)
	s := newState()
	s.Providers["test"] = &Provider{ID: "test", Enabled: true,
		Streams: []Source{{ID: "named", Provider: "test", Name: "Fight Night 2026-01-01 13:00 UTC", Group: "US Events", TVG: "slot"}},
		Guide: map[string][]Programme{"slot": {
			{Start: now.Add(3 * time.Hour), Stop: now.Add(4 * time.Hour), Title: "No event"},
			{Start: now.Add(-time.Hour), Stop: kickoff.Add(-time.Minute), Title: "No event"},
			{Start: ended, Stop: now.Add(3 * time.Hour), Title: "Event ended"},
		}},
	}
	rebuild(s, now)
	out := newLineup(s, nil, now).channels()
	if len(out) != 1 || !out[0].Event.Stop.Equal(ended) || !newLineup(s, nil, kickoff).playable(out[0]) {
		t.Fatalf("expected a playable event up to the first later marker, got %+v", out)
	}
	if lineup := newLineup(s, nil, ended); len(lineup.channels()) != 1 || lineup.channels()[0].IdleSlot == nil || lineup.playable(out[0]) {
		t.Fatal("ended event should be replaced by the idle slot")
	}
}

func TestScheduledEventLineup(t *testing.T) {
	now := time.Date(2026, 6, 2, 14, 0, 0, 0, time.UTC)
	s := newState()
	s.Providers["a"] = &Provider{ID: "a", Enabled: true, Priority: 10, Streams: []Source{
		{ID: "a1", Provider: "a", Group: "USA | Events", Name: "Circuit 25: Tridents vs Bullfrogs (2026-06-02 10:30 EDT)"},
		{ID: "a2", Provider: "a", Group: "USA | Events", Name: "Circuit 23"},
		{ID: "a3", Provider: "a", Group: "USA | Events", Name: "Fictional Awards (2026-06-03 14:30 UTC)"},
		{ID: "a4", Provider: "a", Group: "USA | Events", Name: "Fictional Conference (2026-06-02 10:00 UTC)"},
		{ID: "a5", Provider: "a", Group: "UK | 24/7", Name: "Endless Stories"},
	}}
	s.Providers["b"] = &Provider{ID: "b", Enabled: true, Streams: []Source{
		{ID: "b1", Provider: "b", Group: "UK | PPV", Name: "Game Network: Bullfrogs versus Tridents (2 June at 2:30 PM UTC)"},
	}}
	rebuild(s, now)
	at := func(when time.Time, profile []string) []Channel {
		l := newLineup(s, profile, when)
		l.hideIdleSlots = true
		return l.channels()
	}
	initial := at(now, nil)
	if len(initial) != 1 || len(initial[0].Sources) != 2 || initial[0].Name != "Tridents vs Bullfrogs" || len(initial[0].Guide) != 1 {
		t.Fatalf("unexpected scheduled event lineup: %+v", initial)
	}
	var cache GuideCache
	l := newLineup(s, nil, now)
	l.hideIdleSlots = true
	before, _ := cache.getLineup(l, nil)
	if !strings.Contains(string(before), "Tridents vs Bullfrogs") || strings.Contains(string(before), "Fictional Awards") {
		t.Fatal("bad initial event XMLTV")
	}
	if len(at(now, []string{"247"})) != 1 || len(at(now, []string{})) != 0 {
		t.Fatal("device categories not applied")
	}
	// Move the event across the 24-hour cutoff within an already cached period.
	for i := range s.Channels {
		if s.Channels[i].Name == "Fictional Awards" {
			s.Channels[i].Event.Start = now.Add(24*time.Hour + time.Minute)
			s.Channels[i].Guide[0] = *s.Channels[i].Event
		}
	}
	s.Revision++
	cache.getLineup(l, nil)
	l.now = now.Add(time.Minute)
	after, _ := cache.getLineup(l, nil)
	if !strings.Contains(string(after), "Fictional Awards") {
		t.Fatal("cached event failed to enter the visibility window")
	}
	s.Settings.Include247 = true
	if len(at(now, nil)) != 2 {
		t.Fatal("24/7 inclusion toggle not applied")
	}
}

func TestCatalogEventAndNameIdentity(t *testing.T) {
	state := newState()
	state.Providers["a"] = &Provider{ID: "a", Enabled: true, Priority: 10, Streams: []Source{
		{ID: "a1", Provider: "a", Group: "UK | News", Name: "★ UK | Météo ᶠᴴᴰ HEVC"},
		{ID: "a2", Provider: "a", Group: "UK | News", Name: "UK | Meteo +1 HD"},
		{ID: "a3", Provider: "a", Group: "USA | Events", Name: "Circuit 22: No event"},
		{ID: "a4", Provider: "a", Group: "USA | Events", Name: "Circuit 23"},
		{ID: "a5", Provider: "a", Group: "USA | Events", Name: "Circuit 25: Tridents vs Bullfrogs (2026-06-02 15:00:15)"},
	}}
	state.Providers["b"] = &Provider{ID: "b", Enabled: true, Streams: []Source{
		{ID: "b1", Provider: "b", Group: "UK | News", Name: "Meteo"},
		{ID: "b2", Provider: "b", Group: "USA | Events", Name: "Circuit 23"},
		{ID: "b3", Provider: "b", Group: "USA | Events", Name: "Game Network: Tridents versus Bullfrogs (2026-06-02 15:00)"},
		{ID: "b4", Provider: "b", Group: "USA | Events", Name: "Game Network: Tridents versus Bullfrogs (2026-06-03 15:00)"},
	}}
	rebuild(state, time.Now())
	var clusters, singles int
	for _, ch := range state.Channels {
		if ch.IdleSlot != nil {
			continue
		}
		if len(ch.Sources) == 2 {
			clusters++
		} else if len(ch.Sources) == 1 {
			singles++
		}
	}
	if clusters != 2 || singles != 2 {
		t.Fatalf("got %d matches and %d singles", clusters, singles)
	}
}

func TestGuideFingerprintSkipsDuplicateRowsAndMinorClockSkew(t *testing.T) {
	now := time.Date(2026, 4, 5, 13, 0, 0, 0, time.UTC)
	var a, b []Programme
	for i, name := range []string{"Old and New", "Match Preview", "National Headlines", "Evening Report"} {
		start := now.Add(time.Duration(i) * time.Hour)
		a = append(a, Programme{Start: start, Title: name})
		b = append(b, Programme{Start: start.Add(-time.Minute), Title: name + " (New)"})
		if i == 1 {
			b = append(b, b[len(b)-1])
		}
	}
	keys := map[string]bool{}
	for _, key := range guideKeys(a, now) {
		keys[key] = true
	}
	for _, key := range guideKeys(b, now) {
		if keys[key] {
			return
		}
	}
	t.Fatal("equivalent programme schedule did not produce an overlapping key")
}
