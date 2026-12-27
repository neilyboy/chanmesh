package main

import (
	"bytes"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"time"
)

// Output is deliberately limited to counters. No IDs, viewer names, channel
// names, credentials, feed addresses, programme titles or sample URLs.
type rehearsalReport struct {
	GameStations, GameFeeds, GameEligible, GameWithBackup, GameBlocked                                                                          int
	At                                                                                                                                          time.Time
	Guarded, Initial, StudioReasons, Isolation, PreFlags, PostFlags, Inventory, Global                                                          map[string]int
	UniqueBackupReductions, SplitVisible, SplitNotVisible, SourceAbsent, LocalSplits, EventSplits, SubchannelSplits, NetworkSplits, GuideSplits int
	UnmappedReview, UnmappedExcluded, UnmappedKept                                                                                              int
	CatalogAgeMinutes, EverydayRows, EverydayWithoutChannel, UnmappedScheduledOrSlot, UnmappedAudio, UnmappedStreaming                          int
	Providers, Groups, Listings, StudioRows, StudioFullRows, StudioFullWithoutChannel                                                           int
	Devices, StoredChannels, RebuiltChannels, StoredVersion, TargetVersion                                                                      int
	StoredEntries, RebuiltEntries, Added, Removed, Reassigned, LostGuide, LostBackup                                                            int
	EmptyLineups, DuplicateIDs, RestrictedEntries, MalformedPlaylists, ChangedDevices                                                           int
	InventoryExact                                                                                                                              bool
}

