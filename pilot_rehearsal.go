package main

import "time"

// Offline only. Never replace the shared server state with this projection.
func previewState(saved, candidate *State, user string) *State {
	if saved.Edition != nil && saved.Edition.Account != "" && user == saved.Edition.Account {
		if _, ok := saved.Devices[user]; ok {
			return candidate
		}
	}
	return saved
}

func pilotDelta(saved, next *State, now time.Time) map[string]int {
	u := saved.Edition.Account
	a, b := deviceLineup(saved, u, now), deviceLineup(next, u, now)
	a.setEdition(a.edition)
	b.setEdition(b.edition)
	x, y := a.channels(), b.channels()
	n := sourceDelta(x, y, &b)
	_, compat := favoritePlan(x, y, now)
	for k, v := range compat {
		n[k] = v
	}
	for _, entry := range []struct {
		prefix string
		l      lineup
		rows   []Channel
	}{{"pre ", a, x}, {"post ", b, y}} {
		l := entry.l
		for _, c := range entry.rows {
			if cat := l.outputCategory(c); l.espn != nil && cat != nil && cat.Key == l.espn.Key {
				n[entry.prefix+l.espnKind(c)]++
				alt := broadcastVariant(c.Name) != ""
				for _, src := range c.Sources {
					alt = alt || broadcastVariant(src.Name) != ""
				}
				if c.Event != nil && alt {
					n[entry.prefix+"marked alternate"]++
				}
			}
		}
	}
	return n
}

// Build review-only compatibility proposals. Never redirect to an event,
// another profile, a split pool, a conflicting guide or an ambiguous feed.
func favoritePlan(old, live []Channel, now time.Time) (map[int]int, map[string]int) {
	linear := func(c Channel) bool { return c.Event == nil && c.IdleSlot == nil && c.UntimedMatchup == "" }
	used := map[int]bool{}
	bySource := map[feedKey][]int{}
	for i, c := range live {
		used[c.ID] = true
		if !linear(c) {
			continue
		}
		for _, v := range c.Sources {
			key := baseFeed(v)
			bySource[key] = append(bySource[key], i)
		}
	}
	proposals := map[int]int{}
	stats := map[string]int{}
	for _, c := range old {
		if used[c.ID] || !linear(c) {
			continue
		}
		idx := -1
		reason := ""
		for _, v := range c.Sources {
			hits := bySource[baseFeed(v)]
			if len(hits) != 1 {
				reason = "missingOrAmbiguous"
				break
			}
			if idx != -1 && idx != hits[0] {
				reason = "split"
				break
			}
			idx = hits[0]
		}
		if reason == "" && idx >= 0 {
			dst := live[idx]
			switch {
			case compareGuides(c.Guide, dst.Guide, now).conflict():
				reason = "guideConflict"
			case len(dst.Sources) == 0 || len(c.Sources) == 0 || adultSource(dst.Sources[0]) != adultSource(c.Sources[0]):
				reason = "restriction"
			case baseFeed(c.Sources[0]) != baseFeed(dst.Sources[0]) && normalizedName(c.Name) != normalizedName(dst.Name):
				reason = "primaryChanged"
			default:
				proposals[c.ID] = dst.ID
				reason = "proposed"
			}
		}
		if reason == "" {
			reason = "empty"
		}
		stats["favorite:"+reason]++
	}
	return proposals, stats
}

func sourceDelta(before, after []Channel, view *lineup) map[string]int {
	n := map[string]int{"before": len(before), "after": len(after)}
	old := map[int]Channel{}
	raw, current := map[feedKey]bool{}, map[feedKey]bool{}
	for _, c := range before {
		old[c.ID] = c
		for _, v := range c.Sources {
			raw[baseFeed(v)] = true
		}
	}
	for _, c := range after {
		for _, v := range c.Sources {
			current[baseFeed(v)] = true
		}
		p, ok := old[c.ID]
		if !ok {
			n["added"]++
			continue
		}
		delete(old, c.ID)
		common := false
		for _, v := range c.Sources {
			for _, w := range p.Sources {
				if baseFeed(v) == baseFeed(w) {
					common = true
				}
			}
		}
		if !common {
			n["noOverlap"]++
			if p.Event == nil && p.IdleSlot == nil && p.UntimedMatchup == "" {
				n["linearSwaps"]++
			}
		}
		if p.Event != nil && c.Event != nil && eventTitleKey(p.Event.Title) == eventTitleKey(c.Event.Title) && !c.Event.Start.Equal(p.Event.Start) {
			n["retimed"]++
		}
		if len(p.Guide) > 0 && len(c.Guide) == 0 {
			n["lostGuide"]++
		}
		if len(p.Sources) > 1 && len(c.Sources) == 1 {
			n["lostLastBackup"]++
		}
	}
	n["removed"] = len(old)
	for _, c := range old {
		if c.Event == nil && c.IdleSlot == nil && c.UntimedMatchup == "" {
			n["linearRemoved"]++
		}
		all := true
		for _, v := range c.Sources {
			if !current[baseFeed(v)] {
				all = false
			}
		}
		if all {
			n["retainedUnderOtherID"]++
		}
	}
	lost := map[feedKey]string{}
	for k := range raw {
		if !current[k] {
			n["lost"]++
			lost[k] = "unmapped"
		}
	}
	for k := range current {
		if !raw[k] {
			n["new"]++
		}
	}
	if view != nil && len(lost) > 0 {
		for _, c := range view.state.Channels {
			for _, v := range c.Sources {
				k := baseFeed(v)
				if prev, ok := lost[k]; ok {
					_, why := view.visibility(c)
					if prev == "unmapped" || c.IdleSlot != nil {
						lost[k] = why
					}
				}
			}
		}
		for _, why := range lost {
			n["loss:"+why]++
		}
	}
	return n
}
