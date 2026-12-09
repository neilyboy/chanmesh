package main

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var words = regexp.MustCompile(`[\p{L}\p{N}]+`)
var quality = regexp.MustCompile(`(?i)\b(uhd|fhd|hd|sd|4k|8k|1080p?|720p?|hevc|h265|raw|ᴿᴬᵂ)\b`)
var regionPrefix = regexp.MustCompile(`(?i)^\s*[|\[( ]*(us|usa|uk|gb|ca|can|au|ie|nz|en|eng)[|\]) :_-]+\s*`)
var shift = regexp.MustCompile(`(?i)(\+\s*[1-9]|\b(?:east|west|time\s*shift)\b)`)
var spanish = regexp.MustCompile(`(?i)\b(telemundo|univision|unimas|uni más|estrellatv)\b`)
var foreign = regexp.MustCompile(`(?i)\b(francais|français|french|bulgaria[n]?|russia[n]?|arabic|arab|turkish|turkey|portuguese|brazil|german|germany|italian|italy|poland|polish|romanian|romania|greek|greece|hindi|punjabi|india|pakistan|bengali|chinese|japanese|korean|thai|vietnamese|filipino|somali|persian|farsi|hebrew|israel|latino|latin america|español|espanol|spanish|mexico|colombia|peru|argentina|netherlands|dutch|nordic|sweden|norway|denmark|finland|serbia|croatia|ukraine|ukrainian|czech|slovak|hungary|hungarian|afghanistan|bangladesh|nepal|tamil|telugu|malayalam|indonesia|albania|balkan|ex yu|armenia|georgia tv|iran|iraq|morocco|tunisia|algeria|africa|nigeria|ethiopia|kenya|cambodia|malaysia)` + `\b`)
var foreignGroup = regexp.MustCompile(`(?i)^\s*[|\[( ]*(ar|fr|bg|ru|tr|pt|br|de|it|pl|ro|gr|al|es|mx|cn|jp|kr|vn|in|pk|nl|ua|se|no|dk|fi|ir|il|ba|rs|hr|cz|hu|sk|af|bd|np|lk|id|ma|tn|dz|et|ng|ke|za)\s*(?:[|\]) :_-]|$)`)
var english = regexp.MustCompile(`(?i)\b(uk|usa|united kingdom|united states|english|canada|australia|ireland|new zealand|sky sports|sky cinema|bbc|itv|cbeebies|channel 4|espn|fox news|cnn|pbs|hbo|showtime|discovery|nickelodeon)\b`)
var event = regexp.MustCompile(`(?i)\b(ppv|pay per view|events?\s+only)\b`)
var seasonal = regexp.MustCompile(`(?i)\b(christmas|holiday|halloween|playoffs|olympics|world cup|thanksgiving|seasonal)\b`)
var stationPattern = regexp.MustCompile(`\b[KW][A-Z]{2,3}(?:-TV|-DT)?\b`)
var localNetwork = regexp.MustCompile(`(?i)\b(abc|nbc|cbs|fox|pbs|cw|ion|telemundo|univision|unimas|estrellatv)\b`)

func normal(s string) string { return strings.Join(words.FindAllString(strings.ToLower(s), -1), " ") }

func streamName(s string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(quality.ReplaceAllString(regionPrefix.ReplaceAllString(s, ""), " "))), " ")
}

