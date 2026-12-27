package main

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

type listingKey struct{ provider, id string }
type listingStamp struct {
	group, name       string
	restricted, event bool
}
type catalogBase struct {
	at        time.Time
	groups    map[string]*studioGroup
	providers map[string]string
	private   map[string]bool
	listings  map[listingKey][]listingStamp
}
type catalogChange struct {
	Kind, Provider, Group, Name, Before, GroupID string
	Restricted                                   bool
}

func inventory(i *studioIndex) *catalogBase {
	b := &catalogBase{i.at, i.groups, map[string]string{}, map[string]bool{}, make(map[listingKey][]listingStamp, i.raw)}
	for _, p := range i.providers {
		b.providers[p.ID] = p.Name
	}
	for _, r := range i.rows {
		for _, s := range r.Sources {
			g := i.groups[s.Group]
			k := listingKey{g.Provider, s.sourceID}
			priv := s.Suggestion == "Hidden" || restrictedStudio(Source{Name: s.Name, Group: g.Name})
			if priv {
				b.private[s.Group] = true
			}
			b.listings[k] = append(b.listings[k], listingStamp{s.Group, s.Name, priv, s.Suggestion == "Events"})
		}
	}
	return b
}

// Match identical occurrences first. Never infer a move from an ambiguous or
// missing provider stream ID. No stream identifier leaves this function.
func compareCatalog(a, b *catalogBase) []catalogChange {
	out := []catalogChange{}
	emit := func(snapshot *catalogBase, kind string, s listingStamp, before string) {
		g := snapshot.groups[s.group]
		c := catalogChange{Kind: kind, Provider: snapshot.providers[g.Provider], Group: g.Name, Name: s.name, Before: before, Restricted: s.restricted || snapshot.private[s.group] || b.private[s.group]}
		if b.groups[s.group] != nil {
			c.GroupID = s.group
		}
		out = append(out, c)
	}
	for id, g := range b.groups {
		if a.groups[id] == nil {
			emit(b, "New group", listingStamp{group: id, name: strconv.Itoa(g.Count) + " listings"}, "")
		}
	}
	for id, g := range a.groups {
		if b.groups[id] == nil {
			emit(a, "Removed group", listingStamp{group: id, name: strconv.Itoa(g.Count) + " listings"}, "")
		}
	}
	for k, prev := range a.listings {
		now := b.listings[k]
		if k.id != "" && len(prev) == 1 && len(now) == 1 {
			x, y := prev[0], now[0]
			if x.name == y.name && x.group == y.group {
				continue
			}
			kind := "Label changed"
			if x.event || y.event {
				kind = "Event update"
			}
			if x.group != y.group {
				kind = "Moved"
			}
			y.restricted = y.restricted || x.restricted || a.private[x.group]
			emit(b, kind, y, a.groups[x.group].Name+" / "+x.name)
			continue
		}
		counts := map[[2]string]int{}
		for _, s := range now {
			counts[[2]string{s.group, s.name}]++
		}
		for _, s := range prev {
			key := [2]string{s.group, s.name}
			if counts[key] > 0 {
				counts[key]--
			} else {
				emit(a, "Removed", s, "")
			}
		}
		for _, s := range now {
			key := [2]string{s.group, s.name}
			if counts[key] > 0 {
				counts[key]--
				emit(b, "Added", s, "")
			}
		}
	}
	for k, now := range b.listings {
		if len(a.listings[k]) == 0 {
			for _, s := range now {
				emit(b, "Added", s, "")
			}
		}
	}
	order := map[string]int{"New group": 0, "Removed group": 1, "Added": 2, "Moved": 3, "Label changed": 4, "Removed": 5, "Event update": 6}
	sort.Slice(out, func(i, j int) bool {
		x, y := out[i], out[j]
		if x.Kind != y.Kind {
			return order[x.Kind] < order[y.Kind]
		}
		if x.Provider != y.Provider {
			return x.Provider < y.Provider
		}
		if x.Group != y.Group {
			return x.Group < y.Group
		}
		if x.Name != y.Name {
			return x.Name < y.Name
		}
		return x.Before < y.Before
	})
	return out
}
func (f *studioFeed) changes(w http.ResponseWriter, r *http.Request) {
	f.gate.RLock()
	rows := f.inbox
	f.gate.RUnlock()
	q := r.URL.Query()
	term := strings.ToLower(strings.TrimSpace(q.Get("q")))
	offset, _ := strconv.Atoi(q.Get("offset"))
	items := []catalogChange{}
	counts := map[string]int{}
	total, hidden := 0, 0
	for _, c := range rows {
		if c.Restricted && q.Get("restricted") != "1" {
			hidden++
			continue
		}
		if term != "" && !strings.Contains(strings.ToLower(c.Provider+" "+c.Group+" "+c.Name+" "+c.Before), term) {
			continue
		}
		counts[c.Kind]++
		if kind := q.Get("kind"); kind != "" && kind != c.Kind {
			continue
		}
		if total >= offset && len(items) < 40 {
			items = append(items, c)
		}
		total++
	}
	w.Header().Set("Cache-Control", "private, no-store")
	textJSON(w, 200, map[string]any{"items": items, "total": total, "counts": counts, "hidden": hidden})
}
