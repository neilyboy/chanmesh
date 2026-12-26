package main

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

type libraryTitle struct {
	Name, Genre                                                    string
	Year                                                           int
	Series                                                         bool
	Providers                                                      []string
	Files, CachedFiles, Episodes, AlternateEpisodes, NumberingGaps int
}
type libraryPage struct {
	Preview                              bool
	Movies, Series, Multi, Single, Total int
	Items                                []libraryTitle
}

// Only consult catalog entries and fully published cached detail records.
// Never call detail(), including for uncached series or partial season data.
func (v *vodLibrary) coverage(s *State, r *http.Request, preview bool) libraryPage {
	result := libraryPage{Preview: preview, Items: []libraryTitle{}}
	if v == nil || preview {
		return result
	}
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset"))
	search := strings.ToLower(strings.TrimSpace(q.Get("q")))
	kind, provider, filter := q.Get("kind"), q.Get("provider"), q.Get("coverage")
	now := time.Now()
	active := map[string][32]byte{}
	for id, p := range s.Providers {
		if p.Enabled && p.Kind == "xtream" && accountAlert(p, now) == "" {
			active[id] = vodAccount(p)
		}
	}
	v.mu.RLock()
	entries, order := v.entries, v.coverageOrder
	v.mu.RUnlock()
	var ids []string
	for _, id := range order {
		if r.Context().Err() != nil {
			return result
		}
		e := entries[id]
		if kind == "movie" && e.series || kind == "series" && !e.series {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(e.name+" "+e.genre), search) {
			continue
		}
		ids = ids[:0]
		files := 0
		for _, src := range e.sources {
			if hash, ok := active[src.provider]; !ok || hash != src.account {
				continue
			}
			files++
			if !slices.Contains(ids, src.provider) {
				ids = append(ids, src.provider)
			}
		}
		if len(ids) == 0 || provider != "" && !slices.Contains(ids, provider) {
			continue
		}
		if e.series {
			result.Series++
		} else {
			result.Movies++
		}
		if len(ids) > 1 {
			result.Multi++
		} else {
			result.Single++
		}
		if filter == "multi" && len(ids) < 2 || filter == "single" && len(ids) > 1 {
			continue
		}
		result.Total++
		if result.Total <= offset || len(result.Items) >= 50 {
			continue
		}
		row := libraryTitle{Name: e.name, Genre: e.genre, Year: e.year, Series: e.series, Providers: slices.Clone(ids), Files: files}
		if e.series {
			v.episodeCoverage(&row, e, active, now)
		}
		result.Items = append(result.Items, row)
	}
	return result
}

func (v *vodLibrary) episodeCoverage(row *libraryTitle, e vodEntry, active map[string][32]byte, now time.Time) {
	type seasonRange struct{ low, high, count int }
	seasons := map[int]seasonRange{}
	first := map[vodEpisodeKey]string{}
	multi := map[vodEpisodeKey]bool{}
	for _, src := range e.sources {
		if hash, ok := active[src.provider]; !ok || hash != src.account {
			continue
		}
		v.detailMu.Lock()
		cache := v.details[vodDetailKey{src, true}]
		var episodes map[vodEpisodeKey]vodEpisode
		if cache != nil && cache.expiry.After(now) {
			episodes = cache.detail.episodes
		}
		v.detailMu.Unlock()
		if len(episodes) == 0 {
			continue
		}
		row.CachedFiles++
		for k := range episodes {
			if prev, ok := first[k]; ok {
				if prev != src.provider {
					multi[k] = true
				}
				continue
			}
			first[k] = src.provider
			if k.season <= 0 || k.number <= 0 {
				continue
			}
			b := seasons[k.season]
			if b.count == 0 || k.number < b.low {
				b.low = k.number
			}
			b.high = max(b.high, k.number)
			b.count++
			seasons[k.season] = b
		}
	}
	row.Episodes = len(first)
	row.AlternateEpisodes = len(multi)
	for _, b := range seasons {
		row.NumberingGaps += b.high - b.low + 1 - b.count
	}
}
