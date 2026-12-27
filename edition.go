package main

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"
)

// The projection is applied after profile, time and content checks, never for routing.
type guideEdition struct {
	ReviewOther   bool
	Concise       bool
	Curated       bool
	CompactLocals bool
	LocalHints    map[int]string
	Auto          map[string]string
	Account       string
	At            time.Time
	Labels        map[int]editionLabel
	Folders       map[string]*Category
}

func (s *State) extendEdition() {
	e := s.Edition
	if e != nil && e.CompactLocals {
		if next := compactEdition(s, e); !maps.Equal(next.Labels, e.Labels) {
			s.Edition = next
			s.EditionNumber++
			e = next
		}
	}
	if e == nil || len(e.Auto) == 0 {
		return
	}
	var next *guideEdition
	for _, c := range s.Channels {
		if _, exists := e.Labels[c.ID]; exists || len(c.Sources) == 0 || c.Event != nil || c.IdleSlot != nil || s.channelHidden(c) || slices.Contains(c.Categories, "adult") {
			continue
		}
		key := ""
		for _, src := range c.Sources {
			folder := e.Auto[src.Provider+"\x00"+src.Group]
			if folder == "" || e.Folders[folder] == nil || adultSource(src) || (key != "" && key != folder) {
				key = ""
				break
			}
			key = folder
		}
		if key == "" {
			continue
		}
		if next == nil {
			copy := *e
			next = &copy
			next.Labels = maps.Clone(e.Labels)
		}
		next.Labels[c.ID] = editionLabel{editionSignature(c), c.Name, key}
	}
	if next != nil {
		s.Edition = next
		s.EditionNumber++
	}
}

type editionLabel struct{ Signature, Name, Folder string }
type exportCheck struct {
	At               time.Time
	Version, Catalog uint64
}
type releaseAccount struct {
	User, Name string
	Checks     map[string]exportCheck
}
type releaseChange struct {
	ID            int
	Before, After string
}

func (a *App) exportRequested(w http.ResponseWriter, r *http.Request, s *State, user, kind string) {
	if r.Method != "GET" {
		return
	}
	version := s.EditionNumber
	if s.Edition != nil && s.Edition.Account != "" && s.Edition.Account != user {
		version = 0
	}
	w.Header().Set("X-ChanMesh-Edition", fmt.Sprint(version))
	d := &a.deviceActivity
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.exports == nil {
		d.exports = map[string]map[string]exportCheck{}
	}
	if d.exports[user] == nil {
		d.exports[user] = map[string]exportCheck{}
	}
	d.exports[user][kind] = exportCheck{time.Now(), version, s.Revision}
}
func editionSignature(c Channel) string {
	h := sha256.New()
	fmt.Fprintf(h, "%d|%q|%q", c.ID, c.Name, c.Categories)
	for _, s := range c.Sources {
		fmt.Fprintf(h, "|%q|%q|%q|%q", s.Provider, s.ID, s.Group, s.Name)
	}
	return fmt.Sprintf("%x", h.Sum(nil)[:16])
}
func (l lineup) label(c Channel) (editionLabel, bool) {
	if l.edition == nil {
		return editionLabel{}, false
	}
	v, ok := l.edition.Labels[c.ID]
	return v, ok && v.Signature == editionSignature(c)
}
func (l lineup) display(c Channel) string {
	if v, ok := l.label(c); ok {
		return v.Name
	}
	return c.Name
}
func (l lineup) outputCategory(c Channel) *Category {
	cat := l.category(c)
	if cat != nil && cat.Key != "adult" {
		if l.espn != nil && c.Event != nil && espnEvent(c) {
			return l.espn
		}
		if v, ok := l.label(c); ok {
			if folder := l.edition.Folders[v.Folder]; folder != nil {
				cat = folder
			}
		}
	}
	if cat != nil && l.shelves[cat.Key] != nil {
		return l.shelves[cat.Key]
	}
	return cat
}
func (l lineup) outputCategories() []*Category {
	if l.ordered != nil {
		return l.ordered
	}
	out := sortedCategories(l.state)
	if l.edition == nil {
		return out
	}
	var extra []*Category
	for _, cat := range l.edition.Folders {
		extra = append(extra, cat)
	}
	sort.Slice(extra, func(i, j int) bool {
		if l.edition.CompactLocals {
			a, b := strings.HasPrefix(extra[i].Name, "LOCALS | "), strings.HasPrefix(extra[j].Name, "LOCALS | ")
			if a != b {
				return a
			}
		}
		return extra[i].Name < extra[j].Name
	})
	return append(extra, out...)
}
func (i *studioIndex) projection(s *State, user string) *guideEdition {
	e := &guideEdition{Account: user, At: time.Now(), Labels: map[int]editionLabel{}, Folders: map[string]*Category{}}
	type key struct{ Provider, ID, Group, Name string }
	rows := map[key]*studioChannel{}
	for _, row := range i.rows {
		for _, src := range row.Sources {
			g := i.groups[src.Group]
			if g == nil {
				continue
			}
			k := key{g.Provider, src.sourceID, g.Name, src.Name}
			if _, ok := rows[k]; ok {
				rows[k] = nil
			} else {
				rows[k] = row
			}
		}
	}
	used := map[int]bool{}
	for _, cat := range s.Categories {
		used[cat.Number] = true
	}
	for _, c := range s.Channels {
		if c.Event != nil || c.IdleSlot != nil || s.channelHidden(c) || slices.Contains(c.Categories, "adult") {
			continue
		}
		var row *studioChannel
		for _, src := range c.Sources {
			found := rows[key{src.Provider, src.ID, src.Group, src.Name}]
			if found == nil || (row != nil && row != found) {
				row = nil
				break
			}
			row = found
		}
		if row == nil || row.conflict || row.HoldReason != "" || len(row.Sources) != len(c.Sources) {
			continue
		}
		cat, why := i.placement(row)
		if !studioOn(cat) && cat != "Other markets" {
			continue
		}
		folder := row.Path
		if strings.HasPrefix(why, "Your ") || folder == "" {
			folder = cat
		}
		if strings.ContainsAny(folder+row.Name, "\r\n\x00") || folder == "Hidden" || folder == "Review" || strings.TrimSpace(row.Name) == "" {
			continue
		}
		k := "edition:" + folder
		if e.Folders[k] == nil {
			digest := sha256.Sum256([]byte(k))
			number := 1000000000 + int(digest[0])<<16 + int(digest[1])<<8 + int(digest[2])
			for used[number] {
				number++
			}
			used[number] = true
			e.Folders[k] = &Category{Key: k, Name: folder, Number: number}
		}
		e.Labels[c.ID] = editionLabel{editionSignature(c), row.Name, k}
	}
	return e
}
func (a *App) editionStatus(w http.ResponseWriter, r *http.Request) {
	s, _ := a.store.snapshot()
	d := &a.deviceActivity
	d.mu.Lock()
	defer d.mu.Unlock()
	result := map[string]any{}
	for u := range s.Devices {
		version := s.EditionNumber
		if s.Edition != nil && s.Edition.Account != "" && s.Edition.Account != u {
			version = 0
		}
		result[u] = map[string]any{"Version": version, "Checks": d.exports[u], "Watching": len(d.requests[u]) > 0}
	}
	textJSON(w, 200, result)
}

