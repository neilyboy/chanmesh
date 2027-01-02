package main

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"net/http"
	"os"
	"regexp"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Studio deliberately starts upstream of rebuild(), using only the providers'
// original listings, XMLTV and the admin sign-in of this isolated snapshot.
var studioShelves = []string{"Local TV", "News", "Sports", "Entertainment", "Movies", "Kids", "Discovery", "Lifestyle", "Music"}
var studioOff = []string{"Review", "Filtered", "Other markets", "International", "Events", "24/7", "Hidden"}
var studioGenres = []struct {
	name    string
	pattern *regexp.Regexp
}{
	{"News", regexp.MustCompile(`\b(fox news|fox business|newsmax|newsnation|cnn|cnbc|msnbc|ms now|bbc news|news|weather|c span|cspan|bloomberg|accuweather|cheddar)\b`)},
	{"Kids", regexp.MustCompile(`\b(kids|children|cartoons?|disney (xd|channel|jr|junior)|nick|nickelodeon|nicktoons|boomerang|baby tv|pbs kids|teen nick|teennick)\b`)},
	{"Sports", regexp.MustCompile(`\b(espn[0-9u]*|sports?[0-9]*|fs1|fs2|fox sports|nbcsn|mlb|nba|nfl|nhl|golf|tennis|soccer|fanduel|big ten|btn|sec network|acc network|marquee|motortrend|racing|outdoor channel|bein|motorsport|baseball|football|basketball|hockey|redzone|dazn)\b`)},
	{"Movies", regexp.MustCompile(`\b(hbo|max|starz|cinemax|showtime|sho|the movie channel|tcm|fxm|movie[s]?|films?|cinema|encore|mgm|turner classic movies|hallmark mystery|paramount plus)\b`)},
	{"Discovery", regexp.MustCompile(`\b(discovery|history|smithsonian|science|documentary|documentaries|animal planet|nat geo|national geographic|nature|wildlife|investigation discovery|true crime|crime investigation)\b`)},
	{"Lifestyle", regexp.MustCompile(`\b(lifestyle|hgtv|magnolia|food|cooking|travel|tlc|home garden|diy network|bravo|own|reality|fashion)\b`)},
	{"Music", regexp.MustCompile(`\b(mtv|music|vh1|vevo|cmt|radio|siriusxm|stingray)\b`)},
	{"Entertainment", regexp.MustCompile(`\b(entertainment|variety|tbs|tnt|trutv|tru tv|amc|a e|a and e|fx|fxx|paramount|usa network|syfy|comedy central|hallmark|lifetime|freeform|ifc|sundance|bet|game show|gsn|tv land|ion|metv|me tv|bounce|reelz|oxygen|comedy|drama|general entertainment)\b`)},
}
var studioLocal = regexp.MustCompile(`\b(locals?|affiliates?|abc|cbs|nbc|fox|pbs|cw|my network tv)\b`)
var studioSlot = regexp.MustCompile(`\b(nfl|mlb|nba|ncaaf|ncaab|nhl|espn plus|ppv|event|match|game|feed|court|flo sports|dazn|uefa|ufc)\s*\d{1,4}\b`)

func studioCategory(s Source, market string) (string, string) {
	name, group := normal(fold(s.Name)), normal(fold(s.Group))
	if restrictedStudio(s) {
		return "Hidden", "Restricted group"
	}
	if adultSwim.MatchString(s.Name) {
		return "Entertainment", "Channel name"
	}
	if alwaysOn(s) {
		return "24/7", "Continuous programming"
	}
	if isEvent(s) || emptyEvent.MatchString(s.Name) || studioSlot.MatchString(name) {
		return "Events", "Event or numbered feed"
	}
	call := studioCall(s.Name)
	if market != "" && sourceInMarket(s, call, market) {
		return "Local TV", "Home market"
	}
	if r := region(s); r != "" && r != "us" || labelLanguage(s.Group) == "drop" || explicitLanguage(s.Language) == "drop" || nonLatin(s.Name) {
		return "International", "Region or language"
	}
	if x := networkAliases[normalizedName(s.Name)]; x != "" {
		name = x
	}
	if cat := moreNetworks[name]; cat != "" {
		return cat, "Channel name"
	}
	for _, g := range studioGenres {
		if g.pattern.MatchString(name) {
			return g.name, "Channel name"
		}
	}
	if call != "" || studioLocal.MatchString(name+" "+group) {
		return "Other markets", "Out-of-market or unconfirmed affiliate"
	}
	for _, g := range studioGenres {
		if g.pattern.MatchString(group) {
			return g.name, "Provider group"
		}
	}
	return "Review", "No strong category match"
}

