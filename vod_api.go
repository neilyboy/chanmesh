package main

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type vodProfile struct {
	Hidden []string
}

type vodCategory struct {
	Key, Name string
	Series    bool
}

const vodNew = "New Releases"

func vodCategoryKey(series bool, genre string) string {
	if series {
		return "series-" + strings.ToLower(genre)
	}
	return "movie-" + strings.ToLower(strings.ReplaceAll(genre, " ", "-"))
}

func vodCategories() []vodCategory {
	out := []vodCategory{{vodCategoryKey(false, vodNew), vodNew, false}}
	for _, series := range []bool{false, true} {
		for _, genre := range append(slices.Clone(vodGenres), "Other") {
			out = append(out, vodCategory{vodCategoryKey(series, genre), genre, series})
		}
	}
	return out
}

func validVODCategory(key string) bool {
	for _, c := range vodCategories() {
		if c.Key == key {
			return true
		}
	}
	return false
}

func (e vodEntry) categories(p vodProfile, now time.Time) []string {
	out := []string{}
	genre := vodCategoryKey(e.series, e.genre)
	if !slices.Contains(p.Hidden, genre) {
		out = append(out, genre)
		if recent := vodCategoryKey(false, vodNew); !e.series && e.year >= now.Year()-1 && !slices.Contains(p.Hidden, recent) {
			out = append(out, recent)
		}
	}
	return out
}

func (e vodEntry) xtreamItem(ext, image string) map[string]any {
	id, poster := "stream_id", "stream_icon"
	if e.series {
		id, poster = "series_id", "cover"
	}
	return map[string]any{id: e.id, "name": e.name, "year": e.year, "genre": e.genre,
		"added": strconv.FormatInt(e.added, 10), "last_modified": strconv.FormatInt(e.added, 10),
		"container_extension": ext, "direct_source": "", poster: image}
}

func (a *App) vodAPI(w http.ResponseWriter, r *http.Request, s *State, user, pass, action string) bool {
	var series, listCategories, detail bool
	switch action {
	case "get_series_categories":
		series, listCategories = true, true
	case "get_vod_categories":
		listCategories = true
	case "get_series":
		series = true
	case "get_vod_streams":
	case "get_series_info":
		series, detail = true, true
	case "get_vod_info":
		detail = true
	default:
		return false
	}
	result := []map[string]any{}
	if a.vod == nil {
		textJSON(w, 200, result)
		return true
	}
	p, now := s.DeviceVOD[user], time.Now()
	base := baseURL(s, r)
	query := url.Values{"username": {user}, "password": {pass}}.Encode()
	image := func(entryID, raw string) string {
		if raw == "" || publicVODPoster.MatchString(raw) {
			return raw
		}
		return base + "/img/" + vodArtworkID(entryID, raw) + "?" + query
	}
	if detail {
		param := "vod_id"
		if series {
			param = "series_id"
		}
		e := a.vod.entry(r.URL.Query().Get(param))
		if sources := e.available(s); e.series == series && len(sources) != 0 && len(e.categories(p, now)) > 0 {
			render := func(raw string) string { return image(e.id, raw) }
			if series {
				textJSON(w, 200, a.vod.seriesInfo(r.Context(), s, e, sources, render))
			} else {
				textJSON(w, 200, a.vod.movieInfo(r.Context(), s, e, sources, render))
			}
		} else {
			textJSON(w, 404, map[string]any{})
		}
		return true
	}
	filter := r.URL.Query().Get("category_id")
	used := map[string]bool{}
	a.vod.mu.RLock()
	for _, e := range a.vod.entries {
		if e.series != series {
			continue
		}
		cats := e.categories(p, now)
		if len(cats) == 0 || filter != "" && filter != "0" && !slices.Contains(cats, filter) {
			continue
		}
		sources := e.available(s)
		if len(sources) == 0 {
			continue
		}
		if listCategories {
			for _, cat := range cats {
				used[cat] = true
			}
			continue
		}
		item := e.xtreamItem(sources[0].ext, image(e.id, e.poster))
		cat := cats[0]
		if filter != "" && filter != "0" {
			cat = filter
		} else if len(cats) > 1 {
			cat = cats[1]
		}
		item["category_id"], item["category_ids"] = cat, cats
		result = append(result, item)
	}
	a.vod.mu.RUnlock()
	if listCategories {
		for _, cat := range vodCategories() {
			if used[cat.Key] {
				result = append(result, map[string]any{"category_id": cat.Key, "category_name": cat.Name, "parent_id": 0})
			}
		}
	} else {
		newReleases := !series && filter == vodCategoryKey(false, vodNew)
		slices.SortFunc(result, func(a, b map[string]any) int {
			if newReleases {
				addedA, _ := strconv.ParseInt(a["added"].(string), 10, 64)
				addedB, _ := strconv.ParseInt(b["added"].(string), 10, 64)
				if addedA != addedB {
					if addedA > addedB {
						return -1
					}
					return 1
				}
				if year := b["year"].(int) - a["year"].(int); year != 0 {
					return year
				}
			}
			if order := strings.Compare(vodSortName(a["name"].(string)), vodSortName(b["name"].(string))); order != 0 {
				return order
			}
			key := "stream_id"
			if series {
				key = "series_id"
			}
			return strings.Compare(a[key].(string), b[key].(string))
		})
	}
	textJSON(w, 200, result)
	return true
}

func vodSortName(name string) string {
	return strings.ToLower(strings.TrimLeftFunc(name, func(r rune) bool {
		return unicode.IsPunct(r) || unicode.IsSymbol(r) || unicode.IsSpace(r)
	}))
}
