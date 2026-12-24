package main

import "testing"

func TestStudioChoices(t *testing.T) {
	i := studioIndex{draft: studioDraft{Routes: map[string]string{}}}
	c := &studioChannel{ID: "c", Sources: []studioSource{{Group: "a", Suggestion: "News"}, {Group: "b", Suggestion: "News"}}}
	check := func(want string) {
		t.Helper()
		if got, _ := i.placement(c); got != want {
			t.Fatalf("got %s, want %s", got, want)
		}
	}
	check("News")
	i.draft.Manual = true
	check("Review")
	i.draft.Routes["a"] = "Favorites"
	check("Favorites")
	i.draft.Routes["b"] = "Sports"
	check("Review")
	i.draft.Routes["c"] = "Hidden"
	check("Hidden")
}

func TestStudioSuggestions(t *testing.T) {
	for name, want := range map[string]string{"CNN": "News", "ESPN": "Sports", "HBO": "Movies", "NFL 012": "Events", "Mystery Station": "Review"} {
		if got, _ := studioCategory(Source{Name: name}, ""); got != want {
			t.Errorf("%s: got %s want %s", name, got, want)
		}
	}
}
