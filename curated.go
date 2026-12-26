package main

import (
	"regexp"
	"slices"
	"sort"
	"strings"
)

var auStation = regexp.MustCompile(`^(?:7BRAVO|7FLIX|7MATE|7TWO|SEVEN|9GEM|9GO!?|9LIFE|9RUSH|CHANNEL 9|10(?: COMEDY| DRAMA)?) [(](?:MELBOURNE|SYDNEY|BRISBANE|PERTH|CANBERRA|DARWIN|ADELAIDE|HOBART|TOWNSVILLE|TOOWOOMBA|WIDE BAY|ROCKHAMPTON|MACKAY|CAIRNS|SUNSHINE COAST)[)]$`)
var caStation = regexp.MustCompile(`^(?:CBC |CTV |CTV2 |CITY TV |GLOBAL (?:MONTREAL|TORONTO|SASKATOON|VANCOUVER|MARITIMES|BC)|OMNI (?:EDMONTON|PRAIRIES)|NTV NEWFOUNDLAND|JOYTV 10 BRITISH COLUMBIA|LEGISLATIVE ASSEMBLY OF ONTARIO|RADIO NL LOCAL NEWS NOW - KAMLOOPS)`)
var usStation = regexp.MustCompile(`^(ABC|NBC|CBS|CW|FOX|PBS|MYNET) - ([A-Z]{2}) - ([^()]+) [(]([KW][A-Z]{2,3})[)]$`)

var myStation = regexp.MustCompile(`^MY(?:NET)?(?: [0-9]+)? [(]([KW][A-Z]{2,3})[)](?: (.*))?$`)

func refineOther(c Channel, folder, name string) (string, string) {
	n := strings.TrimSpace(strings.TrimPrefix(name, "Unlocated | "))
	u := strings.ToUpper(n)
	if m := myStation.FindStringSubmatch(u); len(m) > 0 {
		if st := stations[m[1]]; st.Name != "" && st.State != "" {
			return folder, st.State + " | " + st.Name + " · " + m[1] + " (My)"
		}
		if m[2] != "" {
			return folder, "My | " + strings.TrimSpace(strings.SplitN(n, ")", 2)[1]) + " · " + m[1]
		}
	}
	if m := usStation.FindStringSubmatch(u); len(m) > 0 && states[strings.ToLower(m[2])] != "" {
		st := stations[m[4]]
		if st.State == m[2] && (st.Network == m[1] || affiliateNetworks[m[4]] == m[1]) {
			return nationalFolder + m[1], m[2] + " | " + st.Name + " · " + m[4]
		}
		return folder, m[2] + " | " + m[3] + " · " + m[4] + " (" + m[1] + ")"
	}
	switch {
	case auStation.MatchString(u) || u == "7BRAVO":
		return "Australia", n
	case caStation.MatchString(u):
		return "Canada", n
	case strings.HasPrefix(u, "PLEX: LOCAL NOW"):
		return "STREAMING | PLEX", n
	case strings.HasPrefix(u, "XUMO: LOCAL NOW"):
		return "STREAMING | XUMO", n
	case u == "TVNZ 1" || u == "TVNZ 2" || u == "TE REO":
		return "New Zealand", n
	case u == "BBC WORLD NEWS" || u == "DW ENGLISH" || u == "AL JAZEERA":
		return "NEWS", n
	case strings.HasPrefix(u, "GALAVISION"):
		return "ENTERTAINMENT", n
	}
	country := ""
	for _, src := range c.Sources {
		v := region(Source{Group: src.Group})
		if v == "" || (country != "" && v != country) {
			return folder, name
		}
		country = v
	}
	if strings.HasPrefix(name, "Unlocated | ") && studioCall(n) == "" {
		if dest := map[string]string{"au": "Australia", "nz": "New Zealand", "ca": "Canada"}[country]; dest != "" {
			return dest, n
		}
	}
	return folder, name
}

// Only explicit synonyms coalesce. Neither deduplication nor filtering occurs.
var guideAliases = func() map[string]string {
	out := map[string]string{}
	for dest, aliases := range map[string][]string{
		"NEWS": {"News"}, "SPORTS": {"Sports"}, "MOVIES": {"Movies"}, "KIDS": {"Kids"}, "ENTERTAINMENT": {"Entertainment"}, "MUSIC": {"Music"}, "LIFESTYLE": {"Lifestyle"},
		"DISCOVERY": {"Documentary", "Factual"}, "4K": {"4K Channels", "4K UHD"}, "Low bandwidth": {"Low BW", "Low bandwidth SD"},
		"Australia": {"Australian TV", "Australia Free-to-Air"}, "Canada": {"Canadian TV"}, "New Zealand": {"New Zealand TV"},
		"International": {"Internationals", "International Package"}, "Regional": {"Regionals"},
		"STREAMING | AMAZON":      {"Amazon Prime", "Amazon Prime Channels", "EN Amazon Prime Video", "OnePlay Amazon Prime"},
		"STREAMING | PEACOCK":     {"Peacock TV", "Peacock LIVE TV", "OnePlay Peacock Original", "EN Peacock Original"},
		"STREAMING | HULU":        {"OnePlay Hulu Original", "EN Hulu Original"},
		"STREAMING | NETFLIX":     {"OnePlay Netflix Series", "EN Netflix Series"},
		"STREAMING | APPLE TV":    {"EN Apple TV Series", "OnePlay Apple TV Series"},
		"STREAMING | DISNEY+":     {"EN Disney Series", "OnePlay Disney Series"},
		"STREAMING | PARAMOUNT+":  {"Paramount +", "OnePlay Paramount Original"},
		"STREAMING | BBC iPLAYER": {"EN BBCiplayer Series", "OnePlay BBC iplayer Series"},
		"STREAMING | PLEX":        {"PlexTV", "STREAMING | PLEX TV"}, "STREAMING | XUMO": {"Xumo"},
		"STREAMING | TUBI": {"Tubi TV"}, "STREAMING | PLUTO TV": {"Pluto TV"}, "STREAMING | SAMSUNG TV+": {"Samsung TV+"},
		"Sky Mix Series": {"OnePlay Sky Mix Series", "EN Sky Mix Series"}, "Sky Store Premiere": {"OnePlay Sky Store Premiere", "EN Sky Store Premiere"},
		"A-League": {"Australian A-League"}, "NRL": {"Australian NRL"}, "AFL": {"Australian AFL"}, "MiLB": {"MILB Direct"}, "WHL": {"Live WHL"},
		"UEFA Champions League": {"Live UEFA Champions League"}, "UEFA Europa League": {"Live UEFA Europa League"},
		"UEFA Conference League": {"Live UEFA Europa Conf League"}, "FA Cup": {"Live FA Cup"}, "GAA GO": {"Live GAAGO"},
	} {
		for _, a := range append(aliases, dest) {
			out[normal(a)] = dest
		}
	}
	return out
}()
var daily = []string{homeFolder, "NEWS", "SPORTS", "ENTERTAINMENT", "MOVIES", "KIDS", "DISCOVERY", "LIFESTYLE", "MUSIC"}

