package main

import (
	"crypto/sha256"
	"time"
)

// Store only the normalized entries, never raw API responses or account credentials.
// Rows use the existing encrypted store. Page-sized encoding avoids a second
// full-library JSON allocation while creating a snapshot.
const vodPageSize = 512

type vodPage struct {
	Schema, Index, Count int
	Provider             string
	Account              [32]byte
	Due                  time.Time
	Items                []vodRow
}
type vodRow struct {
	Name, Genre, Poster           string
	Series                        bool
	Year                          int
	Added                         int64
	Title, TMDB, Legacy, ID, Ext  string
	Review, ReviewTitle, Category string
}

func vodSlot(id string) []byte {
	k := sha256.Sum256([]byte("vod-cache:" + id))
	return k[:]
}

func (s *Store) saveCatalog(id string, c vodProvider) error {
	if s.db == nil {
		return nil
	}
	s.commit.Lock()
	defer s.commit.Unlock()
	state, _ := s.snapshot()
	p := state.Providers[id]
	if p == nil || !p.Enabled || p.Kind != "xtream" || vodAccount(p) != c.account {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	slot := vodSlot(id)
	if _, err = tx.Exec("DELETE FROM vod_cache WHERE slot=?", slot); err != nil {
		return err
	}
	for start := 0; start == 0 || start < len(c.items); start += vodPageSize {
		page := vodPage{Schema: 1, Index: start / vodPageSize, Count: len(c.items), Provider: id, Account: c.account, Due: c.due}
		for _, x := range c.items[start:min(start+vodPageSize, len(c.items))] {
			page.Items = append(page.Items, vodRow{x.name, x.genre, x.poster, x.series, x.year, x.added, x.titleKey, x.tmdb, x.legacyKey, x.source.id, x.source.ext, x.review, x.reviewTitle, x.reviewCategory})
		}
		raw, err := s.encrypt(page)
		if err != nil {
			return err
		}
		if _, err = tx.Exec("INSERT INTO vod_cache(slot,page,payload) VALUES(?,?,?)", slot, page.Index, raw); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) cachedCatalog(id string, p *Provider, now time.Time) (vodProvider, bool) {
	c := vodProvider{account: vodAccount(p)}
	slot := vodSlot(id)
	count := 0
	for i := 0; ; i++ {
		var page vodPage
		err := s.readPayload(s.db.QueryRow("SELECT payload FROM vod_cache WHERE slot=? AND page=?", slot, i), &page)
		if err != nil || page.Schema != 1 || page.Index != i || page.Provider != id || page.Account != c.account ||
			page.Count < 0 || page.Due.Before(now.Add(-24*time.Hour)) || page.Due.After(now.Add(12*time.Hour)) {
			return vodProvider{}, false
		}
		if i == 0 {
			c.due = page.Due
			count = page.Count
		}
		if page.Count != count || !page.Due.Equal(c.due) || len(page.Items) != min(vodPageSize, count-len(c.items)) {
			return vodProvider{}, false
		}
		for _, x := range page.Items {
			c.items = append(c.items, vodCandidate{
				vodEntry: vodEntry{name: x.Name, genre: x.Genre, poster: x.Poster, series: x.Series, year: x.Year, added: x.Added},
				titleKey: x.Title, tmdb: x.TMDB, legacyKey: x.Legacy, source: vodSource{id, x.ID, x.Ext, c.account},
				review: x.Review, reviewTitle: x.ReviewTitle, reviewCategory: x.Category,
			})
		}
		if len(c.items) == count {
			return c, true
		}
	}
}

// Called once before the HTTP server or refresh workers start. A restored
// deadline is never extended: overdue catalogs still refresh on schedule.
func (v *vodLibrary) restoreCatalog(s *Store, now time.Time) {
	if s.db == nil {
		return
	}
	state, _ := s.snapshot()
	for id, p := range state.Providers {
		if p == nil || !p.Enabled || p.Kind != "xtream" || accountAlert(p, now) != "" {
			continue
		}
		if c, ok := s.cachedCatalog(id, p, now); ok {
			v.providers[id] = c
		}
	}
	if len(v.providers) > 0 {
		v.rebuild(state.Rules)
	}
}
