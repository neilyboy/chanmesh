package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"log"
	"math/rand/v2"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type vodRecord struct {
	ID               xtText `json:"stream_id"`
	SeriesID         xtText `json:"series_id"`
	Name             string `json:"name"`
	Category         xtText `json:"category_id"`
	TMDB             xtText `json:"tmdb_id"`
	TMDBAlt          xtText `json:"tmdb"`
	Year             xtText `json:"year"`
	Release          string `json:"release_date"`
	ReleaseAlt       string `json:"releaseDate"`
	Language         string `json:"language"`
	OriginalLanguage xtText `json:"original_language"`
	Genre            string `json:"genre"`
	Extension        string `json:"container_extension"`
	Added            xtText `json:"added"`
	Modified         xtText `json:"last_modified"`
	Adult            xtText `json:"is_adult"`
	Icon             string `json:"stream_icon"`
	Cover            string `json:"cover"`
}

type vodSource struct {
	provider, id, ext string
	account           [32]byte
}

type vodEntry struct {
	id, name, genre, poster string
	series                  bool
	year                    int
	added                   int64
	sources                 []vodSource
}

type vodProvider struct {
	account [32]byte
	due     time.Time
	items   []vodCandidate
}

type vodCandidate struct {
	vodEntry
	titleKey, tmdb string
	legacyKey      string
	source         vodSource
	review         string
	reviewTitle    string
	reviewCategory string
}

type vodLibrary struct {
	coverageOrder []string
	mu            sync.RWMutex
	providers     map[string]vodProvider
	entries       map[string]vodEntry
	aliases       map[string]string
	reviews       map[string]Review
	images        *vodImages
	detailMu      sync.Mutex
	details       map[vodDetailKey]*vodCachedDetail
	detailSlots   chan struct{}
}

func newVODLibrary() *vodLibrary {
	return &vodLibrary{providers: map[string]vodProvider{}, entries: map[string]vodEntry{}, details: map[vodDetailKey]*vodCachedDetail{}, detailSlots: make(chan struct{}, 4), images: newVODImages()}
}

func vodAccount(p *Provider) [32]byte {
	return sha256.Sum256([]byte(p.URL + "\x00" + p.Username + "\x00" + p.Password))
}

func (s vodSource) providerFor(state *State) *Provider {
	p := state.Providers[s.provider]
	if p == nil || !p.Enabled || p.Kind != "xtream" || accountAlert(p, time.Now()) != "" || vodAccount(p) != s.account {
		return nil
	}
	return p
}

func vodRead(ctx context.Context, f *Fetcher, p *Provider, action, param, id string, out any) error {
	if _, err := webURL(p.URL); err != nil {
		return err
	}
	u, _ := url.Parse(xtURL(*p, "player_api.php", action))
	if param != "" {
		q := u.Query()
		q.Set(param, id)
		u.RawQuery = q.Encode()
	}
	b, err := f.get(ctx, u.String())
	if err != nil {
		return err
	}
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) || json.Unmarshal(b, out) != nil {
		return errors.New("invalid Xtream VOD metadata")
	}
	return nil
}

func readVODRows(ctx context.Context, f *Fetcher, p *Provider, action string, consume func(vodRecord)) error {
	if _, err := webURL(p.URL); err != nil {
		return err
	}
	resp, err := f.requestMetadata(ctx, xtURL(*p, "player_api.php", action), cachedMetadata{})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return responseFailure("VOD", resp, time.Now())
	}
	r, closeReader, err := metadataReader(resp.Body)
	if err != nil {
		return err
	}
	defer closeReader()
	limited := &io.LimitedReader{R: r, N: maxMetadata + 1}
	dec := json.NewDecoder(limited)
	invalid := errors.New("invalid Xtream VOD metadata")
	if token, err := dec.Token(); err != nil || token != json.Delim('[') {
		return invalid
	}
	for dec.More() {
		var row vodRecord
		if err := dec.Decode(&row); err != nil {
			return invalid
		}
		consume(row)
	}
	if _, err := dec.Token(); err != nil {
		return invalid
	}
	if _, err := dec.Token(); err != io.EOF || limited.N == 0 {
		return invalid
	}
	return nil
}

var vodYearSuffix = regexp.MustCompile(`\s*[\[(]\s*((?:19|20)\d{2})\s*[\])]\s*$`)
var vodQualitySuffix = regexp.MustCompile(`(?i)(?:\s*[\[(]\s*(?:4k|uhd|fhd|1080p|720p|2160p|multi[ -]?sub)\s*[\])]|\s+(?:4k|uhd|fhd|1080p|720p|2160p|multi[ -]?sub))\s*$`)

