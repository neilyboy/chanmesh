package main

import (
	"errors"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type lineupRule struct {
	Kind, Pattern, Decision, Category string
}

type compiledLineupRule struct {
	lineupRule
	pattern *regexp.Regexp
}

func (r lineupRule) compile() (compiledLineupRule, error) {
	out := compiledLineupRule{lineupRule: r}
	if r.Pattern == "" || len(r.Pattern) > 300 {
		return out, errors.New("enter a pattern of 1–300 characters")
	}
	switch r.Kind {
	case "group", "name", "network":
		out.Pattern = normal(out.Pattern)
		if out.Pattern == "" {
			return out, errors.New("enter a category, channel or network name")
		}
	case "regex":
		var err error
		out.pattern, err = regexp.Compile(r.Pattern)
		if err != nil {
			return out, errors.New("invalid channel-name regular expression")
		}
	default:
		return out, errors.New("unknown rule pattern type")
	}
	return out, nil
}

func prepareLineupRules(rules []lineupRule) []compiledLineupRule {
	out := make([]compiledLineupRule, 0, len(rules))
	for _, r := range rules {
		if compiled, err := r.compile(); err == nil {
			out = append(out, compiled)
		}
	}
	return out
}

func (r compiledLineupRule) matches(source Source) bool {
	switch r.Kind {
	case "group":
		return r.Pattern == normal(regionPrefix.ReplaceAllString(source.Group, ""))
	case "name":
		return r.Pattern == normal(source.Name)
	case "network":
		return r.Pattern == normal(affiliateNetwork(source, station(source.Name)))
	case "regex":
		return r.pattern.MatchString(source.Name)
	}
	return false
}

type sourceDecision struct{ action, reason, category, rule, review string }

func liveSourceDecisions(s *State, p *Provider, rules []compiledLineupRule) (map[string]*GroupLanguage, map[string]sourceDecision) {
	groups, language := providerLanguage(p, s.Rules, s.Settings.IncludeSpanish)
	out := make(map[string]sourceDecision, len(language))
	pending := make(map[string]int)
	for _, source := range p.Streams {
		id := providerGroupID(p.ID, source.Group)
		group := groups[id]
		d := sourceDecision{action: language[source.ID], reason: group.Reason}
		sourceOverride := false
		if d.action != group.Decision {
			d.reason = "Channel language evidence or a channel override"
		}
		for _, rule := range rules {
			if rule.matches(source) {
				label := rule.Kind + ": " + rule.Pattern
				d = sourceDecision{action: rule.Decision, reason: "Saved rule: " + label, category: rule.Category, rule: label}
				sourceOverride = rule.Kind == "name"
				break
			}
		}
		if key := s.GroupRoutes[id]; key != "" && d.action == "keep" && d.rule == "" && manualCategory(s, key) && canAssignSource(source, s) {
			d.category, d.rule = key, "provider group: "+source.Group
		}
		if override := s.Rules["source:"+source.ID]; override != "" {
			d = sourceDecision{action: override, reason: "Saved source-specific decision", category: s.SourceCategories[source.ID]}
			sourceOverride = true
		}
		if d.action == "review" {
			if group.Decision == "keep" {
				d.review = "guide-spanish:" + id
			} else {
				d.review = id
			}
			pending[d.review]++
		}
		if d.action == "keep" && !sourceOverride && d.category == "" && taxonomy(source, s.Settings)[0].key == "unsorted" {
			if service := serviceForSlot(source); !emptyEvent.MatchString(source.Name) && !eventSlotSource(source, service) {
				reviewID := "unsorted:" + id
				switch s.Rules[reviewID] {
				case "keep":
				case "drop":
					d.action, d.reason = "drop", "Hidden from Unsorted by a saved review decision"
				default:
					d.review = reviewID
					review := groups[reviewID]
					if review == nil {
						review = &GroupLanguage{ID: reviewID, Label: source.Group, Decision: "review", Reason: "No automatic category; exported in Unsorted"}
						groups[reviewID] = review
					}
					review.Count++
				}
			}
		}
		out[source.ID] = d
	}
	for id, g := range groups {
		if !strings.HasPrefix(id, "unsorted:") && g.Decision == "review" {
			if pending[id] == 0 {
				delete(groups, id)
			} else {
				g.Count = pending[id]
			}
		}
	}
	return groups, out
}

func saveLineupRule(s *State, rule lineupRule) error {
	rule.Pattern = strings.TrimSpace(rule.Pattern)
	if rule.Kind == "group" {
		rule.Pattern = regionPrefix.ReplaceAllString(rule.Pattern, "")
	}
	compiled, err := rule.compile()
	if err != nil {
		return err
	}
	rule = compiled.lineupRule
	if rule.Decision != "keep" && rule.Decision != "drop" {
		return errors.New("invalid decision")
	}
	if rule.Category != "" && (rule.Decision != "keep" || s.Categories[rule.Category] == nil ||
		rule.Category == "adult" || strings.HasPrefix(rule.Category, "event-slots:")) {
		return errors.New("choose a regular lineup category")
	}
	for i, existing := range s.LineupRules {
		if existing.Kind == rule.Kind && existing.Pattern == rule.Pattern {
			s.LineupRules = append(s.LineupRules[:i], s.LineupRules[i+1:]...)
			break
		}
	}
	s.LineupRules = append([]lineupRule{rule}, s.LineupRules...)
	return nil
}

type hiddenSource struct {
	ID, Provider, Name, Group, Reason, Detail, Canonical string
	Channel                                              int
}

func hiddenSources(s *State, r *http.Request, now time.Time) ([]hiddenSource, error) {
	query := r.URL.Query()
	user, provider, reason, search := query.Get("device"), query.Get("provider"), query.Get("reason"), strings.ToLower(strings.TrimSpace(query.Get("q")))
	if _, ok := s.Devices[user]; user != "" && !ok {
		return nil, errors.New("unknown device")
	}
	l := deviceLineup(s, user, now)
	type disposition struct {
		reason, name string
		id           int
		rank         int
	}
	catalog := map[string]disposition{}
	for _, ch := range s.Channels {
		_, why := l.visibility(ch)
		for index, src := range ch.Sources {
			id, _, _ := strings.Cut(src.ID, ":event:")
			id = strings.TrimSuffix(id, ":idle")
			d := disposition{why, ch.Name, ch.ID, 0}
			if why == "" {
				if window, ok := ch.EventWindows[src.ID]; ok && !window.Stop.After(now) {
					d.reason = "expired"
				} else if index == 0 {
					d.rank = 2
				} else {
					d.rank, d.reason = 1, "backup"
				}
			}
			if old, ok := catalog[id]; !ok || d.rank > old.rank {
				catalog[id] = d
			}
		}
	}
	items := make([]hiddenSource, 0)
	rules := prepareLineupRules(s.LineupRules)
	for _, p := range s.Providers {
		if provider != "" && p.ID != provider {
			continue
		}
		var decisions map[string]sourceDecision
		if p.Enabled {
			_, decisions = liveSourceDecisions(s, p, rules)
		}
		for _, src := range p.Streams {
			if !strings.Contains(strings.ToLower(src.Name+" "+src.Group+" "+p.Name), search) {
				continue
			}
			d, exists := catalog[src.ID]
			if d.rank == 2 {
				continue
			}
			row := hiddenSource{ID: src.ID, Provider: p.ID, Name: src.Name, Group: src.Group, Reason: d.reason, Channel: d.id, Canonical: d.name}
			if !p.Enabled {
				row.Reason = "disabled-provider"
			} else if decision := decisions[src.ID]; decision.action != "keep" {
				row.Reason, row.Detail = "language", decision.reason
				if decision.action == "review" {
					row.Reason = "review"
				} else if decision.rule != "" || strings.HasPrefix(decision.reason, "Hidden from Unsorted") {
					row.Reason = "rule"
				}
			} else if !exists {
				row.Reason = "not-cataloged"
			}
			if reason == "" || row.Reason == reason {
				items = append(items, row)
			}
		}
	}
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		if a.Provider != b.Provider {
			return a.Provider < b.Provider
		}
		return a.ID < b.ID
	})
	return items, nil
}

