package main

import (
	"errors"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Bare ET/CT/MT/PT require the local offset on the advertised date, not
// today's offset. Use only for review; never silently shift a live window.
var namedZone = regexp.MustCompile(`(?i)\b([ECMP]T)\b`)

func zonedListing(name string, now time.Time) (time.Time, bool) {
	m := namedZone.FindStringSubmatch(name)
	if len(m) == 0 {
		return time.Time{}, false
	}
	clock := matchupClock(name)
	if len(clock) < 4 || !strings.EqualFold(clock[3], m[1]) {
		return time.Time{}, false
	}
	local := kickoffLocation(clock, nil)
	if local == nil {
		return time.Time{}, false
	}
	wall := namedEvent(namedZone.ReplaceAllString(name, "UTC"), now).Start.UTC()
	if wall.IsZero() {
		return time.Time{}, false
	}
	t := time.Date(wall.Year(), wall.Month(), wall.Day(), wall.Hour(), wall.Minute(), 0, 0, local)
	if t.Format("2006-01-02 15:04") != wall.Format("2006-01-02 15:04") || t.Add(time.Hour).Format("2006-01-02 15:04") == t.Format("2006-01-02 15:04") {
		return time.Time{}, false
	}
	return t, true
}
func listedTeams(title, label string) bool {
	sides := matchup.Split(title, 2)
	if len(sides) != 2 {
		return false
	}
	hay := " " + normal(fold(label)) + " "
	for _, v := range sides {
		needle := normal(fold(v))
		if len(needle) < 3 || !strings.Contains(hay, " "+needle+" ") {
			return false
		}
	}
	return true
}
func (r *auditResult) checkFixtures(s *State, fixtures []fixtureInput) error {
	if len(fixtures) == 0 {
		return nil
	}
	zone, err := time.LoadLocation("America/Chicago")
	if err != nil {
		return err
	}
	type pair struct{ name, group string }
	// One private snapshot per provider. Without explicit binding,
	// report inventory similarities only, never verified assignments.
	scope := os.Getenv("CHANMESH_FIXTURE_PROVIDER")
	if scope != "" && (s.Providers[scope] == nil || !s.Providers[scope].Enabled) {
		return errors.New("unknown fixture scope")
	}
	raw := map[pair][]feedKey{}
	ref := map[feedKey][]int{}
	needed := map[pair]bool{}
	for _, f := range fixtures {
		for _, v := range f.Links {
			if len(v) != 2 || v[0] == "" || v[1] == "" {
				return errors.New("invalid channel hint")
			}
			needed[pair{v[0], v[1]}] = true
		}
	}
	for id, p := range s.Providers {
		if p.Enabled && (scope == "" || scope == id) {
			for _, src := range p.Streams {
				k := pair{src.Name, src.Group}
				if needed[k] {
					raw[k] = append(raw[k], feedKey{id, src.ID})
				}
			}
		}
	}
	for i, c := range s.Channels {
		for _, src := range c.Sources {
			k := baseFeed(src)
			ref[k] = append(ref[k], i)
		}
	}
	pilot := newLineup(s, nil, r.At)
	if s.Edition != nil {
		pilot = deviceLineup(s, s.Edition.Account, r.At)
	}
	n := r.Counts
	for i, f := range fixtures {
		start, err := time.ParseInLocation("2006-01-02 15:04", f.Day+" "+f.Clock, zone)
		if err != nil || f.Title == "" {
			return errors.New("bad fixture")
		}
		n["fixtures"]++
		if len(f.Links) == 0 {
			n["tbc"]++
			continue
		}
		n["withHints"]++
		hasExact, hasVisible := false, false
		for j, v := range f.Links {
			n["hints"]++
			keys := raw[pair{v[0], v[1]}]
			if len(keys) == 1 {
				n["uniqueHints"]++
				hasExact = true
			} else if len(keys) > 1 {
				n["ambiguousHints"]++
			} else {
				n["unmatchedHints"]++
			}
			row := fixtureReview{Index: i, Link: j, ExactSources: len(keys), Slot: -1}
			for _, key := range keys {
				for _, idx := range ref[key] {
					c := s.Channels[idx]
					if c.IdleSlot != nil || adultSource(c.Sources[0]) || slices.Contains(c.Categories, "adult") {
						continue
					}
					if !slices.Contains(row.Channels, c.ID) {
						row.Channels = append(row.Channels, c.ID)
					}
					if pilot.category(c) != nil {
						row.Visible = true
					}
					if c.Event != nil && c.Event.Start.Equal(start) {
						row.WindowMatch = true
					}
				}
			}
			if row.Visible && len(keys) == 1 {
				hasVisible = true
			}
			if !espnService.MatchString(v[0]) && !espnService.MatchString(v[1]) {
				continue
			}
			n["espnHints"]++
			src := Source{Name: v[0], Group: v[1]}
			_, row.Slot, _ = idleSlotInfo(src, serviceForSlot(src))
			t, ok := zonedListing(v[0], start)
			row.TimeMatch = ok && start.Equal(t)
			row.TeamsMatch = listedTeams(f.Title, v[0])
			switch {
			case row.Slot < 0 || !row.TimeMatch || !row.TeamsMatch:
				row.Status = "insufficient evidence"
			case len(keys) != 1:
				row.Status = "missing or ambiguous raw feed"
			case len(row.Channels) != 1:
				row.Status = "missing or ambiguous event"
			case !row.WindowMatch:
				row.Status = "stored time differs"
			case scope == "":
				row.Status = "unscoped candidate only"
			case !row.Visible:
				row.Status = "outside lineup"
			default:
				row.Status = "matched event"
			}
			r.Links = append(r.Links, row)
		}
		if hasExact {
			n["fixturesExactHint"]++
		}
		if hasVisible {
			n["fixturesVisibleHint"]++
		}
	}
	return nil
}