func englishDecision(s Source, guide []Programme, spanishLocal bool) (string, string) {
	if spanish.MatchString(s.Name + " " + s.Group) {
		if spanishLocal && (station(s.Name) != "" || english.MatchString(s.Group) || regionPrefix.MatchString(s.Group)) {
			return "keep", "Spanish-language US station"
		}
		return "drop", "Spanish-language station"
	}
	if foreignGroup.MatchString(s.Group) || foreign.MatchString(s.Group) {
		return "drop", "Non-English provider group"
	}
	for _, r := range s.Name {
		if unicode.In(r, unicode.Arabic, unicode.Cyrillic, unicode.Han, unicode.Hangul, unicode.Hiragana, unicode.Katakana, unicode.Devanagari, unicode.Thai, unicode.Hebrew) {
			return "drop", "Non-English name script"
		}
	}
	lang := strings.ToLower(strings.TrimSpace(s.Language))
	if lang == "en" || lang == "eng" || strings.HasPrefix(lang, "en-") {
		return "keep", "XMLTV language"
	}
	if len(lang) == 2 || len(lang) == 3 {
		return "drop", "Non-English XMLTV language"
	}
	en, other := 0, 0
	for _, g := range guide {
		l := strings.ToLower(g.Language)
		if l == "en" || l == "eng" || strings.HasPrefix(l, "en-") {
			en++
		} else if len(l) == 2 || len(l) == 3 {
			other++
		}
	}
	if en > other {
		return "keep", "English XMLTV programme language"
	}
	if other > en {
		return "drop", "Non-English XMLTV programme language"
	}
	tvg := strings.ToLower(strings.TrimSpace(s.TVG))
	for _, suffix := range []string{".us", ".usa", ".uk", ".gb", ".ca", ".au", ".ie", ".nz"} {
		if strings.HasSuffix(tvg, suffix) {
			return "keep", "English-region guide ID"
		}
	}
	if foreign.MatchString(s.Name) && !english.MatchString(s.Name) {
		return "drop", "Non-English channel name"
	}
	if english.MatchString(s.Group+" "+s.Name) || regionPrefix.MatchString(s.Group) || regionPrefix.MatchString(s.Name) {
		return "keep", "English-region label"
	}
	if st := station(s.Name); st != "" && stations[st].State != "" {
		return "keep", "US station callsign"
	}
	return "review", "No reliable language signal"
}

type market struct{ State, Name string }

var stations = map[string]market{
	"WABC": {"NY", "New York"}, "WNBC": {"NY", "New York"}, "WCBS": {"NY", "New York"}, "WNYW": {"NY", "New York"}, "WXTV": {"NY", "New York"},
	"KABC": {"CA", "Los Angeles"}, "KNBC": {"CA", "Los Angeles"}, "KCBS": {"CA", "Los Angeles"}, "KTTV": {"CA", "Los Angeles"}, "KMEX": {"CA", "Los Angeles"},
	"WLS": {"IL", "Chicago"}, "WMAQ": {"IL", "Chicago"}, "WBBM": {"IL", "Chicago"}, "WFLD": {"IL", "Chicago"}, "WGBO": {"IL", "Chicago"},
	"WEEK": {"IL", "Peoria–Bloomington"}, "WHOI": {"IL", "Peoria–Bloomington"}, "WMBD": {"IL", "Peoria–Bloomington"}, "WYZZ": {"IL", "Peoria–Bloomington"}, "WTVP": {"IL", "Peoria–Bloomington"},
	"WAND": {"IL", "Champaign–Springfield–Decatur"}, "WCIA": {"IL", "Champaign–Springfield–Decatur"}, "WICS": {"IL", "Champaign–Springfield–Decatur"}, "WRSP": {"IL", "Champaign–Springfield–Decatur"}, "WILL": {"IL", "Champaign–Springfield–Decatur"},
	"WREX": {"IL", "Rockford"}, "WIFR": {"IL", "Rockford"}, "WTVO": {"IL", "Rockford"}, "WQRF": {"IL", "Rockford"},
	"WHBF": {"IL", "Quad Cities"}, "WQAD": {"IL", "Quad Cities"}, "KWQC": {"IA", "Quad Cities"}, "KLJB": {"IA", "Quad Cities"},
	"KGO": {"CA", "San Francisco"}, "KNTV": {"CA", "San Francisco"}, "KPIX": {"CA", "San Francisco"}, "KTVU": {"CA", "San Francisco"},
	"KTRK": {"TX", "Houston"}, "KPRC": {"TX", "Houston"}, "KHOU": {"TX", "Houston"}, "KRIV": {"TX", "Houston"},
	"WFAA": {"TX", "Dallas–Fort Worth"}, "KXAS": {"TX", "Dallas–Fort Worth"}, "KTVT": {"TX", "Dallas–Fort Worth"}, "KDFW": {"TX", "Dallas–Fort Worth"},
	"WPVI": {"PA", "Philadelphia"}, "WCAU": {"PA", "Philadelphia"}, "KYW": {"PA", "Philadelphia"}, "WTXF": {"PA", "Philadelphia"},
	"WCVB": {"MA", "Boston"}, "WBTS": {"MA", "Boston"}, "WBZ": {"MA", "Boston"}, "WFXT": {"MA", "Boston"},
	"WSB": {"GA", "Atlanta"}, "WXIA": {"GA", "Atlanta"}, "WANF": {"GA", "Atlanta"}, "WAGA": {"GA", "Atlanta"},
	"WPLG": {"FL", "Miami"}, "WTVJ": {"FL", "Miami"}, "WFOR": {"FL", "Miami"}, "WSVN": {"FL", "Miami"},
	"KOMO": {"WA", "Seattle"}, "KING": {"WA", "Seattle"}, "KIRO": {"WA", "Seattle"}, "KCPQ": {"WA", "Seattle"},
	"KMGH": {"CO", "Denver"}, "KUSA": {"CO", "Denver"}, "KCNC": {"CO", "Denver"}, "KDVR": {"CO", "Denver"},
	"WJLA": {"DC", "Washington"}, "WRC": {"DC", "Washington"}, "WUSA": {"DC", "Washington"}, "WTTG": {"DC", "Washington"},
}

