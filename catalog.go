package main

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

var words = regexp.MustCompile(`[\p{L}\p{N}]+`)
var quality = regexp.MustCompile(`(?i)\b(uhd|fhd|hd|sd|4k|8k|1080p?|720p?|hevc|h265|raw|ᴿᴬᵂ)\b`)
var regionPrefix = regexp.MustCompile(`(?i)^\s*[|\[( ]*(us|usa|uk|gb|ca|can|au|ie|nz|en|eng)[|\]) :_-]+\s*`)
var shift = regexp.MustCompile(`(?i)(\+\s*[1-9]|\b(?:east|west|time\s*shift)\b)`)
var spanish = regexp.MustCompile(`(?i)\b(telemundo|univision|unimas|uni más|estrellatv)\b`)
var foreign = regexp.MustCompile(`(?i)\b(francais|français|french|bulgaria[n]?|russia[n]?|arabic|arab|turkish|turkey|portuguese|brazil|german|germany|italian|italy|poland|polish|romanian|romania|greek|greece|hindi|punjabi|india|pakistan|bengali|chinese|japanese|korean|thai|vietnamese|filipino|somali|persian|farsi|hebrew|israel|latino|latin america|español|espanol|spanish|mexico|colombia|peru|argentina|netherlands|dutch|nordic|sweden|norway|denmark|finland|serbia|croatia|ukraine|ukrainian|czech|slovak|hungary|hungarian|afghanistan|bangladesh|nepal|tamil|telugu|malayalam|indonesia|albania|balkan|ex yu|armenia|georgia tv|iran|iraq|morocco|tunisia|algeria|africa|nigeria|ethiopia|kenya|cambodia|malaysia)` + `\b`)
var english = regexp.MustCompile(`(?i)\b(uk|usa|united kingdom|united states|english|canada|australia|ireland|new zealand|sky sports|sky cinema|bbc|itv|cbeebies|channel 4|espn|fox news|cnn|pbs|hbo|showtime|discovery|nickelodeon)\b`)
var event = regexp.MustCompile(`(?i)\b(ppv|pay per view|events?\s+only)\b`)
var seasonal = regexp.MustCompile(`(?i)\b(christmas|holiday|halloween|playoffs|olympics|world cup|thanksgiving|seasonal)\b`)
var stationPattern = regexp.MustCompile(`\b[KW][A-Z]{2,3}(?:-TV|-DT)?\b`)
var stationSubchannel = regexp.MustCompile(`(?i)\b([KW][A-Z]{2,3})(?:-?DT[ -]*|[.-])([2-9]|[1-9][0-9]+)\b`)
var localNetwork = regexp.MustCompile(`(?i)\b(abc|nbc|cbs|fox|pbs|cw|ion|telemundo|univision|unimas|estrellatv)\b`)
var localSubservice = regexp.MustCompile(`\b(pbs kids|create|world|decades|me tv|metv)\b`)

func normal(s string) string { return strings.Join(words.FindAllString(strings.ToLower(s), -1), " ") }

func streamName(s string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(quality.ReplaceAllString(regionPrefix.ReplaceAllString(s, ""), " "))), " ")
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