func rankedShelf(n string) bool {
	return slices.Index(daily, n) > 0 || strings.HasPrefix(n, "STREAMING | ")
}
func shelfPriority(n string) int {
	if i := slices.Index(daily, n); i >= 0 {
		return i
	}
	if strings.HasPrefix(n, nationalFolder) {
		if n == nationalFolder+"OTHER" {
			return 12
		}
		return 11
	}
	if strings.HasPrefix(n, "STREAMING | ") {
		return 13
	}
	switch n {
	case "24/7", "Low bandwidth", "Australia", "Canada", "International", "New Zealand", "UK":
		return 20
	case "Unsorted", "Adult":
		return 30
	}
	return 15
}
func (l *lineup) setEdition(e *guideEdition) {
	l.edition = e
	l.ordered = nil
	l.espn = nil
	l.shelves = nil
	if e == nil || !e.Curated {
		return
	}
	all := l.outputCategories()
	l.shelves = map[string]*Category{}
	merged := map[string]*Category{}
	for _, cat := range all {
		name := guideAliases[normal(categoryName(cat))]
		if e.Concise {
			name = condense(categoryName(cat), name)
		}
		joinESPN := e.ReviewOther && e.Concise && cat.Key == "event-slots:espn-plus"
		if joinESPN {
			name = espnFolder
		}
		if name == "" || cat.Key == "adult" || (strings.HasPrefix(cat.Key, "event-slots:") && !joinESPN) || cat.Hidden {
			l.ordered = append(l.ordered, cat)
			continue
		}
		if merged[name] == nil {
			cp := *cat
			cp.Name, cp.Override = name, ""
			merged[name] = &cp
			l.ordered = append(l.ordered, &cp)
		}
		l.shelves[cat.Key] = merged[name]
		if name == espnFolder && e.ReviewOther && e.Concise {
			l.espn = merged[name]
		}
	}
	sort.SliceStable(l.ordered, func(i, j int) bool {
		a, b := categoryName(l.ordered[i]), categoryName(l.ordered[j])
		pa, pb := shelfPriority(a), shelfPriority(b)
		if pa == pb && pa == 13 {
			return a < b
		}
		return pa < pb
	})
}

func (l lineup) rankChannels(rows []Channel) {
	score := map[int]int{}
	for _, c := range rows {
		if c.Event != nil || c.IdleSlot != nil || c.UntimedMatchup != "" {
			continue
		}
		providers := map[string]bool{}
		for _, src := range c.Sources {
			if src.Provider != "" {
				providers[src.Provider] = true
			}
		}
		points := min(len(providers), 3)
		for _, p := range c.Guide {
			if p.Start.After(l.now) || !p.Stop.After(l.now) || strings.TrimSpace(p.Title) == "" {
				continue
			}
			switch normal(p.Title) {
			case "no information", "no program information", "no data", "tba", "no info", "unknown", "no programme information":
				continue
			}
			points += 4
			break
		}
		score[c.ID] = points + l.historyAdjustment(c)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		x, ax := l.state.ChannelOrder[a.ID]
		y, by := l.state.ChannelOrder[b.ID]
		if ax != by {
			return ax
		}
		if ax && x != y {
			return x < y
		}
		if l.edition != nil && l.edition.Concise && (a.Event != nil || b.Event != nil) {
			tier := func(c Channel) int {
				if c.Event == nil {
					return 1
				}
				if c.Event.Start.After(l.now) {
					return 2
				}
				return 0
			}
			if ta, tb := tier(a), tier(b); ta != tb {
				return ta < tb
			}
			if !a.Event.Start.Equal(b.Event.Start) {
				return a.Event.Start.Before(b.Event.Start)
			}
			return a.ID < b.ID
		}
		if score[a.ID] != score[b.ID] {
			return score[a.ID] > score[b.ID]
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
}
func (l lineup) exportIDs() map[int]int {
	ids := map[int]int{}
	groups := l.groupedChannels()
	for _, cat := range l.outputCategories() {
		for _, c := range groups[cat.Key] {
			ids[c.ID]++
		}
	}
	return ids
}
