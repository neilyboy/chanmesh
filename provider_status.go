package main

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
)

func (p *Provider) manualEligible() time.Time {
	at := p.MetadataPause
	if !p.LastAttempt.IsZero() {
		at = maxTime(at, p.LastAttempt.Add(30*time.Minute))
		if p.Failures > 0 {
			at = maxTime(at, p.Next)
		}
	}
	return at
}

// Compare only an operator-supplied public origin. Never emit a stored URL,
// provider name, login, raw error or playlist.
func providerOriginReport(s *State, expected string, out io.Writer) error {
	u, err := webURL(expected)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" {
		return errors.New("bare server origin required")
	}
	type status struct {
		Contribution                                                         contribution
		BaseMatches, Enabled, CatalogError, HTTP522, GuideError, CustomGuide bool
		Streams, GuideChannels, Failures                                     int
		LastAttempt, LastSuccess, Next, ManualEligible, PauseUntil           time.Time
	}
	rows := []status{}
	for _, p := range s.Providers {
		if p.Kind != "xtream" || !strings.EqualFold(publicProvider(p).Origin, u.Hostname()) {
			continue
		}
		rows = append(rows, status{providerContribution(s, p, time.Now()), strings.EqualFold(strings.TrimRight(p.URL, "/"), strings.TrimRight(expected, "/")), p.Enabled, p.Error != "", strings.Contains(p.Error, "522"), p.GuideError != "", p.EPG != "", len(p.Streams), len(p.Guide), p.Failures, p.LastAttempt, p.LastSuccess, p.Next, p.manualEligible(), p.MetadataPause})
	}
	return json.NewEncoder(out).Encode(rows)
}

// Base feeds can produce several event rows. Count them once in the intake
// breakdown, and count each channel once in the lineup breakdown.
type contribution struct {
	Mapped, Review, Excluded, Unplaced, Pending                     int
	Exclusive, SharedFirst, SharedAlternate, Visible, VisibleShared int
	Corroborated, Conflict, Unconfirmed, Groups, UnreviewedGroups   int
}

func providerContribution(s *State, p *Provider, now time.Time) contribution {
	r := contribution{Pending: len(p.PendingStreams)}
	mapped := map[feedKey]bool{}
	l := newLineup(s, nil, now)
	for _, c := range s.Channels {
		var own, other *Source
		for i := range c.Sources {
			src := &c.Sources[i]
			if src.Provider == p.ID {
				mapped[baseFeed(*src)] = true
				if own == nil {
					own = src
				}
			} else if other == nil {
				other = src
			}
		}
		if own == nil {
			continue
		}
		if l.category(c) != nil {
			r.Visible++
			if other != nil {
				r.VisibleShared++
			}
		}
		if other == nil {
			r.Exclusive++
			continue
		}
		if c.Sources[0].Provider == p.ID {
			r.SharedFirst++
		} else {
			r.SharedAlternate++
		}
		q := s.Providers[other.Provider]
		var check guideCheck
		if q != nil {
			check = compareGuides(p.Guide[strings.ToLower(strings.TrimSpace(own.TVG))], q.Guide[strings.ToLower(strings.TrimSpace(other.TVG))], now)
		}
		switch {
		case check.conflict():
			r.Conflict++
		case check.Same >= 3 && check.Same*4 >= 3*check.Compared:
			r.Corroborated++
		default:
			r.Unconfirmed++
		}
	}
	_, decisions := liveSourceDecisions(s, p, prepareLineupRules(s.LineupRules))
	for _, src := range p.Streams {
		switch {
		case mapped[baseFeed(src)]:
			r.Mapped++
		case decisions[src.ID].action == "review":
			r.Review++
		case decisions[src.ID].action == "drop":
			r.Excluded++
		default:
			r.Unplaced++
		}
	}
	for _, g := range s.Discoveries {
		if g.Provider == p.ID {
			r.Groups++
			if s.GroupReceipts[g.ID] != g.Version {
				r.UnreviewedGroups++
			}
		}
	}
	return r
}
