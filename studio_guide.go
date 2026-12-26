package main

import (
	"fmt"
	"log"
	"slices"
	"strings"
	"time"
)

// Only the short, attributed projection survives indexing. Never write back
// to provider schedules, and never use inherited programmes as evidence.
type guideFill struct {
	Start, Stop        time.Time
	Title, From, Proof string
}
type sourceSchedule struct {
	Agreement int `json:",omitempty"`
	Now, Next string
	Fills     []guideFill `json:",omitempty"`
}

func guideWindow(g []Programme, at time.Time) []Programme {
	var out []Programme
	end := at.Add(24 * time.Hour)
	for _, p := range g {
		if !p.Start.Before(end) {
			break
		}
		if !p.Stop.After(at) || !p.Stop.After(p.Start) || p.Start.IsZero() {
			continue
		}
		out = append(out, p)
	}
	return out
}
func programmeOK(p Programme) bool {
	return studioTitle(p.Title) != "" && !emptyEvent.MatchString(p.Title) && p.Stop.Sub(p.Start) <= 8*time.Hour
}
func overlaps(a, b Programme) bool { return a.Start.Before(b.Stop) && b.Start.Before(a.Stop) }
func sameSlot(a, b Programme) bool {
	return a.Start.Equal(b.Start) && a.Stop.Equal(b.Stop) && normal(fold(cleanShow(a.Title))) == normal(fold(cleanShow(b.Title)))
}
func (i *studioIndex) validateGuides(groups map[string][]*studioPool, at time.Time) {
	names := map[string]string{}
	for _, p := range i.providers {
		names[p.ID] = p.Name
	}
	counts := map[string]int{}
	reasons := map[string]int{}
	filled, slots, current := 0, 0, 0
	for identity, pools := range groups {
		if !strings.HasPrefix(identity, "linear|") && !strings.HasPrefix(identity, "station:") {
			continue
		}
		for _, pool := range pools {
			row := pool.row
			if len(row.Sources) < 2 || len(row.Sources) != len(pool.signals) {
				continue
			}
			ids := make([]string, len(row.Sources))
			windows := make([][]Programme, len(ids))
			block := len(pools) > 1 || row.HoldReason != "" || row.conflict
			missing, verified := false, false
			var first Programme
			for j, s := range pool.signals {
				ids[j] = i.groups[row.Sources[j].Group].Provider
				windows[j] = guideWindow(s.guide, at)
				info := &sourceSchedule{}
				row.Sources[j].Guide = info
				for _, p := range windows[j] {
					if !programmeOK(p) {
						continue
					}
					if p.Start.After(at) {
						info.Next = cleanShow(p.Title)
						break
					}
					if !first.Start.IsZero() && !sameSlot(first, p) {
						block = true
					}
					first = p
					info.Now = cleanShow(p.Title)
				}
				if info.Now == "" {
					missing = true
				}
			}
			// Check all distinct native schedules, not only the two that won
			// the original match. Resolutions from one account get one vote.
			type pair struct{ a, b int }
			proof := map[pair]int{}
			for j, s := range pool.signals {
				for k := 0; k < j; k++ {
					other := pool.signals[k]
					if ids[j] == ids[k] && s.rawID == other.rawID {
						continue
					}
					check := compareTitles(s.guide, other.guide, at, studioTitle)
					if check.Compared != check.Same {
						block = true
					}
					if ids[j] != ids[k] && check.Same >= 3 {
						verified = true
						proof[pair{j, k}] = check.Same
						proof[pair{k, j}] = check.Same
					}
				}
			}
			switch {
			case block:
				row.GuideStatus = "held"
				row.Finding = i.diagnoseHold(pool, pools, at, strings.HasPrefix(identity, "station:"), names)
				reasons[row.Finding.Kind]++
			case missing:
				row.GuideStatus = "gap"
			case verified:
				row.GuideStatus = "aligned"
			default:
				row.GuideStatus = "limited"
			}
			if !block {
				for j, target := range pool.signals {
					info := row.Sources[j].Guide
					others := map[string]bool{}
					for k := range ids {
						if proof[pair{j, k}] >= 3 {
							others[ids[k]] = true
						}
					}
					info.Agreement = len(others)
					for k, donor := range pool.signals {
						if ids[j] == ids[k] || len(windows[k]) == 0 {
							continue
						}
						aligned := proof[pair{j, k}]
						exactID := target.tvg != "" && target.rawID == donor.rawID
						if aligned == 0 && !exactID {
							continue
						}
						for _, p := range windows[k] {
							if !programmeOK(p) || slices.ContainsFunc(windows[j], func(t Programme) bool { return overlaps(t, p) }) {
								continue
							}
							if slices.ContainsFunc(info.Fills, func(f guideFill) bool { return f.Start.Before(p.Stop) && p.Start.Before(f.Stop) }) {
								continue
							}
							// Reject competing titles or boundaries, even if most providers agree.
							conflict, second := false, false
							for n, window := range windows {
								if n == j {
									continue
								}
								for _, test := range window {
									if !overlaps(test, p) {
										continue
									}
									if !sameSlot(test, p) {
										conflict = true
										break
									}
									if ids[n] != ids[j] && ids[n] != ids[k] && pool.signals[n].rawID == target.rawID && proof[pair{k, n}] >= 3 {
										second = true
									}
								}
								if conflict {
									break
								}
							}
							if conflict || aligned == 0 && !second {
								continue
							}
							reason := fmt.Sprintf("%d distinct titles aligned", aligned)
							if aligned == 0 {
								reason = "Same guide ID and two agreeing providers"
							}
							info.Fills = append(info.Fills, guideFill{p.Start, p.Stop, cleanShow(p.Title), names[ids[k]], reason})
							if !p.Start.After(at) {
								current++
							}
							slots++
						}
					}
					if len(info.Fills) > 0 {
						slices.SortFunc(info.Fills, func(a, b guideFill) int { return a.Start.Compare(b.Start) })
						filled++
						row.GuideStatus = "filled"
					}
				}
			}
			counts[row.GuideStatus]++
		}
	}
	log.Printf("Guide validation: rows=%v filledSources=%d currentFills=%d slots24h=%d", counts, filled, current, slots)
	log.Printf("Guide hold reasons: %v", reasons)
}
