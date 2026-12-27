package main

import (
	"maps"
	"slices"
	"strings"
)

// Presentation only. Never use a shelf to authorize, identify or tune a stream.
var conciseNames = func() map[string]string {
	m := map[string]string{}
	for dst, aliases := range map[string][]string{
		"SPORTS | SOCCER":      {"A-League", "EFL CUP", "FA Cup", "FA PLAYER", "LEAGUE OF IRELAND", "LIVE | EPL (Sat)", "LIVE | Enterprise National/North/South League (Sat)", "LIVE | NIFL TV (Sat)", "Live | EFL Backup", "Live | SPFL", "SCOTTISH SPFL", "UEFA Champions League", "UEFA Conference League", "UEFA Europa League", "Live | UEFA/FIFA", "UEFA/FIFA INTERNATIONALS", "NATIONAL LEAGUE TV"},
		"SPORTS | HOCKEY":      {"WHL", "OHL", "QMJHL", "AHL"},
		"SPORTS | MOTORSPORTS": {"Dirtvision", "MOTOGP", "NASCAR Cup/Xfinity/Truck Series (Direct)", "SMX World Championship"},
		"SPORTS | COMBAT":      {"LIVE | Wrestling (Live Only)", "Live | TrillerTV"},
		"SPORTS | BASKETBALL":  {"WNBA"},
		"SPORTS | FOOTBALL":    {"UFL"},
		"SPORTS | BASEBALL":    {"MiLB"},
		"SPORTS | WORLD":       {"AFL", "NRL", "BETFRED SUPER LEAGUE", "GAA GO", "IRE| GAA (Live)"},
		"SPORTS | MORE":        {"Live | Matchroom Snooker / Ultimate Pool", "WST PLAY", "Poker", "Betting", "SPORTS MIX PLAYOFFS"},
		"SPORTS":               {"SPORTS | GENERAL"},
		"STREAMING | SKY":      {"Sky Mix Series", "Sky Store Premiere", "Sky", "Sky Now 5.1", "Sky Store", "Sky TV"},
		"STREAMING | HBO MAX":  {"EN HBOMax Original"},
		"STREAMING | ONEPLAY":  {"EN OnePlay Adventure", "EN OnePlay Anime"},
		"STREAMING | MORE":     {"Stirr", "itvX"},
		"Australia":            {"Australia | Foxtel", "Australia | Paramount+"},
		"Canada":               {"Canada | Internationals"},
		"Seasonal":             {"XMAS", "Christmas", "Christmas | 2026"},
		"LIFESTYLE":            {"Outdoors", "Shopping", "Ambiance | Channels"},
		"ENTERTAINMENT":        {"Television"},
		"PPV / Events":         {"PPV Events"},
	} {
		for _, alias := range append(aliases, dst) {
			m[normal(alias)] = dst
		}
	}
	return m
}()

func condense(raw, alias string) string {
	n := raw
	if alias != "" {
		n = alias
	}
	if dst := conciseNames[normal(n)]; dst != "" {
		return dst
	}
	parts := strings.Split(n, " | ")
	if len(parts) >= 2 {
		if parts[0] == "STREAMING" && parts[1] != "" {
			return strings.Join(parts[:2], " | ")
		}
		if slices.Contains(daily[1:], parts[0]) && parts[0] != "SPORTS" {
			if n == "MUSIC | RADIO" {
				return n
			}
			return parts[0]
		}
	}
	return alias
}

func historyShelf(n string) bool {
	return rankedShelf(n) || strings.HasPrefix(n, "SPORTS | ") || n == "MUSIC | RADIO"
}

// Snapshot existing relay observations only during export. No network I/O,
// no viewer identifiers and no new persistent history.
func (a *App) attachHistory(l *lineup) {
	if l.edition == nil || !l.edition.Concise {
		return
	}
	engine, ok := a.tuner.(*StreamEngine)
	if !ok || engine == nil {
		return
	}
	engine.mu.Lock()
	l.history = maps.Clone(engine.health)
	engine.mu.Unlock()
}

func (l lineup) historyAdjustment(c Channel) int {
	if len(l.history) == 0 || c.Event != nil || c.IdleSlot != nil || c.UntimedMatchup != "" {
		return 0
	}
	best := -4
	for _, src := range c.Sources {
		h, ok := l.history[src.ID]
		if !ok || h.observed.IsZero() || h.observed.After(l.now) || l.now.Sub(h.observed) >= evidenceTTL || h.identity != sourceFingerprint(src) {
			best = max(best, 0)
			continue
		}
		// Stalls already count as relay failures. Don't charge them twice.
		failures := h.recentFailures(l.now)
		minutes := h.minutes(l.now)
		points := 0
		switch {
		case failures >= 1.5:
			points = -4
		case failures >= 0.5:
			points = -2
		case minutes >= 30:
			points = 2
		case minutes >= 5:
			points = 1
		}
		best = max(best, points)
	}
	if len(c.Sources) == 0 {
		return 0
	}
	return best
}
