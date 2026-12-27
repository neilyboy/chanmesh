package main

import (
	"log"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// A comparison board, separate from channel identities and playback routes.
// Only retain display fields; never serialize the raw provider Source.
type gameFeed struct {
	Stop                                            time.Time
	row                                             *studioChannel
	providerID, groupID                             string
	Provider, Group, Name, Title, Edition, Evidence string
}
type studioGame struct {
	Phase                     string
	ID, Title, League, Reason string
	Start                     time.Time
	Feeds                     []gameFeed
	Providers                 int
}
type gameBuilder map[string]*studioGame

var gameSep = regexp.MustCompile(`(?i)\s+(?:vs\.?|versus|v\.?|@|at)\s+`)
var gamePrefix = regexp.MustCompile(`(?i)^(?:(?:live|nfl|nba|wnba|nhl|mlb|mls|ncaa[fb]?|espn\+?|nfhs|nhl center ice|nfl sunday ticket|nba league pass|mlb extra innings|football|basketball|baseball|hockey|soccer)\s*(?:#?\d{1,4})?\s*[-:|]+\s*|(?:nfl|nba|wnba|nhl|mlb|mls|nfhs|espn\+?)\s*#?\d{1,4}\s+)`)
var gameBad = regexp.MustCompile(`\b(tbd|tba|winner of|loser of|to be determined|to be announced|team [ab]|no event|unknown|placeholder)\b`)
var gameSuffix = regexp.MustCompile(`(?i)\s*(?:[|(-]\s*|\[)(?:home|away|visitor|national|english|spanish|espanol|en español|home feed|away feed|alternate|alt|live|hd|fhd|4k)\s*[])]?\s*$`)
var gameVariant = regexp.MustCompile(`\b(womens?|mens?|girls?|boys?|junior varsity|varsity|u ?[0-9]{2}|game [12]|game one|game two|jv|reserve|youth|doubles|singles)\b`)
var gameReplay = regexp.MustCompile(`\b(replay|encore|repeat|re air|highlights?|condensed|pre game|pregame|post game|postgame|classic games?)\b`)
var gameLetters = regexp.MustCompile(`\pL`)
var gameLeague = regexp.MustCompile(`\b(nfl|wnba|nba|nhl|mlb|mls|ufc|ncaaf|ncaab|nfhs|epl|ahl|pwhl|nwsl|milb|nrl|cfl|uefa|wta|atp|liga mx|la liga|premier league|serie a|bundesliga|ligue 1)\b`)
var gameSport = regexp.MustCompile(`\b(basketball|baseball|softball|soccer|football|ice hockey|hockey|lacrosse|volleyball|rugby|cricket|tennis|handball|wrestling|boxing|mma|futsal|field hockey|water polo|badminton)\b`)
var gameCollege = regexp.MustCompile(`\b(ncaa|college)\b`)
var gameHome = regexp.MustCompile(`\b(home|away|visitor|national|alternate|alt|spanish|english|espanol|french|radio|simulcast|4k)\b`)
var nflNames = func() map[string]string {
	out := map[string]string{}
	for _, entry := range strings.Split("ARI Arizona Cardinals|ATL Atlanta Falcons|BAL Baltimore Ravens|BUF Buffalo Bills|CAR Carolina Panthers|CHI Chicago Bears|CIN Cincinnati Bengals|CLE Cleveland Browns|DAL Dallas Cowboys|DEN Denver Broncos|DET Detroit Lions|GB Green Bay Packers|HOU Houston Texans|IND Indianapolis Colts|JAX Jacksonville Jaguars|KC Kansas City Chiefs|LV Las Vegas Raiders|LAC Los Angeles Chargers|LAR Los Angeles Rams|MIA Miami Dolphins|MIN Minnesota Vikings|NE New England Patriots|NO New Orleans Saints|NYG New York Giants|NYJ New York Jets|PHI Philadelphia Eagles|PIT Pittsburgh Steelers|SF San Francisco 49ers|SEA Seattle Seahawks|TB Tampa Bay Buccaneers|TEN Tennessee Titans|WAS Washington Commanders", "|") {
		code, name, _ := strings.Cut(entry, " ")
		city, nick := name[:strings.LastIndex(name, " ")], name[strings.LastIndex(name, " ")+1:]
		for _, v := range []string{code, name, nick, city} {
			if v != "Los Angeles" && v != "New York" {
				out[normal(v)] = name
			}
		}
	}
	return out
}()

func gameTeams(raw, league string) (string, string) {
	text := strings.TrimSpace(raw)
	for _, re := range []*regexp.Regexp{datedEvent, dayMonthEvent, monthDayEvent} {
		if ix := re.FindStringIndex(text); ix != nil {
			tail := text[ix[1]:]
			if z := gameZone.FindStringIndex(tail); z != nil && strings.TrimSpace(tail[:z[0]]) == "" {
				tail = tail[z[1]:]
			}
			text = text[:ix[0]] + " " + tail
		}
	}
	text = teamClockSuffix.ReplaceAllString(matchupClockSuffix.ReplaceAllString(text, ""), "")
	text = strings.Trim(text, " |:-@")
	for n := 0; n < 4; n++ {
		text = gameSuffix.ReplaceAllString(text, "")
		text = gamePrefix.ReplaceAllString(text, "")
	}
	sides := gameSep.Split(text, -1)
	if len(sides) != 2 {
		return "", ""
	}
	if k := strings.LastIndexAny(sides[0], ":|"); k >= 0 {
		sides[0] = sides[0][k+1:]
	}
	for j, s := range sides {
		s = strings.TrimSpace(strings.Trim(s, " |:-"))
		key := normal(fold(s))
		if len(key) < 2 || len(key) > 90 || !gameLetters.MatchString(key) || gameBad.MatchString(key) || timeAsTeam.MatchString(s) || slotTitle.MatchString(s) {
			return "", ""
		}
		if league == "NFL" && nflNames[key] != "" {
			s = nflNames[key]
		}
		sides[j] = s
	}
	a, b := normal(fold(sides[0])), normal(fold(sides[1]))
	if a == b {
		return "", ""
	}
	if a > b {
		a, b = b, a
		sides[0], sides[1] = sides[1], sides[0]
	}
	return a + "|" + b, sides[0] + " vs " + sides[1]
}
func gameScope(text string) string {
	text = joinedLeague.ReplaceAllString(text, "$1 $2")
	league := gameLeague.FindString(text)
	switch league {
	case "ncaaf":
		return "NCAA FOOTBALL"
	case "ncaab":
		return "NCAA BASKETBALL"
	case "epl":
		return "PREMIER LEAGUE"
	}
	sport := gameSport.FindString(text)
	if league == "nfhs" || league == "" && gameCollege.MatchString(text) {
		if sport == "" {
			return ""
		}
		if league == "" {
			league = "ncaa"
		}
		return strings.ToUpper(league + " " + sport)
	}
	if league != "" {
		return strings.ToUpper(league)
	}
	return strings.ToUpper(sport)
}

// Parse a dated listing only when its own timestamp has a zone. The general
// event parser's default of UTC for an unzoned clock is unsuitable here.
var gameZone = regexp.MustCompile(`(?i)\b([ECMP]T)\b`)

func gameStamp(name string, at time.Time) Programme {
	for _, re := range []*regexp.Regexp{datedEvent, dayMonthEvent, monthDayEvent} {
		ix := re.FindStringIndex(name)
		if ix == nil {
			continue
		}
		stamp := name[ix[0]:ix[1]]
		fields := re.FindStringSubmatch(stamp)
		if fields[len(fields)-1] != "" {
			return namedEvent(name, at)
		}
		tail := name[ix[1]:]
		locIndex := gameZone.FindStringIndex(tail)
		if locIndex == nil || strings.TrimSpace(tail[:locIndex[0]]) != "" {
			return Programme{}
		}
		zone := strings.ToUpper(tail[locIndex[0]:locIndex[1]])
		loc := kickoffLocation([]string{"", "", "", zone}, nil)
		if loc == nil {
			return Programme{}
		}
		p := namedEvent(name[:ix[1]]+" UTC"+tail[locIndex[1]:], at)
		if p.Start.IsZero() {
			return Programme{}
		}
		t := p.Start.UTC()
		local := time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, loc)
		const wall = "2006-01-02 15:04"
		if local.Format(wall) != t.Format(wall) || local.Add(time.Hour).Format(wall) == t.Format(wall) || local.Add(-time.Hour).Format(wall) == t.Format(wall) {
			return Programme{}
		}
		p.Start = local
		p.Stop = local.Add(3 * time.Hour)
		return p
	}
	return Programme{}
}
func (b gameBuilder) collect(row *studioChannel, g *studioGroup, s Source, guide []Programme, at time.Time) {
	end := at.Add(7 * 24 * time.Hour)
	hasName := gameSep.MatchString(s.Name)
	found := false
	for _, p := range guide {
		if p.Start.After(end) {
			break
		}
		if p.Start.IsZero() || !p.Stop.After(at) || !gameSep.MatchString(p.Title) {
			continue
		}
		if b.add(row, g, s, p, "Guide", at) {
			found = true
		}
	}
	if !found && hasName {
		p := gameStamp(s.Name, at)
		ev := "Name only"
		if !p.Start.IsZero() {
			if p.Start.After(end) || !p.Stop.After(at) {
				return
			}
			ev = "Dated label"
		} else {
			p.Start = time.Time{}
		}
		p.Title = s.Name
		b.add(row, g, s, p, ev, at)
	}
}
func (b gameBuilder) add(row *studioChannel, g *studioGroup, s Source, p Programme, ev string, at time.Time) bool {
	context := normal(fold(s.Group + " " + s.Name))
	label := normal(fold(p.Title))
	scope := gameScope(context)
	guideScope := gameScope(label)
	if scope == "" {
		scope = guideScope
	}
	pair, title := gameTeams(p.Title, scope)
	if pair == "" {
		return false
	}
	reason := ""
	if scope == "" {
		scope = "Unclassified"
		reason = "Competition unclear"
	}
	if p.Start.IsZero() {
		reason = "Kickoff unconfirmed"
	}
	if ev == "Guide" {
		if other, _ := gameTeams(s.Name, scope); other != "" && other != pair {
			reason = "Channel and guide disagree"
		}
		if gameLeague.MatchString(context) && gameLeague.MatchString(label) && scope != guideScope {
			reason = "League conflict"
		}
		if t := gameStamp(s.Name, at); !t.Start.IsZero() && t.Start.Unix()/60 != p.Start.Unix()/60 {
			reason = "Start times disagree"
		}
	}
	variant := gameVariant.FindAllString(context+" "+label, -1)
	slices.Sort(variant)
	variant = slices.Compact(variant)
	key := scope + "|" + pair + "|" + strings.Join(variant, ",") + "|" + p.Start.UTC().Format("200601021504")
	if gameReplay.MatchString(context + " " + label) {
		reason = "Replay or related coverage"
		key += "|replay"
	}
	if reason == "" && gameLeague.FindString(context+" "+label) == "" && !gameCollege.MatchString(context+" "+label) {
		reason = "Sport known, league unclear"
	}
	if reason != "" {
		key += "|" + reason + "|" + matchupKickoff(s.Name)
	}
	if strings.Contains(reason, "disagree") || reason == "League conflict" {
		key += "|" + g.ID + "|" + s.ID
	}
	game := b[key]
	if game == nil {
		game = &studioGame{ID: studioID("game", key), Title: title, League: scope, Start: p.Start, Reason: reason}
		b[key] = game
	}
	editions := gameHome.FindAllString(context+" "+label, -1)
	if s.Language != "" {
		editions = append(editions, s.Language)
	}
	slices.Sort(editions)
	game.Feeds = append(game.Feeds, gameFeed{Stop: p.Stop, row: row, providerID: g.Provider, groupID: g.ID, Group: g.Name, Name: s.Name, Title: p.Title, Edition: strings.Join(slices.Compact(editions), " · "), Evidence: ev})
	return true
}
func (b gameBuilder) finish() []*studioGame {
	var out []*studioGame
	for _, game := range b {
		game.Feeds = slices.DeleteFunc(game.Feeds, func(f gameFeed) bool {
			return len(f.row.Sports) == 0 && !slices.Contains(f.row.packs, specials) && game.League == "Unclassified"
		})
		if len(game.Feeds) > 0 {
			out = append(out, game)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, c := out[i], out[j]
		if a.Start.IsZero() != c.Start.IsZero() {
			return !a.Start.IsZero()
		}
		if !a.Start.Equal(c.Start) {
			return a.Start.Before(c.Start)
		}
		return a.ID < c.ID
	})
	return out
}

