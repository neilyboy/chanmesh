package main

import (
	"regexp"
	"sort"
)

const espnFolder = "STREAMING | ESPN+"

var espnService = regexp.MustCompile(`(?i)\bespn\s*(?:\+|plus\b)`)

func espnEvent(c Channel) bool {
	if espnService.MatchString(c.Name) {
		return true
	}
	if len(c.Sources) == 0 {
		return false
	}
	for _, src := range c.Sources {
		if !espnService.MatchString(src.Name) && !espnService.MatchString(src.Group) {
			return false
		}
	}
	return true
}
func (l lineup) espnKind(c Channel) string {
	if c.IdleSlot != nil {
		return "Numbered slots"
	}
	if c.Event == nil {
		return "Other listings"
	}
	if c.Event.Start.After(l.now) {
		return "Upcoming"
	}
	return "Live window"
}
func (l lineup) orderESPN(rows []Channel) {
	order := map[string]int{"Live window": 0, "Upcoming": 1, "Other listings": 2, "Numbered slots": 3}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		x, y := order[l.espnKind(a)], order[l.espnKind(b)]
		if x != y {
			return x < y
		}
		if a.IdleSlot != nil && b.IdleSlot != nil {
			p, q := a.IdleSlot.Number, b.IdleSlot.Number
			if p != q {
				return p >= 0 && (q < 0 || p < q)
			}
		}
		if a.Event != nil && b.Event != nil && !a.Event.Start.Equal(b.Event.Start) {
			return a.Event.Start.Before(b.Event.Start)
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
}
