package main

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
)

const vodReviewPrefix = "vod-language:"

var vodRegionalLanguage = regexp.MustCompile(`(?i)^\s*[\[(]?(?:te|tel|ta|tam|ml|mal|kn|kan|bn|ben|gu|guj|mr|mar|hi|hin)(?:\s*[])]|\s*[:|/-]|\s*$)`)
var vodMixedLanguage = regexp.MustCompile(`(?i)\b(?:multi[ -]?language|dual[ -]?audio|international|world cinema)\b`)
var vodEnglishTag = regexp.MustCompile(`(?i)\benglish\b`)
var vodIndicTitle = regexp.MustCompile(`(?i)\b(?:prapancham|premakatha|hrudayam)\b`)
var vodGermanTitle = regexp.MustCompile(`(?i)\b(?:[ks]?einen?|keine[mnr]?|nicht|nichts)\b.*\b(?:sagen|machen|sehen|wissen|haben)\b`)

func vodLanguageDecision(row vodRecord, category, categoryLanguage string) string {
	language, original := explicitLanguage(row.Language), explicitLanguage(string(row.OriginalLanguage))
	if language != "" && original != "" && language != original {
		return "review"
	}
	if language == "drop" || original == "drop" {
		return "drop"
	}
	foreignCategory := explicitLanguage(categoryLanguage) == "drop" || labelLanguage(category) == "drop" ||
		nonEnglishMedia.MatchString(category) || vodRegionalLanguage.MatchString(category)
	if foreignCategory {
		if language == "keep" || original == "keep" || vodMixedLanguage.MatchString(category) || vodEnglishTag.MatchString(category) {
			return "review"
		}
		return "drop"
	}
	if language == "keep" || original == "keep" {
		return "keep"
	}
	if vodMixedLanguage.MatchString(category) || nonLatin(row.Name) ||
		strings.ContainsFunc(row.Name, func(r rune) bool { return unicode.In(r, unicode.Telugu, unicode.Kannada, unicode.Malayalam) }) ||
		vodIndicTitle.MatchString(row.Name) || vodGermanTitle.MatchString(normal(row.Name)) {
		return "review"
	}
	return "keep"
}

func vodReviewLabel(series bool, group string) string {
	if strings.TrimSpace(group) == "" {
		group = "Ungrouped"
	}
	if series {
		return "Series · " + group
	}
	return "Movies · " + group
}

func (v *vodLibrary) reviewAvailable(s *State, item Review) bool {
	provider := s.Providers[item.Provider]
	return provider != nil && provider.Enabled && provider.Kind == "xtream" &&
		accountAlert(provider, time.Now()) == "" && v.providers[item.Provider].account == vodAccount(provider)
}

func vodReviewDecision(rules map[string]string, item Review) string {
	if decision, ok := rules[item.ID]; ok {
		return decision
	}
	return rules[vodReviewPrefix+providerGroupID(item.Provider, item.Group)]
}

func (c *vodCandidate) reviewID() string {
	group := c.review
	if c.reviewCategory != "" {
		group = strings.SplitN(group, " · ", 2)[0] + "\x00" + c.reviewCategory
	}
	return vodReviewPrefix + providerGroupID(c.source.provider, group)
}

func (c *vodCandidate) reviewSourceRule() string {
	return c.reviewSourceRuleKey("stable:" + c.reviewKind() + c.reviewTitle)
}

func (c *vodCandidate) reviewSourceRuleKey(title string) string {
	return "vod-source:" + providerGroupID(c.source.provider, c.source.id+"\x00"+title)
}

func (c *vodCandidate) reviewKind() string {
	if c.series {
		return "series:"
	}
	return "movie:"
}

func (c *vodCandidate) reviewSourceDecision(rules map[string]string) string {
	if decision := rules[c.reviewSourceRule()]; decision != "" {
		return decision
	}
	if decision := rules[c.reviewSourceRuleKey(c.titleKey)]; decision != "" {
		return decision
	}
	undatedTitleKey := c.reviewKind() + "provider:" + c.source.provider + ":" + c.source.id
	if undatedTitleKey != c.titleKey {
		return rules[c.reviewSourceRuleKey(undatedTitleKey)]
	}
	return ""
}

