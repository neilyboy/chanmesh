package main

import (
	"testing"
	"time"
)

func TestFocusSignals(t *testing.T) {
	for _, tc := range []struct {
		s    Source
		flag int
		want bool
	}{
		{Source{Name: "US | ESPN Deportes"}, 2, true},
		{Source{Name: "ESPN 2 HD"}, 4, false},
		{Source{Name: "ESPN+ 117"}, 4, true},
		{Source{Name: "Sky Sports", TVG: "sky.uk"}, 1, true},
		{Source{Name: "Music Choice Hits"}, 8, true},
		{Source{Name: "MTV Live"}, 8, false},
		{Source{Name: "QVC 2"}, 16, true},
		{Source{Name: "Sports Center"}, 3, false},
	} {
		got := sourceFlags(tc.s, nil, "Sports")
		if (got&tc.flag != 0) != tc.want {
			t.Errorf("%s: flags %d", tc.s.Name, got)
		}
	}
	if sourceFlags(Source{Name: "World News"}, []Programme{{Title: "News", Language: "fr"}, {Title: "Headlines", Language: "fr"}}, "News")&2 == 0 {
		t.Fatal("missed guide language")
	}
}

func TestFocusProtection(t *testing.T) {
	i := studioIndex{groups: map[string]*studioGroup{"x": {Provider: "a"}, "y": {Provider: "a"}, "z": {Provider: "b"}}, draft: studioDraft{Routes: map[string]string{}}}
	c := &studioChannel{ID: "one", Sources: []studioSource{{Group: "x"}, {Group: "y"}}}
	d := &studioChannel{ID: "two", Sources: []studioSource{{Group: "x"}, {Group: "z"}}}
	i.rows = []*studioChannel{c, d}
	i.finishFocus()
	check := func(row *studioChannel, cat string, mask int, want string) {
		t.Helper()
		if got, _ := i.filtered(row, cat, "", mask); got != want {
			t.Errorf("got %s want %s", got, want)
		}
	}
	check(c, "News", 63, "Filtered")
	check(c, "Local TV", 255, "Local TV")
	check(c, "International", 255, "International")
	check(d, "News", 95, "News")
	check(d, "News", 159, "Filtered")
	check(d, "News", 512, "Filtered")
	i.draft.Routes["one"] = "News"
	check(c, "News", 1023, "News")
}

func TestFocusAliases(t *testing.T) {
	s := newState()
	s.Providers["a"] = &Provider{ID: "a", Enabled: true, Streams: []Source{
		{ID: "1", Name: "Fox Sports 1", TVG: "FS1.us"},
		{ID: "2", Name: "FS1 HD", TVG: "FS1.us"},
		{ID: "3", Name: "Fox Sports 2", TVG: "FS1.us"},
		{ID: "4", Name: "FS1 West", TVG: "FS1.us"},
		{ID: "5", Name: "FS1", TVG: "other"},
	}}
	idx := makeStudio(s, time.Now(), "")
	if len(idx.rows) != 4 {
		t.Fatalf("got %d, want 4", len(idx.rows))
	}
}