type studioProvider struct {
	ID, Name string
	Count    int
	Enabled  bool
	At       time.Time
}
type studioGroup struct {
	service            string
	ID, Provider, Name string
	Count              int
	Examples           []string
	search             string
}
type studioSource struct {
	Guide                                  *sourceSchedule `json:",omitempty"`
	Group, Name, Suggestion, Why, Evidence string
	sourceID                               string
}
type studioChannel struct {
	StationNote         string `json:",omitempty"`
	station             *stationBundle
	Finding             *guideFinding `json:",omitempty"`
	GuideStatus         string        `json:",omitempty"`
	Sports              []string      `json:",omitempty"`
	schedule            string
	radio               string
	audio               bool
	packs               []string
	service             string
	Held                int
	HoldReason          string
	conflict            bool
	Family              string
	Path                string
	suggested, reason   string
	Review              string
	Related             int
	flags               int
	ID, Name, Now, Next string
	Sources             []studioSource
	search              string
}
type studioDraft struct {
	Focus    int
	Manual   bool
	Revision int
	Routes   map[string]string
	Custom   []string
}
type studioIndex struct {
	stationBundles map[string]*stationBundle
	guideHealth    []guideHealth
	games          []*studioGame
	directory      []*studioChannel
	aliases        map[string]string
	lock           sync.RWMutex
	store          *Store
	providers      []studioProvider
	groups         map[string]*studioGroup
	keys           map[string]bool
	ordered        []*studioGroup
	rows           []*studioChannel
	raw            int
	draft          studioDraft
	previous       *studioDraft
	at             time.Time
}

func studioID(prefix, key string) string {
	return fmt.Sprintf("%s%x", prefix, sha256.Sum256([]byte(key)))[:21]
}

