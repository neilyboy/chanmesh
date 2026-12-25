package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

type guideCheck struct {
	Same, Compared int
	Example        string
}

func (c guideCheck) conflict() bool { return c.Compared >= 4 && c.Same == 0 }
func (c guideCheck) label() string {
	if c.Compared == 0 {
		return "No comparable schedule"
	}
	verdict := "Inconclusive"
	if c.conflict() {
		verdict = "Conflict"
	} else if c.Same >= 3 && c.Same*4 >= 3*c.Compared {
		verdict = "Corroborated"
	}
	return fmt.Sprintf("%s · %d/%d titles aligned", verdict, c.Same, c.Compared)
}

// Sorted XMLTV, one-to-one comparisons. Do not treat missing listings,
// repeating placeholder titles or unrelated time windows as disagreement.
func compareGuides(a, b []Programme, now time.Time) guideCheck {
	return compareTitles(a, b, now, normalProgramme)
}

func compareTitles(a, b []Programme, now time.Time, titleKey func(string) string) guideCheck {
	var check guideCheck
	if len(a) == 0 || len(b) == 0 {
		return check
	}
	const tolerance = 5 * time.Minute
	start, end := now.Add(-2*time.Hour), now.Add(24*time.Hour)
	j := sort.Search(len(b), func(i int) bool { return !b[i].Start.Before(start.Add(-tolerance)) })
	seenA, seenB := map[string]bool{}, map[string]bool{}
	for _, p := range a {
		if p.Start.Before(start) {
			continue
		}
		if p.Start.After(end) || check.Compared >= 12 {
			break
		}
		for j < len(b) && b[j].Start.Before(p.Start.Add(-tolerance)) {
			j++
		}
		if j == len(b) {
			break
		}
		if b[j].Start.After(p.Start.Add(tolerance)) {
			continue
		}
		q := b[j]
		j++
		x, y := titleKey(p.Title), titleKey(q.Title)
		if x == "" || y == "" || seenA[x] || seenB[y] {
			continue
		}
		seenA[x], seenB[y] = true, true
		check.Compared++
		if x == y {
			check.Same++
		} else if check.Example == "" {
			check.Example = p.Title + " / " + q.Title
		}
	}
	return check
}

type guideConflict struct {
	Left, Right           int
	A, B, Reason, Example string
	Compared              int
}
type discovery struct {
	ID, Provider, Group, Version string
	Count, Kept, Review          int
	Examples                     []string
}

// Persist compact, sorted membership snapshots on acknowledgement only.
// The browser gets display fields, never source URLs or upstream credentials.
func memberKey(src Source) string {
	sum := sha256.Sum256([]byte(src.ID + "\x00" + src.Name))
	return hex.EncodeToString(sum[:12])
}

func (s *State) rememberGroups(versions map[string]string) {
	if s.GroupMembers == nil {
		s.GroupMembers = map[string][]string{}
	}
	for id := range versions {
		delete(s.GroupMembers, id)
	}
	for _, p := range s.Providers {
		if !p.Enabled {
			continue
		}
		cache := map[string]string{}
		for _, src := range p.Streams {
			id, ok := cache[src.Group]
			if !ok {
				id = providerGroupID(p.ID, src.Group)
				cache[src.Group] = id
			}
			if versions[id] != "" {
				s.GroupMembers[id] = append(s.GroupMembers[id], memberKey(src))
			}
		}
	}
	for id := range versions {
		slices.Sort(s.GroupMembers[id])
	}
}

type memberView struct {
	Name  string
	Added bool
}

func (s *State) groupContents(id, query string) ([]memberView, int, int) {
	var rows []memberView
	previous := s.GroupMembers[id]
	added, retained := 0, 0
	for _, g := range s.groupInbox() {
		if g.ID != id {
			continue
		}
		p := s.Providers[g.Provider]
		if p == nil {
			break
		}
		for _, src := range p.Streams {
			if !strings.EqualFold(strings.TrimSpace(src.Group), strings.TrimSpace(g.Group)) {
				continue
			}
			_, known := slices.BinarySearch(previous, memberKey(src))
			if known {
				retained++
			} else {
				added++
			}
			if strings.Contains(strings.ToLower(src.Name), strings.ToLower(query)) {
				rows = append(rows, memberView{src.Name, !known})
			}
		}
		break
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Added != rows[j].Added {
			return rows[i].Added
		}
		return rows[i].Name < rows[j].Name
	})
	return rows, added, max(0, len(previous)-retained)
}

func collectGroups(p *Provider, decisions map[string]sourceDecision) []discovery {
	groups := map[string]*discovery{}
	members := map[string][]string{}
	cache := map[string]string{}
	for _, src := range p.Streams {
		id, ok := cache[src.Group]
		if !ok {
			id = providerGroupID(p.ID, src.Group)
			cache[src.Group] = id
		}
		d := groups[id]
		if d == nil {
			d = &discovery{ID: id, Provider: p.ID, Group: src.Group}
			groups[id] = d
		}
		d.Count++
		if decisions[src.ID].action == "keep" {
			d.Kept++
		}
		if decisions[src.ID].review != "" {
			d.Review++
		}
		if len(d.Examples) < 6 {
			d.Examples = append(d.Examples, src.Name)
		}
		members[id] = append(members[id], src.ID+"\x00"+src.Name)
	}
	out := make([]discovery, 0, len(groups))
	for id, d := range groups {
		sort.Strings(members[id])
		d.Version = fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(members[id], "\n"))))
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Group < out[j].Group })
	return out
}

func (s *State) groupInbox() []discovery {
	if s.Discoveries != nil {
		return s.Discoveries
	}
	var out []discovery
	rules := prepareLineupRules(s.LineupRules)
	for _, p := range s.Providers {
		if p.Enabled {
			_, decisions := liveSourceDecisions(s, p, rules)
			out = append(out, collectGroups(p, decisions)...)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Provider != out[j].Provider {
			return out[i].Provider < out[j].Provider
		}
		return out[i].Group < out[j].Group
	})
	return out
}
