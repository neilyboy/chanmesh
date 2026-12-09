package main

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"
)

type vodDetailKey struct {
	source vodSource
	series bool
}

type vodCachedDetail struct {
	done   chan struct{}
	expiry time.Time
	detail vodDetail
}

type vodDescription struct {
	Plot     string `json:"plot,omitempty"`
	Rating   xtText `json:"rating,omitempty"`
	Duration xtText `json:"duration,omitempty"`
	Cover    string `json:"cover,omitempty"`
	Image    string `json:"movie_image,omitempty"`
}

type vodEpisodeKey struct{ season, number int }

type vodEpisode struct {
	ID        xtText         `json:"id"`
	Season    xtText         `json:"season"`
	Number    xtText         `json:"episode_num"`
	Title     string         `json:"title"`
	Extension string         `json:"container_extension"`
	Info      vodDescription `json:"info"`
}

type vodDetail struct {
	Info        vodDescription  `json:"info"`
	Movie       vodRecord       `json:"movie_data"`
	RawEpisodes json.RawMessage `json:"episodes"`
	episodes    map[vodEpisodeKey]vodEpisode
}

func (d *vodDetail) parseEpisodes() {
	d.episodes = map[vodEpisodeKey]vodEpisode{}
	add := func(rows []vodEpisode, season int) {
		for _, episode := range rows {
			s, n := season, int(episode.Number.number())
			if episode.Season != "" {
				s = int(episode.Season.number())
			}
			if s < 0 || n < 1 || episode.ID.number() < 1 {
				continue
			}
			key := vodEpisodeKey{s, n}
			if _, ok := d.episodes[key]; !ok {
				d.episodes[key] = episode
			}
		}
	}
	var seasons map[string][]vodEpisode
	if json.Unmarshal(d.RawEpisodes, &seasons) == nil {
		for raw, rows := range seasons {
			if season, err := strconv.Atoi(raw); err == nil {
				add(rows, season)
			}
		}
	} else {
		var rows []vodEpisode
		if json.Unmarshal(d.RawEpisodes, &rows) == nil {
			add(rows, 1)
		}
	}
	d.RawEpisodes = nil
}

func (v *vodLibrary) detail(ctx context.Context, p *Provider, source vodSource, series bool) vodDetail {
	key := vodDetailKey{source, series}
	v.detailMu.Lock()
	if cached := v.details[key]; cached != nil && (cached.expiry.IsZero() || time.Now().Before(cached.expiry)) {
		v.detailMu.Unlock()
		select {
		case <-cached.done:
			return cached.detail
		case <-ctx.Done():
			return vodDetail{}
		}
	}
	if len(v.details) >= 128 {
		for k, cached := range v.details {
			if !cached.expiry.IsZero() {
				delete(v.details, k)
				break
			}
		}
		if len(v.details) >= 128 {
			v.detailMu.Unlock()
			return vodDetail{}
		}
	}
	cached := &vodCachedDetail{done: make(chan struct{})}
	v.details[key] = cached
	v.detailMu.Unlock()
	ttl := 5 * time.Minute
	defer func() {
		v.detailMu.Lock()
		if ctx.Err() != nil {
			delete(v.details, key)
		}
		cached.expiry = time.Now().Add(ttl)
		close(cached.done)
		v.detailMu.Unlock()
	}()
	fetchCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	select {
	case v.detailSlots <- struct{}{}:
		defer func() { <-v.detailSlots }()
	case <-fetchCtx.Done():
		return vodDetail{}
	}
	action, param := "get_vod_info", "vod_id"
	if series {
		action, param = "get_series_info", "series_id"
	}
	var result vodDetail
	if vodRead(fetchCtx, newFetcher(), p, action, param, source.id, &result) == nil {
		ttl = 6 * time.Hour
		if series {
			result.parseEpisodes()
		}
		cached.detail = result
	}
	return cached.detail
}

