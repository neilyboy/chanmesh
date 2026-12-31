package main

import (
	"log"
	"slices"
	"sort"
	"time"
)

type trafficSample struct {
	At                     time.Time
	Clients, Feeds, Shared int
}
type relayIncident struct {
	At                        time.Time
	Channel, Provider, Reason string
	ChannelID                 int
	DurationMS                int64
}

// Keep container I/O outside the reservation lock. Never log a URL or username.
func (e *StreamEngine) recordIncident(b *broadcast, src Source, reason string, elapsed time.Duration) {
	item := relayIncident{time.Now(), b.channel.Name, src.Provider, reason, b.channel.ID, elapsed.Milliseconds()}
	e.mu.Lock()
	e.noteRelayIssue(b, item)
	e.incidents = append(e.incidents, item)
	if len(e.incidents) > 100 {
		e.incidents = e.incidents[1:]
	}
	e.mu.Unlock()
	log.Printf("relay channel=%d provider=%q reason=%q elapsed_ms=%d", item.ChannelID, item.Provider, item.Reason, item.DurationMS)
}

type liveFeed struct {
	Gaps, Switches, SourceGaps, SourceStalls, SourceFailures int
	TimeoutMS                                                int64
	Pinned                                                   bool
	ID                                                       int
	Name, Provider                                           string
	Users                                                    []string
	Height                                                   int
	Bitrate                                                  int64
	Since, Last                                              time.Time
}
type providerLoad struct {
	Observed, RecentFailures, Stalls int
	Pending                          bool
	Used, Limit                      int
	Draining                         bool
}
type operationView struct {
	Refreshing string
	trafficSample
	Mode      string
	Disabled  bool
	Loads     map[string]providerLoad
	Sessions  []liveFeed
	History   []trafficSample
	Incidents []relayIncident
}

// Count authenticated TS viewers and active HLS leases, not FFmpeg workers.
// Caller holds e.mu. Never retain references to mutable session maps.
func (e *StreamEngine) traffic(now time.Time, view *operationView) trafficSample {
	sample := trafficSample{At: now}
	users := map[int][]string{}
	for lease, end := range e.hlsDevices {
		if now.Before(end) {
			users[lease.key.channel] = append(users[lease.key.channel], lease.device)
		}
	}
	for id, b := range e.sessions {
		if b.ctx.Err() != nil {
			continue
		}
		names := users[id]
		for name, count := range b.devices {
			for range count {
				names = append(names, name)
			}
		}
		sample.Clients += len(names)
		if b.providerID != "" {
			sample.Feeds++
			sample.Shared += max(0, len(names)-1)
		}
		if view == nil {
			continue
		}
		slices.Sort(names)
		b.mu.Lock()
		h := e.health[b.source]
		row := liveFeed{ID: id, Name: b.channel.Name, Provider: b.providerID, Users: names, Height: h.Height, Bitrate: h.Bitrate, Since: b.sourceSince, Last: b.lastTS, Gaps: b.gaps, Switches: b.switches, SourceGaps: h.Gaps, SourceFailures: h.Failures, SourceStalls: h.Stalls, TimeoutMS: b.packetBudget.Milliseconds(), Pinned: b.pin != ""}
		b.mu.Unlock()
		view.Sessions = append(view.Sessions, row)
	}
	return sample
}

func (e *StreamEngine) trackTraffic() {
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-e.root.Done():
			return
		case now := <-tick.C:
			e.mu.Lock()
			e.history = append(e.history, e.traffic(now, nil))
			if len(e.history) > 360 {
				e.history = e.history[1:]
			}
			e.mu.Unlock()
		}
	}
}

func operations(s *State, e *StreamEngine, now time.Time) operationView {
	v := operationView{Mode: s.LiveRouting, Disabled: e == nil, Loads: map[string]providerLoad{}, trafficSample: trafficSample{At: now}}
	for id, p := range s.Providers {
		v.Loads[id] = providerLoad{Limit: providerLimit(p), Draining: p.Draining, Pending: p.PendingVersion != ""}
	}
	if e != nil {
		e.mu.Lock()
		for _, h := range e.health {
			load, ok := v.Loads[h.provider]
			if !ok || now.Sub(h.observed) >= evidenceTTL {
				continue
			}
			load.Observed++
			if now.Sub(h.lastFailure) < 24*time.Hour {
				load.RecentFailures++
			}
			load.Stalls += h.Stalls
			v.Loads[h.provider] = load
		}
		for id, load := range v.Loads {
			load.Used = e.inUse[id]
			v.Loads[id] = load
		}
		v.trafficSample = e.traffic(now, &v)
		v.History = slices.Clone(e.history)
		v.Incidents = slices.Clone(e.incidents)
		e.mu.Unlock()
		slices.Reverse(v.Incidents)
		sort.Slice(v.Sessions, func(i, j int) bool { return v.Sessions[i].ID < v.Sessions[j].ID })
	}
	return v
}

type impactView struct {
	Unique, Backed int
	Examples       []string
}

func providerImpact(s *State, id string) impactView {
	var v impactView
	for _, ch := range s.Channels {
		if s.HiddenChannels[ch.ID] || primaryCategory(s, ch) == nil {
			continue
		}
		match, backup := false, false
		for _, src := range ch.Sources {
			if src.Provider == id {
				match = true
				continue
			}
			if p := s.Providers[src.Provider]; p != nil && p.Enabled && !p.Draining {
				backup = true
			}
		}
		if !match {
			continue
		}
		if backup {
			v.Backed++
			continue
		}
		v.Unique++
		if len(v.Examples) < 50 {
			v.Examples = append(v.Examples, ch.Name)
		}
	}
	return v
}