type gameResult struct {
	Competitions    []string
	Clock           time.Time
	Health          []guideHealth
	Archived, Stale bool
	Games           []studioGame
	Counts, Leagues map[string]int
	Found           int
	At              time.Time
}

func (i *studioIndex) board(mode, league, q string) gameResult {
	return i.boardAt(mode, league, q, i.at)
}
func (i *studioIndex) boardAt(mode, league, q string, clock time.Time) gameResult {
	return i.filteredBoard(mode, league, q, clock, "", "", "")
}
func (i *studioIndex) filteredBoard(mode, league, q string, clock time.Time, window, provider, evidence string) gameResult {
	return i.sportsBoard(mode, league, q, clock, window, provider, evidence, "")
}

func (i *studioIndex) sportsBoard(mode, league, q string, clock time.Time, window, provider, evidence, shelf string, favorites ...string) gameResult {
	year, month, day := clock.Date()
	primeStart := time.Date(year, month, day, 18, 0, 0, 0, clock.Location())
	primeEnd := time.Date(year, month, day, 23, 0, 0, 0, clock.Location())
	follow := map[string]bool{}
	for _, v := range favorites {
		if len(v) > 200 || len(follow) >= 64 {
			continue
		}
		l, t, _ := strings.Cut(v, "|")
		follow[l+"|"+normal(fold(t))] = true
	}
	midnight := time.Date(year, month, day+1, 0, 0, 0, 0, clock.Location())
	result := gameResult{Health: i.guideHealth, Clock: clock, Games: []studioGame{}, At: i.at, Counts: map[string]int{}, Leagues: map[string]int{}}
	names := map[string]string{}
	competitions := map[string]bool{}
	for _, p := range i.providers {
		names[p.ID] = p.Name
	}
	for _, base := range i.games {
		if base.Start.After(clock.Add(48 * time.Hour)) {
			continue
		}
		game := *base
		if window == "timed" && (game.Reason != "" || game.Start.IsZero()) {
			continue
		}
		if hours := map[string]time.Duration{"3": 3, "6": 6, "12": 12, "24": 24}[window]; hours > 0 && (game.Reason != "" || game.Start.IsZero() || game.Start.After(clock.Add(hours*time.Hour))) {
			continue
		}
		game.Feeds = nil
		providers := map[string]bool{}
		match := q == "" || strings.Contains(strings.ToLower(game.Title+" "+game.League), q)
		hasGuide := false
		selected := false
		for _, feed := range base.Feeds {
			if !game.Start.IsZero() && !feed.Stop.After(clock) {
				continue
			}
			cat, _ := i.placement(feed.row)
			if cat == "Hidden" || feed.row.HoldReason != "" || i.draft.Routes[feed.groupID] == "Hidden" {
				continue
			}
			feed.Provider = names[feed.providerID]
			if (provider == "" || provider == feed.Provider) && (evidence == "" || evidence == "guide" && feed.Evidence == "Guide" || evidence == "label" && feed.Evidence != "Guide") {
				selected = true
			}
			hasGuide = hasGuide || feed.Evidence == "Guide"
			game.Feeds = append(game.Feeds, feed)
			providers[feed.providerID] = true
			if !match {
				match = strings.Contains(strings.ToLower(feed.Name+" "+feed.Group+" "+feed.Title+" "+feed.Provider), q)
			}
		}
		if len(game.Feeds) == 0 || !match || !selected {
			continue
		}
		game.Providers = len(providers)
		switch {
		case game.Reason != "" || game.Start.IsZero():
			game.Phase = "review"
		case game.Start.After(clock.Add(time.Hour)):
			game.Phase = "later"
		case game.Start.After(clock):
			game.Phase = "soon"
		case hasGuide:
			game.Phase = "now"
		default:
			game.Phase = "estimated"
		}
		flags := map[string]bool{"all": true, "matched": game.Providers > 1 && game.Reason == "", "review": game.Reason != "", "single": game.Providers == 1 && game.Reason == "", "upcoming": game.Reason == "" && game.Start.After(clock), "compare": len(game.Feeds) > 1, "now": game.Phase == "now", "soon": game.Phase == "soon"}
		flags["today"] = flags["now"] || flags["upcoming"] && game.Start.Before(midnight)
		if flags["now"] || flags["upcoming"] {
			if shelf == "mine" {
				competitions[game.League] = true
			}
			flags["prime"] = clock.Before(primeEnd) && game.Start.Before(primeEnd) && (!game.Start.Before(primeStart) || slices.ContainsFunc(game.Feeds, func(f gameFeed) bool { return f.Evidence == "Guide" && f.Stop.After(primeStart) }))
			if len(follow) > 0 {
				prefix := game.League + "|"
				a, b, _ := strings.Cut(game.Title, " vs ")
				flags["mine"] = follow[prefix] || follow[prefix+normal(fold(a))] || follow[prefix+normal(fold(b))]
			}
		}
		if shelf != "" && !flags[shelf] {
			continue
		}
		result.Leagues[game.League]++
		if league != "" && game.League != league {
			continue
		}
		for k, v := range flags {
			if v {
				result.Counts[k]++
			}
		}
		if mode == "" || flags[mode] {
			result.Games = append(result.Games, game)
		}
	}
	for l := range competitions {
		result.Competitions = append(result.Competitions, l)
	}
	slices.Sort(result.Competitions)
	result.Found = len(result.Games)
	return result
}
func (i *studioIndex) gameList(w http.ResponseWriter, r *http.Request) {
	i.lock.RLock()
	defer i.lock.RUnlock()
	params := r.URL.Query()
	now := time.Now()
	stale := now.Sub(i.at) > 24*time.Hour || i.at.After(now.Add(5*time.Minute))
	archive := params.Get("clock") == "snapshot" || params.Get("clock") != "current" && stale
	clock := now
	if archive {
		clock = i.at
	}
	shelf := params.Get("shelf")
	if shelf != "" && shelf != "now" && shelf != "soon" && shelf != "today" && shelf != "prime" && shelf != "mine" {
		http.Error(w, "Unknown sports category", 400)
		return
	}
	if shelf != "" || params.Get("mode") == "summary" {
		clock = now
		archive = false
	}
	zone := params.Get("zone")
	if zone == "" {
		zone = "America/Chicago"
	}
	if loc, err := time.LoadLocation(zone); err == nil {
		clock = clock.In(loc)
	}
	result := i.sportsBoard(params.Get("mode"), params.Get("league"), strings.ToLower(strings.TrimSpace(params.Get("q"))), clock, params.Get("window"), params.Get("provider"), params.Get("evidence"), shelf, params["follow"]...)
	w.Header().Set("Cache-Control", "private, no-store")
	if params.Get("mode") == "summary" {
		textJSON(w, 200, result.Counts)
		return
	}
	result.Archived, result.Stale = archive, stale
	a, b := page(r, result.Found)
	result.Games = result.Games[a:b]
	textJSON(w, 200, result)
}
func (i *studioIndex) auditGames() {
	now := time.Now()
	if loc, err := time.LoadLocation("America/Chicago"); err == nil {
		now = now.In(loc)
	}
	current := i.boardAt("", "", "", now)
	log.Printf("Schedule clock: snapshot=%s localCounts=%v", i.at.UTC().Format(time.RFC3339), current.Counts)
	log.Printf("Game filters: threeHours=%d sixHours=%d sixHoursWithGuide=%d", i.filteredBoard("all", "", "", current.Clock, "3", "", "").Found, i.filteredBoard("all", "", "", current.Clock, "6", "", "").Found, i.filteredBoard("all", "", "", current.Clock, "6", "", "guide").Found)
	for k, h := range i.guideHealth {
		log.Printf("Guide health: record=%d intervalMin=%d lastAttempt=%s error=%t IDs=%d beyond24=%d beyond48=%d through=%s", k+1, h.Interval, h.Attempt.UTC().Format(time.RFC3339), h.Failed, h.IDs, h.Day, h.TwoDays, h.Through.UTC().Format(time.RFC3339))
	}
	result := i.board("", "", "")
	feeds := 0
	reasons := map[string]int{}
	for _, g := range result.Games {
		feeds += len(g.Feeds)
		if g.Reason != "" {
			reasons[g.Reason]++
		}
	}
	log.Printf("Game audit: feedOccurrences=%d counts=%v reasons=%v leagues=%v", feeds, result.Counts, reasons, result.Leagues)
}