func (entry vodEntry) available(state *State) []vodSource {
	sources := make([]vodSource, 0, len(entry.sources))
	for _, source := range entry.sources {
		if source.providerFor(state) != nil {
			sources = append(sources, source)
		}
	}
	slices.SortStableFunc(sources, func(a, b vodSource) int {
		return strings.Compare(a.id, b.id)
	})
	slices.SortStableFunc(sources, func(a, b vodSource) int {
		return -comparePriority(state.Providers[a.provider].Priority, state.Providers[b.provider].Priority)
	})
	return sources
}

func comparePriority(a, b int) int {
	switch {
	case a > b:
		return 1
	case a < b:
		return -1
	}
	return 0
}

func episodeID(id string, key vodEpisodeKey) string {
	return id + "-" + strconv.Itoa(key.season) + "-" + strconv.Itoa(key.number)
}

func (v *vodLibrary) seriesInfo(ctx context.Context, s *State, entry vodEntry, sources []vodSource, image func(string) string) map[string]any {
	info := map[string]any{"name": entry.name, "genre": entry.genre, "year": entry.year}
	episodes := map[string][]map[string]any{}
	type artworkEpisode struct {
		episode vodEpisode
		still   string
	}
	seen := map[vodEpisodeKey]artworkEpisode{}
	poster := entry.poster
	for _, source := range sources {
		provider := s.Providers[source.provider]
		detail := v.detail(ctx, provider, source, true)
		poster = betterVODArtwork(poster, vodArtworkURL(provider, detail.Info.Cover))
		if info["plot"] == nil && detail.Info.Plot != "" {
			info["plot"] = detail.Info.Plot
		}
		if info["rating"] == nil && detail.Info.Rating != "" {
			info["rating"] = detail.Info.Rating
		}
		for key, ep := range detail.episodes {
			pick, ok := seen[key]
			if !ok {
				pick.episode = ep
			}
			pick.still = betterVODArtwork(pick.still, vodArtworkURL(provider, ep.Info.Image))
			seen[key] = pick
		}
		if ctx.Err() != nil {
			break
		}
	}
	for key, pick := range seen {
		ep := pick.episode
		ep.Info.Image = v.images.link(entry.id, pick.still, image)
		ep.Info.Cover = ""
		season := strconv.Itoa(key.season)
		episodes[season] = append(episodes[season], map[string]any{
			"id": episodeID(entry.id, key), "season": key.season, "episode_num": key.number,
			"title": ep.Title, "info": ep.Info, "container_extension": vodExt(ep.Extension),
		})
	}
	for _, ep := range episodes {
		slices.SortFunc(ep, func(a, b map[string]any) int {
			return comparePriority(a["episode_num"].(int), b["episode_num"].(int))
		})
	}
	info["cover"] = v.images.link(entry.id, poster, image)
	return map[string]any{"info": info, "episodes": episodes}
}

func (v *vodLibrary) movieInfo(ctx context.Context, s *State, entry vodEntry, sources []vodSource, image func(string) string) map[string]any {
	info := vodDescription{}
	poster := entry.poster
	for _, source := range sources {
		provider := s.Providers[source.provider]
		detail := v.detail(ctx, provider, source, false)
		if info.Plot == "" {
			info.Plot = detail.Info.Plot
		}
		if info.Rating == "" {
			info.Rating = detail.Info.Rating
		}
		if info.Duration == "" {
			info.Duration = detail.Info.Duration
		}
		poster = betterVODArtwork(poster, vodArtworkURL(provider, detail.Movie.Icon))
		poster = betterVODArtwork(poster, vodArtworkURL(provider, detail.Info.Image))
		poster = betterVODArtwork(poster, vodArtworkURL(provider, detail.Info.Cover))
		if ctx.Err() != nil || info.Plot != "" && info.Rating != "" && info.Duration != "" && publicVODPoster.MatchString(poster) {
			break
		}
	}
	info.Image = v.images.link(entry.id, poster, image)
	return map[string]any{"info": info, "movie_data": entry.xtreamItem(sources[0].ext, info.Image)}
}