func homeMarket(settings Settings) string {
	if settings.Market != "" {
		return settings.Market
	}
	return zipMarket(settings.ZIP)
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

const nationalLocalPrefix = "national:"

func localCategory(key string) bool {
	return key == "locals" || strings.HasPrefix(key, nationalLocalPrefix)
}

var affiliateNetworks = map[string]string{
	"WABC": "ABC", "KABC": "ABC", "WLS": "ABC", "WHOI": "ABC", "WQAD": "ABC", "KGO": "ABC", "KTRK": "ABC", "WFAA": "ABC", "WPVI": "ABC", "WCVB": "ABC", "WSB": "ABC", "WPLG": "ABC", "KOMO": "ABC", "KMGH": "ABC", "WJLA": "ABC", "WICS": "ABC", "WTVO": "ABC",
	"WNBC": "NBC", "KNBC": "NBC", "WMAQ": "NBC", "WEEK": "NBC", "KWQC": "NBC", "KNTV": "NBC", "KPRC": "NBC", "KXAS": "NBC", "WCAU": "NBC", "WBTS": "NBC", "WXIA": "NBC", "WTVJ": "NBC", "KING": "NBC", "KUSA": "NBC", "WRC": "NBC", "WAND": "NBC", "WREX": "NBC",
	"WCBS": "CBS", "KCBS": "CBS", "WBBM": "CBS", "WMBD": "CBS", "WHBF": "CBS", "KPIX": "CBS", "KHOU": "CBS", "KTVT": "CBS", "KYW": "CBS", "WBZ": "CBS", "WANF": "CBS", "WFOR": "CBS", "KIRO": "CBS", "KCNC": "CBS", "WUSA": "CBS", "WCIA": "CBS", "WIFR": "CBS",
	"WNYW": "FOX", "KTTV": "FOX", "WFLD": "FOX", "WYZZ": "FOX", "KLJB": "FOX", "KTVU": "FOX", "KRIV": "FOX", "KDFW": "FOX", "WTXF": "FOX", "WFXT": "FOX", "WAGA": "FOX", "KCPQ": "FOX", "KDVR": "FOX", "WTTG": "FOX", "WRSP": "FOX", "WQRF": "FOX",
	"WTVP": "PBS", "WILL": "PBS", "WXTV": "UNIVISION", "KMEX": "UNIVISION", "WGBO": "UNIVISION",
}

func isLocalSubchannel(s Source) bool {
	return stationSubchannel.MatchString(s.Name) || stationSubchannel.MatchString(s.TVG) || localSubservice.MatchString(normal(s.Name))
}

func affiliateNetwork(s Source, callsign string) string {
	for _, label := range []string{s.Name, s.Group} {
		if network := localNetwork.FindString(label); network != "" {
			return strings.ToUpper(network)
		}
	}
	if callsign == "" || isLocalSubchannel(s) {
		return ""
	}
	if network := affiliateNetworks[callsign]; network != "" {
		return network
	}
	return stations[callsign].Network
}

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
	if adultSource(s) {
		return []family{{"adult", "Adult", 95, false}}
	}
	if alwaysOn(s) {
		return []family{{"247", "24/7", 65, false}}
	}
	if isEvent(s) {
		return []family{{"events", "PPV / Events", 66, false}}
	}
	st := station(s.Name)
	if near := homeMarket(settings); near != "" && sourceInMarket(s, st, near) {
		return []family{{"locals", "Locals", 20, false}}
	}
	if st != "" || qualifiedLocal(s) != "" || contains("local", "locals", "affiliate", "affiliates") {
		net := affiliateNetwork(s, st)
		switch net {
		case "ABC", "NBC", "CBS", "FOX", "PBS", "CW":
		default:
			net = "Other"
		}
		return []family{{nationalLocalPrefix + strings.ToLower(net), "National " + net, 40, false}}
	}
	if label != "" && seasonal.MatchString(label) {
		return []family{{"provider:" + label, regionPrefix.ReplaceAllString(group, ""), 80, true}}
	}
	switch {
	case contains("news", "business news", "weather", "cspan", "c span", "bloomberg", "cnbc", "msnbc", "cnn"):
		return []family{{"news", "News", 25, false}}
	case contains("sports", "sport", "espn", "nfl", "nba", "mlb", "nhl", "mls", "premier league", "f1", "football", "soccer", "cricket", "rugby", "racing", "hockey", "basketball", "baseball", "golf", "tennis", "motor sports", "motorsport", "bein", "dazn", "kayo", "flosports", "flo sports", "ifollow", "league pass", "triller", "nfhs") || label == "fite":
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
	case contains("movie", "movies", "cinema", "films", "hbo", "cinemax", "starz", "showtime", "turner classic movies", "tcm"):
		return []family{{"movies", "Movies", 30, false}}
	case contains("kids", "children", "cartoon", "cartoons", "cbeebies", "nickelodeon", "nick jr", "disney channel", "disney junior", "disney xd", "babytv", "pbs kids"):
		return []family{{"kids", "Kids", 32, false}}
	case contains("documentary", "documentaries", "discovery", "nature", "national geographic", "nat geo", "animal planet", "smithsonian", "science channel", "history channel"):
		return []family{{"documentary", "Documentary", 34, false}}
	case contains("music", "radio", "mtv", "stingray", "vevo"):
		return []family{{"music", "Music", 36, false}}
	case contains("entertainment", "general", "variety", "lifestyle", "reality", "comedy", "drama", "talk shows", "food network", "hgtv", "travel channel", "game show"):
		return []family{{"entertainment", "Entertainment", 10, false}}
	case label != "" && !containsOnlyRegion(label):
		return []family{{"provider:" + label, regionPrefix.ReplaceAllString(group, ""), 80, true}}
	case contains("uk", "british", "united kingdom"):
		return []family{{"uk", "UK", 50, false}}
	case contains("ca", "canada"):
		return []family{{"canada", "Canada", 51, false}}
	case contains("au", "australia"):
		return []family{{"australia", "Australia", 52, false}}
	default:
		return []family{{"unsorted", "Unsorted", 90, false}}
	}
}

func adultSource(s Source) bool {
	text := " " + normal(s.Group+" "+s.Name) + " "
	group := strings.TrimSpace(regionPrefix.ReplaceAllString(s.Group, ""))
	return strings.Contains(text, " adult ") || strings.Contains(text, " xxx ") || strings.HasPrefix(group, "18+")
}

