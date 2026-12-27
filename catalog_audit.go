package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

type fixtureInput struct {
	Day, Clock, Title string
	Links             [][]string
}
type auditRow struct {
	Channel, Feeds int
	Forced         bool
	Reasons        []string
}
type fixtureReview struct {
	Index, Link                                 int
	ExactSources                                int
	Channels                                    []int
	TimeMatch, TeamsMatch, WindowMatch, Visible bool
	Slot                                        int
	Status                                      string
}
type auditResult struct {
	At              time.Time
	Counts, Reasons map[string]int
	Findings        []auditRow
	Links           []fixtureReview
}

func offlineAudit(dir, file string, now time.Time, w io.Writer) error {
	var fixtures []fixtureInput
	if file != "" {
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		if len(data) > 16<<20 || json.Unmarshal(data, &fixtures) != nil {
			return errors.New("invalid fixtures")
		}
	}
	s, err := rehearsalSnapshot(dir)
	if err != nil {
		return err
	}
	result := auditInventory(s, now)
	if err := result.checkFixtures(s, fixtures); err != nil {
		return err
	}
	return json.NewEncoder(w).Encode(result)
}

type feedKey struct{ provider, id string }

func baseFeed(src Source) feedKey {
	base, _, _ := strings.Cut(src.ID, ":event:")
	return feedKey{src.Provider, strings.TrimSuffix(base, ":idle")}
}

var auditSide = regexp.MustCompile(`(?i)\b(?:east|west|pacific|mountain|central)\b`)
var auditESPN = regexp.MustCompile(`(?i)\bespn\b`)
var auditCall = regexp.MustCompile(`\b[KW][A-Z]{2,3}\b`)
var auditCamera = regexp.MustCompile(`(?i)\b(?:above the rim|skycam|sky cam|all 22|en espa[nñ]ol|spanish|coach(?:es)? film|home feed|away feed|multiview|multicast|alt cast)\b`)