func station(name string) string {
	for _, m := range stationPattern.FindAllString(name, -1) {
		callsign := strings.Split(m, "-")[0]
		if _, ok := stations[callsign]; ok && (len(strings.Fields(name)) == 1 || localNetwork.MatchString(name) || strings.Contains(m, "-") || callsign != "WEEK" && callsign != "WILL" && callsign != "KING") {
			return callsign
		}
		if strings.Contains(m, "-") || (len(callsign) == 4 && localNetwork.MatchString(name) && callsign != "KIDS" && callsign != "WEST") {
			return callsign
		}
	}
	return ""
}

func zipMarket(zip string) string {
	if len(zip) != 5 {
		return ""
	}
	p, _ := strconv.Atoi(zip[:3])
	switch {
	case p >= 100 && p <= 104 || p >= 110 && p <= 116:
		return "New York"
	case p >= 900 && p <= 908:
		return "Los Angeles"
	case p == 606 || p == 607 || p == 608:
		return "Chicago"
	case p == 616 || p == 617:
		return "Peoria–Bloomington"
	case p == 618 || p == 625 || p == 627:
		return "Champaign–Springfield–Decatur"
	case p == 611:
		return "Rockford"
	case p == 528:
		return "Quad Cities"
	case p >= 940 && p <= 941 || p >= 944 && p <= 946:
		return "San Francisco"
	case p >= 770 && p <= 772:
		return "Houston"
	case p == 750 || p == 752 || p == 761:
		return "Dallas–Fort Worth"
	case p == 191:
		return "Philadelphia"
	case p >= 21 && p <= 22:
		return "Boston"
	case p == 303 || p == 311:
		return "Atlanta"
	case p == 331 || p == 332:
		return "Miami"
	case p == 981:
		return "Seattle"
	case p == 802:
		return "Denver"
	case p == 200 || p == 202 || p == 203 || p == 204 || p == 205:
		return "Washington"
	}
	return ""
}

var states = map[string]string{
	"al": "Alabama", "ak": "Alaska", "az": "Arizona", "ar": "Arkansas", "ca": "California", "co": "Colorado", "ct": "Connecticut", "de": "Delaware",
	"dc": "District of Columbia", "fl": "Florida", "ga": "Georgia", "hi": "Hawaii", "id": "Idaho", "il": "Illinois", "in": "Indiana", "ia": "Iowa",
	"ks": "Kansas", "ky": "Kentucky", "la": "Louisiana", "me": "Maine", "md": "Maryland", "ma": "Massachusetts", "mi": "Michigan", "mn": "Minnesota",
	"ms": "Mississippi", "mo": "Missouri", "mt": "Montana", "ne": "Nebraska", "nv": "Nevada", "nh": "New Hampshire", "nj": "New Jersey", "nm": "New Mexico",
	"ny": "New York", "nc": "North Carolina", "nd": "North Dakota", "oh": "Ohio", "ok": "Oklahoma", "or": "Oregon", "pa": "Pennsylvania", "ri": "Rhode Island",
	"sc": "South Carolina", "sd": "South Dakota", "tn": "Tennessee", "tx": "Texas", "ut": "Utah", "vt": "Vermont", "va": "Virginia", "wa": "Washington",
	"wv": "West Virginia", "wi": "Wisconsin", "wy": "Wyoming",
}
var stateTag = regexp.MustCompile(`(?:\(([A-Z]{2})\)|,\s*([A-Z]{2})(?:\b|$))`)