func makeStudio(s *State, at time.Time, market string) *studioIndex {
	home := map[string]string{}
	for call, st := range stations {
		if st.Name != market || st.Network == "" {
			continue
		}
		net := strings.ToUpper(st.Network)
		if _, ok := home[net]; ok {
			home[net] = ""
		} else {
			home[net] = call
		}
	}
	idx := &studioIndex{groups: map[string]*studioGroup{}, keys: map[string]bool{}, at: at, draft: studioDraft{Routes: map[string]string{}}}
	for _, p := range s.Providers {
		idx.providers = append(idx.providers, studioProvider{p.ID, p.Name, len(p.Streams), p.Enabled, p.LastSuccess})
	}
	sort.Slice(idx.providers, func(i, j int) bool {
		a, b := idx.providers[i], idx.providers[j]
		if a.Name == b.Name {
			return a.ID < b.ID
		}
		return a.Name < b.Name
	})
	idx.aliases = map[string]string{}
	matched := map[string][]*studioPool{}
	board := gameBuilder{}
	for _, pr := range idx.providers {
		p := s.Providers[pr.ID]
		if p.Enabled {
			idx.guideHealth = append(idx.guideHealth, inspectGuide(p, at))
		}
		cache := map[string]*studioGroup{}
		for _, src := range p.Streams {
			idx.raw++
			g := cache[src.Group]
			if g == nil {
				id := studioID("g", pr.ID+"\x00"+src.Group)
				g = &studioGroup{ID: id, Name: src.Group, Provider: pr.ID, search: strings.ToLower(src.Group + " " + pr.Name)}
				cache[src.Group] = g
				g.service = serviceFor(src.Group)
				idx.groups[id] = g
				idx.ordered = append(idx.ordered, g)
				idx.keys[id] = true
			}
			g.Count++
			if len(g.Examples) < 4 {
				g.Examples = append(g.Examples, src.Name)
			}
			cat, why := studioCategory(src, market)
			if !pr.Enabled {
				cat, why = "Hidden", "Disabled provider"
			}
			name := normalizedName(src.Name)
			guide := p.Guide[strings.ToLower(strings.TrimSpace(src.TVG))]
			if strings.TrimSpace(src.TVG) == "" {
				guide = nil
			}
			tvg := normalizedTVG(src.TVG)
			key := name + "|" + region(src) + "|" + strings.ToLower(shift.FindString(src.Name))
			if len(name) < 3 || slices.Contains(studioOff, cat) && cat != "Review" || slotPrefix.MatchString(name) || slotPatternStudio(name) {
				key = pr.ID + "|" + src.ID
			}
			oldKey := key
			flags := sourceFlags(src, guide, cat)
			key, label, isLocal := studioIdentity(src, cat, market, home, flags)
			signal := studioSignal{guide: guide, tvg: tvg, rawID: strings.ToLower(strings.TrimSpace(src.TVG)), numbered: strings.HasPrefix(key, "radio-number|")}
			signal.variant = flags&6 != 0
			if cat == "24/7" {
				signal.tvg = ""
			}
			ref, evidence := pickPool(matched[key], signal, isLocal, at)
			if ref == nil {
				display := strings.Trim(streamName(fold(src.Name)), " |:-")
				if display == "" {
					display = src.Name
				}
				if label != "" {
					display = label
				}
				row := &studioChannel{ID: studioID("c", oldKey+"\x00"+pr.ID+"\x00"+src.ID), Name: display, search: strings.ToLower(display)}
				idx.rows = append(idx.rows, row)
				idx.keys[row.ID] = true
				ref = &studioPool{row: row}
				if key != "" {
					if evidence != "Single source" {
						row.Review = evidence
					}
					matched[key] = append(matched[key], ref)
				}
			} else if len(ref.row.Sources) == 1 {
				ref.row.Sources[0].Evidence = "Reference listing"
			}
			row := ref.row
			if key != "" {
				ref.signals = append(ref.signals, signal)
			}
			if len(row.Sources) == 0 {
				row.flags = flags
			} else {
				row.flags &= flags
			}
			if key != "" {
				idx.aliases[studioID("c", oldKey+"\x00"+pr.ID+"\x00"+src.ID)] = row.ID
			}
			row.Sources = append(row.Sources, studioSource{Group: g.ID, Name: src.Name, Suggestion: cat, Why: why, Evidence: evidence, sourceID: src.ID})
			if cat != "Hidden" {
				board.collect(row, g, src, guide, at)
			}
			if row.Now == "" {
				for _, show := range guide {
					if show.Start.After(at) {
						row.Next = cleanShow(show.Title)
						break
					}
					if show.Stop.After(at) {
						row.Now = cleanShow(show.Title)
					}
				}
			}
			row.search += " " + strings.ToLower(src.Name+" "+src.Group)
		}
	}
	for identity, pools := range matched {
		if len(pools) < 2 {
			continue
		}
		mismatch := ""
		for _, pool := range pools {
			if strings.HasPrefix(pool.row.Review, "Schedule mismatch") {
				mismatch = pool.row.Review
				break
			}
		}
		for _, pool := range pools {
			pool.row.Family = studioID("f", identity)
			pool.row.conflict = mismatch != ""
			pool.row.Related = len(pools) - 1
			if pool.row.Review == "" {
				pool.row.Review = "Same identity · kept separate for review"
				if mismatch != "" {
					pool.row.Review = "Schedule conflict in this group"
				}
			}
		}
		idx.consensus(identity, pools, at)
	}
	idx.validateGuides(matched, at)
	for _, row := range idx.rows {
		idx.describe(row)
	}
	sort.SliceStable(idx.rows, func(i, j int) bool { return strings.ToLower(idx.rows[i].Name) < strings.ToLower(idx.rows[j].Name) })
	idx.directory = slices.Clone(idx.rows)
	ranks := map[string]int{}
	for _, r := range idx.rows {
		if _, ok := ranks[r.Path]; !ok {
			root, _, _ := strings.Cut(r.Path, " | ")
			ranks[r.Path] = slices.Index(directoryOrder, root)
		}
	}
	sort.SliceStable(idx.directory, func(a, b int) bool {
		x, y := idx.directory[a].Path, idx.directory[b].Path
		if ranks[x] != ranks[y] {
			return ranks[x] < ranks[y]
		}
		return x < y
	})
	sort.SliceStable(idx.ordered, func(i, j int) bool { return idx.ordered[i].search < idx.ordered[j].search })
	idx.finishFocus()
	for _, r := range idx.rows {
		idx.indexCollections(r)
	}
	idx.checkAlternates()
	idx.bundleStations(matched, at)
	idx.games = board.finish()
	return idx
}

