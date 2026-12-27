package main

import (
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"
)

// Studio only: match typography and clock notation, not loosely similar titles.
var studioBadge = regexp.MustCompile(`(?i)(?:[\s\p{Z}]*[ᴺⁿᴺ][ᵉᴱ][ʷᵂ]|[\s\p{Z}]+(?:NEW|\[NEW\]|\(NEW\)|\(REPEAT\)|\[REPEAT\]))[\s\p{Z}]*$`)
var studioClock = regexp.MustCompile(`(?i)\b(1[0-2]|0?[1-9])(?::00)?\s*([ap])\.?m\.?\b`)
var studioNoTitle = regexp.MustCompile(`^(?:no (?:information|program|programming|data|listing|guide)(?: available)?|to be announced|tba|tbd|not available|unknown|off air|paid programming|programming unavailable)$`)

func cleanShow(s string) string {
	out := strings.TrimSpace(studioBadge.ReplaceAllString(s, ""))
	if out == "" {
		return s
	}
	return out
}
func studioTitle(s string) string {
	s = studioClock.ReplaceAllString(fold(cleanShow(s)), "${1} ${2}m")
	n := normalProgramme(s)
	if studioNoTitle.MatchString(n) {
		return ""
	}
	return n
}

// Multiple resolutions from one provider count once. Never pool a rejected
// signal simply to remove a duplicate from the suggested lineup.
func (i *studioIndex) consensus(identity string, pools []*studioPool, at time.Time) {
	if len(pools) < 2 {
		return
	}
	local := strings.HasPrefix(identity, "station:")
	voters := map[string]int{}
	for k, p := range pools {
		for _, src := range p.row.Sources {
			id := i.groups[src.Group].Provider
			if old, ok := voters[id]; ok && old != k {
				voters[id] = -1
			} else {
				voters[id] = k
			}
		}
	}
	counts := make([]int, len(pools))
	for _, k := range voters {
		if k >= 0 {
			counts[k]++
		}
	}
	for k, n := range counts {
		if n < 2 || n*2 <= len(voters) {
			continue
		}
		leader := pools[k]
		if !local {
			// A name match alone is not enough to hide a national or regional feed.
			if !leader.row.conflict || !strings.HasPrefix(identity, "linear|") {
				return
			}
			if _, ok := studioBrands[studioStem(leader.row.Sources[0].Name)]; !ok {
				return
			}
		}
		for j, p := range pools {
			if j == k {
				continue
			}
			if !local && len(p.row.Sources) != 1 {
				continue
			}
			reason := fmt.Sprintf("%d of %d providers support the other listing", n, len(voters))
			var strongest guideCheck
			for _, a := range leader.signals {
				for _, b := range p.signals {
					check := compareTitles(a.guide, b.guide, at, studioTitle)
					if check.Compared > strongest.Compared {
						strongest = check
					}
				}
			}
			if !local && (!strongest.conflict() || strongest.Compared < 6) {
				continue
			}
			if strongest.Compared > 0 {
				reason += fmt.Sprintf(" · %d/%d titles aligned", strongest.Same, strongest.Compared)
			}
			leader.row.Held += len(p.row.Sources)
			p.row.HoldReason = reason
			if local && p.row.Sources[0].Suggestion == "Local TV" {
				log.Printf("Station check %s: held=%d · %s", identity, len(p.row.Sources), reason)
			}
		}
		return
	}
}

func (i *studioIndex) checkAlternates() {
	held, locals := 0, 0
	for _, r := range i.rows {
		if r.HoldReason == "" {
			continue
		}
		held++
		if r.Sources[0].Suggestion != "Local TV" {
			continue
		}
		locals++
		if a, b := studioTitle(r.Now), studioTitle(r.Next); a != "" && b != "" && a != b {
			for _, other := range i.rows {
				if other.HoldReason != "" || other.Family == r.Family || other.Sources[0].Suggestion != "Local TV" || other.flags&64 != 0 {
					continue
				}
				if studioTitle(other.Now) == a && studioTitle(other.Next) == b {
					r.HoldReason += " · Both snapshot titles match " + other.Name + "; check guide mapping"
					log.Printf("Local schedule overlap: %.65q resembles %.65q", r.Name, other.Name)
					break
				}
			}
		}
	}
	log.Printf("Consensus audit: setAsideRows=%d homeMarketRows=%d", held, locals)
}