func (a *App) release(i *studioIndex, w http.ResponseWriter, r *http.Request) {
	i.lock.RLock()
	defer i.lock.RUnlock()
	s, _ := a.store.snapshot()
	user := r.URL.Query().Get("account")
	mode := r.URL.Query().Get("locals")
	reviewOther := mode == "other"
	if reviewOther {
		if s.Edition == nil || !s.Edition.Concise || s.Edition.Account != user {
			http.Error(w, "Choose the active compact guide first.", 409)
			return
		}
		mode = "concise"
	}
	if (mode == "only" || mode == "curate" || mode == "concise") && (s.Edition == nil || s.Edition.Account != user) {
		http.Error(w, "Choose the current edition's account first.", 409)
		return
	}
	project := func() *guideEdition {
		if mode == "curate" || mode == "concise" {
			base := *s.Edition
			base.ReviewOther = base.ReviewOther || reviewOther
			base.Curated = true
			base.Concise = mode == "concise"
			return compactEdition(s, &base)
		}
		if mode == "only" {
			return compactEdition(s, s.Edition)
		}
		e := i.projection(s, user)
		if mode == "compact" {
			return compactEdition(s, e)
		}
		return e
	}
	if user != "" {
		if _, ok := s.Devices[user]; !ok {
			http.Error(w, "Unknown account", 400)
			return
		}
	}
	if r.Method == "POST" {
		var req struct {
			Auto     bool
			Revision uint64
			Draft    int
			Action   string
		}
		if decode(w, r, &req) != nil || req.Revision != s.Revision || req.Draft != i.draft.Revision {
			http.Error(w, "Catalog or draft changed. Review again.", 409)
			return
		}
		var next *guideEdition
		switch req.Action {
		case "publish":
			if !i.reconciles(s) {
				http.Error(w, "Catalog changed. Refresh Studio.", 409)
				return
			}
			next = project()
			if mode == "curate" || mode == "concise" {
				prev := deviceLineup(s, user, time.Now())
				prev.setEdition(prev.edition)
				post := prev
				post.setEdition(next)
				if !maps.Equal(prev.exportIDs(), post.exportIDs()) {
					http.Error(w, "Channel inventory changed. Nothing published.", 409)
					return
				}
			}
			next.At = time.Now()
			if req.Auto && mode != "only" && mode != "curate" && mode != "concise" {
				next.Auto = map[string]string{}
				for id, g := range i.groups {
					if name := i.draft.Routes[id]; name != "" && studioOn(name) && next.Folders["edition:"+name] != nil {
						next.Auto[g.Provider+"\x00"+g.Name] = "edition:" + name
					}
				}
			}
			if len(next.Labels) == 0 {
				http.Error(w, "No exact matches to publish", 409)
				return
			}
		case "rollback":
			if !s.CanRevert {
				http.Error(w, "No rollback available", 409)
				return
			}
			next = s.PreviousEdition
		default:
			http.Error(w, "Invalid action", 400)
			return
		}
		err := a.store.update(func(n *State) error {
			if n.Revision != req.Revision {
				return fmt.Errorf("stale")
			}
			n.PreviousEdition, n.Edition = n.Edition, next
			n.EditionNumber++
			n.CanRevert = true
			return nil
		})
		if err != nil {
			http.Error(w, "Could not save. Review again.", 409)
			return
		}
		textJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	accounts := []releaseAccount{}
	d := &a.deviceActivity
	d.mu.Lock()
	for u := range s.Devices {
		checks := map[string]exportCheck{}
		for k, v := range d.exports[u] {
			checks[k] = v
		}
		accounts = append(accounts, releaseAccount{u, s.DeviceNames[u], checks})
	}
	d.mu.Unlock()
	sort.Slice(accounts, func(i, j int) bool { return accounts[i].User < accounts[j].User })
	next := project()
	before := deviceLineup(s, user, time.Now())
	before.setEdition(before.edition)
	after := before
	after.setEdition(next)
	a.attachHistory(&after)
	changes := []releaseChange{}
	for _, c := range s.Channels {
		old := before.outputCategory(c)
		if old == nil || old.Key == "adult" {
			continue
		}
		newCat := after.outputCategory(c)
		oldText := categoryName(old) + " / " + before.display(c)
		newText := categoryName(newCat) + " / " + after.display(c)
		if oldText != newText {
			changes = append(changes, releaseChange{c.ID, oldText, newText})
		}
	}
	scope := "Original lineup"
	if s.Edition != nil {
		scope = "All accounts"
		if s.Edition.Account != "" {
			scope = s.Edition.Account
		}
	}
	counts := map[string]int{}
	prior := map[string]int{}
	identityOK := true
	totalBefore, totalAfter := 0, 0
	var sequence []string
	weighted, visible := 0, 0
	espnCounts := map[string]int{}
	if next.CompactLocals {
		collect := func(l lineup, folders map[string]int, total *int) map[int]int {
			ids := map[int]int{}
			grouped := l.groupedChannels()
			for _, cat := range l.outputCategories() {
				rows := grouped[cat.Key]
				if len(rows) > 0 {
					*total++
					if total == &totalAfter && cat.Key != "adult" {
						sequence = append(sequence, categoryName(cat))
					}
				}
				if len(rows) > 0 && (localCategory(cat.Key) || strings.HasPrefix(cat.Name, "LOCALS | ")) {
					folders[cat.Name] += len(rows)
				}
				for _, c := range rows {
					if total == &totalAfter {
						if l.espn != nil && cat.Key == l.espn.Key {
							espnCounts[l.espnKind(c)]++
						}
						visible++
						if cat.Key != "adult" && historyShelf(categoryName(cat)) && l.historyAdjustment(c) != 0 {
							weighted++
						}
					}
					ids[c.ID]++
				}
			}
			return ids
		}
		identityOK = maps.Equal(collect(before, prior, &totalBefore), collect(after, counts, &totalAfter))
	}
	textJSON(w, 200, map[string]any{"ESPN": espnCounts, "Concise": s.Edition != nil && s.Edition.Concise, "Weighted": weighted, "Visible": visible, "FolderOrder": sequence, "TotalBefore": totalBefore, "TotalAfter": totalAfter, "SameChannelIDs": identityOK, "PriorFolders": len(prior), "Accounts": accounts, "Version": s.EditionNumber, "Revision": s.Revision, "Draft": i.draft.Revision, "CanRevert": s.CanRevert, "Scope": scope, "Changes": changes, "Matched": len(next.Labels), "Preview": a.preview, "LocalCounts": counts, "CanCompact": s.Edition != nil && s.Edition.Account == user, "Compact": s.Edition != nil && s.Edition.CompactLocals})
}
