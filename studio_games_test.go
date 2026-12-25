package main

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var fixtureAt = time.Date(2026, 12, 24, 16, 0, 0, 0, time.UTC)

func TestGameTimeZones(t *testing.T) {
	key, _ := gameTeams("CHI vs GB 2026-12-24 12:00 CT", "NFL")
	if key != "chicago bears|green bay packers" {
		t.Fatalf("unexpected timed identity: %s", key)
	}
	for stamp, want := range map[string]string{
		"2026-07-01 12:00 CT": "17:00", "2026-12-24 12:00 CT": "18:00", "2026-12-24 13:00 ET": "18:00", "2026-12-24 10:00 PST": "18:00", "2026-11-01 01:30 CT": "", "2026-03-08 02:30 CT": "", "2026-12-24 12:00": "",
	} {
		got := gameStamp("Bears vs Packers "+stamp, fixtureAt).Start
		if (want == "" && !got.IsZero()) || (want != "" && got.UTC().Format("15:04") != want) {
			t.Errorf("%s: got %v expected %s", stamp, got, want)
		}
	}
}

func gameFixture() *State {
	s := newState()
	for _, id := range []string{"North", "East", "West", "Disabled"} {
		s.Providers[id] = &Provider{ID: id, Name: id, Enabled: id != "Disabled", Guide: map[string][]Programme{}}
	}
	add := func(pid, name, group, guide string, h int) {
		p := s.Providers[pid]
		key := studioID("k", pid+name)
		p.Streams = append(p.Streams, Source{Provider: pid, ID: key, Name: name, Group: group, TVG: key, URL: "https://example.invalid/private-path"})
		if guide != "" {
			start := fixtureAt.Add(time.Duration(h) * time.Hour)
			p.Guide[key] = []Programme{{Start: start, Stop: start.Add(3 * time.Hour), Title: guide}}
		}
	}
	add("North", "NFL 04 - Chicago Bears vs Green Bay (Home)", "NFL Sunday Ticket", "Chicago Bears vs Green Bay Packers", 2)
	add("East", "NFL 12 - GB @ CHI (Away)", "NFL", "Packers at Bears", 2)
	add("West", "NFL 09 - Green Bay Packers vs Chicago Bears 2026-12-24 12:00 CST", "NFL", "", 0)
	add("West", "NFL 10 - Bears vs Packers 2026-12-24 18:00 UTC", "NFL", "", 0)
	add("East", "NFL 11 - Bears vs Packers 2026-12-24 12:00", "NFL", "", 0)
	add("North", "NFL 06 - Bears vs Lions", "NFL", "Bears vs Packers", 2)
	add("West", "NFL 07 - Bears vs Packers", "NFL Replay", "Bears vs Packers", 2)
	add("West", "NFL 08 - Bears vs Packers", "NFL", "Bears vs Packers", 7)
	add("Disabled", "NFL 10 - Bears vs Packers", "NFL", "Bears vs Packers", 2)
	add("North", "NFL 02", "Adult 18+", "Bears vs Packers", 2)
	add("East", "NBA 01", "NBA", "Boston Celtics at Chicago Bulls", 4)
	add("North", "NBA 02", "NBA", "Chicago Bulls vs Boston Celtics", 4)
	add("North", "NBA 03", "NBA", "Chicago Bulls vs Boston Celtics", 9)
	add("North", "NBA 04", "NBA", "Boston Celtics vs Chicago Bulls", 54)
	add("North", "NBA 05", "NBA", "TBD vs Boston Celtics", 5)
	add("West", "MLB 03", "MLB", "Chicago Cubs vs Milwaukee Brewers", 2)
	add("West", "MLB 04", "MLB", "Chicago Cubs vs Milwaukee Brewers", 8)
	return s
}
func TestStudioGameBoard(t *testing.T) {
	idx := makeStudio(gameFixture(), fixtureAt, "")
	result := idx.board("matched", "NFL", "")
	if result.Found != 1 || result.Games[0].Providers != 3 || len(result.Games[0].Feeds) != 4 || !result.Games[0].Start.Equal(fixtureAt.Add(2*time.Hour)) {
		t.Fatalf("games=%+v", idx.board("", "NFL", "").Games)
	}
	if idx.board("review", "NFL", "").Found != 3 || idx.board("single", "NFL", "").Found != 1 || idx.board("matched", "NBA", "").Found != 1 || idx.board("", "NBA", "").Found != 2 || idx.board("", "MLB", "").Found != 2 {
		t.Fatalf("unexpected board %+v", idx.board("", "", ""))
	}
	w := httptest.NewRecorder()
	idx.gameList(w, httptest.NewRequest("GET", "/studio/games?mode=matched&q=packers", nil))
	for _, bad := range []string{"private-path", "Disabled", "Adult 18+", "Boston Celtics"} {
		if strings.Contains(w.Body.String(), bad) {
			t.Fatal(bad)
		}
	}
	for _, want := range []string{"home", "away", "Dated label", "Guide"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Fatal(w.Body.String())
		}
	}
	for _, feed := range result.Games[0].Feeds {
		if feed.Provider != "West" {
			idx.draft.Routes[feed.groupID] = "Hidden"
		}
	}
	if idx.board("matched", "NFL", "").Found != 0 {
		t.Error("duplicate feeds at one provider counted as independent")
	}
}