func (v *vodLibrary) reviewCandidates(s *State, id string, visit func(Review, *vodCandidate)) {
	group, ok := v.reviews[id]
	if !ok || vodReviewDecision(s.Rules, group) != "" || !v.reviewAvailable(s, group) {
		return
	}
	for _, item := range v.providers[group.Provider].items {
		if item.review != "" && item.reviewID() == id && item.reviewSourceDecision(s.Rules) == "" {
			visit(group, &item)
		}
	}
}

func (a *App) vodReviewSources(s *State, id, search string) []reviewSourceView {
	rows := make([]reviewSourceView, 0)
	if a.vod == nil {
		return rows
	}
	a.vod.mu.RLock()
	defer a.vod.mu.RUnlock()
	a.vod.reviewCandidates(s, id, func(group Review, item *vodCandidate) {
		provider := s.Providers[group.Provider].Name
		if !strings.Contains(strings.ToLower(item.name+" "+group.Group+" "+provider), search) {
			return
		}
		row := reviewSourceView{ID: item.reviewSourceRule(), Name: item.name, Group: group.Group, Provider: provider, Language: "Uncertain", Reason: "The provider metadata and title do not establish the audio language"}
		if item.poster != "" {
			row.Logo = "/api/catalog/logo?" + (url.Values{"review": {id}, "source": {row.ID}}).Encode()
		}
		rows = append(rows, row)
	})
	return rows
}

func (a *App) vodReviewPoster(s *State, id, source string) string {
	if a.vod == nil {
		return ""
	}
	a.vod.mu.RLock()
	defer a.vod.mu.RUnlock()
	var poster string
	a.vod.reviewCandidates(s, id, func(_ Review, item *vodCandidate) {
		if item.reviewSourceRule() == source {
			poster = item.poster
		}
	})
	return poster
}

func (a *App) applyVODReviewSource(f reviewSourceAction) error {
	if f.Action != "keep" && f.Action != "drop" {
		return errors.New("VOD review titles can be kept or hidden, not assigned to live categories")
	}
	v := a.vod
	if v == nil {
		return errReviewNotFound
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	err := a.store.update(func(s *State) error {
		var label string
		v.reviewCandidates(s, f.Review, func(group Review, item *vodCandidate) {
			if item.reviewSourceRule() == f.Source {
				label = s.Providers[group.Provider].Name + " · " + item.name
			}
		})
		if label == "" {
			return errReviewNotFound
		}
		s.Rules[f.Source], s.RuleLabels[f.Source] = f.Action, label
		return nil
	})
	if err == nil {
		s, _ := a.store.snapshot()
		v.rebuild(s.Rules)
	}
	return err
}

func (v *vodLibrary) pendingReviews(s *State) []Review {
	if v == nil {
		return nil
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	var items []Review
	for _, item := range v.reviews {
		if vodReviewDecision(s.Rules, item) == "" && v.reviewAvailable(s, item) {
			items = append(items, item)
		}
	}
	return items
}

func (a *App) updateVODRule(id, decision string) error {
	v := a.vod
	if v == nil {
		return errReviewNotFound
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	err := a.store.update(func(s *State) error {
		if decision == "" {
			delete(s.Rules, id)
			delete(s.RuleLabels, id)
			return nil
		}
		item, ok := v.reviews[id]
		if !ok || vodReviewDecision(s.Rules, item) != "" || !v.reviewAvailable(s, item) {
			return errReviewNotFound
		}
		s.Rules[id] = decision
		s.RuleLabels[id] = s.Providers[item.Provider].Name + " · " + item.Group
		return nil
	})
	if err == nil {
		s, _ := a.store.snapshot()
		v.rebuild(s.Rules)
	}
	return err
}
