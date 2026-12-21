package main

import (
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"
)

type categoryAlias struct {
	Source, Name, Target string
}

type categoryMergeForm struct {
	Sources      []string
	Target, Name string
}

func categoryAliasName(name string) string {
	name = normal(name)
	for stripped := regionPrefix.ReplaceAllString(name, ""); stripped != name; stripped = regionPrefix.ReplaceAllString(name, "") {
		name = stripped
	}
	return name
}

func canMergeCategory(s *State, key string) bool {
	return manualCategory(s, key) && key != "247"
}

type categoryAliases struct {
	keys, names map[string]string
	categories  map[string]*Category
	exclusions  map[string]bool
}

func (s *State) categoryAliasIndex() categoryAliases {
	index := categoryAliases{keys: map[string]string{}, names: map[string]string{}, categories: s.Categories, exclusions: s.CategoryAliasExclusions}
	destinations := map[string]bool{}
	for _, rule := range s.CategoryAliases {
		index.keys[rule.Source] = rule.Target
		destinations[rule.Target] = true
		if rule.Name != "" {
			index.names[rule.Name] = rule.Target
		}
	}
	for key := range destinations {
		index.keys[key] = key
	}
	return index
}

func (a categoryAliases) target(key string) string {
	if target := a.keys[key]; target != "" {
		return target
	}
	if c := a.categories[key]; len(a.names) != 0 && !a.exclusions[key] && c != nil && c.Dynamic {
		if target := a.names[categoryAliasName(c.Name)]; target != "" {
			return target
		}
	}
	return key
}

func applyCategoryMerge(s *State, f categoryMergeForm, now time.Time) error {
	name := strings.TrimSpace(f.Name)
	if len(f.Sources) == 0 || (f.Target == "") == (name == "") || len(name) > 256 {
		return errors.New("select categories and choose an existing category or enter a new name")
	}
	aliases := s.categoryAliasIndex()
	if direct := aliases.keys[f.Target]; f.Target != "" && (!canMergeCategory(s, f.Target) || direct != "" && direct != f.Target) {
		return errors.New("choose an unmerged destination category")
	}
	if name != "" {
		for _, c := range s.Categories {
			if strings.EqualFold(categoryName(c), name) {
				return errors.New("that category already exists; select it as the destination")
			}
		}
	}
	destinations := map[string]bool{}
	for _, rule := range s.CategoryAliases {
		destinations[rule.Target] = true
	}
	selected := map[string]bool{}
	for _, key := range f.Sources {
		if selected[key] || !canMergeCategory(s, key) || destinations[key] || aliases.keys[key] != "" || key == f.Target {
			return errors.New("only unmerged categories that are not destinations can be selected")
		}
		selected[key] = true
		c := s.Categories[key]
		if match := categoryAliasName(c.Name); c.Dynamic && aliases.names[match] != "" && aliases.names[match] != f.Target {
			return errors.New("a matching category name already has a different destination")
		}
	}
	if name != "" {
		f.Target = "custom:" + strconv.Itoa(s.NextCategory)
		s.Categories[f.Target] = &Category{Key: f.Target, Name: name, Number: s.NextCategory, Order: 80, FirstSeen: now, LastSeen: now}
		s.NextCategory++
	}
	for _, key := range f.Sources {
		rule := categoryAlias{Source: key, Target: f.Target}
		if c := s.Categories[key]; c.Dynamic {
			rule.Name = categoryAliasName(c.Name)
		}
		s.CategoryAliases = append(s.CategoryAliases, rule)
		delete(s.CategoryAliasExclusions, key)
	}
	return nil
}

func removeCategoryAlias(s *State, source string) error {
	for i, rule := range s.CategoryAliases {
		if rule.Source == source {
			s.CategoryAliases = append(s.CategoryAliases[:i], s.CategoryAliases[i+1:]...)
			if rule.Name != "" {
				if s.CategoryAliasExclusions == nil {
					s.CategoryAliasExclusions = map[string]bool{}
				}
				s.CategoryAliasExclusions[source] = true
			}
			return nil
		}
	}
	return errors.New("category merge not found")
}

type categoryMergeSuggestion struct {
	Sources []string
	Target  string
}

func categoryMergeSuggestions(s *State) []categoryMergeSuggestion {
	aliases := s.categoryAliasIndex()
	destinations := map[string]bool{}
	for _, rule := range s.CategoryAliases {
		destinations[rule.Target] = true
	}
	groups := map[string][]*Category{}
	for _, c := range sortedCategories(s) {
		if direct := aliases.keys[c.Key]; !canMergeCategory(s, c.Key) || direct != "" && direct != c.Key {
			continue
		}
		parts := strings.Fields(categoryAliasName(categoryName(c)))
		if len(parts) > 1 && (parts[len(parts)-1] == "original" || parts[len(parts)-1] == "originals") {
			parts = parts[:len(parts)-1]
		}
		if len(parts) > 0 {
			name := strings.Join(parts, " ")
			groups[name] = append(groups[name], c)
		}
	}
	names := make([]string, 0, len(groups))
	for name := range groups {
		names = append(names, name)
	}
	sort.Strings(names)
	out := []categoryMergeSuggestion{}
	for _, name := range names {
		categories := groups[name]
		if len(categories) < 2 {
			continue
		}
		target := categories[0]
		for _, c := range categories[1:] {
			if !destinations[target.Key] && (destinations[c.Key] || categoryAliasName(categoryName(target)) != name && categoryAliasName(categoryName(c)) == name) {
				target = c
			}
		}
		result := categoryMergeSuggestion{Target: target.Key}
		for _, c := range categories {
			if c != target && !destinations[c.Key] {
				result.Sources = append(result.Sources, c.Key)
			}
		}
		if len(result.Sources) != 0 {
			out = append(out, result)
		}
	}
	return out
}
