package main

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"log"
	"math"
	"sort"
	"time"
)

// An opaque digest binds evidence to a particular feed, not just a reusable slot.
func sourceFingerprint(s Source) [32]byte {
	return sha256.Sum256([]byte(s.Provider + "\x00" + s.ID + "\x00" + s.URL + "\x00" + s.Name))
}
func (h SourceHealth) minutes(now time.Time) float64 {
	if h.observed.IsZero() {
		return min(120, h.Watched.Minutes())
	}
	return h.credit * math.Exp2(-max(0, now.Sub(h.observed).Hours())/24)
}

type observation struct {
	Feed             [32]byte
	At, Failed       time.Time
	Credit, Weight   float64
	Watched          time.Duration
	Failures, Stalls int
	Gaps             int
	LastGap          time.Time
	GapWeight        float64
}

const evidenceTTL = 14 * 24 * time.Hour

// Startup only. Ignore removed feeds and never persist player or account identifiers.
func (e *StreamEngine) restoreHealth(db *Store, now time.Time) error {
	if _, err := db.db.Exec("CREATE TABLE IF NOT EXISTS relay_history(id INTEGER PRIMARY KEY, payload BLOB NOT NULL)"); err != nil {
		return err
	}
	var rows []observation
	err := db.readPayload(db.db.QueryRow("SELECT payload FROM relay_history WHERE id=1"), &rows)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	byFeed := map[[32]byte]observation{}
	for _, r := range rows {
		if !r.At.After(now) && now.Sub(r.At) < evidenceTTL {
			byFeed[r.Feed] = r
		}
	}
	if len(byFeed) == 0 {
		return nil
	}
	for _, ch := range e.state().Channels {
		for _, src := range ch.Sources {
			if r, ok := byFeed[sourceFingerprint(src)]; ok {
				e.health[src.ID] = SourceHealth{identity: r.Feed, provider: src.Provider, observed: r.At, credit: r.Credit, lastFailure: r.Failed, failureWeight: r.Weight, Watched: r.Watched, Failures: r.Failures, Stalls: r.Stalls, Gaps: r.Gaps, lastGap: r.LastGap, gapWeight: r.GapWeight}
			}
		}
	}
	return nil
}

func (e *StreamEngine) saveHealth(db *Store, now time.Time) error {
	e.mu.Lock()
	rows := make([]observation, 0, len(e.health))
	for _, h := range e.health {
		if h.observed.IsZero() || now.Sub(h.observed) >= evidenceTTL {
			continue
		}
		rows = append(rows, observation{h.identity, h.observed, h.lastFailure, h.credit, h.failureWeight, h.Watched, h.Failures, h.Stalls, h.Gaps, h.lastGap, h.gapWeight})
	}
	e.mu.Unlock()
	sort.Slice(rows, func(i, j int) bool { return rows[i].At.After(rows[j].At) })
	payload, err := db.encrypt(rows[:min(len(rows), 4096)])
	if err != nil {
		return err
	}
	_, err = db.db.Exec("INSERT OR REPLACE INTO relay_history VALUES(1,?)", payload)
	return err
}

func (e *StreamEngine) checkpoint(db *Store) func() {
	if err := e.restoreHealth(db, time.Now()); err != nil {
		log.Print("Relay history unavailable; using memory only")
		return func() {}
	}
	done := make(chan struct{})
	stop := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(2 * time.Minute)
		defer tick.Stop()
		save := func() {
			if e.saveHealth(db, time.Now()) != nil {
				log.Print("Relay history checkpoint failed")
			}
		}
		for {
			select {
			case <-tick.C:
				save()
			case <-stop:
				save()
				return
			}
		}
	}()
	return func() { close(stop); <-done }
}
