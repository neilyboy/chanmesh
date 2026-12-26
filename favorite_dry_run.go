package main

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
)

// Focused rerun without the Studio index or per-device M3U serialization.
func favoriteDryRun(dir string, now time.Time, w io.Writer) error {
	s, err := rehearsalSnapshot(dir)
	if err != nil {
		return err
	}
	if s.Edition == nil || s.Edition.Account == "" {
		return errors.New("no single-account edition")
	}
	next := s.copyForUpdate()
	if previewState(s, next, s.Edition.Account) != next {
		return errors.New("missing pilot")
	}
	rebuild(next, now)
	delta := pilotDelta(s, next, now)
	check := auditInventory(next, now)
	evidence := map[string]int{}
	byID := map[int]Channel{}
	for _, c := range next.Channels {
		byID[c.ID] = c
	}
	for _, row := range check.Findings {
		c := byID[row.Channel]
		for _, flag := range row.Reasons {
			if row.Forced {
				evidence["manual:"+flag]++
			}
			switch flag {
			case "differentTerritories":
				geo := map[string]bool{}
				for _, src := range c.Sources {
					if g := region(src); g != "" {
						geo[g] = true
					}
				}
				if len(geo) > 1 {
					evidence["conflictingResolvedRegions"]++
				} else {
					evidence["prefixOnly"]++
				}
			case "repeatFeed":
				seen := map[feedKey]string{}
				mismatch := false
				for _, src := range c.Sources {
					k := baseFeed(src)
					if url, ok := seen[k]; ok && url != src.URL {
						mismatch = true
					}
					seen[k] = src.URL
				}
				if mismatch {
					evidence["differentEndpoints"]++
				} else {
					evidence["sameEndpoint"]++
				}
			case "crossServiceEvent":
				matched := c.Event != nil
				for _, src := range c.Sources {
					if c.Event == nil {
						break
					}
					event := namedEvent(src.Name, now)
					if event.Start.IsZero() || !event.Start.Equal(c.Event.Start) || eventTitleKey(event.Title) != eventTitleKey(c.Event.Title) || strings.TrimSpace(event.Title) == "" {
						matched = false
					}
				}
				if matched {
					evidence["sameNamedGameAndTime"]++
				} else {
					evidence["needsBroadcastReview"]++
				}
			}
		}
	}
	return json.NewEncoder(w).Encode(map[string]any{"at": now, "impact": delta, "flags": check.Reasons, "evidence": evidence})
}
