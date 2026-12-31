package main

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

func crossProvider(c Channel) bool {
	for i, src := range c.Sources {
		if i > 0 && src.Provider != c.Sources[0].Provider {
			return true
		}
	}
	return false
}

func coverageMatch(s *State, c Channel, id, quality string, at time.Time) bool {
	if len(c.Sources) == 0 {
		return id == "" && quality != "shared" && quality != "conflict" && quality != "alternate" && quality != "exclusive"
	}
	first := c.Sources[0]
	if id != "" {
		found := false
		for _, src := range c.Sources {
			if src.Provider == id {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	switch quality {
	case "shared":
		return crossProvider(c)
	case "exclusive":
		return !crossProvider(c)
	case "alternate":
		return id != "" && first.Provider != id
	case "hidden":
		return s.channelHidden(c)
	case "conflict":
		p := s.Providers[first.Provider]
		if p == nil || !crossProvider(c) {
			return false
		}
		base := p.Guide[strings.ToLower(strings.TrimSpace(first.TVG))]
		seen := map[string]bool{first.Provider: true}
		for _, src := range c.Sources {
			if seen[src.Provider] {
				continue
			}
			seen[src.Provider] = true
			if id != "" && id != first.Provider && id != src.Provider {
				continue
			}
			q := s.Providers[src.Provider]
			if q != nil && compareGuides(base, q.Guide[strings.ToLower(strings.TrimSpace(src.TVG))], at).conflict() {
				return true
			}
			if id == first.Provider {
				break
			}
		}
		return false
	}
	return true
}

type visibilityEdit struct {
	Revision uint64
	IDs      []int
	Hidden   *bool
}

func (f visibilityEdit) apply(s *State) error {
	if f.Revision != s.Revision {
		return errors.New("lineup changed; reload and reselect channels")
	}
	if f.Hidden == nil || len(f.IDs) == 0 || len(f.IDs) > 50 {
		return errors.New("choose visibility and 1 to 50 channels")
	}
	rows := make([]*Channel, 0, len(f.IDs))
	seen := map[int]bool{}
	for _, id := range f.IDs {
		c := findChannel(s, id)
		if c == nil || seen[id] || !canMoveChannel(c) {
			return errors.New("choose distinct, regular channels only")
		}
		seen[id] = true
		rows = append(rows, c)
	}
	for _, c := range rows {
		s.setChannelHidden(*c, *f.Hidden)
	}
	return nil
}

// Only fixed descriptions, internal provider IDs and counts are journaled.
// Do not retain paths, request fields, user identifiers or remote errors.
type activityEntry struct {
	At                   time.Time
	Kind, Text, Provider string
	Warning              bool
}

func appendBounded(rows []activityEntry, item activityEntry, n int) []activityEntry {
	tail := rows[max(0, len(rows)-n+1):]
	out := make([]activityEntry, len(tail)+1)
	copy(out, tail)
	out[len(tail)] = item
	return out
}
func (s *State) record(kind, text, id string, warn bool) {
	s.Journal = appendBounded(s.Journal, activityEntry{time.Now(), kind, text, id, warn}, 300)
}
func (s *State) recordSync(p *Provider, manual, failed bool) {
	mode := "Scheduled"
	if manual {
		mode = "Manual"
	}
	result := fmt.Sprintf("%d sources · %d guide IDs", len(p.Streams), len(p.Guide))
	if failed {
		result = "Catalog refresh failed"
	} else if p.GuideError != "" {
		result += " · Guide issue"
	}
	if p.PendingVersion != "" {
		result += " · Smaller catalog pending approval"
	}
	s.record("Refresh", mode+" · "+result, p.ID, failed || p.GuideError != "" || p.PendingVersion != "")
}
func (s *State) recordChange(path, method string) {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) < 2 {
		return
	}
	label := map[string]string{"settings": "System settings saved", "providers": "Provider configuration saved", "discovery": "Group review or routing saved", "drain": "Provider availability changed", "routing": "Live routing changed", "merge": "Channels merged", "split": "Source split", "channel-visibility": "Channel visibility updated", "accept-catalog": "Catalog accepted", "categories": "Category saved", "hidden": "Hidden source decision saved", "rules": "Review decision saved", "lineup-rules": "Lineup rules updated"}[parts[1]]
	if label == "" {
		label = "Lineup configuration saved"
	}
	if method == "DELETE" {
		label = "Configuration removed"
	}
	id := ""
	if len(parts) == 3 && parts[1] == "providers" && s.Providers[parts[2]] != nil {
		id = parts[2]
	}
	s.record("Settings", label, id, false)
}
