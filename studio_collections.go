package main

import (
	"log"
	"regexp"
	"strings"
)

// Collections are overlapping indexes, not new channels or fallback pools.
const (
	streaming     = "Streaming"
	extraSports   = "Sports extras"
	audioStations = "Music & radio"
	specials      = "Events & PPV"
	loops         = "24/7 channels"
	privateTV     = "Adult 18+"
	outsideFull   = "Outside full guide"
)

var collectionOrder = []string{sportsHub, streaming, extraSports, audioStations, specials, loops, privateTV}
var sportsPack = regexp.MustCompile(`\b(espn plus|espn extra|espn player|dazn|fubo|nfl|redzone|sunday ticket|nba|wnba|league pass|mlb|extra innings|nhl|center ice|mls|season pass|ncaa[a-z]*|college sports|big ten plus|btn plus|sec plus|ufc|wwe|boxing|mma|pga|golf|racing|nascar|formula 1|f1|cricket|soccer|epl|uefa|fifa|premier league|rugby|tennis|flo sports|flosports|nfhs|hockey|basketball|football|baseball|sports extras?|sports events?|bein sports|ahl|whl|ohl)\b`)
var musicPack = regexp.MustCompile(`\b(sirius ?xm|sirius|sxm|musicchoice|music choice|stingray|audio|radio|music only|music stations|music channels|iheartradio|tunein|dmx|xtra music|sonic tap|sonictap|xm radio)\b`)
var adultPack = regexp.MustCompile(`(?i)(?:\b18\s*\+|\b(?:adults?|xxx|xxxl|x[ -]rated|adultos|after dark|pay per night)\b)`)
var adultSwim = regexp.MustCompile(`(?i)\badult\s+swim\b`)
var radioServices = regexp.MustCompile(`\b(sirius ?xm|sirius|sxm|xm radio|music ?choice|stingray|iheartradio|tunein|dmx|sonic ?tap)\b`)

func radioService(n string) string {
	switch m := radioServices.FindString(n); m {
	case "siriusxm", "sirius xm", "sxm", "sirius", "xm radio":
		return "SiriusXM"
	case "musicchoice", "music choice":
		return "Music Choice"
	case "stingray":
		return "Stingray"
	case "iheartradio":
		return "iHeartRadio"
	case "tunein":
		return "TuneIn"
	case "sonictap", "sonic tap":
		return "SonicTap"
	default:
		return strings.ToUpper(m)
	}
}

func restrictedStudio(s Source) bool {
	return adultPack.MatchString(adultSwim.ReplaceAllString(s.Group+" "+s.Name, ""))
}

func (i *studioIndex) indexCollections(r *studioChannel) {
	if r.suggested == "Hidden" {
		if r.reason == "Restricted group" {
			r.packs = []string{privateTV}
		}
		return
	}
	var service, sport, music, event, loop bool
	if strings.HasPrefix(r.Path, "STREAMING | ") {
		service = true
	}
	event = r.suggested == "Events"
	loop = r.suggested == "24/7"
	music = r.flags&8 != 0
	for _, src := range r.Sources {
		g := i.groups[src.Group]
		n := normal(studioPlus.ReplaceAllString(fold(src.Name+" "+g.Name), "$1 plus "))
		svc := g.service
		if svc == "" {
			svc = serviceFor(src.Name)
		}
		if svc != "" {
			service = true
			if r.service == "" {
				r.service = svc
			}
		}
		if svc == "ESPN+" || svc == "DAZN" || sportsPack.MatchString(n) || src.Suggestion == "Sports" && (r.flags&4 != 0 || r.flags&64 != 0) || event && genericEnglishGroup.MatchString(n) && strings.Contains(n, "sport") {
			sport = true
		}
		if musicPack.MatchString(n) || src.Suggestion == "Music" {
			music = true
			if r.radio == "" {
				r.radio = radioService(n)
			}
			if musicPack.MatchString(n) {
				r.audio = true
			}
		}
		if src.Suggestion == "Events" || eventGroup.MatchString(g.Name) || r.flags&4 != 0 {
			event = true
		}
		if src.Suggestion == "24/7" {
			loop = true
		}
	}
	if service {
		r.packs = append(r.packs, streaming)
	}
	if sport {
		r.packs = append(r.packs, extraSports)
	}
	if music {
		r.packs = append(r.packs, audioStations)
		if r.radio == "" {
			if r.audio {
				r.radio = "Other audio"
			} else {
				r.radio = "Music TV"
			}
		}
	}
	if event {
		r.packs = append(r.packs, specials)
	}
	if loop {
		r.packs = append(r.packs, loops)
	}
	r.Sports = i.sportLabels(r, sport, event)
	if len(r.Sports) > 0 {
		r.packs = append(r.packs, sportsHub)
	}
	if event || sport || service || len(r.Sports) > 0 {
		r.schedule = listingSchedule(r)
	}
}

