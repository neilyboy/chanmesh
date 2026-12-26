package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var fixtureAt = time.Date(2026, 12, 24, 16, 0, 0, 0, time.UTC)

func TestFollowAndPrime(t *testing.T) {
	i := makeStudio(gameFixture(), fixtureAt, "")
	mine := func(keys ...string) gameResult {
		return i.sportsBoard("all", "", "", fixtureAt, "", "", "", "mine", keys...)
	}
	if mine().Found != 0 || mine("NFL|Chicago Bulls").Found != 0 || mine("NBA|Bulls").Found != 0 {
		t.Fatal("cross-league or substring match")
	}
	team := mine("NBA|chicago bulls")
	if team.Found != 2 || mine("NBA", "NBA|Chicago Bulls").Found != 2 || len(team.Competitions) < 3 {
		t.Fatalf("unexpected team results: %+v", team)
	}
	prime := func(at time.Time) int { return i.sportsBoard("all", "", "", at, "", "", "", "prime").Found }
	g := team.Games[0]
	i.games = []*studioGame{&g}
	g.Start = fixtureAt.Add(time.Hour)
	for j := range g.Feeds {
		g.Feeds[j].Stop = g.Start.Add(2 * time.Hour)
	}
	if prime(fixtureAt) != 1 || prime(g.Start.Add(2*time.Hour)) != 0 {
		t.Fatal("overlap/expiry")
	}
	g.Start = fixtureAt.Add(7 * time.Hour)
	for j := range g.Feeds {
		g.Feeds[j].Stop = g.Start.Add(time.Hour)
	}
	if prime(fixtureAt) != 0 {
		t.Fatal("11 PM must be excluded")
	}
	g.Start = g.Start.Add(-time.Minute)
	if prime(fixtureAt) != 1 || prime(fixtureAt.Add(7*time.Hour)) != 0 {
		t.Fatal("primetime cutoff")
	}
}

