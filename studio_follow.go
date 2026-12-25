package main

import (
	"errors"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
	"time"
)

// Build outside the gate. An edit that finishes while the replacement is
// indexing is copied at handoff, not overwritten by an older draft.
type studioFeed struct {
	gate        sync.RWMutex
	current     *studioIndex
	dir, market string
	last        os.FileInfo
	status      mirrorStatus
	base        *catalogBase
	inbox       []catalogChange
}
type mirrorStatus struct {
	Integrated                       bool
	Enabled, Building, Held, Offline bool
	Checked, Applied                 time.Time
	NewGroups, RemovedGroups         int
	Revision                         uint64
	Changes                          int
	Baseline                         time.Time
}

func (f *studioFeed) serve(fn func(*studioIndex, http.ResponseWriter, *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f.gate.RLock()
		defer f.gate.RUnlock()
		fn(f.current, w, r)
	}
}
func (f *studioFeed) info(w http.ResponseWriter, r *http.Request) {
	f.gate.RLock()
	out := f.status
	f.gate.RUnlock()
	out.Enabled = f.dir != "" || out.Integrated
	if f.dir != "" {
		info, err := os.Stat(filepath.Join(f.dir, "checked"))
		if err == nil {
			out.Checked = info.ModTime()
		}
		out.Offline = time.Since(out.Checked) > 16*time.Minute
	}
	textJSON(w, 200, out)
}
func (f *studioFeed) replace(c *mirrorCatalog) error {
	var at time.Time
	for _, p := range c.Providers {
		if p.LastSuccess.After(at) {
			at = p.LastSuccess
		}
	}
	old := f.current
	if at.IsZero() || at.Before(old.at) || at.After(time.Now().Add(5*time.Minute)) {
		return errors.New("invalid or older catalog date")
	}
	for _, p := range old.providers {
		if next := c.Providers[p.ID]; next != nil && p.Enabled && next.Enabled && p.Count >= 20 && len(next.Streams)*2 <= p.Count {
			return errors.New("large provider reduction")
		}
	}
	return f.install(c.state(), at, f.market, false)
}

func (f *studioFeed) install(s *State, at time.Time, market string, integrated bool) error {
	old := f.current
	next := makeStudio(s, at, market)
	if !next.reconciles(s) {
		return errors.New("source identities do not reconcile")
	}
	total := 0
	byGroup := map[string]int{}
	for _, r := range next.rows {
		for _, src := range r.Sources {
			byGroup[src.Group]++
			total++
		}
	}
	if total == 0 && !integrated || total != next.raw || len(byGroup) != len(next.groups) {
		return errors.New("source totals do not reconcile")
	}
	added, removed := 0, 0
	for id, g := range next.groups {
		if byGroup[id] != g.Count {
			return errors.New("group totals do not reconcile")
		}
		if old.groups[id] == nil {
			added++
		}
	}
	for id := range old.groups {
		if next.groups[id] == nil {
			removed++
		}
	}
	if f.base == nil {
		f.base = inventory(old)
	}
	inbox := compareCatalog(f.base, inventory(next))
	f.gate.Lock()
	next.store = old.store
	next.draft = old.draft
	next.draft.Routes = maps.Clone(old.draft.Routes)
	next.draft.Revision++
	next.restoreChoices()
	if old.previous != nil {
		undo := *old.previous
		undo.Routes = maps.Clone(undo.Routes)
		temp := studioIndex{draft: undo, aliases: next.aliases}
		temp.restoreChoices()
		next.previous = &temp.draft
	}
	if err := next.saveDraft(next.draft); err != nil {
		f.gate.Unlock()
		return err
	}
	f.current = next
	f.inbox = inbox
	f.status = mirrorStatus{Integrated: integrated, Applied: time.Now(), Revision: s.Revision, NewGroups: added, RemovedGroups: removed}
	f.status.Changes = len(inbox)
	f.status.Baseline = f.base.at
	f.gate.Unlock()
	log.Printf("Studio inbox: netChanges=%d baseline=%s", len(inbox), f.base.at.UTC().Format(time.RFC3339))
	log.Printf("Studio mirror applied: revision=%d snapshot=%s providers=%d groups=%d listings=%d groupedRows=%d newGroups=%d removedGroups=%d", s.Revision, at.UTC().Format(time.RFC3339), len(next.providers), len(next.groups), total, len(next.rows), added, removed)
	next.lock.RLock()
	next.auditCollections()
	next.auditGames()
	next.lock.RUnlock()
	return nil
}
func (f *studioFeed) poll() {
	file, err := os.Stat(filepath.Join(f.dir, "catalog.gz"))
	if err != nil || f.last != nil && os.SameFile(f.last, file) && file.Size() == f.last.Size() && file.ModTime().Equal(f.last.ModTime()) {
		return
	}
	f.gate.Lock()
	f.status.Building = true
	f.gate.Unlock()
	c, err := readMirror(f.dir)
	if err == nil {
		err = f.replace(c)
	}
	f.gate.Lock()
	f.status.Building = false
	f.status.Held = err != nil
	f.last = file
	f.gate.Unlock()
	if err != nil {
		log.Printf("Mirror update held (%T); previous guide remains available", err)
	}
}
func (f *studioFeed) follow() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		before := f.last
		f.poll()
		if before != f.last {
			debug.FreeOSMemory()
		}
		<-ticker.C
	}
}
func (i *studioIndex) saveDraft(d studioDraft) error {
	payload, err := i.store.encrypt(d)
	if err == nil {
		_, err = i.store.db.Exec("INSERT OR REPLACE INTO studio_draft VALUES(1,?)", payload)
	}
	return err
}