func alwaysOn(s Source) bool {
	text := " " + normal(s.Group+" "+s.Name) + " "
	return strings.Contains(text, " 24 7 ") || strings.Contains(text, " 247 ") || strings.Contains(text, " always on ")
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
	type item struct {
		when  time.Time
		title string
	}
	programmes := make([]item, 0, len(guide))
	for _, p := range guide {
		if p.Start.Before(now.Add(-2*time.Hour)) || p.Start.After(now.Add(24*time.Hour)) || len(programmes) > 0 && p.Start.Equal(programmes[len(programmes)-1].when) {
			continue
		}
		if title := normalProgramme(p.Title); title != "" {
			programmes = append(programmes, item{p.Start, title})
		}
	}
	for i := 0; i+4 <= len(programmes); i++ {
		titles := map[string]bool{}
		for _, entry := range programmes[i : i+4] {
			titles[entry.title] = true
		}
		if len(titles) >= 3 {
			for phase, offset := range []time.Duration{0, 150 * time.Second} {
				var key strings.Builder
				for _, entry := range programmes[i : i+4] {
					fmt.Fprintf(&key, "%d:%s\x00", entry.when.Add(offset).Truncate(5*time.Minute).Unix(), entry.title)
				}
				h := sha256.Sum256([]byte(key.String()))
				keys = append(keys, fmt.Sprintf("epg:%d:%s", phase, string(h[:16])))
			}
		}
		if len(keys) >= 40 {
			break
		}
	}
	return keys
}

type candidate struct {
	eventFromGuide         bool
	eventLocalCutoff       bool
	event                  Programme
	untimedMatchup         string
	idleSource             string
	idleFamily             family
	idleNumber             int
	source                 Source
	guide                  []Programme
	aliases                []string
	geo, variant, callsign string
	network                string
	forced                 int
	placement              string
	categories             []family
}
type cluster struct {
	parent, size, forced   int
	variant, callsign, geo string
	network                string
}

func sourceCandidate(source Source) candidate {
	callsign := station(source.Name)
	variant := strings.ReplaceAll(strings.ToLower(shift.FindString(source.Name)), " ", "")
	if alwaysOn(source) {
		variant = "247:" + variant
	}
	return candidate{source: source, variant: variant, callsign: callsign, network: strings.ToLower(affiliateNetwork(source, callsign)), geo: region(source)}
}

func (c candidate) identityKey(alias string) string {
	key := alias + ":" + c.variant + ":" + c.geo + ":" + c.callsign
	if c.callsign != "" {
		return "affiliate:" + c.network + ":" + key
	}
	return key
}

func (c candidate) withLinearAliases(settings Settings) candidate {
	source := c.source
	if tvg := normalizedTVG(source.TVG); tvg != "" {
		c.aliases = append(c.aliases, "tvg:"+tvg)
	}
	if c.callsign != "" && (c.network != "" || !isLocalSubchannel(source)) {
		c.aliases = append(c.aliases, "station:"+c.callsign)
	}
	if local := qualifiedLocal(source); local != "" {
		c.aliases = append(c.aliases, "local:"+local)
	}
	if near := homeMarket(settings); near != "" && sourceInMarket(source, c.callsign, near) {
		if c.network != "" && !localSubservice.MatchString(normal(source.Name)) {
			c.aliases = append(c.aliases, "home-network:"+near+":"+strings.ToUpper(c.network))
		}
	}
	name := normalizedName(stationSubchannel.ReplaceAllString(source.Name, "${1}.${2}"))
	if len(name) >= 3 && (c.callsign != "" || !strings.Contains(normal(source.Group), "local")) {
		c.aliases = append(c.aliases, "name:"+name)
	}
	return c
}

func (c candidate) withForcedAlias() candidate {
	if c.forced != 0 {
		c.aliases = append(c.aliases, fmt.Sprintf("forced:%d", c.forced))
	}
	return c
}

func mergeArchiveGuide(s *State, members []candidate, selected int, guide []Programme, now time.Time) []Programme {
	type listing struct {
		Programme
		source  int
		archive bool
		dropped bool
	}
	var merged []listing
	for i, c := range members {
		if i == selected || archiveProvider(s, c.source) == nil {
			continue
		}
		earliest := now.Add(-time.Duration(c.source.ArchiveDays) * 24 * time.Hour)
		for _, p := range c.guide {
			if !p.Stop.After(now) && !p.Start.Truncate(time.Minute).Before(earliest) {
				merged = append(merged, listing{Programme: p, source: i, archive: true})
			}
		}
	}
	if len(merged) == 0 {
		return guide
	}
	var earliest time.Time
	if selected >= 0 && archiveProvider(s, members[selected].source) != nil {
		earliest = now.Add(-time.Duration(members[selected].source.ArchiveDays) * 24 * time.Hour)
	}
	for _, p := range guide {
		archive := !earliest.IsZero() && !p.Stop.After(now) && !p.Start.Truncate(time.Minute).Before(earliest)
		merged = append(merged, listing{Programme: p, source: selected, archive: archive})
	}
	sort.SliceStable(merged, func(i, j int) bool {
		if merged[i].Start.Equal(merged[j].Start) {
			return merged[i].source == selected && merged[j].source != selected
		}
		return merged[i].Start.Before(merged[j].Start)
	})
	out := make([]Programme, 0, len(merged))
	for i := range merged {
		a := &merged[i]
		if a.dropped {
			continue
		}
		for j := i + 1; j < len(merged) && merged[j].Start.Sub(a.Start) <= archiveListingTolerance; j++ {
			b := &merged[j]
			if b.dropped {
				continue
			}
			if (a.archive || b.archive) && a.source != b.source && !a.Stop.After(now) && !b.Stop.After(now) &&
				sameArchiveListing(a.Programme, b.Programme) {
				if !a.archive && b.archive || a.archive == b.archive && b.source == selected {
					a.dropped = true
					break
				}
				b.dropped = true
			}
		}
		if !a.dropped && (len(out) == 0 || !a.Start.Equal(out[len(out)-1].Start)) {
			out = append(out, a.Programme)
		}
	}
	return out
}