func localMarker(src Source) string {
	if ignorePlace.MatchString(src.Name) {
		return ""
	}
	upper := strings.ToUpper(src.Name)
	for _, k := range auditCall.FindAllString(upper, -1) {
		if k == "KIDS" || k == "WEST" || k == "WITH" || k == "WILD" || k == "WILL" && !localNetwork.MatchString(upper) {
			continue
		}
		if strings.Contains(upper, "("+k+")") || strings.Contains(upper, k+"-TV") || strings.Contains(upper, k+"-DT") || stations[k].Name != "" && localNetwork.MatchString(upper) {
			return k
		}
	}
	return ""
}
func auditInventory(s *State, now time.Time) auditResult {
	r := auditResult{At: now, Counts: map[string]int{}, Reasons: map[string]int{}}
	n := r.Counts
	mapped := map[feedKey]bool{}
	ids := map[int]bool{}
	dup := map[string]int{}
	linearNames := map[string]int{}
	pilot := newLineup(s, nil, now)
	if s.Edition != nil {
		pilot = deviceLineup(s, s.Edition.Account, now)
	}
	for _, ch := range s.Channels {
		n["channels"]++
		if ids[ch.ID] {
			n["duplicateIDs"]++
		}
		ids[ch.ID] = true
		if pilot.category(ch) != nil {
			n["visible"]++
		}
		if s.channelHidden(ch) {
			n["hidden"]++
		}
		if ch.IdleSlot != nil {
			n["slots"]++
		} else if ch.Event != nil {
			n["events"]++
		} else if ch.UntimedMatchup != "" {
			n["untimed"]++
		} else {
			n["linear"]++
			if len(ch.Guide) == 0 {
				n["noGuide"]++
			}
			for _, p := range ch.Guide {
				if !p.Start.After(now) && p.Stop.After(now) && strings.TrimSpace(p.Title) != "" {
					n["currentGuide"]++
					break
				}
			}
			if key := studioStem(ch.Name); key != "" {
				linearNames[key]++
			}
		}
		row := auditRow{Channel: ch.ID, Feeds: len(ch.Sources)}
		mark := func(k string) {
			if !slices.Contains(row.Reasons, k) {
				row.Reasons = append(row.Reasons, k)
				r.Reasons[k]++
			}
		}
		if len(ch.Sources) == 0 {
			mark("empty")
			n["empty"]++
		} else if len(ch.Sources) == 1 {
			n["single"]++
		} else {
			n["multi"]++
		}
		providers, calls, nets, sides, angles := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
		guideRows := [][]Programme{}
		stationsSeen, espn, ordinary, restricted := false, false, false, 0
		seen := map[feedKey]bool{}
		subs, territories, titles := map[string]bool{}, map[string]bool{}, map[string]bool{}
		hasPlus, hasDisney := false, false
		for _, src := range ch.Sources {
			n["memberships"]++
			k := baseFeed(src)
			mapped[k] = true
			if seen[k] {
				mark("repeatFeed")
			}
			seen[k] = true
			if adultSource(src) {
				restricted++
			}
			providers[src.Provider] = true
			if s.Forced[src.ID] != 0 || s.Forced[k.id] != 0 || ch.Matches[src.ID] == "forced" {
				row.Forced = true
			}
			p := s.Providers[src.Provider]
			if p == nil {
				mark("missingProvider")
			} else if len(ch.Sources) > 1 {
				g := p.Guide[strings.ToLower(strings.TrimSpace(src.TVG))]
				guideRows = append(guideRows, g)
			}
			if ch.IdleSlot != nil {
				service := serviceForSlot(src)
				if service != nil {
					_, number, _ := idleSlotInfo(src, service)
					if number >= 0 && ch.IdleSlot.Number >= 0 && number != ch.IdleSlot.Number {
						mark("slotNumber")
					}
				}
				continue
			}
			if ch.Event != nil || ch.UntimedMatchup != "" {
				hasPlus = hasPlus || espnService.MatchString(src.Name+" "+src.Group)
				hasDisney = hasDisney || strings.Contains(strings.ToLower(src.Name+" "+src.Group), "disney+")
				if w, ok := ch.EventWindows[src.ID]; ok && w.Title != "" {
					titles[eventTitleKey(w.Title)] = true
				}
				if angle := auditCamera.FindString(src.Name); angle != "" {
					angles[normal(angle)] = true
				} else {
					ordinary = true
				}
				if ch.Event != nil {
					if window, ok := ch.EventWindows[src.ID]; ok && !window.Start.Equal(ch.Event.Start) {
						mark("differentStarts")
					}
					if t, ok := zonedListing(src.Name, now); ok && !t.Equal(ch.Event.Start) {
						mark("clockMismatch")
					}
				}
				continue
			}
			if len(ch.Sources) < 2 {
				continue
			}
			if m := regionPrefix.FindStringSubmatch(src.Name); m != nil {
				switch strings.ToLower(m[1]) {
				case "us", "usa":
					territories["us"] = true
				case "uk", "gb":
					territories["uk"] = true
				case "ca", "can":
					territories["ca"] = true
				case "au", "nz", "ie":
					territories[strings.ToLower(m[1])] = true
				}
			}
			if m := stationSubchannel.FindStringSubmatch(src.Name); m != nil {
				subs[m[2]] = true
			}
			call := localMarker(src)
			if call == "" {
				call = station(src.Name)
			}
			if call != "" {
				calls[call] = true
				stationsSeen = true
				if net := strings.ToUpper(localNetwork.FindString(src.Name)); net != "" {
					nets[net] = true
				}
			}
			if auditESPN.MatchString(src.Name) {
				espn = true
			}
			if side := auditSide.FindString(src.Name); side != "" {
				sides[normal(side)] = true
			}
		}
		if restricted > 0 && restricted < len(ch.Sources) {
			mark("mixedRestriction")
		}
		if len(providers) > 1 {
			n["crossProvider"]++
		}
		if len(subs) > 1 {
			mark("differentSubchannels")
		}
		if len(territories) > 1 {
			mark("differentTerritories")
		}
		if len(titles) > 1 {
			mark("differentEventTitles")
		}
		if hasPlus && hasDisney {
			mark("crossServiceEvent")
		}
		if len(calls) > 1 {
			mark("differentCallsigns")
		}
		if len(nets) > 1 {
			mark("differentNetworks")
		}
		if stationsSeen && espn {
			mark("affiliateSports")
		}
		if len(sides) > 1 {
			mark("regionalVariants")
		}
		if len(angles) > 1 || len(angles) == 1 && ordinary {
			mark("broadcastVariants")
		}
		if ch.Event != nil {
			dup[eventKey(*ch.Event)]++
		}
		if len(ch.Sources) > 1 {
			n["pairs"] += len(ch.Sources) * (len(ch.Sources) - 1) / 2
			if row.Forced {
				n["forcedMulti"]++
			}
			if ch.Event == nil && ch.IdleSlot == nil && ch.UntimedMatchup == "" {
				n["linearMulti"]++
				compared, aligned := 0, 0
				for i, g := range guideRows {
					for _, h := range guideRows[:i] {
						n["linearPairs"]++
						if len(g) == 0 || len(h) == 0 {
							continue
						}
						check := compareGuides(g, h, now)
						if check.Compared >= 4 {
							n["comparablePairs"]++
							compared++
							if check.conflict() {
								n["conflictingPairs"]++
								mark("scheduleConflict")
							} else if check.Same*4 >= 3*check.Compared {
								aligned++
								n["alignedPairs"]++
							}
						}
					}
				}
				if compared == 0 {
					n["noComparablePair"]++
				}
				if aligned == len(ch.Sources)*(len(ch.Sources)-1)/2 {
					n["allPairsAligned"]++
				}
			}
		}
		if len(row.Reasons) > 0 {
			n["flagged"]++
			if row.Forced {
				n["flaggedForced"]++
			}
			if pilot.category(ch) != nil {
				n["flaggedVisible"]++
			}
			if restricted == 0 && !slices.Contains(ch.Categories, "adult") {
				r.Findings = append(r.Findings, row)
			}
		}
	}
	for _, v := range dup {
		if v > 1 {
			n["repeatedEventKeys"]++
		}
	}
	for _, v := range linearNames {
		if v > 1 {
			n["repeatedLinearNames"]++
		}
	}
	rules := prepareLineupRules(s.LineupRules)
	for id, p := range s.Providers {
		_, decisions := liveSourceDecisions(s, p, rules)
		n["providers"]++
		n["pending"] += len(p.PendingStreams)
		for _, src := range p.Streams {
			n["raw"]++
			if !p.Enabled {
				n["disabled"]++
				continue
			}
			if mapped[feedKey{id, src.ID}] {
				n["mapped"]++
			} else {
				n["notMapped"]++
				switch decisions[src.ID].action {
				case "keep":
					n["unmappedKeep"]++
				case "review":
					n["unmappedReview"]++
				default:
					n["unmappedOther"]++
				}
			}
		}
	}
	return r
}