func vodTitleYear(name string, year int) (string, int) {
	if match := vodYearSuffix.FindStringSubmatchIndex(name); match != nil {
		if year == 0 {
			year, _ = strconv.Atoi(name[match[2]:match[3]])
		}
		name = strings.TrimSpace(name[:match[0]])
	}
	return name, year
}

func vodTrimQuality(name string) string {
	for {
		trimmed := vodQualitySuffix.ReplaceAllString(name, "")
		if trimmed == name || strings.TrimSpace(trimmed) == "" {
			return name
		}
		name = trimmed
	}
}

func vodTitleKey(kind, name string, year int, provider string, id xtText, now time.Time) string {
	title := normal(fold(name))
	if title == "" || year < 1888 || year > now.Year()+2 {
		return kind + "provider:" + provider + ":" + string(id)
	}
	return kind + "title:" + title + ":" + strconv.Itoa(year)
}

var vodExtension = regexp.MustCompile(`^[a-zA-Z0-9]{1,8}$`)
var vodLanguagePrefix = regexp.MustCompile(`(?i)^\s*([a-z]{2,3})\s*[|:]\s*`)
var publicVODPoster = regexp.MustCompile(`^https://image\.tmdb\.org/t/p/(?:original|w[0-9]{2,4})/[a-zA-Z0-9_-]+\.(?:jpg|jpeg|png|webp)$`)

func vodExt(ext string) string {
	if vodExtension.MatchString(ext) {
		return strings.ToLower(ext)
	}
	return "mp4"
}

var vodGenres = []string{"Action", "Adventure", "Animation", "Anime", "Comedy", "Crime", "Documentary", "Drama", "Family", "Fantasy", "History", "Horror", "Kids", "Music", "Mystery", "Reality", "Romance", "Sci-Fi", "Thriller", "War", "Western"}

func vodGenre(hint string) string {
	words := " " + normal(hint) + " "
	for _, genre := range vodGenres {
		if strings.Contains(words, " "+normal(genre)+" ") {
			return genre
		}
	}
	if strings.Contains(words, " science fiction ") || strings.Contains(words, " scifi ") {
		return "Sci-Fi"
	}
	if strings.Contains(words, " documentaries ") {
		return "Documentary"
	}
	return "Other"
}