func (c candidate) idleSlot(service *eventService, synthetic bool, forced map[string]int) candidate {
	c.idleSource = c.source.ID
	var key string
	c.idleFamily, c.idleNumber, key = idleSlotInfo(c.source, service)
	c.event, c.guide, c.aliases = Programme{}, nil, nil
	c.eventFromGuide, c.eventLocalCutoff = false, false
	c.untimedMatchup = ""
	c.geo = region(c.source)
	id := c.source.ID + ":idle"
	if assignment := forced[id]; synthetic || assignment != 0 {
		c.source.ID = id
		c.forced = assignment
	}
	if key != "" {
		c.aliases = append(c.aliases, key)
	}
	return c.withForcedAlias()
}

var geography = regexp.MustCompile(`(?i)^\s*[|\[( ]*(us|usa|uk|gb|ca|can|au|ie|nz)(?:[|\]) :_-]|$)`)

func region(s Source) string {
	if m := regionalStation.FindStringSubmatch(s.Name); len(m) > 0 && states[strings.ToLower(m[1])] != "" && localNetwork.MatchString(s.Name) {
		return "us"
	}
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
	rebuildCatalog(s, now, !s.stableCatalog)
}

func rebuildCatalog(s *State, now time.Time, guard bool) {
	s.Discoveries = []discovery{}
	s.GuideConflicts = nil
	aliases := s.categoryAliasIndex()
	resolvedCategories := make(map[string]string)
	legacyCutoffs := s.CatalogVersion == 11
	s.CatalogVersion = catalogVersion
	previousGuideEvents := map[string]Programme{}
	previousGuideWindows := map[string]EventWindow{}
	previousIdle := map[int]bool{}
	previousPrimary := map[int]string{}
	previousAffiliateIDs := map[string]int{}
	for _, c := range s.Channels {
		if len(c.Sources) != 0 {
			previousPrimary[c.ID] = c.Sources[0].ID
		}
		if c.IdleSlot != nil {
			previousIdle[c.ID] = true
		}
		if len(c.EventWindows) == 0 && c.Event != nil && c.EventFromGuide {
			previousGuideEvents[eventKey(*c.Event)] = *c.Event
		}
		for id, window := range c.EventWindows {
			if window.FromGuide {
				key := eventKey(window.Programme)
				if !window.Inferred {
					previousGuideWindows[id] = window
					if old := previousGuideEvents[key]; !legacyCutoffs && !window.LocalCutoff && window.Stop.After(old.Stop) {
						previousGuideEvents[key] = window.Programme
					}
				}
			}
		}
		for _, source := range c.Sources {
			if c.Event == nil && c.IdleSlot == nil && c.UntimedMatchup == "" && station(source.Name) != "" {
				affiliate := sourceCandidate(source).withLinearAliases(s.Settings)
				if adultSource(source) {
					affiliate.variant = "adult:" + affiliate.variant
				}
				for _, alias := range affiliate.aliases {
					key := affiliate.identityKey(alias)
					if old, exists := previousAffiliateIDs[key]; !exists || old == c.ID {
						previousAffiliateIDs[key] = c.ID
					} else {
						previousAffiliateIDs[key] = 0
					}
				}
			}
			base, _, synthetic := strings.Cut(source.ID, ":event:")
			if synthetic && s.Forced[base] == c.ID {
				if s.Forced[source.ID] == 0 {
					s.Forced[source.ID] = c.ID
				}
				delete(s.Forced, base)
			}
		}
	}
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
	legacyAssignments := map[int]int{}
	eventsByAssignment := map[int][]Programme{}
	s.Reviews = nil
	rules := prepareLineupRules(s.LineupRules)
	for _, p := range providers {
		groups, decisions := liveSourceDecisions(s, p, rules)
		s.Discoveries = append(s.Discoveries, collectGroups(p, decisions)...)
		for _, group := range groups {
			if group.Decision == "review" {
				s.Reviews = append(s.Reviews, Review{ID: group.ID, Provider: p.ID, Group: group.Label, Reason: group.Reason, Count: group.Count, English: group.English, NonEnglish: group.NonEnglish})
			}
		}
		for _, source := range p.Streams {
			decision := decisions[source.ID]
			if decision.action != "keep" {
				continue
			}
			guide := p.Guide[strings.ToLower(strings.TrimSpace(source.TVG))]
			always := alwaysOn(source)
			service := serviceForSlot(source)
			explicitIdle := emptyEvent.MatchString(source.Name)
			isEventSource := explicitIdle || !always && (isEvent(source) || eventSlotSource(source, service))
			c := sourceCandidate(source)
			c.guide, c.forced = guide, s.Forced[source.ID]
			if decision.category != "" && !adultSource(source) {
				if cat := s.Categories[decision.category]; cat != nil && cat.Key != "adult" && !strings.HasPrefix(cat.Key, "event-slots:") {
					c.categories = []family{{cat.Key, cat.Name, cat.Order, cat.Dynamic}}
				}
			}
			c.placement = decision.rule
			if isEventSource {
				c.callsign, c.geo, c.variant, c.network = "", "", "", ""
				if adultSource(source) {
					c.variant = "adult:"
				}
				if explicitIdle {
					list = append(list, c.idleSlot(service, false, s.Forced))
					continue
				}
				event, schedule, fromGuide, localCutoff, finishedMatchup := scheduledEventMode(source, guide, now, s.stableCatalog)
				c.event, c.eventFromGuide, c.eventLocalCutoff = event, fromGuide, localCutoff
				if len(schedule) > 0 {
					assigned := -1
					for i, entry := range schedule {
						if assigned == -1 || entry.Start.Before(schedule[assigned].Start) {
							assigned = i
						}
					}
					idle := c
					idle.forced = 0
					seen := map[string]bool{}
					for i, entry := range schedule {
						key := eventKey(entry)
						if seen[key] {
							continue
						}
						seen[key] = true
						eventCandidate := c
						eventCandidate.event, eventCandidate.eventFromGuide = entry, true
						hash := sha256.Sum256([]byte(key))
						eventCandidate.source.ID = fmt.Sprintf("%s:event:%x", source.ID, hash[:12])
						eventCandidate.forced = s.Forced[eventCandidate.source.ID]
						if i == assigned {
							if eventCandidate.forced == 0 && c.forced != 0 {
								legacyAssignments[len(list)] = c.forced
							}
							if id := s.Identities["source:"+source.ID]; previousIdle[id] && s.Identities["source:"+eventCandidate.source.ID] == 0 {
								s.Identities["source:"+eventCandidate.source.ID] = id
							}
						}
						eventCandidate.aliases = []string{key}
						list = append(list, eventCandidate.withForcedAlias())
					}
					list = append(list, idle.idleSlot(service, false, s.Forced))
					delete(s.Forced, source.ID)
					continue
				}
				if !event.Start.IsZero() {
					list = append(list, c.idleSlot(service, true, s.Forced))
					key := eventKey(event)
					c.aliases = append(c.aliases, key)
					if c.forced != 0 {
						if previous, ok := previousGuideEvents[key]; ok && !fromGuide {
							event = previous
						}
						eventsByAssignment[c.forced] = append(eventsByAssignment[c.forced], event)
					}
				} else {
					if title, key := untimedMatchup(source.Name); !localCutoff && !finishedMatchup && key != "" {
						c.untimedMatchup = title
						c.aliases = append(c.aliases, key)
					} else {
						list = append(list, c.idleSlot(service, false, s.Forced))
						continue
					}
				}
			} else {
				c.aliases = append(c.aliases, guideKeys(guide, now)...)
				c = c.withLinearAliases(s.Settings)
			}
			if !isEventSource && adultSource(source) {
				c.variant = "adult:" + c.variant
			}
			list = append(list, c.withForcedAlias())
		}
	}
	// Do this before alias inheritance, so even an untimed alternative
	// cannot inherit a standard broadcast's kickoff.
	for i := range list {
		c := &list[i]
		if !s.stableCatalog && (!c.event.Start.IsZero() || c.untimedMatchup != "") {
			c.variant += broadcastVariant(c.source.Name + " " + c.event.Title)
		}
	}
	type matchupAlias struct {
		key   string
		clock []string
	}
	matchupKeys := map[string]matchupAlias{}
	for _, c := range list {
		if c.untimedMatchup == "" {
			continue
		}
		base := untimedMatchupKey(c.untimedMatchup, "")
		if key := c.aliases[0]; key != base {
			clock := matchupClock(c.source.Name)
			if old, ok := matchupKeys[base+c.variant]; !ok {
				matchupKeys[base+c.variant] = matchupAlias{key, clock}
			} else if old.key != key || old.clock[3] != "" && clock[3] != "" && !strings.EqualFold(old.clock[3], clock[3]) {
				matchupKeys[base+c.variant] = matchupAlias{}
			} else if old.clock[3] == "" && clock[3] != "" {
				matchupKeys[base+c.variant] = matchupAlias{key, clock}
			}
		}
	}
	for i := range list {
		c := &list[i]
		if c.untimedMatchup != "" {
			base := untimedMatchupKey(c.untimedMatchup, "")
			if inherited := matchupKeys[base+c.variant]; inherited.key != "" && c.aliases[0] == base {
				c.aliases[0] = inherited.key
			}
		}
	}
	timedMatchups := map[string][]candidate{}
	for _, c := range list {
		if !c.event.Start.IsZero() && c.event.Stop.After(now.Add(-24*time.Hour)) &&
			!c.event.Start.After(now.Add(24*time.Hour)) && matchup.MatchString(c.event.Title) {
			key := untimedMatchupKey(c.event.Title, "") + c.variant
			timedMatchups[key] = append(timedMatchups[key], c)
		}
	}
	var simulcastSlots []candidate
	for i := range list {
		c := &list[i]
		if c.untimedMatchup == "" {
			continue
		}
		base := untimedMatchupKey(c.untimedMatchup, "")
		clock := strings.TrimPrefix(c.aliases[0], base+":")
		if clock == base {
			clock = ""
		}
		advertised := matchupClock(c.source.Name)
		if advertised == nil && clock != "" {
			advertised = matchupKeys[base+c.variant].clock
		}
		key := ""
		for _, timed := range timedMatchups[base+c.variant] {
			if timed.source.Provider == c.source.Provider {
				continue
			}
			if !matchesKickoff(advertised, clock, timed.event.Start) {
				continue
			}
			event := eventKey(timed.event)
			if key != "" && key != event {
				key = ""
				break
			}
			key = event
		}
		if key != "" {
			simulcastSlots = append(simulcastSlots, c.idleSlot(serviceForSlot(c.source), true, s.Forced))
			c.aliases[0] = key
		}
	}
	list = append(list, simulcastSlots...)
	if guard {
		protectCandidates(list)
	}
	for i, id := range legacyAssignments {
		events := eventsByAssignment[id]
		apply := len(events) == 0
		for _, event := range events {
			if (!event.Start.After(now) && event.Stop.After(now)) || eventKey(event) == eventKey(list[i].event) {
				apply = true
				break
			}
		}
		if apply {
			s.Forced[list[i].source.ID] = id
			list[i].forced = id
			list[i] = list[i].withForcedAlias()
		}
	}
	sort.Slice(s.Reviews, func(i, j int) bool {
		if s.Reviews[i].Count != s.Reviews[j].Count {
			return s.Reviews[i].Count > s.Reviews[j].Count
		}
		return s.Reviews[i].ID < s.Reviews[j].ID
	})
	sets := make([]cluster, len(list))
	guided := make([][]int, len(list))
	anchors := make([]int, len(list))
	type rejection struct {
		left, right int
		reason      string
		check       guideCheck
	}
	rejected := map[[2]int]rejection{}
	matches := make(map[string]string)
	for i, c := range list {
		anchors[i] = i
		if len(c.guide) >= 4 && c.event.Start.IsZero() && c.idleSource == "" && c.untimedMatchup == "" {
			guided[i] = []int{i}
		}
		sets[i] = cluster{parent: i, size: 1, forced: c.forced, variant: c.variant, callsign: c.callsign, geo: c.geo, network: c.network}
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
		left, right := list[i].source.ID, list[j].source.ID
		i, j = root(i), root(j)
		if i == j {
			return true
		}
		a, b := sets[i], sets[j]
		if !strings.HasPrefix(key, "forced:") {
			if a.forced != 0 && b.forced != 0 && a.forced != b.forced {
				return false
			}
			if a.variant != b.variant || !compatible(a.callsign, b.callsign) || !compatible(a.geo, b.geo) || !compatible(a.network, b.network) {
				return false
			}
			// Check every comparable cross-pool pair. An unlisted or
			// partially matching intermediary must not bridge a conflict.
			for _, u := range guided[i] {
				for _, v := range guided[j] {
					x, y := u, v
					if x > y {
						x, y = y, x
					}
					if _, ok := rejected[[2]int{x, y}]; ok {
						return false
					}
					if check := compareGuides(list[x].guide, list[y].guide, now); check.conflict() {
						if len(rejected) < 500 {
							rejected[[2]int{x, y}] = rejection{x, y, strings.SplitN(key, ":", 2)[0], check}
						}
						return false
					}
				}
			}
		}
		if a.size < b.size {
			i, j = j, i
			a, b = b, a
		}
		for _, id := range []string{left, right} {
			if matches[id] == "" {
				matches[id] = strings.SplitN(key, ":", 2)[0]
			}
		}
		a.size += b.size
		if s.stableCatalog {
			if len(list[anchors[j]].guide) > len(list[anchors[i]].guide) {
				anchors[i] = anchors[j]
				guided[i] = guided[j]
			}
		} else {
			guided[i] = append(guided[i], guided[j]...)
		}
		guided[j] = nil
		if a.forced == 0 {
			a.forced = b.forced
		}
		if a.callsign == "" {
			a.callsign = b.callsign
		}
		if a.geo == "" {
			a.geo = b.geo
		}
		if a.network == "" {
			a.network = b.network
		}
		sets[i] = a
		sets[j].parent = i
		return true
	}
	for _, class := range []string{"forced:", "epg:", "tvg:", "station:", "local:", "home-network:", "event:", "slot:", "name:"} {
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
	var owners map[int]int
	if guard {
		owners = reserveLinearIDs(s.Channels, groups, order)
	}
	promoted := map[int]bool{}
	for _, c := range list {
		if !c.event.Start.IsZero() {
			if id := s.Identities["source:"+c.source.ID]; previousIdle[id] {
				promoted[id] = true
			}
		}
	}
	out := make([]Channel, 0, len(groups))
	// Reserve explicit IDs before assigning automatic IDs.
	for _, r := range order {
		if id := sets[r].forced; id != 0 {
			used[id] = true
		}
	}
	seenCategories := map[string]bool{}
	idleSources := map[int][]string{}
	slotEvents := map[string][]Programme{}
	for _, r := range order {
		members := groups[r]
		id := sets[r].forced
		if id == 0 {
			idAvailable := func(id int) bool {
				if owner, ok := owners[id]; ok && owner != r {
					return false
				}
				return id != 0 && !used[id] && !(members[0].idleSource != "" && promoted[id])
			}
			count := map[int]int{}
			for _, c := range members {
				if old := s.Identities["source:"+c.source.ID]; idAvailable(old) {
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
						identity := c.identityKey(key)
						old := s.Identities[identity]
						if id, exists := previousAffiliateIDs[identity]; exists {
							old = id
						}
						if idAvailable(old) {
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
		if sets[r].forced != 0 {
			primary := previousPrimary[id]
			for i := 1; i < len(members); i++ {
				if members[i].source.ID == primary {
					c := members[i]
					copy(members[1:i+1], members[:i])
					members[0] = c
					break
				}
			}
		}
		name := streamName(members[0].source.Name)
		if name == "" {
			name = members[0].source.Name
		}
		if strings.TrimSpace(name) == "" && members[0].idleFamily.key != "" {
			name = members[0].idleFamily.name + " slot"
		}
		channel := Channel{ID: id, Name: name}
		guideEvents := map[string]Programme{}
		var earliestStart, latestStop time.Time
		for _, c := range members {
			if c.eventFromGuide && !c.eventLocalCutoff {
				key := eventKey(c.event)
				if old := guideEvents[key]; c.event.Stop.After(old.Stop) {
					guideEvents[key] = c.event
				}
			}
		}
		categories := map[string]bool{}
		var assignedCategory string
		schoolLabel := ""
		future, selectedGuide := 0, -1
		for memberIndex, c := range members {
			s.Identities["source:"+c.source.ID] = id
			for _, key := range c.aliases {
				if !strings.HasPrefix(key, "epg:") {
					s.Identities[c.identityKey(key)] = id
				}
			}
			channel.Sources = append(channel.Sources, c.source)
			if reason := matches[c.source.ID]; reason != "" {
				if channel.Matches == nil {
					channel.Matches = map[string]string{}
				}
				channel.Matches[c.source.ID] = reason
			}
			if c.placement != "" {
				if channel.Placements == nil {
					channel.Placements = map[string]string{}
				}
				channel.Placements[c.source.ID] = c.placement
			}
			if c.idleSource != "" {
				idleSources[id] = append(idleSources[id], c.idleSource)
				if channel.IdleSlot == nil || channel.IdleSlot.Number < 0 && c.idleNumber >= 0 {
					channel.IdleSlot = &IdleEventSlot{Number: c.idleNumber}
				}
			}
			if channel.UntimedMatchup == "" {
				channel.UntimedMatchup = c.untimedMatchup
			}
			if !c.event.Start.IsZero() || c.untimedMatchup != "" {
				if nfhsLabel.MatchString(c.source.Group) || nfhsLabel.MatchString(c.source.Name) {
					schoolLabel = "NFHS"
				} else if schoolLabel == "" && schoolEventLabel.MatchString(c.source.Group) {
					schoolLabel = "High School"
				}
			}
			if !c.event.Start.IsZero() {
				key := eventKey(c.event)
				window := EventWindow{Programme: c.event, FromGuide: c.eventFromGuide, LocalCutoff: c.eventLocalCutoff}
				if !window.FromGuide {
					if previous, ok := previousGuideWindows[c.source.ID]; ok && eventKey(previous.Programme) == key {
						window = previous
					} else if current, ok := guideEvents[key]; ok {
						window.Stop, window.FromGuide, window.Inferred = current.Stop, true, true
					} else if previous, ok := previousGuideEvents[key]; ok {
						window.Stop, window.FromGuide, window.Inferred = previous.Stop, true, true
					}
				}
				if earliestStart.IsZero() || window.Start.Before(earliestStart) {
					earliestStart = window.Start
				}
				if window.Stop.After(latestStop) {
					latestStop = window.Stop
				}
				if channel.EventWindows == nil {
					channel.EventWindows = make(map[string]EventWindow)
				}
				channel.EventWindows[c.source.ID] = window
				if channel.Event == nil || window.FromGuide && !channel.EventFromGuide {
					event := window.Programme
					channel.Event = &event
					channel.EventFromGuide = window.FromGuide
				}
			}
			coverage := 0
			for _, programme := range c.guide {
				if programme.Stop.After(now) {
					coverage++
				}
			}
			if coverage > future || len(channel.Guide) == 0 && len(c.guide) > 0 && c.source.ArchiveDays > 0 {
				future = coverage
				channel.Guide = c.guide
				selectedGuide = memberIndex
			}
			families := c.categories
			if len(families) == 0 {
				families = taxonomy(c.source, s.Settings)
			}
			if !adultSource(c.source) {
				if c.idleFamily.key != "" {
					families = []family{c.idleFamily}
				} else if !c.event.Start.IsZero() || c.untimedMatchup != "" {
					families = []family{{"events", "PPV / Events", 66, false}}
				} else if len(c.categories) != 0 && assignedCategory == "" {
					assignedCategory = families[0].key
				}
			}
			for _, f := range families {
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
				key := f.key
				if len(s.CategoryAliases) != 0 {
					if cached := resolvedCategories[key]; cached != "" {
						key = cached
					} else {
						key = aliases.target(key)
						resolvedCategories[f.key] = key
					}
				}
				if !categories[key] {
					categories[key] = true
					channel.Categories = append(channel.Categories, key)
				}
			}
		}
		if channel.Event != nil {
			channel.Event.Start = earliestStart
			channel.Event.Stop = latestStop
			channel.Name = channel.Event.Title
			channel.Guide = []Programme{*channel.Event}
			channel.UntimedMatchup = ""
		} else if channel.UntimedMatchup != "" {
			channel.Name = channel.UntimedMatchup
		} else if channel.IdleSlot == nil && len(members) > 1 {
			channel.Guide = mergeArchiveGuide(s, members, selectedGuide, channel.Guide, now)
		}
		if channel.Event != nil || channel.UntimedMatchup != "" {
			channel.IdleSlot = nil
			if channel.Event != nil {
				for _, source := range channel.Sources {
					base, _, _ := strings.Cut(source.ID, ":event:")
					slotEvents[base] = append(slotEvents[base], *channel.Event)
				}
			}
		}
		if schoolLabel != "" && !schoolEventPrefix.MatchString(channel.Name) {
			channel.Name = schoolLabel + ": " + channel.Name
		}
		if categories["adult"] {
			channel.Categories = []string{"adult"}
		} else if canMoveChannel(&channel) {
			if key := s.ChannelCategories[id]; s.Categories[key] != nil {
				assignedCategory = key
			}
			if assignedCategory != "" {
				channel.Categories = []string{aliases.target(assignedCategory)}
			}
		}
		out = append(out, channel)
	}
	for _, channel := range out {
		if channel.IdleSlot != nil {
			for _, source := range idleSources[channel.ID] {
				channel.IdleSlot.Events = append(channel.IdleSlot.Events, slotEvents[source]...)
			}
		}
	}
	assignable := make(map[string]bool)
	for _, rule := range rules {
		if rule.Category != "" {
			assignable[rule.Category] = true
		}
	}
	for _, key := range s.SourceCategories {
		assignable[key] = true
	}
	for _, key := range s.GroupRoutes {
		assignable[key] = true
	}
	for _, key := range s.ChannelCategories {
		assignable[key] = true
	}
	for _, rule := range s.CategoryAliases {
		assignable[rule.Source], assignable[rule.Target] = true, true
	}
	for k, c := range s.Categories {
		if strings.HasPrefix(k, "us-local:") || k == "locals" && !seenCategories[k] && !assignable[k] ||
			c.Dynamic && !seenCategories[k] && !assignable[k] && now.Sub(c.LastSeen) >= 24*time.Hour {
			delete(s.Categories, k)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	s.Channels = out
	s.extendEdition()
	for _, r := range rejected {
		a, b := list[r.left].source, list[r.right].source
		x, y := s.Identities["source:"+a.ID], s.Identities["source:"+b.ID]
		if x != 0 && y != 0 && x != y {
			s.GuideConflicts = append(s.GuideConflicts, guideConflict{x, y, a.Provider, b.Provider, r.reason, r.check.Example, r.check.Compared})
		}
	}
	sort.Slice(s.GuideConflicts, func(i, j int) bool {
		a, b := s.GuideConflicts[i], s.GuideConflicts[j]
		if a.Left != b.Left {
			return a.Left < b.Left
		}
		return a.Right < b.Right
	})
}
