package main

import (
	"database/sql"
	"errors"
	"maps"
	"net/http"
	"sync"
	"time"
)

// Totals alone cannot detect a source silently replacing another one.
func (i *studioIndex) reconciles(s *State) bool {
	type key struct{ provider, id, group, name string }
	left := make(map[key]int, i.raw)
	for id, p := range s.Providers {
		for _, src := range p.Streams {
			left[key{id, src.ID, src.Group, src.Name}]++
		}
	}
	for _, row := range i.rows {
		for _, src := range row.Sources {
			g := i.groups[src.Group]
			if g == nil {
				return false
			}
			k := key{g.Provider, src.sourceID, g.Name, src.Name}
			if left[k] == 0 {
				return false
			}
			left[k]--
			if left[k] == 0 {
				delete(left, k)
			}
		}
	}
	return len(left) == 0
}

type catalogStamp struct {
	Name                    string
	Enabled                 bool
	Count, Interval         int
	Catalog, Guide, Attempt time.Time
}

// Index only when an administrator opens Studio. No fetcher, scheduler, stream
// engine, or duplicate copy of credentials is needed. Published State is immutable.
func (a *App) integratedStudio() http.Handler {
	var mu sync.Mutex
	var feed studioFeed
	var last map[string]catalogStamp
	routes := http.NewServeMux()
	routes.HandleFunc("GET /studio/release", feed.serve(a.release))
	routes.HandleFunc("POST /studio/release", feed.serve(a.release))
	routes.HandleFunc("GET /studio/list", feed.serve((*studioIndex).list))
	routes.HandleFunc("GET /studio/games", feed.serve((*studioIndex).gameList))
	routes.HandleFunc("GET /studio/changes", feed.changes)
	routes.HandleFunc("GET /studio/mirror", feed.info)
	routes.HandleFunc("POST /studio/edit", feed.serve((*studioIndex).edit))
	prepare := func() error {
		mu.Lock()
		defer mu.Unlock()
		s, _ := a.store.snapshot()
		market := homeMarket(s.Settings)
		stamp := map[string]catalogStamp{}
		var at time.Time
		for id, p := range s.Providers {
			stamp[id] = catalogStamp{p.Name, p.Enabled, len(p.Streams), p.RefreshMinutes, p.LastSuccess, p.LastGuideSuccess, p.LastGuideAttempt}
			if p.LastSuccess.After(at) {
				at = p.LastSuccess
			}
		}
		if feed.current != nil && market == feed.market && maps.Equal(last, stamp) {
			return nil
		}
		if at.IsZero() {
			at = time.Now()
		}
		if feed.current == nil {
			db := a.store
			if _, err := db.db.Exec("CREATE TABLE IF NOT EXISTS studio_draft (id INTEGER PRIMARY KEY, payload BLOB NOT NULL)"); err != nil {
				return err
			}
			idx := makeStudio(s, at, market)
			if !idx.reconciles(s) {
				return errors.New("inconsistent inventory")
			}
			idx.store = db
			if err := db.readPayload(db.db.QueryRow("SELECT payload FROM studio_draft WHERE id=1"), &idx.draft); err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			idx.restoreChoices()
			feed.current = idx
			feed.status = mirrorStatus{Integrated: true, Applied: time.Now(), Revision: s.Revision}
		} else if err := feed.install(s, at, market, true); err != nil {
			return err
		}
		feed.market = market
		last = stamp
		return nil
	}
	// A large cold index can exceed a proxy timeout. Let interactive clients
	// check back without cancelling or duplicating that build.
	type job struct {
		done chan struct{}
		err  error
	}
	var gate sync.Mutex
	var pending *job
	return a.authorize(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gate.Lock()
		work := pending
		if work == nil {
			work = &job{done: make(chan struct{})}
			pending = work
			go func() {
				defer func() {
					if recover() != nil {
						work.err = errors.New("guide build failed")
					}
					gate.Lock()
					pending = nil
					close(work.done)
					gate.Unlock()
				}()
				work.err = prepare()
			}()
		}
		gate.Unlock()
		var timeout <-chan time.Time
		if r.Method == "GET" && r.URL.Path == "/studio/list" && r.URL.Query().Get("wait") == "short" {
			t := time.NewTimer(time.Second)
			defer t.Stop()
			timeout = t.C
		}
		select {
		case <-work.done:
		case <-r.Context().Done():
			return
		case <-timeout:
			w.Header().Set("Retry-After", "3")
			textJSON(w, http.StatusAccepted, map[string]bool{"building": true})
			return
		}
		if work.err != nil {
			textJSON(w, 503, map[string]string{"error": "Studio could not verify the saved catalog"})
			return
		}
		routes.ServeHTTP(w, r)
	}))
}
