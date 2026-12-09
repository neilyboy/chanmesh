package main

import (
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
