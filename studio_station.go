package main

import (
	"fmt"
	"log"
	"strings"
	"time"
)

// A station is a guide presentation, never a pool of interchangeable
// streams. Keep the independent pool objects for Directory and Game Center.
type stationBundle struct {
	parts   []*studioChannel
	display studioChannel
}

func (i *studioIndex) stationDisplay(b *stationBundle) (*studioChannel, bool) {
	route := i.draft.Routes[b.parts[0].ID]
	for _, part := range b.parts {
		if i.draft.Routes[part.ID] != route {
			return nil, false
		}
		for _, s := range part.Sources {
			if i.draft.Routes[s.Group] != "" {
				return nil, false
			}
		}
	}
	return &b.display, true
}

func (i *studioIndex) channelRoute(r *studioChannel) string {
	if b := i.stationBundles[r.ID]; b != nil {
		return i.draft.Routes[b.parts[0].ID]
	}
	return i.draft.Routes[r.ID]
}

// A provider has at most one vote, even when it offers many resolutions.
// Count the actual slot, not just membership of an EPG comparison pool.
func stationVote(entries map[string][]Programme, at time.Time, next bool) (string, int) {
	type slot struct {
		start, stop int64
		title       string
	}
	totals := map[slot]int{}
	labels := map[slot]string{}
	for _, shows := range entries {
		var vote slot
		ambiguous := false
		for _, p := range shows {
			if p.Start.After(at) != next {
				continue
			}
			k := slot{p.Start.Unix(), p.Stop.Unix(), normal(fold(cleanShow(p.Title)))}
			if vote.title != "" && k != vote {
				ambiguous = true
				break
			}
			vote = k
			if labels[k] == "" || cleanShow(p.Title) < labels[k] {
				labels[k] = cleanShow(p.Title)
			}
		}
		if !ambiguous && vote.title != "" {
			totals[vote]++
		}
	}
	for k, n := range totals {
		if n >= 2 && n*2 > len(entries) {
			return labels[k], n
		}
	}
	return "", 0
}

func strongStation(identity string, pools []*studioPool) bool {
	parts := strings.Split(identity, ":")
	if len(parts) != 4 || parts[0] != "station" || len(pools) == 0 || len(pools) == 1 && pools[0].row.GuideStatus != "held" {
		return false
	}
	call, net, sub := parts[1], parts[2], parts[3]
	st := stations[call]
	if st.Name == "" || net == "" {
		return false
	}
	if sub == "" && st.Network != net {
		return false
	}
	if sub != "" && !(call == "WEEK" && (net == "ABC" && sub == "2" || net == "CW" && sub == "3")) {
		return false
	}
	for _, p := range pools {
		if len(p.signals) != len(p.row.Sources) || p.row.Finding != nil && p.row.Finding.Kind == "Possible time shift" {
			return false
		}
		for j, s := range p.row.Sources {
			id := p.signals[j].rawID
			if studioCall(s.Name) != call || shift.MatchString(s.Name) || studioShiftID.MatchString(id) || shift.MatchString(id) || p.signals[j].variant {
				return false
			}
			if c := studioCall(id); c != "" && stations[c].Name != "" && c != call {
				return false
			}
			if n := strings.ToUpper(localNetwork.FindString(s.Name)); n != "" && n != net {
				return false
			}
			if sub != "" && !strings.EqualFold(localNetwork.FindString(s.Name), net) {
				return false
			}
		}
	}
	return true
}

func (i *studioIndex) bundleStations(all map[string][]*studioPool, at time.Time) {
	i.stationBundles = map[string]*stationBundle{}
	home, removed, sources, undecided := 0, 0, 0, 0
	for identity, pools := range all {
		if !strings.HasPrefix(identity, "station:") || !strongStation(identity, pools) {
			continue
		}
		b := &stationBundle{display: *pools[0].row}
		r := &b.display
		r.ID = studioID("station", identity)
		r.Sources = nil
		r.Now = ""
		r.Next = ""
		r.HoldReason = ""
		r.Held = 0
		r.Finding = nil
		r.GuideStatus = "held"
		r.Related = len(pools) - 1
		r.Review = "Separate schedules for this station"
		votes := map[string][]Programme{}
		shifted := false
		for k, p := range pools {
			b.parts = append(b.parts, p.row)
			if k > 0 {
				r.search += " " + p.row.search
			}
			r.flags &= p.row.flags
			for j, src := range p.row.Sources {
				pid := i.groups[src.Group].Provider
				if _, ok := votes[pid]; !ok {
					votes[pid] = nil
				}
				sig := p.signals[j]
				window := guideWindow(sig.guide, at)
				for _, p := range window {
					if !programmeOK(p) {
						continue
					}
					votes[pid] = append(votes[pid], p)
					if p.Start.After(at) {
						break
					}
				}
				if src.Guide == nil {
					src.Guide = &sourceSchedule{}
					for _, show := range window {
						if !programmeOK(show) {
							continue
						}
						if show.Start.After(at) {
							src.Guide.Next = cleanShow(show.Title)
							break
						}
						src.Guide.Now = cleanShow(show.Title)
					}
				}
				if len(pools) > 1 {
					src.Evidence = fmt.Sprintf("Schedule %d · %s", k+1, src.Evidence)
				}
				r.Sources = append(r.Sources, src)
				for _, prev := range pools[:k] {
					for _, other := range prev.signals {
						if scheduleOffset(window, guideWindow(other.guide, at)) != nil {
							shifted = true
							break
						}
					}
				}
			}
		}
		if shifted {
			continue
		}
		title, n := stationVote(votes, at, false)
		r.flags &^= 32 | 64 | 128
		if len(votes) < 2 {
			r.flags |= 64
		}
		if title == "" {
			r.flags |= 128
			if len(votes) < 2 {
				r.flags |= 32
			}
		}
		r.StationNote = fmt.Sprintf("Same station · %d separate schedules. ", len(pools))
		if len(pools) == 1 {
			r.StationNote = "Same station · guide differences. "
			r.Finding = pools[0].row.Finding
		}
		if n > 0 {
			r.Now = title
			r.Next, _ = stationVote(votes, at, true)
			r.StationNote += fmt.Sprintf("Current listing supported by %d of %d providers.", n, len(votes))
		} else {
			r.StationNote += "No majority. Compare the original listings below."
			undecided++
		}
		for _, part := range b.parts {
			part.station = b
		}
		i.stationBundles[r.ID] = b
		i.keys[r.ID] = true
		removed += len(pools) - 1
		sources += len(r.Sources)
		if r.suggested == "Local TV" {
			home++
		}
	}
	log.Printf("Station presentation: eligibleStations=%d home=%d sources=%d duplicateRows=%d noMajority=%d", len(i.stationBundles), home, sources, removed, undecided)
}

func (i *studioIndex) auditStations() {
	active, reduced, home, sources, total := 0, 0, 0, 0, 0
	for _, row := range i.rows {
		if b := row.station; b != nil {
			if display, ok := i.stationDisplay(b); ok {
				if row != b.parts[0] {
					continue
				}
				row = display
				active++
				reduced += len(b.parts) - 1
			}
		}
		total += len(row.Sources)
		if cat, _ := i.placement(row); cat == "Local TV" {
			home++
			sources += len(row.Sources)
		}
	}
	log.Printf("Station view audit: active=%d collapsedRows=%d localRows=%d localSources=%d accounted=%d expected=%d", active, reduced, home, sources, total, i.raw)
}