type family struct {
	key, name string
	order     int
	dynamic   bool
}

func taxonomy(s Source, settings Settings) []family {
	group := strings.TrimSpace(s.Group)
	label := normal(regionPrefix.ReplaceAllString(group, ""))
	text := normal(group + " " + s.Name)
	contains := func(list ...string) bool {
		for _, v := range list {
			if strings.Contains(" "+text+" ", " "+v+" ") {
				return true
			}
		}
		return false
	}
	if st := station(s.Name); st != "" || contains("local", "locals", "affiliate", "affiliates") {
		m := stations[st]
		state := states[strings.ToLower(m.State)]
		namedState := stateTag.FindStringSubmatch(s.Name + " " + group)
		if state == "" && len(namedState) > 0 {
			state = states[strings.ToLower(namedState[1]+namedState[2])]
		}
		if state == "" {
			state = "Unassigned"
		}
		net := strings.ToUpper(localNetwork.FindString(s.Name + " " + group))
		if net == "" {
			net = "Other"
		}
		out := []family{{"us-local:" + normal(state) + ":" + normal(net), "US Locals / " + state + " / " + net, 40, false}}
		if near := zipMarket(settings.ZIP); near != "" && near == m.Name {
			out = append(out, family{"locals", "Locals", 20, false})
		}
		return out
	}
	if label != "" && seasonal.MatchString(label) {
		return []family{{"provider:" + label, regionPrefix.ReplaceAllString(group, ""), 80, true}}
	}
	switch {
	case contains("adult", "xxx"):
		return []family{{"adult", "Adult", 95, false}}
	case contains("entertainment", "general", "variety"):
		return []family{{"entertainment", "Entertainment", 10, false}}
	case contains("news"):
		return []family{{"news", "News", 25, false}}
	case contains("sports", "sport", "espn", "nfl", "nba", "mlb", "nhl", "mls", "premier league", "f1"):
		out := []family{{"sports", "Sports", 45, false}}
		if settings.SportsSubgroups {
			for _, league := range []string{"nfl", "nba", "mlb", "nhl", "mls", "premier league", "f1"} {
				if contains(league) {
					out = append(out, family{"sports:" + league, "Sports / " + strings.ToUpper(league), 46, false})
					break
				}
			}
			if teamLabel.MatchString(label) {
				out = append(out, family{"sports:team:" + label, "Sports / " + regionPrefix.ReplaceAllString(group, ""), 47, false})
			}
		}
		return out
	case contains("movie", "movies", "cinema", "films", "hbo"):
		return []family{{"movies", "Movies", 30, false}}
	case contains("kids", "children", "cartoons", "cbeebies", "nickelodeon"):
		return []family{{"kids", "Kids", 32, false}}
	case contains("documentary", "documentaries", "discovery", "nature"):
		return []family{{"documentary", "Documentary", 34, false}}
	case contains("music"):
		return []family{{"music", "Music", 36, false}}
	case contains("24 7", "247"):
		return []family{{"247", "24/7", 65, false}}
	case contains("ppv", "events"):
		return []family{{"events", "PPV / Events", 66, false}}
	case label != "" && !containsOnlyRegion(label):
		return []family{{"provider:" + label, regionPrefix.ReplaceAllString(group, ""), 80, true}}
	case contains("uk", "british", "united kingdom"):
		return []family{{"uk", "UK", 50, false}}
	case contains("ca", "canada"):
		return []family{{"canada", "Canada", 51, false}}
	case contains("au", "australia"):
		return []family{{"australia", "Australia", 52, false}}
	default:
		return []family{{"entertainment", "Entertainment", 10, false}}
	}
}

var teamLabel = regexp.MustCompile(`(?i)^(?:nfl|nba|mlb|nhl|mls)\s+.+`)

func containsOnlyRegion(s string) bool {
	switch s {
	case "us", "usa", "uk", "gb", "ca", "can", "au", "ie", "nz", "english", "en", "united states", "united kingdom", "canada", "australia", "ireland", "new zealand", "tv", "live", "live tv", "uk tv", "usa tv", "us tv":
		return true
	}
	return false
}

