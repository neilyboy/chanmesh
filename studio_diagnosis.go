package main

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Review-only: these looser comparisons never authorize a merge or a fill.
type guideFinding struct {
	Kind, Detail, Left, Right string
	A, B                      Programme
	rank                      int
}

var episodeMarker = regexp.MustCompile(`(?i)\b(?:s\d{1,3}\s*e\d{1,4}|season\s+\d+\s+episode\s+\d+)\b`)

func seriesName(v string) string {
	return studioTitle(strings.Trim(episodeMarker.ReplaceAllString(v, ""), " :-|"))
}

// Count titles occurring only once on each side. Repeated syndicated
// programmes cannot by themselves establish a constant delay.
func uniqueShows(g []Programme) map[string]Programme {
	out := map[string]Programme{}
	for _, p := range g {
		if !programmeOK(p) {
			continue
		}
		k := studioTitle(p.Title)
		if _, ok := out[k]; ok {
			out[k] = Programme{}
		} else {
			out[k] = p
		}
	}
	return out
}
func scheduleOffset(a, b []Programme) *guideFinding {
	left, right := uniqueShows(a), uniqueShows(b)
	votes := map[int]int{}
	common := 0
	for title, x := range left {
		y := right[title]
		if x.Start.IsZero() || y.Start.IsZero() {
			continue
		}
		common++
		delta := y.Start.Sub(x.Start)
		n := int(delta.Round(30*time.Minute) / time.Minute)
		if n != 0 && n >= -240 && n <= 240 && (delta-time.Duration(n)*time.Minute).Abs() <= 3*time.Minute {
			votes[n]++
		}
	}
	for n, v := range votes {
		if v < 3 || v*5 < common*4 {
			continue
		}
		for _, x := range a {
			title := studioTitle(x.Title)
			y := right[title]
			if left[title].Start.IsZero() || y.Start.IsZero() || (y.Start.Sub(x.Start)-time.Duration(n)*time.Minute).Abs() > 3*time.Minute {
				continue
			}
			return &guideFinding{"Possible time shift", fmt.Sprintf("%d of %d unique shared titles start %+d minutes apart (second source relative to first). Check the feed edition.", v, common, n), "", "", x, y, 9}
		}
	}
	return nil
}

func diagnosePair(a, b studioSignal, at time.Time, local bool) *guideFinding {
	x, y := guideWindow(a.guide, at), guideWindow(b.guide, at)
	if len(x) == 0 || len(y) == 0 {
		return nil
	}
	if shift := scheduleOffset(x, y); shift != nil {
		return shift
	}
	check := compareTitles(a.guide, b.guide, at, studioTitle)
	var result *guideFinding
	for _, p := range x {
		if !programmeOK(p) {
			continue
		}
		for _, q := range y {
			if !overlaps(p, q) || !programmeOK(q) || sameSlot(p, q) {
				continue
			}
			if (p.Start.Sub(q.Start)).Abs() > 5*time.Minute && (p.Start.After(at) || q.Start.After(at)) {
				continue
			}
			f := &guideFinding{A: p, B: q}
			switch {
			case studioTitle(p.Title) == studioTitle(q.Title):
				if p.Start.Equal(q.Start) && p.Stop.Equal(q.Stop) {
					f.Kind = "Title formatting"
					f.Detail = "Same normalized title and times, different display text. Check live and repeat labels."
					f.rank = 2
				} else {
					f.Kind = "Timing difference"
					f.Detail = "The title matches, but one or both programme boundaries differ."
					f.rank = 3
				}
			case seriesName(p.Title) != "" && seriesName(p.Title) == seriesName(q.Title):
				f.Kind = "Episode labels"
				f.Detail = "Same series after removing episode numbers. Episodes may differ."
				f.rank = 4
			case a.rawID != "" && a.tvg != "" && a.rawID == b.rawID && check.Compared >= 4 && check.Same*4 <= check.Compared:
				f.Kind = "Check guide mapping"
				f.Detail = "Same guide ID, substantially different schedules. Check which feed the ID refers to."
				f.rank = 8
			case local:
				f.Kind = "Local programming"
				f.Detail = "Different titles on a local station match. Check the affiliate and market."
				f.rank = 6
			default:
				f.Kind = "Different programs"
				f.Detail = "Overlapping listings have different titles. Check regional editions and schedule assignments."
				f.rank = 5
			}
			if result == nil || f.rank > result.rank {
				result = f
			}
		}
	}
	if result == nil && check.Compared > check.Same {
		result = &guideFinding{Kind: "Different programs", Detail: "Compared titles differ: " + check.Example, rank: 5}
	}
	if result != nil {
		result.Detail += " " + check.label() + "."
	}
	return result
}

func (i *studioIndex) diagnoseHold(pool *studioPool, pools []*studioPool, at time.Time, local bool, names map[string]string) *guideFinding {
	best := &guideFinding{Kind: "Competing identity", Detail: "Another candidate shares this identity. There is not enough evidence to choose a schedule."}
	if len(pools) == 1 {
		best = &guideFinding{Kind: "Unresolved schedule", Detail: "The original comparison found a conflict, but the 24-hour window does not isolate a clear cause."}
	}
	label := func(s studioSource) string { return names[i.groups[s.Group].Provider] + " · " + s.Name }
	type key struct{ provider, id string }
	seen := map[[2]key]bool{}
	for a, left := range pool.signals {
		first := pool.row.Sources[a]
		for _, other := range pools {
			for b, right := range other.signals {
				if other == pool && b <= a {
					continue
				}
				second := other.row.Sources[b]
				k := [2]key{{i.groups[first.Group].Provider, left.rawID}, {i.groups[second.Group].Provider, right.rawID}}
				if seen[k] || k[0] == k[1] {
					continue
				}
				seen[k] = true
				finding := diagnosePair(left, right, at, local)
				if finding == nil || finding.rank <= best.rank {
					continue
				}
				finding.Left = label(first)
				finding.Right = label(second)
				if other != pool {
					finding.Detail += " Compared with a separate candidate."
				}
				best = finding
				if best.rank == 9 {
					return best
				}
			}
		}
	}
	return best
}