func slotPatternStudio(name string) bool {
	return slotPrefix.MatchString(name) || slotPrefix.MatchString(strings.TrimRight(name, " 0123456789"))
}

func (i *studioIndex) placement(c *studioChannel) (string, string) {
	cat, why := i.basePlacement(c)
	return i.filtered(c, cat, why, i.draft.Focus)
}
func (i *studioIndex) basePlacement(c *studioChannel) (string, string) {
	if c.reason == "Restricted group" || c.reason == "Disabled provider" {
		return "Hidden", c.reason
	}
	if v := i.channelRoute(c); v != "" {
		return v, "Your channel choice"
	}
	cat, why := "Review", "No strong category match"
	group := ""
	for _, src := range c.Sources {
		if v := i.draft.Routes[src.Group]; v != "" {
			if group != "" && group != v {
				return "Review", "Different group choices"
			}
			group = v
		}
		if cat == "Review" || src.Why == "Channel name" {
			cat, why = src.Suggestion, src.Why
		}
	}
	if group != "" {
		return group, "Your group choice"
	}
	if c.HoldReason != "" {
		return "Review", c.HoldReason
	}
	if c.suggested != "" {
		cat, why = c.suggested, c.reason
	}
	if i.draft.Manual && !slices.Contains(studioOff, cat) {
		return "Review", "Awaiting your choice · suggested " + cat
	}
	return cat, why
}