func rehearsalSnapshot(dir string) (*State, error) {
	u := url.URL{Scheme: "file", Path: filepath.Join(dir, "chanmesh.db"), RawQuery: "mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(1500)"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	defer db.Close()
	key, err := os.ReadFile(filepath.Join(dir, "key"))
	if err != nil {
		return nil, err
	}
	box, err := storeBox(key)
	if err != nil {
		return nil, err
	}
	reader := Store{box: box}
	// One WAL snapshot for catalog and devices. Release before CPU-heavy processing.
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	s := newState()
	if err = reader.readPayload(tx.QueryRow("SELECT payload FROM state WHERE id=1"), s); err != nil {
		return nil, err
	}
	d := newDeviceState()
	if err = reader.readPayload(tx.QueryRow("SELECT payload FROM device_state WHERE id=1"), &d); err == nil {
		s.deviceState = d
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	return s, nil
}

func rehearseCatalog(dir string, now time.Time) (rehearsalReport, error) {
	var out rehearsalReport
	s, err := rehearsalSnapshot(dir)
	if err != nil {
		return out, err
	}
	debug.FreeOSMemory()
	out.Providers = len(s.Providers)
	var latest time.Time
	for _, p := range s.Providers {
		if p.LastSuccess.After(latest) {
			latest = p.LastSuccess
		}
	}
	if !latest.IsZero() {
		out.CatalogAgeMinutes = int(now.Sub(latest).Minutes())
	}
	out.Devices = len(s.Devices)
	out.StoredVersion = s.CatalogVersion
	out.StoredChannels = len(s.Channels)
	for _, ch := range s.Channels {
		p, n := currentListing(ch.Guide, now)
		if n != 1 || !isGuardedGame(p, ch.Name) || ch.Event != nil || ch.IdleSlot != nil || len(ch.EventWindows) > 0 {
			continue
		}
		out.GameStations++
		out.GameFeeds += len(ch.Sources)
		eligible := len(gameSafeSources(s, ch, now))
		out.GameEligible += eligible
		if eligible > 1 {
			out.GameWithBackup++
		} else if eligible == 0 {
			out.GameBlocked++
		}
	}
	out.At = now
	out.StudioReasons = map[string]int{}
	out.Isolation = map[string]int{}
	out.PreFlags = auditInventory(s, now).Reasons
	if s.Edition != nil && s.Edition.Account != "" {
		previous := s.copyForUpdate()
		rebuildCatalog(previous, now, false)
		out.Initial = pilotDelta(s, previous, now)
	}
	debug.FreeOSMemory()
	next := s.copyForUpdate()
	rebuild(next, now)
	check := auditInventory(next, now)
	out.PostFlags = check.Reasons
	out.Inventory = check.Counts
	out.Global = sourceDelta(s.Channels, next.Channels, nil)
	if s.Edition != nil && s.Edition.Account != "" {
		out.Guarded = pilotDelta(s, next, now)
	}
	out.TargetVersion = next.CatalogVersion
	out.RebuiltChannels = len(next.Channels)
	diagnoseBackups(s, next, now, &out)
	for user := range s.Devices {
		out.compare(deviceLineup(s, user, now), deviceLineup(next, user, now))
		target := previewState(s, next, user)
		if target == next {
			out.Isolation["candidate"]++
			continue
		}
		old := playlistPayload(deviceLineup(s, user, now), "https://example.invalid", "demo", "fixture", ".ts")
		projected := playlistPayload(deviceLineup(target, user, now), "https://example.invalid", "demo", "fixture", ".ts")
		if bytes.Equal(old, projected) {
			out.Isolation["identical"]++
		} else {
			out.Isolation["changed"]++
		}
	}
	mapped := map[listingKey]bool{}
	for _, ch := range next.Channels {
		for _, src := range ch.Sources {
			mapped[listingKey{src.Provider, src.ID}] = true
			base, _, _ := strings.Cut(src.ID, ":event:")
			mapped[listingKey{src.Provider, strings.TrimSuffix(base, ":idle")}] = true
		}
	}
	debug.FreeOSMemory()
	idx := makeStudio(next, now, homeMarket(next.Settings))
	actions := map[listingKey]string{}
	reasons := map[listingKey]string{}
	rules := prepareLineupRules(next.LineupRules)
	for id, p := range next.Providers {
		if !p.Enabled {
			continue
		}
		_, decisions := liveSourceDecisions(next, p, rules)
		nameOverrides := map[string]bool{}
		for _, src := range p.Streams {
			if s.Rules["name:"+normal(src.Name)] != "" {
				nameOverrides[src.ID] = true
			}
		}
		for key, d := range decisions {
			if !mapped[listingKey{id, key}] {
				actions[listingKey{id, key}] = d.action
				why := "language/group"
				switch {
				case d.action == "keep":
					why = "kept"
				case d.action == "review":
					why = "review"
				case d.rule != "" || strings.HasPrefix(d.reason, "Saved") || strings.Contains(d.reason, "saved review") || nameOverrides[key]:
					why = "saved"
				case d.reason == "Channel language evidence or a channel override":
					why = "individual"
				}
				reasons[listingKey{id, key}] = why
			}
		}
	}
	out.InventoryExact = idx.reconciles(next)
	out.Groups, out.Listings, out.StudioRows = len(idx.groups), idx.raw, len(idx.rows)
	for _, row := range idx.rows {
		cat, _ := idx.placement(row)
		on := studioOn(cat)
		if on {
			out.EverydayRows++
		}
		if !on && !(idx.included(row, cat) && slices.ContainsFunc(row.packs, func(pack string) bool { return pack != privateTV })) {
			continue
		}
		out.StudioFullRows++
		if !slices.ContainsFunc(row.Sources, func(src studioSource) bool { return mapped[listingKey{idx.groups[src.Group].Provider, src.sourceID}] }) {
			out.StudioFullWithoutChannel++
			review, keep := false, false
			for _, src := range row.Sources {
				a := actions[listingKey{idx.groups[src.Group].Provider, src.sourceID}]
				review = review || a == "review"
				keep = keep || a == "keep"
			}
			switch {
			case keep:
				out.UnmappedKept++
			case review:
				out.UnmappedReview++
			default:
				out.UnmappedExcluded++
			}
			if on {
				out.EverydayWithoutChannel++
				set := map[string]bool{}
				for _, src := range row.Sources {
					set[reasons[listingKey{idx.groups[src.Group].Provider, src.sourceID}]] = true
				}
				why := "mixed"
				if len(set) == 1 {
					for key := range set {
						why = key
					}
				}
				if keep {
					why = "kept"
				} else if review {
					why = "review"
				}
				out.StudioReasons[why]++
				if row.schedule != "" || slotPatternStudio(row.Name) {
					out.StudioReasons["scheduledOrSlot"]++
				}
				if slices.Contains(row.packs, streaming) {
					out.StudioReasons["streaming"]++
				}
				if row.audio {
					out.StudioReasons["audio"]++
				}
			}
			if row.schedule != "" || slotPatternStudio(row.Name) {
				out.UnmappedScheduledOrSlot++
			}
			if slices.Contains(row.packs, audioStations) {
				out.UnmappedAudio++
			}
			if slices.Contains(row.packs, streaming) {
				out.UnmappedStreaming++
			}
		}
	}
	return out, nil
}

func diagnoseBackups(before, after *State, now time.Time, r *rehearsalReport) {
	byID := map[int]*Channel{}
	bySource := map[listingKey]*Channel{}
	conflicts := map[int]bool{}
	for _, c := range after.GuideConflicts {
		conflicts[c.Left] = true
		conflicts[c.Right] = true
	}
	for i := range after.Channels {
		c := &after.Channels[i]
		byID[c.ID] = c
		for _, src := range c.Sources {
			bySource[listingKey{src.Provider, src.ID}] = c
		}
	}
	for _, c := range before.Channels {
		next := byID[c.ID]
		if len(c.Sources) < 2 || next == nil || len(next.Sources) > 1 {
			continue
		}
		var viewers []string
		for u := range before.Devices {
			if deviceLineup(before, u, now).category(c) != nil && deviceLineup(after, u, now).category(*next) != nil {
				viewers = append(viewers, u)
			}
		}
		if len(viewers) == 0 {
			continue
		}
		r.UniqueBackupReductions++
		absent, hidden, local, sub := false, false, false, false
		networks := map[string]bool{}
		for _, src := range c.Sources {
			call := station(src.Name)
			if call != "" {
				local = true
			}
			if n := affiliateNetwork(src, call); n != "" {
				networks[n] = true
			}
			sub = sub || isLocalSubchannel(src)
			alt := bySource[listingKey{src.Provider, src.ID}]
			if alt == nil {
				absent = true
				continue
			}
			for _, u := range viewers {
				if deviceLineup(after, u, now).category(*alt) == nil {
					hidden = true
				}
			}
		}
		switch {
		case absent:
			r.SourceAbsent++
		case hidden:
			r.SplitNotVisible++
		default:
			r.SplitVisible++
		}
		if local {
			r.LocalSplits++
		}
		if sub {
			r.SubchannelSplits++
		}
		if len(networks) > 1 {
			r.NetworkSplits++
		}
		if conflicts[c.ID] {
			r.GuideSplits++
		}
		if c.Event != nil || c.IdleSlot != nil {
			r.EventSplits++
		}
	}
}

func (out *rehearsalReport) compare(before, after lineup) {
	old := map[int]Channel{}
	for _, c := range before.channels() {
		old[c.ID] = c
	}
	out.StoredEntries += len(old)
	current := after.channels()
	out.RebuiltEntries += len(current)
	if len(current) == 0 {
		out.EmptyLineups++
	}
	seen := map[int]bool{}
	changed := false
	for _, c := range current {
		if seen[c.ID] {
			out.DuplicateIDs++
		}
		seen[c.ID] = true
		if !after.includeAdult && (slices.Contains(c.Categories, "adult") || slices.ContainsFunc(c.Sources, adultSource)) {
			out.RestrictedEntries++
		}
		prev, ok := old[c.ID]
		if !ok {
			out.Added++
			changed = true
			continue
		}
		delete(old, c.ID)
		if !slices.ContainsFunc(c.Sources, func(s Source) bool {
			return slices.ContainsFunc(prev.Sources, func(p Source) bool { return s.Provider == p.Provider && s.ID == p.ID })
		}) || (prev.Event != nil || c.Event != nil) && !prev.sameEvent(c) {
			out.Reassigned++
			changed = true
		}
		if len(prev.Guide) > 0 && len(c.Guide) == 0 {
			out.LostGuide++
			changed = true
		}
		if len(prev.Sources) > 1 && len(c.Sources) < 2 {
			out.LostBackup++
			changed = true
		}
		if prev.Name != c.Name || before.category(prev).Key != after.category(c).Key {
			changed = true
		}
	}
	out.Removed += len(old)
	if len(old) > 0 || changed {
		out.ChangedDevices++
	}
	m := playlistPayload(after, "https://example.invalid", "demo", "fixture", ".ts")
	if bytes.Count(m, []byte("\n#EXTINF:")) != len(current) || bytes.Count(m, []byte("\nhttps://example.invalid/live/demo/fixture/")) != len(current) {
		out.MalformedPlaylists++
	}
}