func fetchVODCatalog(ctx context.Context, f *Fetcher, p *Provider, now time.Time, old []vodCandidate) []vodCandidate {
	items, _ := vodCatalogAttempt(ctx, f, p, now, old)
	return items
}
func vodCatalogAttempt(ctx context.Context, f *Fetcher, p *Provider, now time.Time, old []vodCandidate) ([]vodCandidate, error) {
	var result []vodCandidate
	var wait *upstreamWait
	account := vodAccount(p)
	for _, series := range []bool{false, true} {
		catAction, listAction := "get_vod_categories", "get_vod_streams"
		if series {
			catAction, listAction = "get_series_categories", "get_series"
		}
		type category struct {
			ID       xtText `json:"category_id"`
			Name     string `json:"category_name"`
			Language xtText `json:"language"`
		}
		var categories []category
		if err := vodRead(ctx, f, p, catAction, "", "", &categories); err != nil {
			if errors.As(err, &wait) {
				return old, wait
			}
			for _, item := range old {
				if item.series == series {
					result = append(result, item)
				}
			}
			continue
		}
		names := map[xtText]category{}
		for _, c := range categories {
			names[c.ID] = c
		}
		start := len(result)
		err := readVODRows(ctx, f, p, listAction, func(row vodRecord) {
			category := names[row.Category]
			group := category.Name
			decision := vodLanguageDecision(row, group, string(category.Language))
			if row.Adult == "1" || row.Adult == "true" || adultSource(Source{Name: row.Name, Group: group}) || decision == "drop" {
				return
			}
			id := row.ID
			if series {
				id = row.SeriesID
			}
			name := strings.TrimSpace(row.Name)
			if prefix := vodLanguagePrefix.FindStringSubmatch(name); prefix != nil {
				switch knownCountries[strings.ToLower(prefix[1])] {
				case "drop":
					return
				case "keep":
					name = strings.TrimSpace(strings.TrimPrefix(name, prefix[0]))
				}
			}
			if id.number() <= 0 || name == "" {
				return
			}
			year := int(row.Year.number())
			for _, release := range []string{row.Release, row.ReleaseAlt} {
				if year == 0 && len(release) >= 4 {
					year, _ = strconv.Atoi(release[:4])
				}
			}
			legacyName, legacyYear := vodTitleYear(name, year)
			name, year = vodTitleYear(vodTrimQuality(name), year)
			if name != legacyName && year == 0 {
				name, year = vodTitleYear(vodTrimQuality(legacyName), legacyYear)
			}
			identityName := vodTrimQuality(name)
			if year != 0 {
				name = identityName
			}
			if name == "" {
				return
			}
			if year < 1888 || year > now.Year()+2 {
				year = 0
			}
			genre := vodGenre(row.Genre)
			if genre == "Other" {
				genre = vodGenre(group)
			}
			tmdb := max(row.TMDB.number(), row.TMDBAlt.number())
			kind := "movie:"
			if series {
				kind = "series:"
			}
			base := vodTitleKey(kind, identityName, year, p.ID, id, now)
			legacy := vodTitleKey(kind, legacyName, legacyYear, p.ID, id, now)
			tmdbKey := ""
			if tmdb > 0 {
				tmdbKey = kind + "tmdb:" + strconv.FormatInt(tmdb, 10)
			}
			poster := betterVODArtwork(vodArtworkURL(p, row.Icon), vodArtworkURL(p, row.Cover))
			review := ""
			if decision == "review" {
				review = vodReviewLabel(series, group)
			}
			result = append(result, vodCandidate{
				vodEntry: vodEntry{name: name, genre: genre, poster: poster, series: series, year: year, added: max(row.Added.number(), row.Modified.number())},
				titleKey: base, tmdb: tmdbKey, legacyKey: legacy, source: vodSource{p.ID, string(id), vodExt(row.Extension), account},
				review: review, reviewTitle: normal(fold(identityName)), reviewCategory: string(row.Category),
			})
		})
		if err != nil {
			if errors.As(err, &wait) {
				return old, wait
			}
			clear(result[start:])
			result = result[:start]
			for _, item := range old {
				if item.series == series {
					result = append(result, item)
				}
			}
		}
	}
	return result, nil
}

func vodID(key string) string {
	sum := sha256.Sum256([]byte(key))
	return strconv.FormatUint(binary.BigEndian.Uint64(sum[:])>>12, 10)
}