func studioOn(section string) bool { return !slices.Contains(studioOff, section) }
func (i *studioIndex) list(w http.ResponseWriter, r *http.Request) {
	i.lock.RLock()
	defer i.lock.RUnlock()
	params := r.URL.Query()
	q := strings.ToLower(strings.TrimSpace(params.Get("q")))
	cat, pid, gid := params.Get("category"), params.Get("provider"), params.Get("group")
	pages := params.Get("view")
	pack := params.Get("pack")
	service := params.Get("service")
	sport := params.Get("sport")
	sports := map[string]int{}
	collectionView := pages == "guide" && pack != ""
	everydaySport := pages == "guide" && pack == "" && cat == "Sports"
	sportView := everydaySport || collectionView && (pack == sportsHub || pack == extraSports)
	kind, evidence := params.Get("feedType"), params.Get("evidence")
	sizes, services, originals := map[string]int{}, map[string]int{}, map[string]int{}
	full := 0
	indexed := 0
	coverage := params.Get("coverage")
	path := params.Get("path")
	family := params.Get("family")
	issue := params.Get("issue")
	directory := pages == "directory"
	paths := map[string]int{}
	checked, merged, unresolved := 0, 0, 0
	guideCounts := map[string]int{}
	holdFilter := params.Get("hold")
	counts := map[string]int{}
	mask := i.draft.Focus
	if v, err := strconv.Atoi(params.Get("preview")); err == nil && v >= 0 && v < 1<<17 {
		mask = v
	}
	before := map[string]int{}
	impact := make([]int, len(focusLabels))
	baseTotal := 0
	type listing struct {
		*studioChannel
		Category, Why       string
		Collection, Service string
	}
	type groupRow struct {
		*studioGroup
		Route string
	}
	groups := []groupRow{}
	visible := []listing{}
	extraRows := []listing{}
	total := 0
	rows := i.rows
	if directory {
		rows = i.directory
	}
	for _, row := range rows {
		if row.station != nil && (pages == "guide" || pages == "outside") {
			if combined, ok := i.stationDisplay(row.station); ok {
				if row != row.station.parts[0] {
					continue
				}
				row = combined
			}
		}
		indexed += len(row.Sources)
		section, why := i.basePlacement(row)
		if !slices.Contains(studioOff, section) {
			before[section]++
			baseTotal++
			if i.channelRoute(row) == "" {
				for k := range impact {
					if row.flags&(1<<k) != 0 && (section != "Local TV" || k < 5) {
						impact[k]++
					}
				}
			}
		}
		section, why = i.filtered(row, section, why, mask)
		counts[section]++
		on := !slices.Contains(studioOff, section)
		if on {
			total++
		}
		included := i.included(row, section)
		common := on
		if included {
			for _, name := range row.packs {
				sizes[name]++
				if name != privateTV {
					common = true
				}
			}
		}
		if common {
			full++
		} else if section != "Hidden" {
			sizes[outsideFull]++
		}
		tag := ""
		brand := row.service
		if pack == audioStations || pack == "full" && row.radio != "" && brand == "" {
			brand = row.radio
		}
		if collectionView || everydaySport {
			if everydaySport {
				if section != cat {
					continue
				}
			} else if pack == outsideFull {
				if common || section == "Hidden" {
					continue
				}
				tag = outsideFull
				brand = gapReason(row, section)
			} else if pack == "full" {
				if !common {
					continue
				}
				if !on && included {
					tag = row.packs[0]
				}
			} else {
				if !included || !slices.Contains(row.packs, pack) {
					continue
				}
				tag = pack
			}
			if pack != "full" && pid != "" && !slices.ContainsFunc(row.Sources, func(s studioSource) bool { return i.groups[s.Group].Provider == pid }) {
				continue
			}
			if pack == audioStations && coverage == "audio" && !row.audio {
				continue
			}
			if strings.HasPrefix(coverage, "schedule:") && row.schedule != strings.TrimPrefix(coverage, "schedule:") {
				continue
			}
			if sportView {
				if !i.sportMatch(row, kind, evidence) {
					continue
				}
				if coverage == "no-empty" && row.schedule == "placeholder" {
					continue
				}
				if coverage == "events" && !slices.Contains(row.packs, specials) {
					continue
				}
				if coverage == "non-events" && slices.Contains(row.packs, specials) {
					continue
				}
				for _, label := range row.Sports {
					sports[label]++
				}
				if sport != "" && !slices.Contains(row.Sports, sport) {
					continue
				}
			}
			if brand != "" {
				services[brand]++
			}
			if service != "" && brand != service {
				continue
			}
			if pack != "full" {
				for j, s := range row.Sources {
					if pid != "" && i.groups[s.Group].Provider != pid {
						continue
					}
					seen := false
					for _, prev := range row.Sources[:j] {
						if prev.Group == s.Group {
							seen = true
							break
						}
					}
					if !seen {
						originals[s.Group]++
					}
				}
			}
		}
		if directory {
			if section == "Hidden" || params.Get("scope") == "guide" && !on {
				continue
			}
			checked++
			if row.Finding != nil {
				guideCounts["reason:"+row.Finding.Kind]++
			}
			if row.GuideStatus != "" {
				guideCounts[row.GuideStatus]++
			}
			if row.Related > 0 {
				unresolved++
			}
			if len(row.Sources) > 1 {
				merged++
			}
			if strings.HasPrefix(coverage, "guide:") && row.GuideStatus != strings.TrimPrefix(coverage, "guide:") {
				continue
			}
			if coverage == "guide:held" && holdFilter != "" && (row.Finding == nil || row.Finding.Kind != holdFilter) {
				continue
			}
			if coverage == "review" && row.Related == 0 || coverage == "backups" && len(row.Sources) < 2 || coverage == "single" && len(row.Sources) > 1 {
				continue
			}
			if coverage == "review" && family == "" && (issue == "conflict" && !row.conflict || issue == "uncertain" && row.conflict) {
				continue
			}
			if coverage == "review" && family == "" && issue == "held" && row.Held == 0 && row.HoldReason == "" {
				continue
			}
			paths[row.Path]++
			if family != "" && family != row.Family {
				continue
			}
			if path != "" && row.Path != path && !strings.HasPrefix(row.Path, path+" | ") {
				continue
			}
		}
		if pages == "groups" || cat != "" && section != cat || pages == "guide" && !collectionView && !on || pages == "outside" && on {
			continue
		}
		if coverage == "review" && row.Related == 0 || coverage == "epg" && row.Now == "" || coverage == "missing" && row.Now != "" || coverage == "backups" && len(row.Sources) < 2 || coverage == "single" && len(row.Sources) > 1 {
			continue
		}
		if q != "" && !strings.Contains(row.search, q) && !strings.Contains(strings.ToLower(row.Now+" "+row.Next), q) {
			continue
		}
		if pid != "" || gid != "" {
			match := false
			for _, s := range row.Sources {
				if (gid == "" || s.Group == gid) && (pid == "" || i.groups[s.Group].Provider == pid) {
					match = true
					break
				}
			}
			if !match {
				continue
			}
		}
		entry := listing{row, section, why, tag, brand}
		if collectionView && pack == "full" && !on {
			extraRows = append(extraRows, entry)
		} else {
			visible = append(visible, entry)
		}
	}
	if len(extraRows) != 0 {
		visible = append(visible, extraRows...)
	}
	if pages == "groups" {
		for _, g := range i.ordered {
			if (pid == "" || pid == g.Provider) && strings.Contains(g.search, q) {
				groups = append(groups, groupRow{g, i.draft.Routes[g.ID]})
			}
		}
	}
	found := len(visible) + len(groups)

	a, b := page(r, found)
	names := map[string]*studioGroup{}
	for id := range originals {
		names[id] = i.groups[id]
	}
	if pages == "groups" {
		groups = groups[a:b]
	} else {
		visible = visible[a:b]
		for _, c := range visible {
			for _, src := range c.Sources {
				names[src.Group] = i.groups[src.Group]
			}
		}
	}
	textJSON(w, 200, map[string]any{"guideCounts": guideCounts, "sports": sports, "indexed": indexed, "full": full, "collections": sizes, "collectionOrder": collectionOrder, "services": services, "originals": originals, "paths": paths, "order": directoryOrder, "checked": checked, "merged": merged, "unresolved": unresolved, "focus": i.draft.Focus, "preview": mask, "before": before, "base": baseTotal, "impact": impact, "filters": focusLabels, "manual": i.draft.Manual, "rows": visible, "groups": groups, "names": names, "providers": i.providers, "found": found, "raw": i.raw, "stations": len(i.rows), "on": total, "groupCount": len(i.groups), "counts": counts, "shelves": append(slices.Clone(studioShelves), i.draft.Custom...), "outside": studioOff, "at": i.at, "revision": i.draft.Revision, "undo": i.previous != nil, "changes": len(i.draft.Routes)})
}

