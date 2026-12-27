package main

import (
	"math"
	"time"
)

// Keep this evidence local to a single upstream response. Some sources send
// groups of packets several seconds apart. Do not shorten the next deadline
// below a cadence we have just watched recover twice.
type packetCadence struct {
	last, previous time.Time
	gap, prior     time.Duration
}

func (c *packetCadence) recovered(now time.Time, gap time.Duration) {
	if gap < 4*time.Second {
		return
	}
	c.previous, c.prior = c.last, c.gap
	c.last, c.gap = now, gap
}

func (c packetCadence) budget(now time.Time, base, ceiling time.Duration) time.Duration {
	if c.previous.IsZero() || c.last.Before(c.previous) || now.Before(c.last) || now.Sub(c.previous) > time.Minute {
		return base
	}
	return min(ceiling, max(base, max(c.gap, c.prior)+1500*time.Millisecond))
}

// A recovered interruption is weaker evidence than a failed connection.
// Decay it quickly so one bad evening doesn't permanently demote a source.
func (h SourceHealth) gapPenalty(now time.Time) float64 {
	return h.gapWeight * math.Exp2(-max(0, now.Sub(h.lastGap).Hours())/2)
}

func (e *StreamEngine) noteGap(b *broadcast, src Source, now time.Time) {
	e.mu.Lock()
	h := e.health[src.ID]
	if h.identity == sourceFingerprint(src) {
		h.Gaps++
		h.gapWeight = min(8, h.gapPenalty(now)+1)
		h.lastGap = now
		h.credit = h.minutes(now)
		h.observed = now
		e.health[src.ID] = h
	}
	e.mu.Unlock()
	b.mu.Lock()
	b.gaps++
	b.mu.Unlock()
}

// Only shorten an established stream's silence window. Never probe a
// candidate or reserve another slot. run releases the old relay first.
func (e *StreamEngine) packetTimeout(b *broadcast, active Source, now time.Time) time.Duration {
	if b.pin != "" || len(b.channel.Sources) < 2 || e.stall <= 5*time.Second {
		return e.stall
	}
	s := e.state()
	if b.channel.pilotClock {
		s = s.forViewer(s.clockScope)
	}
	ch := findChannel(s, b.channel.ID)
	if ch == nil || ch.pilotClock != b.channel.pilotClock || b.channel.Event != nil && !b.channel.sameEvent(*ch) {
		return e.stall
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, src := range ch.Sources {
		if src.ID == active.ID || src.URL == active.URL {
			continue
		}
		if w, ok := ch.EventWindows[src.ID]; ok && !w.covers(now) {
			continue
		}
		p := s.Providers[src.Provider]
		if p == nil || !p.Enabled || p.Draining || src.Provider != active.Provider && e.inUse[p.ID] >= providerLimit(p) {
			continue
		}
		if _, err := webURL(src.URL); err != nil {
			continue
		}
		other := e.health[src.ID]
		if now.Before(other.RetryAt) || now.Sub(other.lastFailure) < time.Minute {
			continue
		}
		h := e.health[active.ID]
		if h.gapPenalty(now) >= 1.5 || now.Sub(h.lastFailure) < 10*time.Minute {
			return min(e.stall, 5*time.Second)
		}
		return min(e.stall, 7*time.Second)
	}
	return e.stall
}
