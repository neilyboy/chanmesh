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
		BaseMatches, Enabled, CatalogError, HTTP522, GuideError, CustomGuide bool
		Streams, GuideChannels, Failures                                     int
		LastAttempt, LastSuccess, Next, ManualEligible, PauseUntil           time.Time
	}
	rows := []status{}
	for _, p := range s.Providers {
		if p.Kind != "xtream" || !strings.EqualFold(publicProvider(p).Origin, u.Hostname()) {
			continue
		}
		rows = append(rows, status{strings.EqualFold(strings.TrimRight(p.URL, "/"), strings.TrimRight(expected, "/")), p.Enabled, p.Error != "", strings.Contains(p.Error, "522"), p.GuideError != "", p.EPG != "", len(p.Streams), len(p.Guide), p.Failures, p.LastAttempt, p.LastSuccess, p.Next, p.manualEligible(), p.MetadataPause})
	}
	return json.NewEncoder(out).Encode(rows)
}