func applyHiddenSourceAction(s *State, id, action, category string, target int) error {
	var found *Source
	for _, p := range s.Providers {
		for i := range p.Streams {
			if p.Streams[i].ID == id && p.Enabled {
				found = &p.Streams[i]
				break
			}
		}
	}
	if found == nil {
		return errors.New("source not found on an enabled provider")
	}
	ruleKey := "source:" + id
	restore := func(rule lineupRule) error {
		if err := saveLineupRule(s, rule); err != nil {
			return err
		}
		if s.Rules[ruleKey] == "drop" {
			delete(s.Rules, ruleKey)
			delete(s.RuleLabels, ruleKey)
		}
		return nil
	}
	switch action {
	case "keep", "category":
		rule := lineupRule{Kind: "name", Pattern: found.Name, Decision: "keep", Category: category}
		if normal(found.Name) == "" {
			if action == "keep" {
				s.Rules["source:"+id] = "keep"
				s.RuleLabels["source:"+id] = "Unnamed source · " + found.Group
				return nil
			}
			return errors.New("use a group rule for an unnamed source")
		}
		if action == "category" && category == "" {
			return errors.New("choose a category")
		}
		return restore(rule)
	case "merge":
		ch := findChannel(s, target)
		if ch == nil || ch.Event != nil || ch.UntimedMatchup != "" || ch.IdleSlot != nil || taxonomy(*found, s.Settings)[0].key == "events" ||
			eventSlotSource(*found, serviceForSlot(*found)) || emptyEvent.MatchString(found.Name) {
			return errors.New("choose a regular channel; use Channels for events and idle slots")
		}
		if adultSource(*found) != (len(ch.Categories) == 1 && ch.Categories[0] == "adult") {
			return errors.New("adult and non-adult channels must remain separate")
		}
		_, decisions := liveSourceDecisions(s, s.Providers[found.Provider], prepareLineupRules(s.LineupRules))
		if decisions[id].action != "keep" {
			if err := restore(lineupRule{Kind: "name", Pattern: found.Name, Decision: "keep"}); err != nil {
				return err
			}
		}
		for _, src := range ch.Sources {
			s.Forced[src.ID] = ch.ID
		}
		s.Forced[id] = ch.ID
		return nil
	default:
		return errors.New("unknown source action " + strconv.Quote(action))
	}
}
