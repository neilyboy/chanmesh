package main

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Explicit, local channel pairs only. Targets must have multiple native
// sources and may not themselves bridge. No provider or guide requests.
func parseGameRoutes(raw string) map[int]int {
	routes := map[int]int{}
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	for _, entry := range strings.Split(raw, ",") {
		left, right, ok := strings.Cut(strings.TrimSpace(entry), ":")
		a, x := strconv.Atoi(left)
		b, y := strconv.Atoi(right)
		if !ok || x != nil || y != nil || a <= 0 || b <= 0 || a == b || routes[a] != 0 {
			return nil
		}
		routes[a] = b
	}
	for _, b := range routes {
		if routes[b] != 0 {
			return nil
		}
	}
	return routes
}

var gameNetwork = regexp.MustCompile(`(?i)^(ABC|CBS|NBC|FOX)\b`)
var namedGame = regexp.MustCompile(`(?i)\b(?:football|basketball|baseball|hockey|soccer|nfl|nba|mlb|nhl|wnba|ncaa)\b.*[a-z]{2,}\s+vs\.?\s+[a-z]{2,}\b`)
var notLiveGame = regexp.MustCompile(`(?i)\b(replay|encore|classic|highlights|preview|postgame|pregame|repeat|rerun)\b`)

func liveGame(guide []Programme, now time.Time) (Programme, bool) {
	var game Programme
	for _, p := range guide {
		if p.Start.After(now) || !p.Stop.After(now) {
			continue
		}
		if !game.Start.IsZero() || p.Start.IsZero() || p.Stop.Sub(p.Start) > 8*time.Hour || !namedGame.MatchString(p.Title) || notLiveGame.MatchString(p.Title) || broadcastVariant(p.Title) != "" || spanishProgramme(p) {
			return Programme{}, false
		}
		game = p
	}
	return game, !game.Start.IsZero()
}

func sameGame(a, b Programme) bool {
	return a.Start.Equal(b.Start) && a.Stop.Equal(b.Stop) && strings.EqualFold(strings.Join(strings.Fields(a.Title), " "), strings.Join(strings.Fields(b.Title), " ")) && strings.EqualFold(a.Language, b.Language)
}

func gamePair(s *State, origin, target int, src Source, now time.Time) (Channel, Programme, bool) {
	no := func() (Channel, Programme, bool) { return Channel{}, Programme{}, false }
	a, b := findChannel(s, origin), findChannel(s, target)
	if a == nil || b == nil || len(a.Sources) != 1 || len(b.Sources) < 2 || a.Sources[0].ID != src.ID || a.Sources[0].URL != src.URL {
		return no()
	}
	network := gameNetwork.FindString(a.Name)
	if network == "" || !strings.EqualFold(network, gameNetwork.FindString(b.Name)) {
		return no()
	}
	for _, ch := range []*Channel{a, b} {
		if ch.pilotClock || ch.Event != nil || ch.IdleSlot != nil || len(ch.EventWindows) > 0 || s.channelHidden(*ch) || primaryCategory(s, *ch) == nil || broadcastVariant(ch.Name) != "" {
			return no()
		}
		for _, v := range ch.Sources {
			if adultSource(v) || broadcastVariant(v.Name) != "" || ch == b && (v.ID == src.ID || v.URL == src.URL) {
				return no()
			}
		}
	}
	game, ok := liveGame(a.Guide, now)
	other, match := liveGame(b.Guide, now)
	if !ok || !match || !sameGame(game, other) {
		return no()
	}
	// A canonical listing cannot override a contradictory source schedule.
	for _, v := range b.Sources {
		provider := s.Providers[v.Provider]
		if provider == nil || !provider.Enabled || provider.Draining {
			continue
		}
		for _, p := range provider.Guide[strings.ToLower(strings.TrimSpace(v.TVG))] {
			if !p.Start.After(now) && p.Stop.After(now) && !sameGame(game, p) {
				return no()
			}
		}
	}
	// All current and potential viewers of this shared broadcast must also
	// have access to the alternate station, including scoped guide views.
	for user := range s.Devices {
		view := s.forViewer(user)
		lineup := deviceLineup(view, user, now)
		from, to := findChannel(view, origin), findChannel(view, target)
		if from != nil && lineup.playable(*from) && (to == nil || !lineup.playable(*to)) {
			return no()
		}
	}
	return *b, game, true
}

func (e *StreamEngine) bridgeGame(b *broadcast, failed Source) {
	if b.pin != "" || b.channel.pilotClock || len(b.channel.Sources) != 1 || b.ctx.Err() != nil {
		return
	}
	target := e.gameRoutes[b.channel.ID]
	state := e.state()
	alternate, game, ok := gamePair(state, b.channel.ID, target, failed, time.Now())
	if !ok || time.Until(game.Stop) < 15*time.Second {
		return
	}
	ctx, cancel := context.WithDeadline(b.ctx, game.Stop)
	defer cancel()
	// Use normal session coalescing, provider limits and circuit breakers.
	// A viewer already on the affiliate keeps the same single connection.
	feed, release, err := e.attach(ctx, alternate, "")
	if err != nil {
		return
	}
	defer func() {
		release()
		if feed.ctx.Err() != nil {
			select {
			case <-feed.done:
			case <-b.ctx.Done():
			}
		}
		b.mu.Lock()
		b.source, b.sourceSince = "", time.Time{}
		b.mu.Unlock()
	}()
	// Stay at the live edge: do not replay an earlier local advertisement
	// or material from before the matched programme.
	feed.mu.Lock()
	seq := feed.seq
	feed.mu.Unlock()
	splice := tsSplice{waitPAT: true}
	expire := time.AfterFunc(e.stall, cancel)
	defer expire.Stop()
	nextCheck := time.Time{}
	started := false
	for ctx.Err() == nil {
		data, next, err := feed.packet(ctx, seq)
		if err != nil || ctx.Err() != nil {
			return
		}
		seq = next
		now := time.Now()
		if !now.Before(game.Stop) {
			return
		}
		if !now.Before(nextCheck) {
			current := e.state()
			if current != state {
				_, updated, ok := gamePair(current, b.channel.ID, target, failed, now)
				if !ok || !sameGame(game, updated) {
					return
				}
				state = current
			}
			nextCheck = now.Add(time.Second)
		}
		data = splice.packets(data)
		if len(data) == 0 {
			continue
		}
		expire.Reset(e.stall)
		if !started {
			started = true
			e.recordIncident(b, failed, "Matched game handoff", 0)
		}
		b.publish(data, "game:"+strconv.Itoa(target))
	}
}
