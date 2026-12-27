package main

import "time"

// Horizons describe the saved guide, not a live polling status. Count each
// guide ID once, even when multiple channel variants share an XMLTV ID.
type guideHealth struct {
	Name                        string
	Interval, IDs, Day, TwoDays int
	Attempt, Success, Through   time.Time
	Failed                      bool
}

func inspectGuide(p *Provider, at time.Time) guideHealth {
	h := guideHealth{Name: p.Name, Interval: p.RefreshMinutes, Attempt: p.LastGuideAttempt, Success: p.LastGuideSuccess, Failed: p.GuideError != ""}
	for _, programs := range p.Guide {
		var until time.Time
		for _, show := range programs {
			if show.Stop.After(until) {
				until = show.Stop
			}
		}
		if until.IsZero() {
			continue
		}
		h.IDs++
		if until.After(h.Through) {
			h.Through = until
		}
		if until.After(at.Add(24 * time.Hour)) {
			h.Day++
		}
		if until.After(at.Add(48 * time.Hour)) {
			h.TwoDays++
		}
	}
	return h
}
