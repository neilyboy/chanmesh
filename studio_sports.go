package main

import (
	"regexp"
	"slices"
	"strings"
)

const sportsHub = "All sports"

func (i *studioIndex) sportMatch(row *studioChannel, kind, evidence string) bool {
	event := slices.Contains(row.packs, specials)
	network := slices.Contains(row.Sports, "Sports networks") || slices.Contains(row.Sports, "Regional networks")
	switch kind {
	case "channels":
		if event {
			return false
		}
	case "networks":
		if !network || event {
			return false
		}
	case "events":
		if !event {
			return false
		}
	case "regional":
		if !slices.Contains(row.Sports, "Regional networks") {
			return false
		}
	case "multi":
		distinct := false
		for _, s := range row.Sources[1:] {
			if i.groups[s.Group].Provider != i.groups[row.Sources[0].Group].Provider {
				distinct = true
				break
			}
		}
		if !distinct {
			return false
		}
	}
	switch evidence {
	case "":
		return true
	case "useful":
		return row.schedule == "scheduled" || row.schedule == "named"
	case "clean":
		return row.schedule != "placeholder"
	case "unknown":
		return row.schedule == "" || row.schedule == "unknown"
	default:
		return row.schedule == evidence
	}
}

// Build a single matcher once. Keep independent tags for sport, league,
// college and network so a listing can be found along multiple paths.
var sportTerms = map[string]string{
	"Football":          "american football|football|gridiron|cfl|ufl",
	"NFL":               "nfl|redzone|red zone|sunday ticket|nfl network",
	"Basketball":        "basketball|nba league pass|nba|wnba|g league|euroleague|ncaab|ncaam|ncaaw|march madness",
	"Baseball":          "baseball|mlb|mlb extra innings|milb|minor league baseball|world baseball classic",
	"Softball":          "softball",
	"Hockey":            "ice hockey|hockey|nhl|nhl center ice|ahl|echl|whl|ohl|pwhl|khl|qmjhl",
	"Soccer":            "soccer|mls|mls season pass|nwsl|uefa|fifa|epl|premier league|champions league|europa league|la liga|laliga|bundesliga|serie a|ligue 1|liga mx|efl|copa america|copa libertadores|fa cup|concacaf|world cup soccer",
	"College":           "ncaa|ncaaf|college sports|college football|college basketball|college baseball|college hockey|college softball|college volleyball|big ten|big 10|big twelve|big 12|btn|sec network|sec plus|acc network|accn|espnu|pac 12|cfb|ncaa football|ncaa basketball|ncaa baseball|ncaa softball",
	"High school":       "high school sports|nfhs|high school football|high school basketball",
	"Motor sports":      "motorsport|motorsports|nascar|indycar|indy car|formula one|formula 1|f1|formula e|motogp|moto gp|motocross|supercross|nhra|auto racing|imsa|motoamerica|world superbike",
	"Combat sports":     "ufc|mma|boxing|wwe|aew|wrestling|kickboxing|bellator|pfl|muay thai|one championship|bare knuckle",
	"Golf":              "golf|pga|lpga|ryder cup",
	"Tennis":            "tennis|atp|wta|wimbledon",
	"Cricket":           "cricket|ipl cricket|willow tv|t20|icc cricket",
	"Rugby":             "rugby|nrl|six nations",
	"Volleyball":        "volleyball|beach volleyball",
	"Lacrosse":          "lacrosse|premier lacrosse league",
	"Horse racing":      "horse racing|horse races|tvg racing|equidia|racing tv|sky sports racing",
	"Cycling":           "cycling|tour de france|giro d italia",
	"Olympics":          "olympics|olympic games|paralympics|olympic channel",
	"Winter sports":     "skiing|snowboarding|biathlon|figure skating|curling|speed skating",
	"Outdoor sports":    "fishing|hunting|outdoor channel|sportsman channel|world fishing network",
	"Other sports":      "darts|snooker|billiards|bowling|pickleball|badminton|table tennis|water polo|swimming|gymnastics|track and field|athletics|triathlon|handball|squash|surfing|sailing|rodeo|bull riding|futsal|netball|aussie rules|australian football|esports|padel|field hockey|beach soccer|equestrian|weightlifting|skateboarding|racquetball|gaelic football|gaelic games|hurling|sports|sport",
	"Regional networks": "regional sports|rsn|marquee sports|chicago sports network|chsn|bally sports|fanduel sports network|nesn|yes network|sny|msg network|altitude sports|root sports|monumental sports|nbc sports chicago|nbc sports boston|nbc sports california|nbc sports philadelphia|nbc sports bay area|nbc sports washington|sportsnet pittsburgh|sportsnet la|sportsnet new york",
	"Sports networks":   "espn|espn2|espnews|fs1|fs2|fox sports|cbs sports|nbc sports|sky sports|sportsnet|tsn|tnt sports|bein sports|eurosport|espn deportes|big ten network",
}
var sportDictionary = map[string]string{}
var sportPattern = func() *regexp.Regexp {
	var terms []string
	for tag, list := range sportTerms {
		for _, term := range strings.Split(list, "|") {
			sportDictionary[term] = tag
			terms = append(terms, term)
		}
	}
	re := regexp.MustCompile(`\b(?:` + strings.Join(terms, "|") + `)\b`)
	re.Longest()
	return re
}()
var joinedLeague = regexp.MustCompile(`\b(nba|wnba|nhl|nfl|mlb|mls|ufc|ncaaf|ncaab)([0-9]+)\b`)

