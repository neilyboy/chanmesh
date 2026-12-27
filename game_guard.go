package main

import (
	"regexp"
	"strings"
	"time"
)

// Do not infer a sporting event from a station name, a generic "at", or a
// listing outside the current time window. This does not expand game bridges.
var sportsMarker = regexp.MustCompile(`(?i)\b(nfl|nba|wnba|mlb|nhl|ncaa|mls|football|basketball|baseball|hockey|soccer|rugby|cricket|tennis)\b`)
var gameDivider = regexp.MustCompile(`(?i)\s+(?:vs\.?|versus|at|@)\s+`)
var explicitMatchup = regexp.MustCompile(`(?i)\s+(?:vs\.?|versus|@)\s+`)
var sportPrefix = regexp.MustCompile(`(?i)^(?:(?:nfl|nba|wnba|mlb|nhl|ncaa|mls|football|basketball|baseball|hockey|soccer)\s+)+(?:[-–]\s+)?`)
var liveSuffix = regexp.MustCompile(`(?i)\s*(?:ᴸᶦᵛᵉ|\(live\)|\[live\]|\blive)\s*$`)

func currentListing(guide []Programme, now time.Time) (Programme, int) {
	var show Programme
	count := 0
	for _, p := range guide {
		if !p.Start.After(now) && p.Stop.After(now) {
			show = p
			count++
		}
	}
	return show, count
}

func gameIdentity(title string) string {
	if notLiveGame.MatchString(title) {
		return ""
	}
	title = liveSuffix.ReplaceAllString(title, "")
	if i := strings.LastIndex(title, ":"); i >= 0 {
		title = title[i+1:]
	}
	teams := gameDivider.Split(sportPrefix.ReplaceAllString(strings.TrimSpace(title), ""), -1)
	if len(teams) != 2 {
		return ""
	}
	left, right := normal(fold(teams[0])), normal(fold(teams[1]))
	if len(left) < 2 || len(right) < 2 || left == right {
		return ""
	}
	return left + "|" + right
}

// Prefer positive source-level evidence. A playable stream and a high quality
// score are not evidence that a station is carrying the requested game.
func gameSafeSources(s *State, ch Channel, now time.Time) []Source {
	if len(ch.Sources) == 0 || ch.Event != nil || ch.IdleSlot != nil || len(ch.EventWindows) > 0 {
		return ch.Sources
	}
	game, n := currentListing(ch.Guide, now)
	if n > 1 {
		for _, p := range ch.Guide {
			if !p.Start.After(now) && p.Stop.After(now) && isGuardedGame(p, ch.Name) {
				return ch.Sources[:1]
			}
		}
	}
	if n != 1 || !isGuardedGame(game, ch.Name) {
		return ch.Sources
	}
	key := gameIdentity(game.Title)
	var verified, primary []Source
	for i, src := range ch.Sources {
		provider := s.Providers[src.Provider]
		if provider == nil {
			continue
		}
		id := strings.ToLower(strings.TrimSpace(src.TVG))
		var guide []Programme
		if id != "" {
			guide = provider.Guide[id]
		}
		p, count := currentListing(guide, now)
		if count == 0 && i == 0 {
			primary = []Source{src}
		}
		if count != 1 || p.Stop.Sub(p.Start) > 8*time.Hour || p.Start.Sub(game.Start).Abs() > 15*time.Minute {
			continue
		}
		if gameIdentity(p.Title) == key && broadcastVariant(p.Title) == broadcastVariant(game.Title) &&
			spanishProgramme(p) == spanishProgramme(game) {
			verified = append(verified, src)
		}
	}
	if len(verified) > 0 {
		return verified
	}
	// With no source guide at all, keep the original primary, never rotate
	// blindly through unidentified backups. A contradictory primary is blocked.
	return primary
}

func isGuardedGame(p Programme, station string) bool {
	return p.Stop.Sub(p.Start) <= 8*time.Hour &&
		(sportsMarker.MatchString(p.Title+" "+station) || explicitMatchup.MatchString(p.Title)) &&
		gameIdentity(p.Title) != ""
}