func listingSchedule(r *studioChannel) string {
	placeholder := false
	for _, title := range []string{r.Now, r.Next} {
		if title == "" {
			continue
		}
		if emptyEvent.MatchString(title) || studioTitle(title) == "" {
			placeholder = true
			continue
		}
		return "scheduled"
	}
	for _, s := range r.Sources {
		if emptyEvent.MatchString(s.Name) {
			placeholder = true
			continue
		}
		if matchup.MatchString(s.Name) || datedEvent.MatchString(s.Name) || dayMonthEvent.MatchString(s.Name) || monthDayEvent.MatchString(s.Name) {
			return "named"
		}
	}
	if placeholder {
		return "placeholder"
	}
	return "unknown"
}

func (i *studioIndex) included(r *studioChannel, section string) bool {
	if r.HoldReason != "" || len(r.packs) == 0 || r.reason == "Disabled provider" {
		return false
	}
	if section != "Hidden" {
		return true
	}
	if r.reason != "Restricted group" || i.draft.Routes[r.ID] != "" {
		return false
	}
	for _, s := range r.Sources {
		if i.draft.Routes[s.Group] == "Hidden" {
			return false
		}
	}
	return true
}

func (i *studioIndex) auditCollections() {
	i.auditStations()
	breakdown := map[string]int{}
	defer func() { log.Printf("Sports filters: %v", breakdown) }()
	reasons := map[string]int{}
	events := map[string]int{}
	sports, availability := map[string]int{}, map[string]int{}
	sourceCounts := map[string]int{}
	groups := map[string]int{}
	checked, numbered, merged := 0, 0, 0
	radio, services := map[string]int{}, map[string]int{}
	sizes := map[string]int{}
	added := map[string]int{}
	full, core, extras, unique := 0, 0, 0, 0
	for _, r := range i.rows {
		section, _ := i.placement(r)
		on := studioOn(section)
		if on {
			core++
		}
		main := on
		if i.included(r, section) {
			for _, pack := range r.packs {
				sizes[pack]++
				if pack == sportsHub {
					for _, kind := range []string{"channels", "events", "networks", "multi", "regional"} {
						if i.sportMatch(r, kind, "") {
							breakdown[kind]++
						}
					}
					if i.sportMatch(r, "events", "useful") {
						breakdown["namedOrScheduledEvents"]++
					}
					for _, label := range r.Sports {
						sports[label]++
					}
					availability[r.schedule]++
				}
				if pack == specials {
					events[r.schedule]++
				}
				if pack == audioStations {
					radio[r.radio]++
				}
				if pack == streaming {
					services[r.service]++
				}
				if !on {
					added[pack]++
				}
				if pack != privateTV {
					main = true
				}
			}
		}
		if main {
			full++
			if !on {
				extras++
				if r.flags&64 != 0 {
					unique++
				}
			}
		}
		bucket := "Full"
		if !main {
			bucket = outsideFull
			if section == "Hidden" {
				bucket = "Hidden"
				if i.included(r, section) {
					bucket = privateTV
				}
			} else {
				reasons[gapReason(r, section)]++
			}
		}
		sourceCounts[bucket] += len(r.Sources)
		for _, s := range r.Sources {
			groups[s.Group]++
			checked++
		}
		if r.radio != "" && len(r.Sources) > 1 {
			merged++
			for _, s := range r.Sources {
				if s.Evidence == audioEvidence {
					numbered++
				}
			}
		}
	}
	unbalanced := 0
	for id, g := range i.groups {
		if groups[id] != g.Count {
			unbalanced++
		}
	}
	log.Printf("Inventory audit: indexed=%d expected=%d groups=%d unbalancedGroups=%d sources=%v outsideRows=%v groupedMusicRows=%d numberNameMatches=%d", checked, i.raw, len(i.groups), unbalanced, sourceCounts, reasons, merged, numbered)
	log.Printf("Collections audit: everyday=%d full=%d additional=%d singleProviderAdditional=%d visible=%v beyondEveryday=%v", core, full, extras, unique, sizes, added)
	log.Printf("Collection services: music=%v streaming=%v", radio, services)
	log.Printf("Event inventory: %v", events)
	log.Printf("Sports inventory: tags=%v coverage=%v", sports, availability)
}

func gapReason(r *studioChannel, section string) string {
	if r.HoldReason != "" {
		return "Held for review"
	}
	return section
}
