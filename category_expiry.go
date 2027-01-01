package main

import "time"

// Keep the scheduler and the catalog's deletion policy in sync. A retained
// alias or route may be old indefinitely; it isn't a reason to rebuild.
func protectedCategoryKeys(s *State, rules []compiledLineupRule) map[string]bool {
	assignable := make(map[string]bool)
	for _, rule := range rules {
		if rule.Category != "" {
			assignable[rule.Category] = true
		}
	}
	for _, key := range s.SourceCategories {
		assignable[key] = true
	}
	for _, key := range s.GroupRoutes {
		assignable[key] = true
	}
	for _, key := range s.ChannelCategories {
		assignable[key] = true
	}
	for _, rule := range s.CategoryAliases {
		assignable[rule.Source], assignable[rule.Target] = true, true
	}
	return assignable
}

func categorySweepDue(s *State, now time.Time) bool {
	var protected map[string]bool
	for key, c := range s.Categories {
		if c == nil || !c.Dynamic || now.Sub(c.LastSeen) < 24*time.Hour {
			continue
		}
		if protected == nil {
			protected = protectedCategoryKeys(s, prepareLineupRules(s.LineupRules))
		}
		if !protected[key] {
			return true
		}
	}
	return false
}