func (i *studioIndex) edit(w http.ResponseWriter, r *http.Request) {
	var f struct {
		IDs        []string
		To, Action string
		Revision   int
	}
	if err := decode(w, r, &f); err != nil {
		http.Error(w, "Invalid change", 400)
		return
	}
	i.lock.Lock()
	defer i.lock.Unlock()
	if f.Revision != i.draft.Revision {
		http.Error(w, "Draft changed. Refresh before editing.", 409)
		return
	}
	prev := i.draft
	next := studioDraft{prev.Focus, prev.Manual, prev.Revision + 1, maps.Clone(prev.Routes), slices.Clone(prev.Custom)}
	v := strings.TrimSpace(f.To)
	switch f.Action {
	case "focus":
		mask, err := strconv.Atoi(v)
		if err != nil || mask < 0 || mask >= 1<<17 {
			http.Error(w, "Invalid filters", 400)
			return
		}
		next.Focus = mask
	case "mode":
		next.Manual = !prev.Manual
	case "undo":
		if i.previous == nil {
			http.Error(w, "Nothing to undo", 400)
			return
		}
		next = *i.previous
		next.Revision = prev.Revision + 1
	case "clear":
		next.Focus = 0
		next.Manual = false
		next.Routes = map[string]string{}
		next.Custom = nil
	case "route":
		if len(f.IDs) == 0 || len(v) > 64 || len(f.IDs) > 10000 {
			http.Error(w, "Select listings and use a shorter name.", 400)
			return
		}
		if v != "" && !slices.Contains(studioShelves, v) && !slices.Contains(studioOff, v) && !slices.Contains(next.Custom, v) {
			if len(next.Custom) >= 100 {
				http.Error(w, "Too many custom categories", 400)
				return
			}
			next.Custom = append(next.Custom, v)
		}
		for _, id := range f.IDs {
			if !i.keys[id] {
				http.Error(w, "Unknown listing", 400)
				return
			}
			targets := []string{id}
			if bundle := i.stationBundles[id]; bundle != nil {
				targets = nil
				for _, part := range bundle.parts {
					targets = append(targets, part.ID)
				}
			}
			for _, target := range targets {
				if v == "" {
					delete(next.Routes, target)
				} else {
					next.Routes[target] = v
				}
			}
		}
	default:
		http.Error(w, "Unknown change", 400)
		return
	}
	if err := i.saveDraft(next); err != nil {
		http.Error(w, "Could not save draft", 500)
		return
	}
	i.previous = &prev
	if f.Action == "undo" {
		i.previous = nil
	}
	i.draft = next
	textJSON(w, 200, map[string]bool{"ok": true})
}

