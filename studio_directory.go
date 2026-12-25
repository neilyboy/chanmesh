package main

import (
	"fmt"
	"log"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Names are display-only. Original labels and stable source IDs remain intact.
var studioBrands = map[string]string{
	"a e": "A&E", "trutv": "truTV", "syfy": "SYFY", "nick junior": "Nick Jr.", "disney junior": "Disney Jr.", "btn": "Big Ten Network", "fs1": "FOX Sports 1", "fs2": "FOX Sports 2", "fox news": "FOX News", "fox business": "FOX Business", "cspan": "C-SPAN", "cspan2": "C-SPAN 2", "cspan3": "C-SPAN 3", "nat geo": "National Geographic", "nat geo wild": "Nat Geo Wild", "hbo2": "HBO 2", "showtime2": "Showtime 2", "tv land": "TV Land", "metv": "MeTV", "newsnation": "NewsNation", "starz": "STARZ", "paramount plus": "Paramount+", "espn plus": "ESPN+", "disney plus": "Disney+", "apple tv plus": "Apple TV+", "discovery plus": "Discovery+", "mgm plus": "MGM+", "hgtv": "HGTV", "espnews": "ESPNEWS", "espnu": "ESPNU", "vh1": "VH1", "weather channel": "The Weather Channel", "ifc": "IFC",
}
var studioInitials = regexp.MustCompile(`^(abc|cbs|nbc|cw|pbs|fox|tv|usa|us|uk|bbc|cnn|msnbc|cnbc|hl[n]|espn[0-9u]*|nfl|nba|mlb|nhl|mls|nascar|pga|ufc|wwe|golf tv|ncaa|acc|sec|hbo|tnt|tbs|mtv[0-9]*|fx|fxx|fxm|amc|hgtv|tlc|tcm|gsn|cmt|tmc|bet|diy|id|ae|ax[s]|xd|ion|qvc|hsn|hdnet|mgm|f1|starz|rsn|aew|nflpa|cbs[n]|cbssn|[kw][a-z]{3})$`)
var leadingUSA = regexp.MustCompile(`(?i)^\s*(?:[|\[( ]*USA?[|\]): -]+\s*)+`)
var studioService = regexp.MustCompile(`(?i)\b(hulu|amazon(?: prime)?|prime video|primevideo|peacock|netflix|apple tv|appletv|paramount plus|disney plus|discovery plus|espn plus|pluto tv|tubi|roku channel|hbo max|freevee|sling tv|samsung tv plus|fubo(?:tv)?|youtube tv|dazn|plex tv)\b`)
var serviceNames = map[string]string{"AMAZON PRIME": "AMAZON", "PRIME VIDEO": "AMAZON", "PRIMEVIDEO": "AMAZON", "APPLETV": "APPLE TV", "FUBOTV": "FUBO", "PARAMOUNT PLUS": "PARAMOUNT+", "DISNEY PLUS": "DISNEY+", "ESPN PLUS": "ESPN+", "DISCOVERY PLUS": "DISCOVERY+", "SAMSUNG TV PLUS": "SAMSUNG TV+"}

func serviceFor(label string) string {
	n := normal(studioPlus.ReplaceAllString(fold(label), "$1 plus "))
	v := strings.ToUpper(studioService.FindString(n))
	if name := serviceNames[v]; name != "" {
		return name
	}
	return v
}

func prettyNetwork(n string) string {
	if label := studioBrands[n]; label != "" {
		return label
	}
	fields := strings.Fields(n)
	for j, w := range fields {
		if w == "kids" || w == "wild" || w == "west" || w == "with" || w == "world" {
			fields[j] = strings.ToUpper(w[:1]) + w[1:]
			continue
		}
		if studioInitials.MatchString(w) {
			fields[j] = strings.ToUpper(w)
			continue
		}
		if j > 0 && (w == "and" || w == "of" || w == "the") {
			continue
		}
		runes := []rune(w)
		runes[0] = unicode.ToUpper(runes[0])
		fields[j] = string(runes)
	}
	return strings.Join(fields, " ")
}
func displayNetwork(raw string) string {
	n := studioStem(raw)
	if n == "" {
		return raw
	}
	for _, s := range []string{" east", " west", " pacific", " central", " mountain"} {
		if strings.HasSuffix(n, s) {
			return prettyNetwork(strings.TrimSuffix(n, s)) + " · " + prettyNetwork(strings.TrimSpace(s))
		}
	}
	if v := studioBrands[n]; v != "" {
		return v
	}
	if strings.ContainsAny(raw, "&+!'’") || nonLatin(raw) {
		name := strings.Trim(leadingUSA.ReplaceAllString(nameTransport.ReplaceAllString(quality.ReplaceAllString(raw, " "), " "), ""), " |:-[]")
		if name != "" {
			return strings.Join(strings.Fields(name), " ")
		}
	}
	return prettyNetwork(n)
}

// Each provider contributes at most one vote per category; a provider
// supplying six resolutions must not outvote two other providers.
type studioVotes map[string]map[string]bool

func (v studioVotes) add(value, pid string) {
	if value == "" {
		return
	}
	if v[value] == nil {
		v[value] = map[string]bool{}
	}
	v[value][pid] = true
}
func (v studioVotes) winner() (string, int) {
	name, best := "", 0
	for label, set := range v {
		if len(set) > best {
			name, best = label, len(set)
		} else if len(set) == best {
			name = ""
		}
	}
	return name, best
}

var directoryOrder = []string{"LOCALS", "NEWS", "SPORTS", "ENTERTAINMENT", "MOVIES", "KIDS", "DISCOVERY", "LIFESTYLE", "MUSIC", "STREAMING", "EVENTS", "24/7", "INTERNATIONAL", "REVIEW", "HIDDEN"}
var directoryGenres = []struct {
	parent, leaf string
	re           *regexp.Regexp
}{
	{"SPORTS", "FOOTBALL", regexp.MustCompile(`\b(nfl|ncaaf|football|redzone)\b`)},
	{"SPORTS", "BASKETBALL", regexp.MustCompile(`\b(basketball|nba|wnba|ncaab)\b`)},
	{"SPORTS", "BASEBALL", regexp.MustCompile(`\b(mlb|baseball)\b`)},
	{"SPORTS", "HOCKEY", regexp.MustCompile(`\b(hockey|nhl|ahl)\b`)},
	{"SPORTS", "SOCCER", regexp.MustCompile(`\b(mls|fifa|uefa|soccer|premier league)\b`)},
	{"SPORTS", "MOTORSPORTS", regexp.MustCompile(`\b(racing|nascar|motorsports?|f1|formula 1)\b`)},
	{"SPORTS", "COMBAT", regexp.MustCompile(`\b(wwe|ufc|boxing|mma|wrestling)\b`)},
	{"SPORTS", "REGIONAL", regexp.MustCompile(`\b(fanduel|marquee|bally|regional|sportsnet|nesn)\b`)},
	{"NEWS", "BUSINESS", regexp.MustCompile(`\b(business|cnbc|bloomberg)\b`)},
	{"NEWS", "WEATHER", regexp.MustCompile(`\b(weather|accuweather)\b`)},
	{"MOVIES", "PREMIUM", regexp.MustCompile(`\b(hbo2?|starz|showtime|cinemax|mgm|epix)\b`)},
	{"KIDS", "PRESCHOOL", regexp.MustCompile(`\b(jr|junior|baby|preschool)\b`)},
	{"ENTERTAINMENT", "COMEDY", regexp.MustCompile(`\b(comedy|sitcom)\b`)},
	{"ENTERTAINMENT", "GAME SHOWS", regexp.MustCompile(`\b(game show|gsn)\b`)},
	{"DISCOVERY", "NATURE", regexp.MustCompile(`\b(nature|animal|wildlife|wild)\b`)},
	{"DISCOVERY", "HISTORY", regexp.MustCompile(`\bhistory\b`)},
	{"LIFESTYLE", "HOME & FOOD", regexp.MustCompile(`\b(food|cooking|hgtv|home|diy)\b`)},
	{"MUSIC", "RADIO", audioOnly},
}

func (i *studioIndex) describe(r *studioChannel) {
	tags, groups, services := studioVotes{}, studioVotes{}, studioVotes{}
	cat, why := r.Sources[0].Suggestion, r.Sources[0].Why
	call, net, state, num := "", "", "", ""
	for _, src := range r.Sources {
		g := i.groups[src.Group]
		if src.Why == "Channel name" {
			tags.add(src.Suggestion, g.Provider)
		}
		if src.Why == "Provider group" {
			groups.add(src.Suggestion, g.Provider)
		}
		if g.service != "" {
			services.add(g.service, g.Provider)
		} else if strings.ContainsAny(src.Name, "|:") || cat == "Events" || cat == "Review" || cat == "Entertainment" {
			services.add(serviceFor(src.Name), g.Provider)
		}
		if cat == "Local TV" || cat == "Other markets" {
			s := Source{Name: src.Name, Group: g.Name}
			c := studioCall(s.Name)
			if stations[c].Name != "" {
				call = c
				state = stations[c].State
			}
			if n := affiliateNetwork(s, c); n != "" {
				net = n
			}
			if state == "" {
				if q := qualifiedLocal(s); q != "" {
					state = strings.ToUpper(strings.Split(q, ":")[0])
				}
			}
			if v := localNumber.FindString(normalizedName(src.Name)); v != "" && num == "" {
				num = v
			}
		}
	}
	if len(tags) > 0 || len(groups) > 0 {
		votes, reason := tags, "Network name"
		if len(tags) == 0 {
			votes, reason = groups, "Source groups"
		}
		pick, n := votes.winner()
		if pick == "" {
			cat, why = "Review", "Conflicting category evidence"
		} else {
			cat, why = pick, fmt.Sprintf("%s · %d provider vote(s)", reason, n)
		}
	}
	r.suggested, r.reason = cat, why
	root := strings.ToUpper(cat)
	r.Path = root
	if cat == "Local TV" || cat == "Other markets" {
		if state == "" && strings.Contains(r.Name, " · ") {
			if c := studioCall(r.Name); stations[c].Name != "" {
				state = stations[c].State
				call = c
			}
		}
		if net == "" {
			net = "OTHER"
		}
		if state == "" {
			state = "UNKNOWN"
		}
		r.Path = "LOCALS | " + net + " | " + state
		if call != "" && strings.Contains(r.Name, " · ") && call != "WEEK" && !strings.Contains(r.Name, "(DT") {
			r.Name = net + " · " + call
			if num != "" {
				r.Name += " " + num
			}
			if st := stations[call]; st.Name != "" {
				r.Name += " · " + st.Name
			}
		}
	} else if cat != "Hidden" {
		if !slices.Contains(studioOff, cat) && r.flags&4 == 0 {
			r.Name = displayNetwork(r.Sources[0].Name)
		}
		if service, _ := services.winner(); service != "" {
			r.Path = "STREAMING | " + service
			if cat != "Review" && cat != "Entertainment" {
				r.Path += " | " + root
			}
		} else if !slices.Contains(studioOff, cat) {
			r.Path = root + " | GENERAL"
			n := normal(r.Name)
			for _, rule := range directoryGenres {
				if rule.parent == root && rule.re.MatchString(n) {
					r.Path = root + " | " + rule.leaf
					break
				}
			}
		}
	}
	r.search += " " + strings.ToLower(r.Name+" "+r.Path)
}

func (i *studioIndex) auditDirectory() {
	families, disputed, active := map[string]bool{}, map[string]bool{}, map[string]bool{}
	merged, conflicts, review, raw := 0, 0, 0, 0
	paths, services, parents := map[string]bool{}, map[string]int{}, map[string]int{}
	for _, r := range i.rows {
		raw += len(r.Sources)
		if len(r.Sources) > 1 {
			merged++
		}
		if r.Related > 0 {
			review++
			families[r.Family] = true
			if r.conflict {
				disputed[r.Family] = true
			}
			if cat, _ := i.placement(r); !slices.Contains(studioOff, cat) {
				active[r.Family] = true
			}
		}
		if strings.HasPrefix(r.Review, "Schedule mismatch") {
			conflicts++
		}
		paths[r.Path] = true
		head, rest, _ := strings.Cut(r.Path, " | ")
		parents[head]++
		if head == "STREAMING" {
			service, _, _ := strings.Cut(rest, " | ")
			services[service]++
		}
	}
	if raw != i.raw {
		log.Fatal("Source count mismatch")
	}
	log.Printf("Match audit: distinctCases=%d scheduleConflicts=%d otherCases=%d casesTouchingGuide=%d", len(families), len(disputed), len(families)-len(disputed), len(active))
	log.Printf("Directory audit: retained=%d groupedRows=%d reviewRows=%d conflictRows=%d paths=%d roots=%v services=%v", raw, merged, review, conflicts, len(paths), parents, services)
}
