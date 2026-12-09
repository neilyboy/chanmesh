package main

import "testing"

func TestPortableGroupRuleStripsOnlyTheProviderRegion(t *testing.T) {
	s := newState()
	if err := saveLineupRule(s, lineupRule{Kind: "group", Pattern: "US | UK Sports", Decision: "drop"}); err != nil {
		t.Fatal(err)
	}
	rule := prepareLineupRules(s.LineupRules)[0]
	if !rule.matches(Source{Group: "US | UK Sports"}) || rule.matches(Source{Group: "US Sports"}) {
		t.Fatal("rule did not distinguish UK Sports from generic Sports")
	}
}