func guideKeys(guide []Programme, now time.Time) []string {
	if len(guide) < 4 {
		return nil
	}
	var keys []string
	for i := 0; i+4 <= len(guide); i++ {
		if guide[i].Start.Before(now.Add(-2*time.Hour)) || guide[i+3].Start.After(now.Add(24*time.Hour)) {
			continue
		}
		titles := map[string]bool{}
		var key strings.Builder
		for _, entry := range guide[i : i+4] {
			title := normal(entry.Title)
			if title == "" {
				break
			}
			titles[title] = true
			fmt.Fprintf(&key, "%d:%s\x00", entry.Start.UTC().Round(5*time.Minute).Unix(), title)
		}
		if len(titles) >= 3 {
			h := sha256.Sum256([]byte(key.String()))
			keys = append(keys, "epg:"+string(h[:16]))
		}
		if len(keys) >= 12 {
			break
		}
	}
	return keys
}

type candidate struct {
	source                 Source
	guide                  []Programme
	aliases                []string
	geo, variant, callsign string
	forced                 int
}
type cluster struct {
	parent, size, forced   int
	variant, callsign, geo string
}

var geography = regexp.MustCompile(`(?i)^\s*[|\[( ]*(us|usa|uk|gb|ca|can|au|ie|nz)(?:[|\]) :_-]|$)`)

func region(s Source) string {
	for _, x := range []string{s.Group, s.Name} {
		m := geography.FindStringSubmatch(x)
		if len(m) == 0 {
			continue
		}
		raw := strings.ToLower(m[1])
		switch raw {
		case "usa":
			return "us"
		case "gb":
			return "uk"
		case "can":
			return "ca"
		}
		return raw
	}
	return ""
}