func (v *vodLibrary) rebuild(rules map[string]string) {
	keys := make([]string, 0, len(v.providers))
	for key := range v.providers {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	tmdbByTitle := map[string]string{}
	reviewTMDB := map[string]string{}
	reviewTitles := map[string]string{}
	reviews := map[string]Review{}
	var selected []*vodCandidate
	for _, key := range keys {
		items := v.providers[key].items
		for i := range items {
			item := &items[i]
			decision := item.reviewSourceDecision(rules)
			if item.review != "" {
				id := item.reviewID()
				review := reviews[id]
				review.ID, review.Provider, review.Group = id, key, item.review
				if decision == "" {
					if review.Count == 0 {
						review.Reason = "Uncertain VOD language; example: " + item.name
						if item.reviewCategory != "" {
							review.Reason += " (category ID " + item.reviewCategory + ")"
						}
					}
					review.Count++
					reviews[id] = review
					decision = vodReviewDecision(rules, review)
				}
				if decision != "keep" {
					if item.tmdb != "" {
						if prior, ok := reviewTMDB[item.titleKey]; !ok || prior == item.tmdb {
							reviewTMDB[item.titleKey] = item.tmdb
						} else {
							reviewTMDB[item.titleKey] = ""
						}
						if prior, ok := reviewTitles[item.tmdb]; !ok || prior == item.titleKey {
							reviewTitles[item.tmdb] = item.titleKey
						} else {
							reviewTitles[item.tmdb] = ""
						}
					}
					continue
				}
			} else if decision == "drop" {
				continue
			}
			selected = append(selected, item)
			if item.tmdb != "" {
				if prior, ok := tmdbByTitle[item.titleKey]; !ok || prior == item.tmdb {
					tmdbByTitle[item.titleKey] = item.tmdb
				} else {
					tmdbByTitle[item.titleKey] = ""
				}
			}
		}
	}
	entries := map[string]vodEntry{}
	aliases := map[string]string{}
	for _, item := range selected {
		identity := item.tmdb
		if identity == "" {
			identity = tmdbByTitle[item.titleKey]
		}
		if identity == "" {
			identity = item.titleKey
		}
		id := vodID(identity)
		if identity != item.titleKey && tmdbByTitle[item.titleKey] == identity {
			aliases[vodID(item.titleKey)] = id
		}
		if item.legacyKey != "" && item.legacyKey != item.titleKey && item.tmdb == "" {
			aliases[vodID(item.legacyKey)] = id
		}
		entry, ok := entries[id]
		if !ok {
			entry = item.vodEntry
			entry.id = id
		}
		if entry.genre == "Other" {
			entry.genre = item.genre
		}
		if entry.year == 0 {
			entry.year = item.year
		}
		entry.poster = betterVODArtwork(entry.poster, item.poster)
		entry.added = max(entry.added, item.added)
		if !slices.Contains(entry.sources, item.source) {
			entry.sources = append(entry.sources, item.source)
		}
		entries[id] = entry
	}
	for key, title := range reviewTitles {
		if title == "" || reviewTMDB[title] != key {
			continue
		}
		_, activeTMDB := tmdbByTitle[title]
		id, target := vodID(key), vodID(title)
		if !activeTMDB && entries[id].id == "" && entries[target].id != "" && aliases[id] == "" {
			aliases[id] = target
		}
	}
	// Publish immutable ordering alongside the title map, not on every search.
	order := make([]string, 0, len(entries))
	for id := range entries {
		order = append(order, id)
	}
	slices.SortFunc(order, func(a, b string) int {
		x, y := entries[a], entries[b]
		if x.added > y.added {
			return -1
		}
		if x.added < y.added {
			return 1
		}
		if x.name != y.name {
			return strings.Compare(x.name, y.name)
		}
		return strings.Compare(a, b)
	})
	v.coverageOrder = order
	v.entries = entries
	v.aliases = aliases
	v.reviews = reviews
}

func (v *vodLibrary) entry(id string) vodEntry {
	v.mu.RLock()
	defer v.mu.RUnlock()
	if e, ok := v.entries[id]; ok {
		return e
	}
	return v.entries[v.aliases[id]]
}

func (v *vodLibrary) refresh(ctx context.Context, store *Store, f *Fetcher, now time.Time) {
	state, _ := store.snapshot()
	v.mu.Lock()
	pruned := false
	for id, cached := range v.providers {
		p := state.Providers[id]
		if p == nil || !p.Enabled || p.Kind != "xtream" || cached.account != vodAccount(p) {
			delete(v.providers, id)
			pruned = true
		}
	}
	if pruned {
		current, _ := store.snapshot()
		v.rebuild(current.Rules)
	}
	v.mu.Unlock()
	for id, p := range state.Providers {
		if ctx.Err() != nil {
			return
		}
		if !p.Enabled || p.Kind != "xtream" || accountAlert(p, now) != "" {
			continue
		}
		v.mu.RLock()
		cached := v.providers[id]
		v.mu.RUnlock()
		if now.Before(cached.due) {
			continue
		}
		store.metadata.Lock()
		latest, _ := store.snapshot()
		currentProvider := latest.Providers[id]
		if currentProvider == nil || !currentProvider.Enabled || currentProvider.Kind != "xtream" || vodAccount(currentProvider) != vodAccount(p) || now.Before(currentProvider.MetadataPause) || accountAlert(currentProvider, now) != "" || ctx.Err() != nil {
			store.metadata.Unlock()
			continue
		}
		items, blocked := vodCatalogAttempt(ctx, f, currentProvider, now, cached.items)
		if blocked != nil {
			saveErr := store.update(func(s *State) error {
				if target := s.Providers[id]; target != nil && vodAccount(target) == vodAccount(p) {
					target.honorWait(blocked)
					s.alert(now, target.Name+": background refresh paused: "+blocked.Error())
				}
				return nil
			})
			if saveErr != nil {
				log.Print("could not persist VOD cooldown")
			}
		}
		store.metadata.Unlock()
		cached.items = items
		cached.account = vodAccount(p)
		cached.due = now.Add(time.Duration(6*60+rand.IntN(6*60+1)) * time.Minute)
		if err := store.saveCatalog(id, cached); err != nil {
			log.Print("VOD snapshot unavailable; continuing with memory catalog")
		}
		v.mu.Lock()
		v.providers[id] = cached
		current, _ := store.snapshot()
		v.rebuild(current.Rules)
		v.mu.Unlock()
	}
}

func (v *vodLibrary) run(ctx context.Context, store *Store) {
	f := newFetcher()
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		v.refresh(ctx, store, f, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
