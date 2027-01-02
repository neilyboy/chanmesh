package main

import (
	"crypto/sha256"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

type providerForm struct {
	Name, Kind, URL, Username, Password, EPG string
	Enabled, ClearEPG                        bool
	MaxConnections, Priority, RefreshMinutes int
}

var errReviewNotFound = errors.New("review group is no longer pending")

type providerView struct {
	AccountChecked                                                                       time.Time
	LastGuideAttempt, LastGuideSuccess, GuideEligible, MetadataPause                     time.Time
	GuideFailures                                                                        int
	PauseReason                                                                          string
	AccountStatus                                                                        string
	AccountTrial                                                                         bool
	ID, Name, Kind, Origin, Error, GuideError                                            string
	Enabled, HasEPG                                                                      bool
	MaxConnections, Priority, RefreshMinutes, Active, AccountMax, Streams, GuideChannels int
	Expiry                                                                               int64
	LastAttempt, LastSuccess, Next                                                       time.Time
	ManualEligible, SettingsSaved                                                        time.Time
	AwaitingCatalog                                                                      bool
}

func publicProvider(p *Provider) providerView {
	origin := ""
	if u, e := webURL(p.URL); e == nil {
		origin = u.Hostname()
	}
	return providerView{p.AccountChecked, p.LastGuideAttempt, p.LastGuideSuccess, p.guideEligible(), p.MetadataPause, p.GuideFailures, p.PauseReason, p.AccountStatus, p.AccountTrial, p.ID, p.Name, p.Kind, origin, p.Error, p.GuideError, p.Enabled, p.EPG != "", p.MaxConnections, p.Priority, p.RefreshMinutes, p.Active, p.AccountMax, len(p.Streams), len(p.Guide), p.Expiry, p.LastAttempt, p.LastSuccess, p.Next, p.manualEligible(), p.SettingsSaved, p.AwaitingCatalog}
}

type sourceView struct{ ID, Provider, Name, Group, TVG, Match, Placement, Evidence string }
type channelView struct {
	Now, Next       string
	ID              int
	Name            string
	Categories      []string
	Sources         []sourceView
	Programmes      int
	Hidden, CanMove bool
	Order           int
}

var (
	deviceName  = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,40}$`)
	zipCode     = regexp.MustCompile(`^[0-9]{5}$`)
	zipPlusFour = regexp.MustCompile(`^[0-9]{5}-[0-9]{4}$`)
)

func page(r *http.Request, total int) (int, int) {
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	return min(total, max(0, offset)), min(total, min(total, max(0, offset))+50)
}

func (a *App) api(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		a.readAPI(w, r)
		return
	}
	var result any = map[string]bool{"ok": true}
	var err error
	mutate := func(fn func(*State) error) error {
		return a.store.update(func(s *State) error {
			if e := fn(s); e != nil {
				return e
			}
			s.recordChange(r.URL.Path, r.Method)
			return nil
		})
	}
	refresh := func(fn func(*State) error) error {
		return mutate(func(s *State) error {
			if err := fn(s); err != nil {
				return err
			}
			rebuild(s, time.Now())
			return nil
		})
	}
	async := r.URL.Query().Get("async") == "1"
	p := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	id := ""
	if len(p) == 3 || len(p) == 4 && p[1] == "devices" {
		id = p[2]
	}
	switch {
	case r.Method == "POST" && r.URL.Path == "/api/discovery":
		var f struct {
			Versions map[string]string
			Route    *string
		}
		if err = decode(w, r, &f); err != nil {
			break
		}
		err = mutate(func(s *State) error {
			if len(f.Versions) == 0 {
				return errors.New("select at least one group")
			}
			if f.Route != nil && *f.Route != "" && !manualCategory(s, *f.Route) {
				return errors.New("choose a regular category")
			}
			if s.GroupReceipts == nil {
				s.GroupReceipts = map[string]string{}
			}
			if s.GroupRoutes == nil {
				s.GroupRoutes = map[string]string{}
			}
			count := 0
			for _, g := range s.groupInbox() {
				if f.Versions[g.ID] != g.Version {
					continue
				}
				count++
				s.GroupReceipts[g.ID] = g.Version
				if f.Route != nil {
					if *f.Route == "" {
						delete(s.GroupRoutes, g.ID)
					} else {
						s.GroupRoutes[g.ID] = *f.Route
					}
				}
			}
			if count != len(f.Versions) {
				return errors.New("groups changed during review; refresh and try again")
			}
			s.rememberGroups(f.Versions)
			if f.Route != nil {
				rebuild(s, time.Now())
			}
			return nil
		})
	case r.Method == "POST" && p[1] == "accept-catalog" && id != "":
		var f struct{ Version string }
		if err = decode(w, r, &f); err != nil {
			break
		}
		err = refresh(func(s *State) error {
			provider := s.Providers[id]
			if provider == nil || f.Version == "" || provider.PendingVersion != f.Version || len(provider.PendingStreams) == 0 {
				return errors.New("catalog changed; review the latest refresh")
			}
			provider.Streams = provider.PendingStreams
			provider.PendingStreams, provider.PendingVersion = nil, ""
			provider.LastSuccess, provider.Error, provider.Failures = provider.LastAttempt, "", 0
			provider.Next = maxTime(provider.MetadataPause, maxTime(time.Now(), provider.LastAttempt.Add(time.Duration(max(30, provider.RefreshMinutes))*time.Minute)))
			s.alert(time.Now(), provider.Name+": smaller catalog approved")
			return nil
		})
	case r.Method == "PUT" && r.URL.Path == "/api/routing":
		var f struct{ Mode string }
		if err = decode(w, r, &f); err != nil {
			break
		}
		if f.Mode != "" && f.Mode != "balanced" && f.Mode != "priority" {
			err = errors.New("unknown routing policy")
			break
		}
		err = mutate(func(s *State) error { s.LiveRouting = f.Mode; return nil })
	case r.Method == "PUT" && p[1] == "drain" && id != "":
		var f struct{ Draining *bool }
		if err = decode(w, r, &f); err != nil {
			break
		}
		err = mutate(func(s *State) error {
			if s.Providers[id] == nil || f.Draining == nil {
				return errors.New("provider and drain state required")
			}
			s.Providers[id].Draining = *f.Draining
			return nil
		})
	case (r.Method == "POST" && r.URL.Path == "/api/providers") || (r.Method == "PUT" && p[1] == "providers" && id != ""):
		var form providerForm
		if err = decode(w, r, &form); err != nil {
			break
		}
		if id == "" {
			id = randomID(8)
		}
		err = refresh(func(s *State) error {
			previous := s.Providers[id]
			if r.Method == "PUT" && previous == nil {
				return errors.New("provider not found")
			}
			next, e := updateProvider(previous, id, form)
			if e != nil {
				return e
			}
			s.Providers[id] = next
			result = map[string]any{"ok": true, "provider": publicProvider(next)}
			return nil
		})
		if err == nil {
			a.scheduler.notify()
		}
	case r.Method == "DELETE" && p[1] == "providers" && id != "":
		err = refresh(func(s *State) error {
			if e, ok := a.tuner.(*StreamEngine); ok {
				e.mu.Lock()
				active := e.inUse[id]
				e.mu.Unlock()
				if active > 0 {
					return errors.New("drain active provider slots before removing")
				}
			}
			delete(s.Providers, id)
			return nil
		})
	case r.Method == "POST" && p[1] == "refresh" && id != "":
		err = a.scheduler.refresh(r.Context(), id, true)
	case r.Method == "PUT" && r.URL.Path == "/api/settings/password":
		var form struct{ CurrentPassword, NewPassword string }
		if err = decode(w, r, &form); err != nil {
			break
		}
		if len(form.NewPassword) < 12 {
			err = errors.New("new password must be at least 12 characters")
		} else {
			err = a.store.updateAdminPasswordHash(sha256.Sum256([]byte(form.NewPassword)), func(state *State) bool {
				return a.validAdminPassword(state, form.CurrentPassword)
			})
			if err == nil {
				// A new password signs every other browser out; keep this one in.
				state, _ := a.store.snapshot()
				a.startSession(w, r, state)
			}
		}
	case r.Method == "PUT" && r.URL.Path == "/api/settings":
		var form struct {
			Settings
			ClearNtfy, SaveHomeMarket, SaveSystemOnly bool
		}
		if err = decode(w, r, &form); err != nil {
			break
		}
		err = refresh(func(s *State) error {
			if form.SaveHomeMarket {
				zip, market, spanish := form.ZIP, form.Market, form.IncludeSpanish
				form.Settings = s.Settings
				form.ZIP, form.Market, form.IncludeSpanish = zip, market, spanish
				form.NtfyURL, form.ClearNtfy = "", false
			} else if form.SaveSystemOnly {
				form.ZIP, form.Market, form.IncludeSpanish = s.Settings.ZIP, s.Settings.Market, s.Settings.IncludeSpanish
			}
			if form.GuideDays < 1 || form.GuideDays > 7 {
				return errors.New("guide window must be 1–7 days")
			}
			form.ZIP = strings.TrimSpace(form.ZIP)
			if zipPlusFour.MatchString(form.ZIP) {
				form.ZIP = form.ZIP[:5]
			}
			if form.ZIP != "" && !zipCode.MatchString(form.ZIP) {
				return errors.New("enter a five-digit ZIP or leave it blank")
			}
			if form.Market != "" && !slices.Contains(availableMarkets(), form.Market) {
				return errors.New("choose a market from the list")
			}
			if (form.SaveHomeMarket || form.ZIP != s.Settings.ZIP || form.Market != s.Settings.Market) &&
				form.ZIP != "" && form.Market == "" && zipMarket(form.ZIP) == "" {
				return errors.New("This ZIP is outside the bundled market table. Choose a market manually.")
			}
			if form.PublicURL != "" {
				u, e := webURL(form.PublicURL)
				if e != nil || u.RawQuery != "" || (u.Path != "" && u.Path != "/") {
					return errors.New("public URL must be an HTTP(S) origin")
				}
			}
			if form.NtfyURL != "" {
				if _, e := webURL(form.NtfyURL); e != nil {
					return e
				}
			} else if !form.ClearNtfy {
				form.NtfyURL = s.Settings.NtfyURL
			}
			s.Settings = form.Settings
			return nil
		})
	case r.Method == "POST" && r.URL.Path == "/api/rules":
		var f struct {
			ID, Decision string
			Portable     bool
		}
		if err = decode(w, r, &f); err != nil {
			break
		}
		if f.Decision != "keep" && f.Decision != "drop" {
			err = errors.New("invalid decision")
			break
		}
		if strings.HasPrefix(f.ID, vodReviewPrefix) {
			if async {
				a.enqueueAdminChange(w, adminChange{run: func() error { return a.updateVODRule(f.ID, f.Decision) }})
				return
			}
			err = a.updateVODRule(f.ID, f.Decision)
			break
		}
		apply := func(s *State) error {
			for _, item := range s.Reviews {
				if item.ID != f.ID {
					continue
				}
				if f.Portable && strings.HasPrefix(item.ID, "provider-group:") {
					label := regionPrefix.ReplaceAllString(item.Group, "")
					if normal(label) != "" {
						return saveLineupRule(s, lineupRule{Kind: "group", Pattern: item.Group, Decision: f.Decision})
					}
				}
				s.Rules[item.ID] = f.Decision
				s.RuleLabels[item.ID] = s.Providers[item.Provider].Name + " · " + item.Group
				return nil
			}
			return errReviewNotFound
		}
		if async {
			a.enqueueAdminChange(w, adminChange{apply: apply, rebuild: true})
			return
		}
		err = refresh(apply)
	case r.Method == "DELETE" && r.URL.Path == "/api/rules":
		key := r.URL.Query().Get("key")
		if strings.HasPrefix(key, vodReviewPrefix) || strings.HasPrefix(key, "vod-source:") {
			err = a.updateVODRule(key, "")
			break
		}
		err = refresh(func(s *State) error {
			delete(s.Rules, key)
			delete(s.RuleLabels, key)
			if source, ok := strings.CutPrefix(key, "source:"); ok {
				delete(s.SourceCategories, source)
			}
			return nil
		})
	case r.Method == "POST" && r.URL.Path == "/api/lineup-rules":
		var rule lineupRule
		if err = decode(w, r, &rule); err == nil {
			err = refresh(func(s *State) error { return saveLineupRule(s, rule) })
		}
	case r.Method == "DELETE" && r.URL.Path == "/api/lineup-rules":
		err = refresh(func(s *State) error {
			s.LineupRules = slices.DeleteFunc(s.LineupRules, func(rule lineupRule) bool {
				return rule.Kind == r.URL.Query().Get("kind") && rule.Pattern == r.URL.Query().Get("pattern")
			})
			return nil
		})
	case r.Method == "POST" && r.URL.Path == "/api/hidden":
		var f struct {
			Source, Action, Category string
			Target                   int
		}
		if err = decode(w, r, &f); err == nil {
			err = refresh(func(s *State) error { return applyHiddenSourceAction(s, f.Source, f.Action, f.Category, f.Target) })
		}
	case r.Method == "POST" && r.URL.Path == "/api/review/source":
		var f reviewSourceAction
		if err = decode(w, r, &f); err != nil {
			break
		}
		if strings.HasPrefix(f.Review, vodReviewPrefix) {
			a.enqueueAdminChange(w, adminChange{run: func() error { return a.applyVODReviewSource(f) }})
		} else {
			a.enqueueAdminChange(w, adminChange{rebuild: true, apply: func(s *State) error { return applyLiveReviewSource(s, f) }})
		}
		return
	case r.URL.Path == "/api/category-merges" && r.Method == "POST":
		var f categoryMergeForm
		if err = decode(w, r, &f); err != nil {
			break
		}
		a.enqueueAdminChange(w, adminChange{rebuild: true, apply: func(s *State) error {
			return applyCategoryMerge(s, f, time.Now())
		}})
		return
	case r.URL.Path == "/api/category-merges" && r.Method == "DELETE":
		var f struct{ Source string }
		if err = decode(w, r, &f); err != nil {
			break
		}
		a.enqueueAdminChange(w, adminChange{rebuild: true, apply: func(s *State) error {
			return removeCategoryAlias(s, f.Source)
		}})
		return
	case r.Method == "POST" && r.URL.Path == "/api/categories":
		var f struct {
			Name  string
			Order int
		}
		if err = decode(w, r, &f); err != nil {
			break
		}
		name := strings.TrimSpace(f.Name)
		if name == "" {
			err = errors.New("enter a category name")
			break
		}
		a.enqueueAdminChange(w, adminChange{apply: func(s *State) error {
			number := s.NextCategory
			key := "custom:" + strconv.Itoa(number)
			s.NextCategory++
			now := time.Now()
			s.Categories[key] = &Category{Key: key, Name: name, Number: number, Order: f.Order, FirstSeen: now, LastSeen: now}
			return nil
		}})
		return
	case r.Method == "PUT" && r.URL.Path == "/api/channel-visibility":
		var f visibilityEdit
		if err = decode(w, r, &f); err == nil {
			err = mutate(f.apply)
		}
	case r.Method == "PUT" && p[1] == "channels" && id != "":
		var f struct {
			Category string
			Hidden   *bool
			Order    *int
		}
		if err = decode(w, r, &f); err != nil {
			break
		}
		number, _ := strconv.Atoi(id)
		a.enqueueAdminChange(w, adminChange{apply: func(s *State) error {
			c := findChannel(s, number)
			if c == nil {
				return errors.New("channel not found")
			}
			if (f.Category != "" || f.Order != nil) && !canMoveChannel(c) || f.Category != "" && !manualCategory(s, f.Category) {
				return errors.New("only regular channels can be moved or reordered in regular categories")
			}
			if f.Category != "" {
				s.ChannelCategories[number] = f.Category
				c.Categories = []string{s.categoryAliasIndex().target(f.Category)}
			}
			if f.Order != nil {
				s.ChannelOrder[number] = *f.Order
			}
			if f.Hidden != nil {
				s.setChannelHidden(*c, *f.Hidden)
			}
			return nil
		}})
		return
	case r.Method == "PUT" && p[1] == "categories" && id != "":
		var f struct {
			Name   string
			Order  int
			Hidden bool
		}
		if err = decode(w, r, &f); err != nil {
			break
		}
		number, _ := strconv.Atoi(id)
		f.Name = strings.TrimSpace(f.Name)
		s, _ := a.store.snapshot()
		for _, c := range s.Categories {
			if c.Number == number && c.Override == f.Name && c.Order == f.Order && c.Hidden == f.Hidden {
				textJSON(w, http.StatusOK, map[string]bool{"ok": true, "unchanged": true})
				return
			}
		}
		apply := func(s *State) error {
			for _, c := range s.Categories {
				if c.Number == number {
					c.Override = f.Name
					c.Order = f.Order
					c.Hidden = f.Hidden
					return nil
				}
			}
			return errors.New("category not found")
		}
		if async {
			a.enqueueAdminChange(w, adminChange{apply: apply})
			return
		}
		err = mutate(apply)
	case r.Method == "POST" && r.URL.Path == "/api/merge":
		var f struct{ Target, Other int }
		if err = decode(w, r, &f); err != nil {
			break
		}
		err = refresh(func(s *State) error {
			left, right := findChannel(s, f.Target), findChannel(s, f.Other)
			if left == nil || right == nil || f.Target == f.Other {
				return errors.New("choose two different channel IDs")
			}
			// Update persisted choices, including sources temporarily missing.
			for k, v := range s.Forced {
				if v == f.Other {
					s.Forced[k] = f.Target
				}
			}
			for _, ch := range []*Channel{left, right} {
				for _, src := range ch.Sources {
					s.Forced[src.ID] = f.Target
				}
			}
			return nil
		})
	case r.Method == "POST" && r.URL.Path == "/api/split":
		var f struct {
			Channel int
			Source  string
		}
		if err = decode(w, r, &f); err != nil {
			break
		}
		err = refresh(func(s *State) error {
			ch := findChannel(s, f.Channel)
			if ch == nil || len(ch.Sources) < 2 {
				return errors.New("pick a channel with multiple sources")
			}
			exists := false
			for _, src := range ch.Sources {
				if src.ID == f.Source {
					exists = true
				}
			}
			if !exists {
				return errors.New("source not found")
			}
			for _, src := range ch.Sources {
				s.Forced[src.ID] = ch.ID
			}
			s.Forced[f.Source] = s.NextChannel
			s.NextChannel++
			return nil
		})
	case r.Method == "POST" && r.URL.Path == "/api/devices":
		var f createDeviceForm
		if err = decode(w, r, &f); err != nil {
			break
		}
		result, err = a.createDevice(f)
	case len(p) == 4 && p[1] == "devices" && id != "" &&
		(r.Method == "PUT" && p[3] == "subscription" || r.Method == "POST" && (p[3] == "extend" || p[3] == "reset-password")):
		result, err = a.changeDeviceSubscription(r, w, id, p[3])
	case r.Method == "POST" && len(p) == 4 && p[1] == "devices" && id != "" && p[3] == "kick":
		s, _ := a.store.snapshot()
		if _, ok := s.Devices[id]; !ok {
			err = errors.New("unknown device")
		} else {
			a.kickDevice(id)
		}
	case r.Method == "DELETE" && len(p) == 3 && p[1] == "devices" && id != "":
		err = a.store.updateDevices(func(s *State) error {
			delete(s.Devices, id)
			delete(s.DeviceNames, id)
			delete(s.DeviceProfiles, id)
			delete(s.DeviceAdult, id)
			delete(s.DeviceHideIdleSlots, id)
			delete(s.DeviceVOD, id)
			delete(s.DevicePlayback, id)
			delete(s.DeviceSubscriptions, id)
			return nil
		})
		if err == nil {
			a.forgetDevice(id)
		}
	case r.Method == "PUT" && id != "" && r.URL.Path == "/api/devices/"+id+"/adult":
		var form struct{ IncludeAdult bool }
		if err = decode(w, r, &form); err != nil {
			break
		}
		err = a.store.updateDevices(func(s *State) error {
			if _, exists := s.Devices[id]; !exists {
				return errors.New("unknown device")
			}
			if form.IncludeAdult {
				s.DeviceAdult[id] = true
			} else {
				delete(s.DeviceAdult, id)
			}
			return nil
		})
	case r.Method == "PUT" && id != "" && r.URL.Path == "/api/devices/"+id+"/idle-slots":
		var form struct{ IncludeIdleEventSlots *bool }
		if err = decode(w, r, &form); err != nil {
			break
		}
		if form.IncludeIdleEventSlots == nil {
			err = errors.New("include idle event slots must be set")
			break
		}
		err = a.store.updateDevices(func(s *State) error {
			if _, exists := s.Devices[id]; !exists {
				return errors.New("unknown device")
			}
			if *form.IncludeIdleEventSlots {
				delete(s.DeviceHideIdleSlots, id)
			} else {
				s.DeviceHideIdleSlots[id] = true
			}
			return nil
		})
	case r.Method == "PUT" && p[1] == "devices" && id != "" && r.URL.Path == "/api/devices/"+id+"/playback":
		var form devicePlayback
		if err = decode(w, r, &form); err != nil {
			break
		}
		if form.MaxStreams < 0 || form.MaxStreams > 100 || form.Quality != "" && form.Quality != "Original" && qualityHeight(form.Quality) == 0 {
			err = errors.New("enter a stream limit between 0 and 100 and a supported quality")
			break
		}
		if form.hlsProfile() != "" && (a.hls == nil || a.hls.ffmpeg == "") {
			err = errors.New("transcoding or timestamp normalization requires ffmpeg and enabled playback")
			break
		}
		err = a.store.updateDevices(func(s *State) error {
			if _, exists := s.Devices[id]; !exists {
				return errors.New("unknown device")
			}
			s.DevicePlayback[id] = form
			return nil
		})
	case r.Method == "PUT" && p[1] == "devices" && id != "" && r.URL.Path == "/api/devices/"+id+"/vod":
		var form vodProfile
		if err = decode(w, r, &form); err != nil {
			break
		}
		err = a.store.updateDevices(func(s *State) error {
			if _, exists := s.Devices[id]; !exists {
				return errors.New("unknown device")
			}
			for _, key := range form.Hidden {
				if !validVODCategory(key) {
					return errors.New("unknown VOD category")
				}
			}
			s.DeviceVOD[id] = form
			return nil
		})
	case r.Method == "PUT" && len(p) == 3 && p[1] == "devices" && id != "":
		var form struct{ Categories []string }
		if err = decode(w, r, &form); err != nil {
			break
		}
		err = a.store.updateDevices(func(s *State) error {
			if _, exists := s.Devices[id]; !exists {
				return errors.New("unknown device")
			}
			if form.Categories == nil {
				delete(s.DeviceProfiles, id)
				return nil
			}
			keys := make([]string, 0, len(form.Categories))
			seen := map[string]bool{}
			for _, key := range form.Categories {
				if s.Categories[key] == nil {
					return errors.New("unknown category")
				}
				if !seen[key] {
					keys = append(keys, key)
					seen[key] = true
				}
			}
			sort.Strings(keys)
			s.DeviceProfiles[id] = keys
			return nil
		})
	default:
		textJSON(w, 404, map[string]string{"error": "unknown endpoint"})
		return
	}
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, errReviewNotFound) {
			status = http.StatusNotFound
		}
		textJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	textJSON(w, 200, result)
}

func updateProvider(previous *Provider, id string, form providerForm) (*Provider, error) {
	p := Provider{ID: id, AwaitingCatalog: true}
	if previous != nil {
		p = *previous
	}
	p.SettingsSaved = time.Now()
	p.Name = strings.TrimSpace(form.Name)
	p.Kind = form.Kind
	p.Enabled = form.Enabled
	if p.Name == "" || (p.Kind != "xtream" && p.Kind != "m3u") {
		return nil, errors.New("provider name and type are required")
	}
	if form.URL != "" {
		p.URL = strings.TrimSpace(form.URL)
	}
	if form.Username != "" {
		p.Username = form.Username
	}
	if form.Password != "" {
		p.Password = form.Password
	}
	if form.ClearEPG {
		p.EPG = ""
	}
	if form.EPG != "" {
		p.EPG = strings.TrimSpace(form.EPG)
	}
	if _, err := webURL(p.URL); err != nil {
		return nil, err
	}
	if p.EPG != "" {
		if _, err := webURL(p.EPG); err != nil {
			return nil, err
		}
	}
	if p.Kind == "xtream" && (p.Username == "" || p.Password == "") {
		return nil, errors.New("Xtream username and password are required")
	}
	if p.Kind == "m3u" {
		p.Username, p.Password = "", ""
	}
	if form.RefreshMinutes == 0 {
		form.RefreshMinutes = 180
		if previous != nil && previous.RefreshMinutes > 0 {
			form.RefreshMinutes = previous.RefreshMinutes
		}
	}
	if form.RefreshMinutes < 30 || form.RefreshMinutes > 1440 || form.MaxConnections < 0 || form.MaxConnections > 100 || form.Priority > 100 || form.Priority < 0 {
		return nil, errors.New("refresh 30–1440 min, max connections blank or 1–100, priority 0–100")
	}
	p.MaxConnections, p.Priority, p.RefreshMinutes = form.MaxConnections, form.Priority, form.RefreshMinutes
	if previous != nil && (p.URL != previous.URL || p.Kind != previous.Kind || p.Username != previous.Username || p.Password != previous.Password || p.EPG != previous.EPG) {
		if p.URL != previous.URL || p.Kind != previous.Kind || p.Username != previous.Username || p.Password != previous.Password {
			p.AccountStatus, p.AccountTrial, p.Expiry, p.Active, p.AccountMax = "", false, 0, 0, 0
			p.AccountChecked = time.Time{}
		}
		p.LastGuideAttempt = time.Time{}
		p.LastGuideSuccess = time.Time{}
		p.GuideFailures = 0
		p.Guide, p.GuideLogos, p.Streams = nil, nil, nil
		p.AwaitingCatalog = true
		p.PendingStreams, p.PendingVersion = nil, ""
		p.Error, p.GuideError = "", ""
		p.Next = maxTime(time.Now(), p.LastAttempt.Add(30*time.Minute))
	} else if previous != nil && p.RefreshMinutes != previous.RefreshMinutes && p.Failures == 0 {
		p.Next = maxTime(time.Now(), p.LastAttempt.Add(time.Duration(p.RefreshMinutes)*time.Minute))
	}
	p.Next = maxTime(p.Next, p.MetadataPause)
	return &p, nil
}

func maxTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return b
	}
	return a
}

func (a *App) readAPI(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/jobs/") {
		a.adminJobStatus(w, r)
		return
	}
	if r.URL.Path == "/api/markets" {
		textJSON(w, 200, searchMarkets(r.URL.Query().Get("q")))
		return
	}
	s, _ := a.store.snapshot()
	switch r.URL.Path {
	case "/api/category-overlap":
		textJSON(w, 200, categoryOverlap(s))
	case "/api/group-contents":
		rows, added, removed := s.groupContents(r.URL.Query().Get("id"), r.URL.Query().Get("q"))
		start, end := page(r, len(rows))
		textJSON(w, 200, map[string]any{"items": rows[start:end], "total": len(rows), "added": added, "removed": removed})
	case "/api/discovery":
		textJSON(w, 200, map[string]any{"groups": s.groupInbox(), "receipts": s.GroupReceipts, "routes": s.GroupRoutes, "conflicts": s.GuideConflicts})
	case "/api/pending-catalog":
		provider := s.Providers[r.URL.Query().Get("provider")]
		if provider == nil || provider.PendingVersion == "" {
			http.NotFound(w, r)
			return
		}
		ids := map[string]bool{}
		for _, src := range provider.PendingStreams {
			ids[src.ID] = true
		}
		var missing []string
		for _, src := range provider.Streams {
			if !ids[src.ID] {
				missing = append(missing, src.Name)
			}
		}
		textJSON(w, 200, map[string]any{"Version": provider.PendingVersion, "Count": len(provider.PendingStreams), "Missing": len(missing), "Examples": missing[:min(50, len(missing))]})
	case "/api/library":
		textJSON(w, 200, a.vod.coverage(s, r, a.preview))
	case "/api/operations":
		engine, _ := a.tuner.(*StreamEngine)
		view := operations(s, engine, time.Now())
		if a.scheduler != nil {
			if id := a.scheduler.refreshing.Load(); id != nil {
				view.Refreshing = *id
			}
		}
		textJSON(w, 200, view)
	case "/api/impact":
		id := r.URL.Query().Get("provider")
		if s.Providers[id] == nil {
			http.NotFound(w, r)
			return
		}
		textJSON(w, 200, providerImpact(s, id))
	case "/api/accounts":
		textJSON(w, 200, a.accounts(s))
	case "/api/playback":
		if engine, ok := a.tuner.(*StreamEngine); ok {
			textJSON(w, 200, engine.activity())
			return
		}
		textJSON(w, 200, map[string]bool{"disabled": true})
	case "/api/contribution":
		p := s.Providers[r.URL.Query().Get("provider")]
		if p == nil {
			http.NotFound(w, r)
			return
		}
		textJSON(w, 200, providerContribution(s, p, time.Now()))
	case "/api/activity":
		textJSON(w, 200, append(slices.Clone(s.Journal), s.DeviceJournal...))
	case "/api/state":
		providers := make([]providerView, 0, len(s.Providers))
		totalSources, epg, shared := 0, 0, 0
		for _, p := range s.Providers {
			providers = append(providers, publicProvider(p))
			totalSources += len(p.Streams)
		}
		sort.Slice(providers, func(i, j int) bool { return providers[i].Name < providers[j].Name })
		for _, c := range s.Channels {
			if crossProvider(c) {
				shared++
			}
			if len(c.Guide) > 0 {
				epg++
			}
		}
		settings := s.Settings
		settings.NtfyURL = ""
		devices := make([]map[string]any, 0, len(s.Devices))
		for user := range s.Devices {
			active := 0
			if engine, ok := a.tuner.(*StreamEngine); ok {
				active = engine.deviceCount(user)
			}
			devices = append(devices, map[string]any{"Username": user, "Name": s.DeviceNames[user], "Categories": s.DeviceProfiles[user], "IncludeAdult": s.DeviceAdult[user], "IncludeIdleEventSlots": !s.DeviceHideIdleSlots[user], "VOD": s.DeviceVOD[user], "Playback": s.DevicePlayback[user], "ActiveStreams": active})
		}
		sort.Slice(devices, func(i, j int) bool { return devices[i]["Username"].(string) < devices[j]["Username"].(string) })
		counts := map[string]int{}
		for _, c := range s.Channels {
			for _, k := range c.Categories {
				counts[k]++
			}
		}
		unseen := 0
		for _, g := range s.groupInbox() {
			if s.GroupReceipts[g.ID] != g.Version {
				unseen++
			}
		}
		textJSON(w, 200, map[string]any{"shared": shared, "revision": s.Revision, "preview": a.preview, "unseen": unseen, "providers": providers, "channels": len(s.Channels), "sources": totalSources, "review": len(s.Reviews) + len(a.vod.pendingReviews(s)),
			"epg": epg, "categories": sortedCategories(s), "categoryCounts": counts, "categoryAliases": s.CategoryAliases,
			"categoryMergeSuggestions": categoryMergeSuggestions(s), "settings": settings, "devices": devices,
			"alerts": s.Alerts, "rules": s.Rules, "ruleLabels": s.RuleLabels, "lineupRules": s.LineupRules, "market": homeMarket(settings), "markets": availableMarkets(), "ntfy": s.Settings.NtfyURL != "", "base": baseURL(s, r), "vodCategories": vodCategories()})
	case "/api/hidden":
		items, err := hiddenSources(s, r, time.Now())
		if err != nil {
			textJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		start, end := page(r, len(items))
		textJSON(w, 200, map[string]any{"total": len(items), "items": items[start:end]})
	case "/api/review/sources":
		a.readReviewSources(w, r, s)
	case "/api/catalog/logo":
		a.adminCatalogLogo(w, r, s)
	case "/api/channels":
		provider := r.URL.Query().Get("provider")
		at := time.Now()
		quality := r.URL.Query().Get("quality")
		q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
		var found []Channel
		filter := r.URL.Query().Get("category")
		for _, c := range s.Channels {
			if !coverageMatch(s, c, provider, quality, at) {
				continue
			}
			if quality == "single" && len(c.Sources) != 1 || quality == "backup" && len(c.Sources) < 2 || quality == "missing" && len(c.Guide) != 0 {
				continue
			}
			if filter != "" {
				matched := false
				for _, k := range c.Categories {
					if k == filter || filter == "locals:*" && localCategory(k) {
						matched = true
						break
					}
				}
				if !matched {
					continue
				}
			}
			if strings.Contains(strings.ToLower(c.Name), q) || q == strconv.Itoa(c.ID) {
				found = append(found, c)
			}
		}
		if filter != "" && len(s.ChannelOrder) != 0 && !strings.HasPrefix(filter, "event-slots:") {
			sort.SliceStable(found, func(i, j int) bool { return channelOrder(s, found[i]) < channelOrder(s, found[j]) })
		}
		start, end := page(r, len(found))
		rows := make([]channelView, 0, end-start)
		for _, c := range found[start:end] {
			src := make([]sourceView, 0, len(c.Sources))
			var base []Programme
			for i, item := range c.Sources {
				evidence := ""
				if p := s.Providers[item.Provider]; p != nil && len(c.Sources) > 1 {
					guide := p.Guide[strings.ToLower(strings.TrimSpace(item.TVG))]
					if i == 0 {
						base = guide
						evidence = "Schedule reference"
					} else {
						check := compareGuides(base, guide, at)
						evidence = check.label()
						if check.conflict() && check.Example != "" {
							evidence += " · " + check.Example
						}
					}
				}
				src = append(src, sourceView{item.ID, item.Provider, item.Name, item.Group, item.TVG, c.Matches[item.ID], c.Placements[item.ID], evidence})
			}
			current, next := "", ""
			now := time.Now()
			for _, show := range c.Guide {
				if show.Start.After(now) {
					next = show.Title
					break
				}
				if show.Stop.After(now) {
					current = show.Title
				}
			}
			rows = append(rows, channelView{current, next, c.ID, c.Name, c.Categories, src, len(c.Guide), s.channelHidden(c), canMoveChannel(&c), channelOrder(s, c)})
		}
		textJSON(w, 200, map[string]any{"revision": s.Revision, "total": len(found), "items": rows})
	case "/api/review":
		q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
		found := make([]Review, 0)
		for _, v := range append(a.vod.pendingReviews(s), s.Reviews...) {
			p := s.Providers[v.Provider]
			if strings.Contains(strings.ToLower(v.Group), q) || p != nil && strings.Contains(strings.ToLower(p.Name), q) {
				found = append(found, v)
			}
		}
		sort.Slice(found, func(i, j int) bool {
			if found[i].Count != found[j].Count {
				return found[i].Count > found[j].Count
			}
			return found[i].ID < found[j].ID
		})
		start, end := page(r, len(found))
		textJSON(w, 200, map[string]any{"total": len(found), "items": found[start:end]})
	default:
		textJSON(w, 404, map[string]string{"error": "unknown endpoint"})
	}
}
