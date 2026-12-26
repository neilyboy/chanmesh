package main

import (
	"sort"
	"strings"
)

// A slot number is not a programme identifier. Do not let the active window
// on one feed suppress an unrelated idle listing on a second provider.
func protectCandidates(list []candidate) {
	schedules := map[feedKey][]string{}
	for i := range list {
		c := &list[i]
		if !c.event.Start.IsZero() {
			key := baseFeed(c.source)
			schedules[key] = append(schedules[key], eventKey(c.event)+":"+c.event.Stop.UTC().Format("20060102150405")+":"+c.variant)
			continue
		}
		if c.idleSource != "" || c.untimedMatchup != "" {
			continue
		}
		// An explicit station marker can be more specific than a broad group
		// or a reused guide identifier. Leave unqualified names alone.
		if call := localMarker(c.source); call != "" && c.callsign == "" {
			c.callsign = call
		}
		if auditESPN.MatchString(c.source.Name) && c.callsign == "" {
			c.variant += ":espn-brand"
		}
		if regionPrefix.MatchString(c.source.Name) && c.callsign == "" && !regionalStation.MatchString(c.source.Name) {
			if country := region(Source{Name: c.source.Name}); country != "" {
				c.geo = country
			}
		}
	}
	for i := range list {
		c := &list[i]
		if c.idleSource == "" {
			continue
		}
		entries := schedules[baseFeed(c.source)]
		if len(entries) > 0 {
			sort.Strings(entries)
			c.variant += ":schedule:" + strings.Join(entries, ";")
		}
	}
}

// Only reserve IDs while the old feed is still present. This preserves
// legitimate renumbering via alias when a provider replaces a source ID.
// Prefer the original primary when a pool splits, then source overlap.
func reserveLinearIDs(old []Channel, groups map[int][]candidate, order []int) map[int]int {
	byFeed := map[feedKey]int{}
	for _, r := range order {
		for _, c := range groups[r] {
			if c.event.Start.IsZero() && c.idleSource == "" && c.untimedMatchup == "" {
				byFeed[baseFeed(c.source)] = r
			}
		}
	}
	owners := map[int]int{}
	for _, ch := range old {
		if ch.Event != nil || ch.IdleSlot != nil || ch.UntimedMatchup != "" {
			continue
		}
		votes := map[int]int{}
		best := 0
		for i, src := range ch.Sources {
			if r, ok := byFeed[baseFeed(src)]; ok {
				votes[r]++
				if i == 0 {
					owners[ch.ID] = r
					break
				}
				if votes[r] > best {
					owners[ch.ID] = r
					best = votes[r]
				}
			}
		}
	}
	return owners
}
