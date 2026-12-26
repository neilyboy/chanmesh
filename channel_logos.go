package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

var channelPlaceholder = func() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 96, 64))
	fill := func(rect image.Rectangle, c color.Color) {
		draw.Draw(img, rect, &image.Uniform{C: c}, image.Point{}, draw.Src)
	}
	dark := color.RGBA{22, 51, 38, 255}
	light := color.RGBA{156, 245, 196, 255}
	fill(img.Bounds(), dark)
	fill(image.Rect(25, 14, 71, 45), light)
	fill(image.Rect(28, 17, 68, 42), dark)
	fill(image.Rect(39, 48, 57, 51), light)
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}()

func channelLogoURLs(s *State, c *Channel) []string {
	var feed, guide []string
	for _, source := range c.Sources {
		p := s.Providers[source.Provider]
		if p == nil || !p.Enabled {
			continue
		}
		if raw := vodArtworkURL(p, source.Logo); raw != "" && !slices.Contains(feed, raw) {
			feed = append(feed, raw)
		}
		if raw := p.GuideLogos[strings.ToLower(strings.TrimSpace(source.TVG))]; raw != "" && !slices.Contains(guide, raw) {
			guide = append(guide, raw)
		}
	}
	for _, raw := range guide {
		if !slices.Contains(feed, raw) {
			feed = append(feed, raw)
		}
	}
	return feed
}

func (a *App) logos() *vodImages {
	a.logoOnce.Do(func() { a.logoCache = newVODImages() })
	return a.logoCache
}

func (a *App) logo(w http.ResponseWriter, r *http.Request) {
	s, _ := a.store.snapshot()
	user, _, status := a.authenticateDevice(s, r)
	if status != "Active" {
		rejectDevice(w, status)
		return
	}
	id, _ := strconv.Atoi(r.PathValue("id"))
	s = s.forViewer(user)
	c := findChannel(s, id)
	if c == nil || deviceLineup(s, user, time.Now()).category(*c) == nil {
		http.NotFound(w, r)
		return
	}
	a.serveChannelArtwork(w, r, channelLogoURLs(s, c))
}

func (a *App) serveChannelArtwork(w http.ResponseWriter, r *http.Request, urls []string) {
	w.Header().Set("Content-Security-Policy", "sandbox")
	if len(urls) == 0 {
		servePayload(w, r, "image/png", "", channelPlaceholder)
		return
	}
	cache := a.logos()
	for _, raw := range urls {
		if entry, ready := cache.cached(r.Context(), vodArtworkID("", raw), raw); ready && entry.mime != "" {
			servePayload(w, r, entry.mime, "", entry.body)
			return
		}
		if r.Context().Err() != nil {
			return
		}
	}
	http.Error(w, "Channel logo unavailable", http.StatusServiceUnavailable)
}
