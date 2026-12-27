package main

import (
	"regexp"
	"strings"
	"time"
)

// Schedule evidence stays in the temporary builder, never in the serving index.
type studioSignal struct {
	variant  bool
	rawID    string
	numbered bool
	guide    []Programme
	tvg      string
}
type studioPool struct {
	row     *studioChannel
	signals []studioSignal
}

var studioTechnical = regexp.MustCompile(`(?i)\b(?:full[ -]?hd|ultra[ -]?hd|sd|hdr10?|hd[ +]?feed|(?:50|60|30|25)\s*fps|x26[45]|h[.]?26[45]|vip feed|source [ab]|back[ -]?up|alternate feed|1080i|720i|uhd|fhd)\b`)
var studioShiftID = regexp.MustCompile(`(?i)(?:^|[._ -])(east|west|pacific|mountain|central)(?:[._ -]|$)`)
var studioNation = regexp.MustCompile(`(?i)^(?:[\s|:\[\]-]*)([a-z]{2,3})\s*[|:\]]`)
var studioPlus = regexp.MustCompile(`([[:alnum:]])\s*\+`)
var usaBrand = regexp.MustCompile(`(?i)\busa\s+network\b`)
var studioSpelling = map[string]string{
	"espn 1": "espn", "espn one": "espn", "espn two": "espn2", "espn news": "espnews", "espn university": "espnu", "fox sports one": "fs1", "fox sports two": "fs2", "fox sports1": "fs1", "fox sports2": "fs2", "big ten network": "btn", "big 10 network": "btn", "nhl net": "nhl network", "nfl net": "nfl network", "nba television": "nba tv", "nbatv": "nba tv", "mlb net": "mlb network",
	"a e network": "a e", "tru tv": "trutv", "sy fy": "syfy", "sci fi channel": "syfy", "free form": "freeform", "turner broadcasting system": "tbs", "turner network tv": "tnt", "country music tv": "cmt", "tvland": "tv land", "nick jr channel": "nick junior", "disney jr channel": "disney junior", "disney xd channel": "disney xd", "cartoon network east": "cartoon network east", "nat geo wild": "nat geo wild", "national geographic wild": "nat geo wild", "natgeo wild": "nat geo wild", "discovery id": "investigation discovery", "hbo 2": "hbo2", "home box office 2": "hbo2", "showtime 2": "showtime2", "starz encore": "starz encore", "sci channel": "science channel", "foodnetwork": "food network", "h g tv": "hgtv", "c span": "cspan", "c span 2": "cspan2", "c span 3": "cspan3", "cnn usa": "cnn", "fox business channel": "fox business", "ms nbc": "msnbc",
}

func studioStem(raw string) string {
	clean := studioTechnical.ReplaceAllString(fold(raw), " ")
	clean = usaBrand.ReplaceAllString(clean, "usanetwork")
	n := normalizedName(studioPlus.ReplaceAllString(clean, "$1 plus "))
	n = strings.ReplaceAll(n, "usanetwork", "usa network")
	suffix := ""
	for _, v := range []string{" east", " west", " pacific", " central", " mountain"} {
		if strings.HasSuffix(n, v) {
			suffix = v
			n = strings.TrimSuffix(n, v)
			break
		}
	}
	if s := studioSpelling[n]; s != "" {
		n = s
	}
	return canonicalNetwork(n) + suffix
}

func marketHint(s Source) string {
	for _, label := range []string{s.Name, s.Group} {
		if m := studioNation.FindStringSubmatch(label); len(m) > 1 {
			c := strings.ToLower(m[1])
			if knownCountries[c] == "drop" {
				return c
			}
			if r := region(Source{Name: label}); r != "" {
				return r
			}
		}
	}
	if r := region(s); r != "" {
		return r
	}
	if m := countrySuffix.FindStringSubmatch(s.TVG); len(m) > 1 {
		c := strings.ToLower(m[1])
		if knownCountries[c] != "" {
			return c
		}
	}
	return ""
}