func rebuild(s *State, now time.Time) {
	var providers []*Provider
	for _, p := range s.Providers {
		if p.Enabled {
			providers = append(providers, p)
		}
	}
	sort.Slice(providers, func(i, j int) bool {
		if providers[i].Priority != providers[j].Priority {
			return providers[i].Priority > providers[j].Priority
		}
		return providers[i].ID < providers[j].ID
	})
	var list []candidate
	s.Reviews = nil
	for _, p := range providers {
		for _, source := range p.Streams {
			guide := p.Guide[strings.ToLower(strings.TrimSpace(source.TVG))]
			decision, reason := englishDecision(source, guide, s.Settings.IncludeSpanish)
			for _, key := range []string{"source:" + source.ID, "group:" + normal(source.Group), "name:" + normal(source.Name)} {
				if override := s.Rules[key]; override != "" {
					decision = override
					break
				}
			}
			if decision == "drop" {
				continue
			}
			if decision != "keep" {
				s.Reviews = append(s.Reviews, Review{source.ID, p.ID, source.Name, source.Group, reason})
				continue
			}
			c := candidate{source: source, guide: guide, variant: strings.ReplaceAll(strings.ToLower(shift.FindString(source.Name)), " ", ""), callsign: station(source.Name), forced: s.Forced[source.ID], geo: region(source)}
			if c.forced != 0 {
				c.aliases = append(c.aliases, fmt.Sprintf("forced:%d", c.forced))
			}
			if !event.MatchString(source.Group+" "+source.Name) || len(guide) > 0 {
				c.aliases = append(c.aliases, guideKeys(guide, now)...)
				tvg := strings.ToLower(strings.TrimSpace(source.TVG))
				if tvg != "" && tvg != "0" && tvg != "none" && tvg != "null" && tvg != "undefined" && tvg != "n/a" && tvg != "-" {
					c.aliases = append(c.aliases, "tvg:"+tvg)
				}
				if c.callsign != "" {
					c.aliases = append(c.aliases, "station:"+c.callsign)
				}
				name := normal(streamName(source.Name))
				if len(name) >= 3 && (c.callsign != "" || !strings.Contains(normal(source.Group), "local")) {
					c.aliases = append(c.aliases, "name:"+name)
				}
			}
			list = append(list, c)
		}
	}
	sets := make([]cluster, len(list))
	for i, c := range list {
		sets[i] = cluster{i, 1, c.forced, c.variant, c.callsign, c.geo}
	}
	var root func(int) int
	root = func(i int) int {
		if sets[i].parent != i {
			sets[i].parent = root(sets[i].parent)
		}
		return sets[i].parent
	}
	compatible := func(x, y string) bool { return x == "" || y == "" || x == y }
	join := func(i, j int, key string) bool {
		i, j = root(i), root(j)
		if i == j {
			return true
		}
		a, b := sets[i], sets[j]
		if !strings.HasPrefix(key, "forced:") {
			if a.forced != 0 && b.forced != 0 && a.forced != b.forced {
				return false
			}
			if a.variant != b.variant || !compatible(a.callsign, b.callsign) || !compatible(a.geo, b.geo) {
				return false
			}
		}
		if a.size < b.size {
			i, j = j, i
			a, b = b, a
		}
		a.size += b.size
		if a.forced == 0 {
			a.forced = b.forced
		}
		if a.callsign == "" {
			a.callsign = b.callsign
		}
		if a.geo == "" {
			a.geo = b.geo
		}
		sets[i] = a
		sets[j].parent = i
		return true
	}
	for _, class := range []string{"forced:", "epg:", "tvg:", "station:", "name:"} {
		index := map[string][]int{}
		for i, c := range list {
			for _, key := range c.aliases {
				if !strings.HasPrefix(key, class) {
					continue
				}
				found := false
				for _, j := range index[key] {
					if join(i, j, key) {
						found = true
						break
					}
				}
				if !found {
					index[key] = append(index[key], i)
				}
			}
		}
	}
	groups := map[int][]candidate{}
	var order []int
	for i, c := range list {
		r := root(i)
		if groups[r] == nil {
			order = append(order, r)
		}
		groups[r] = append(groups[r], c)
	}
	used := map[int]bool{}
	out := make([]Channel, 0, len(groups))
	// Reserve explicit IDs before assigning automatic IDs.
	for _, r := range order {
		if id := sets[r].forced; id != 0 {
			used[id] = true
		}
	}
	seenCategories := map[string]bool{}
	for _, r := range order {
		members := groups[r]
		id := sets[r].forced
		if id == 0 {
			count := map[int]int{}
			for _, c := range members {
				if old := s.Identities["source:"+c.source.ID]; old != 0 && !used[old] {
					count[old]++
				}
			}
			for old, votes := range count {
				if id == 0 || votes > count[id] || votes == count[id] && old < id {
					id = old
				}
			}
			if id == 0 {
				for _, c := range members {
					for _, key := range c.aliases {
						if old := s.Identities[key+":"+c.variant+":"+c.geo+":"+c.callsign]; old != 0 && !used[old] {
							id = old
							break
						}
					}
					if id != 0 {
						break
					}
				}
			}
		}
		if id == 0 {
			id = s.NextChannel
			s.NextChannel++
		}
		used[id] = true
		name := streamName(members[0].source.Name)
		if name == "" {
			name = members[0].source.Name
		}
		channel := Channel{ID: id, Name: name}
		categories := map[string]bool{}
		future := 0
		for _, c := range members {
			s.Identities["source:"+c.source.ID] = id
			for _, key := range c.aliases {
				if !strings.HasPrefix(key, "epg:") {
					s.Identities[key+":"+c.variant+":"+c.geo+":"+c.callsign] = id
				}
			}
			channel.Sources = append(channel.Sources, c.source)
			coverage := 0
			for _, programme := range c.guide {
				if programme.Stop.After(now) {
					coverage++
				}
			}
			if coverage > future {
				future = coverage
				channel.Guide = c.guide
			}
			for _, f := range taxonomy(c.source, s.Settings) {
				if !categories[f.key] {
					categories[f.key] = true
					channel.Categories = append(channel.Categories, f.key)
				}
				seenCategories[f.key] = true
				cat := s.Categories[f.key]
				if cat == nil {
					cat = &Category{Key: f.key, Name: f.name, Number: s.NextCategory, Order: f.order, Dynamic: f.dynamic, FirstSeen: now, Hidden: f.key == "adult"}
					s.NextCategory++
					s.Categories[f.key] = cat
					if f.dynamic {
						s.alert(now, "New category: "+f.name)
					}
				}
				cat.LastSeen = now
			}
		}
		out = append(out, channel)
	}
	for k, c := range s.Categories {
		if c.Dynamic && !seenCategories[k] && now.Sub(c.LastSeen) >= 24*time.Hour {
			delete(s.Categories, k)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	s.Channels = out
}