func TestDynamicShelves(t *testing.T) {
	idx := makeStudio(gameFixture(), fixtureAt, "")
	original := idx.board("matched", "NBA", "").Games[0]
	idx.games = []*studioGame{&original}
	at := original.Start
	check := func(clock time.Time, now, soon, today int) {
		t.Helper()
		for shelf, want := range map[string]int{"now": now, "soon": soon, "today": today} {
			b := idx.sportsBoard("all", "", "", clock, "", "", "", shelf)
			if b.Found != want || b.Counts["all"] != want || b.Leagues["NBA"] != want || idx.boardAt("summary", "", "", clock).Counts[shelf] != want {
				t.Fatalf("%s at %v got %+v want %d", shelf, clock, b, want)
			}
		}
	}
	check(at.Add(-time.Hour-time.Second), 0, 0, 1)
	check(at.Add(-time.Hour), 0, 1, 1)
	check(at, 1, 0, 1)
	check(at.Add(3*time.Hour), 0, 0, 0)
	original.Reason = "Replay or related coverage"
	check(at, 0, 0, 0)
	original.Reason = ""
	for j := range original.Feeds {
		original.Feeds[j].Evidence = "Label"
	}
	check(at, 0, 0, 0)
	check(at.Add(-time.Minute), 0, 1, 1)
	for j := range original.Feeds {
		idx.draft.Routes[original.Feeds[j].groupID] = "Hidden"
	}
	check(at.Add(-time.Minute), 0, 0, 0)
	idx.draft.Routes = map[string]string{}
	zone, err := time.LoadLocation("America/Chicago")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []time.Time{time.Date(2026, 3, 8, 0, 0, 0, 0, zone), time.Date(2026, 11, 1, 0, 0, 0, 0, zone)} {
		midnight := d.AddDate(0, 0, 1)
		original.Start = midnight
		for j := range original.Feeds {
			original.Feeds[j].Evidence = "Guide"
			original.Feeds[j].Stop = midnight.Add(time.Hour)
		}
		check(d, 0, 0, 0)
		check(midnight.Add(-15*time.Minute), 0, 1, 0)
		check(midnight, 1, 0, 1)
		original.Start = midnight.Add(-time.Minute)
		check(d, 0, 0, 1)
		check(midnight, 1, 0, 1)
	}
}
func TestShelvesIgnoreArchivedClock(t *testing.T) {
	i := makeStudio(gameFixture(), fixtureAt, "")
	i.at = time.Now().Add(-72 * time.Hour)
	w := httptest.NewRecorder()
	i.gameList(w, httptest.NewRequest("GET", "/studio/games?shelf=today&clock=snapshot&zone=America%2FChicago", nil))
	var got gameResult
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Archived || !got.Stale || time.Since(got.Clock) > time.Minute {
		t.Fatal("unexpected category clock", err, got.Clock)
	}
}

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
func TestStackedSportsFilters(t *testing.T) {
	i := makeStudio(gameFixture(), fixtureAt, "")
	b := i.filteredBoard("matched", "NBA", "", fixtureAt, "6", "East", "guide")
	if b.Found != 1 || b.Games[0].Providers != 2 {
		t.Fatalf("expected both comparison feeds: %+v", b)
	}
	if i.filteredBoard("all", "NBA", "", fixtureAt, "3", "", "").Found != 0 {
		t.Fatal("later NBA game in three-hour window")
	}
	if i.filteredBoard("all", "NBA", "", fixtureAt, "6", "West", "guide").Found != 0 {
		t.Fatal("unrelated provider")
	}
	if i.filteredBoard("review", "", "", fixtureAt, "timed", "", "").Found != 0 {
		t.Fatal("included review cases")
	}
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
	idx.gameList(w, httptest.NewRequest("GET", "/studio/games?clock=snapshot&mode=matched&q=packers", nil))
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

func TestGameClock(t *testing.T) {
	idx := makeStudio(gameFixture(), fixtureAt, "")
	for _, tc := range []struct {
		h            int
		mode, league string
		want         int
	}{
		{0, "soon", "NFL", 0}, {1, "soon", "NFL", 1}, {2, "now", "NFL", 1}, {5, "now", "NFL", 0}, {6, "soon", "NFL", 1},
		{0, "upcoming", "NBA", 2}, {6, "upcoming", "NBA", 2}, {55, "now", "NBA", 1}, {58, "all", "NBA", 0},
	} {
		got := idx.boardAt(tc.mode, tc.league, "", fixtureAt.Add(time.Duration(tc.h)*time.Hour))
		if got.Found != tc.want {
			t.Errorf("at %+v got %d", tc, got.Found)
		}
	}
	for _, g := range idx.games {
		if g.League == "NFL" && g.Reason == "" && len(g.Feeds) == 4 {
			for j := range g.Feeds {
				if g.Feeds[j].Evidence == "Guide" {
					g.Feeds[j].Stop = fixtureAt.Add(3 * time.Hour)
				}
			}
		}
	}
	late := idx.boardAt("all", "NFL", "", fixtureAt.Add(4*time.Hour))
	estimated := 0
	for _, g := range late.Games {
		if g.Phase == "estimated" && g.Providers == 1 {
			estimated++
		}
	}
	if late.Counts["now"] != 0 || late.Counts["matched"] != 0 || estimated != 1 {
		t.Fatalf("ended guide counted: %+v", late)
	}
	if idx.board("matched", "NFL", "").Found != 1 {
		t.Fatal("rolling clock mutated snapshot")
	}
	if gameScope("epl") != gameScope("premier league") || gameScope("ncaaf") != gameScope("ncaa football") || gameScope("ncaab") != gameScope("ncaa basketball") {
		t.Fatal("league aliases")
	}
}
func TestGuideHorizon(t *testing.T) {
	p := &Provider{Guide: map[string][]Programme{"a": {{Stop: fixtureAt.Add(72 * time.Hour)}, {Stop: fixtureAt.Add(time.Hour)}}, "b": {{Stop: fixtureAt.Add(36 * time.Hour)}}, "c": {}}, GuideError: "error"}
	h := inspectGuide(p, fixtureAt)
	if h.IDs != 2 || h.Day != 2 || h.TwoDays != 1 || !h.Failed || !h.Through.Equal(fixtureAt.Add(72*time.Hour)) {
		t.Fatal(h)
	}
}