func runStudio(db *Store, addr, pass string) {
	if os.Getenv("CHANMESH_PREVIEW") != "1" {
		log.Fatal("Studio requires an isolated preview")
	}
	at := time.Time{}
	for _, p := range db.state.Providers {
		if p.LastSuccess.After(at) {
			at = p.LastSuccess
		}
	}
	if at.IsZero() {
		at = time.Now()
	}
	idx := makeStudio(db.state, at, zipMarket(os.Getenv("STUDIO_ZIP")))
	idx.store = db
	admin := db.state.AdminPasswordHash
	db.state = newState()
	db.state.AdminPasswordHash = admin
	if _, err := db.db.Exec("CREATE TABLE IF NOT EXISTS studio_draft (id INTEGER PRIMARY KEY, payload BLOB NOT NULL)"); err != nil {
		log.Fatal(err)
	}
	if err := db.readPayload(db.db.QueryRow("SELECT payload FROM studio_draft WHERE id=1"), &idx.draft); err != nil && !errors.Is(err, sql.ErrNoRows) {
		log.Fatal(err)
	}
	debug.FreeOSMemory()
	idx.restoreChoices()
	idx.logFocus()
	idx.auditDirectory()
	idx.auditCollections()
	idx.auditGames()
	for _, row := range idx.rows {
		if row.Sources[0].Suggestion == "Local TV" {
			providers := map[string]bool{}
			for _, src := range row.Sources {
				providers[idx.groups[src.Group].Provider] = true
			}
			cat, _ := idx.placement(row)
			log.Printf("Local station %.72q: %d sources, %d providers; %s; %s", row.Name, len(row.Sources), len(providers), cat, row.Review)
		}
	}
	app := &App{store: db, admin: sha256.Sum256([]byte(pass)), studioOnly: true}
	web, _ := fs.Sub(assets, "web/dist")
	files := http.FileServer(http.FS(web))
	root := http.NewServeMux()
	root.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { textJSON(w, 200, map[string]string{"status": "ok"}) })
	feed := &studioFeed{current: idx, dir: os.Getenv("STUDIO_EXCHANGE"), market: zipMarket(os.Getenv("STUDIO_ZIP"))}
	app.registerSignIn(root)
	root.Handle("GET /studio/changes", app.authorize(http.HandlerFunc(feed.changes)))
	root.Handle("GET /studio/list", app.authorize(feed.serve((*studioIndex).list)))
	root.Handle("GET /studio/games", app.authorize(feed.serve((*studioIndex).gameList)))
	root.Handle("POST /studio/edit", app.authorize(feed.serve((*studioIndex).edit)))
	root.Handle("GET /studio/mirror", app.authorize(http.HandlerFunc(feed.info)))
	root.Handle("GET /", app.authorize(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			index, err := fs.ReadFile(web, "studio.html")
			if err != nil {
				http.Error(w, "Missing UI", 500)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(index)
			return
		}
		files.ServeHTTP(w, r)
	})))
	counts := map[string]int{}
	for _, row := range idx.rows {
		cat, _ := idx.placement(row)
		if !slices.Contains(studioShelves, cat) && !slices.Contains(studioOff, cat) {
			cat = "Custom"
		}
		counts[cat]++
	}
	log.Printf("Studio ready: providers=%d groups=%d listings=%d stations=%d sections=%v", len(idx.providers), len(idx.groups), idx.raw, len(idx.rows), counts)
	srv := &http.Server{Addr: addr, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		root.ServeHTTP(w, r)
	})}
	if feed.dir != "" {
		go feed.follow()
	}
	log.Fatal(srv.ListenAndServe())
}
