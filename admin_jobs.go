package main

import (
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
)

const adminJobDelay = 150 * time.Millisecond

type adminJob struct {
	Done, Missing bool
	Error         string
}

type adminChange struct {
	id      string
	apply   func(*State) error
	rebuild bool
	run     func() error
}

type adminJobs struct {
	mu      sync.Mutex
	active  bool
	pending []adminChange
	results map[string]adminJob
	order   []string
}

func (a *App) enqueueAdminChange(w http.ResponseWriter, change adminChange) {
	j := &a.adminJobs
	j.mu.Lock()
	if len(j.pending) >= 128 {
		j.mu.Unlock()
		textJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Too many queued changes. Try again shortly."})
		return
	}
	change.id = randomID(12)
	j.pending = append(j.pending, change)
	if j.results == nil {
		j.results = map[string]adminJob{}
	}
	j.results[change.id] = adminJob{}
	if !j.active {
		j.active = true
		time.AfterFunc(adminJobDelay, a.applyAdminChanges)
	}
	j.mu.Unlock()
	textJSON(w, http.StatusAccepted, map[string]string{"job": change.id})
}

func (a *App) adminJobStatus(w http.ResponseWriter, r *http.Request) {
	j := &a.adminJobs
	j.mu.Lock()
	result, ok := j.results[strings.TrimPrefix(r.URL.Path, "/api/jobs/")]
	j.mu.Unlock()
	if !ok {
		textJSON(w, http.StatusNotFound, map[string]string{"error": "Change status no longer available. Reload to check the result."})
		return
	}
	textJSON(w, http.StatusOK, result)
}

func (a *App) applyAdminChanges() {
	j := &a.adminJobs
	j.mu.Lock()
	batch := j.pending
	j.pending = nil
	j.mu.Unlock()
	finish := func(changes []adminChange, results []error) {
		j.mu.Lock()
		defer j.mu.Unlock()
		for i, change := range changes {
			result := adminJob{Done: true}
			if err := results[i]; errors.Is(err, errReviewNotFound) {
				result.Missing = true
			} else if err != nil {
				result.Error = err.Error()
			}
			j.results[change.id] = result
			j.order = append(j.order, change.id)
		}
		for len(j.order) > 512 {
			delete(j.results, j.order[0])
			j.order = j.order[1:]
		}
	}
	for len(batch) > 0 {
		if batch[0].run != nil {
			finish(batch[:1], []error{batch[0].run()})
			batch = batch[1:]
			continue
		}
		n := 0
		for n < len(batch) && batch[n].run == nil {
			n++
		}
		results := make([]error, n)
		skipped := errors.New("no changes applied")
		err := a.store.update(func(s *State) error {
			changed, rebuildCatalog := false, false
			for i, change := range batch[:n] {
				results[i] = change.apply(s)
				if results[i] == nil {
					changed = true
					rebuildCatalog = rebuildCatalog || change.rebuild
				}
			}
			if !changed {
				return skipped
			}
			s.record("Settings", "Lineup edits applied", "", false)
			if rebuildCatalog {
				rebuild(s, time.Now())
			}
			return nil
		})
		if err != nil && err != skipped {
			for i := range results {
				if results[i] == nil {
					results[i] = err
				}
			}
		}
		finish(batch[:n], results)
		batch = batch[n:]
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(j.pending) == 0 {
		j.active = false
	} else {
		time.AfterFunc(adminJobDelay, a.applyAdminChanges)
	}
}