func studioIdentity(s Source, cat, market string, home map[string]string, flags int) (key, label string, local bool) {
	if cat == "Hidden" || cat == "Events" || flags&4 != 0 {
		return
	}
	if cat == "Local TV" || cat == "Other markets" {
		if cat == "Other markets" {
			st := stations[studioCall(s.Name)]
			if st.Name == "" {
				return
			}
			market = st.Name
			home = nil
		}
		id, display := localIdentity(s, market, home)
		if id == "" {
			return
		}
		return "station:" + id, display, true
	}
	if flags&8 != 0 && flags&3 == 0 && cat != "24/7" && cat != "International" {
		if id := audioStationKey(s); id != "" {
			return id, "", false
		}
	}
	n := studioStem(s.Name)
	if len(n) < 2 || slotPatternStudio(n) || slotTitle.MatchString(n) || n == "channel" || n == "unknown" || n == "live" || n == "sports" || n == "news" {
		return
	}
	country := marketHint(s)
	if country == "usa" {
		country = "us"
	}
	if country == "gb" {
		country = "uk"
	}
	if country == "can" {
		country = "ca"
	}
	if country == "us" {
		country = ""
	}
	lang := ""
	if flags&2 != 0 {
		lang = strings.ToLower(s.Language)
		if lang == "" {
			lang = "foreign"
		}
	}
	if cat == "International" && country == "" && lang == "" {
		return
	}
	kind := "linear"
	if cat == "24/7" || cat == "International" {
		kind = cat
	}
	variant := strings.ToLower(strings.ReplaceAll(shift.FindString(s.Name), " ", ""))
	if variant == "" {
		if m := studioShiftID.FindStringSubmatch(s.TVG); len(m) > 1 {
			variant = strings.ToLower(m[1])
		}
	}
	return strings.Join([]string{kind, n, country, lang, variant}, "|"), "", false
}

// Compare every schedule in the pool. A missing schedule must never bridge
// two contradictory sets of programmes. A TVG ID by itself isn't an identity.
func (p *studioPool) candidate(in studioSignal, local bool, at time.Time) (int, string) {
	best, why := 0, "Needs guide evidence"
	if local {
		best, why = 1, "Station + network · no confirmed schedule"
	}
	for _, other := range p.signals {
		if in.numbered && other.numbered {
			if in.tvg != "" && other.tvg != "" && in.tvg != other.tvg {
				return -1, "Different audio guide IDs"
			}
			if best == 0 {
				best, why = 1, audioEvidence
			}
		}
		check := compareTitles(other.guide, in.guide, at, studioTitle)
		if in.numbered && check.Compared > check.Same {
			return -1, "Schedule mismatch · " + check.label()
		}
		if check.conflict() || check.Compared >= 2 && check.Same*2 < check.Compared {
			return -1, "Schedule mismatch · " + check.label()
		}
		if check.Same >= 3 && check.Same*4 >= check.Compared*3 {
			best, why = 3, check.label()
		} else if best < 2 && in.tvg != "" && in.tvg == other.tvg {
			best, why = 2, "Identity + guide ID"
		}
	}
	return best, why
}

func pickPool(pools []*studioPool, in studioSignal, local bool, at time.Time) (*studioPool, string) {
	var winner *studioPool
	score, why := 0, "Single source"
	tied := false
	for _, p := range pools {
		rank, evidence := p.candidate(in, local, at)
		if rank < 0 {
			if score == 0 {
				why = evidence
			}
			continue
		}
		if rank == 0 {
			if why == "Single source" {
				why = evidence
			}
			continue
		}
		if rank == score {
			tied = true
		}
		if rank > score {
			winner, score, why, tied = p, rank, evidence, false
		}
	}
	if tied {
		return nil, "Ambiguous · multiple possible matches"
	}
	return winner, why
}