func (i *studioIndex) sportLabels(r *studioChannel, known, event bool) []string {
	var tags []string
	add := func(tag string) {
		if !slices.Contains(tags, tag) {
			tags = append(tags, tag)
		}
	}
	scan := func(n string, guide bool) {
		for _, term := range sportPattern.FindAllString(joinedLeague.ReplaceAllString(n, "$1 $2"), -1) {
			tag := sportDictionary[term]
			if tag == "Other sports" {
				if term == "sport" || term == "sports" {
					if !guide {
						known = true
					}
					continue
				}
				add(tag)
				switch term {
				case "darts", "snooker", "billiards", "bowling", "pickleball", "badminton", "table tennis", "water polo", "swimming", "gymnastics", "track and field", "handball", "esports", "rodeo", "field hockey", "equestrian":
					add(strings.ToUpper(term[:1]) + term[1:])
				}
				continue
			}
			if guide && (tag == "Sports networks" || tag == "Regional networks") {
				continue
			}
			add(tag)
			switch term {
			case "nfl", "redzone", "red zone", "sunday ticket", "nfl network":
				add("Football")
			case "nba", "nba league pass", "g league":
				add("NBA")
			case "wnba":
				add("WNBA")
			case "mlb", "mlb extra innings":
				add("MLB")
			case "nhl", "nhl center ice":
				add("NHL")
			case "mls", "mls season pass":
				add("MLS")
			case "ufc":
				add("UFC")
			case "ncaab", "ncaam", "ncaaw", "march madness":
				add("College")
			case "ncaaf", "cfb", "college football", "ncaa football", "high school football":
				add("Football")
			case "college basketball", "ncaa basketball", "high school basketball":
				add("Basketball")
			case "college softball", "ncaa softball":
				add("Softball")
			case "college baseball", "ncaa baseball":
				add("Baseball")
			case "college volleyball":
				add("Volleyball")
			case "college hockey":
				add("Hockey")
			case "big ten network":
				add("College")
			}
		}
	}
	for _, src := range r.Sources {
		if src.Suggestion == "Sports" {
			known = true
		}
		for _, label := range []string{src.Name, i.groups[src.Group].Name} {
			scan(normal(studioPlus.ReplaceAllString(fold(label), "$1 plus ")), false)
		}
	}
	if known || len(tags) > 0 || event {
		for _, title := range []string{r.Now, r.Next} {
			if title != "" {
				scan(normal(fold(title)), true)
			}
		}
	}
	if len(tags) == 0 && known {
		add("Other sports")
	}
	slices.Sort(tags)
	return tags
}
