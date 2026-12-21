package main

import (
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	peacockSource  = "provider:peacock original"
	peacockVariant = "provider:uk peacock original"
	peacockTarget  = "provider:peacock"
)

func peacockMergeFixture(now time.Time) *State {
	s := newState()
	s.Providers["p"] = &Provider{ID: "p", Enabled: true, Streams: []Source{
		{ID: "p:1", Provider: "p", Group: "EN | Peacock Original", Name: "Alpha Channel"},
		{ID: "p:2", Provider: "p", Group: "EN | UK | Peacock Original", Name: "Beta Channel"},
		{ID: "p:3", Provider: "p", Group: "US | Peacock", Name: "Gamma Channel"},
		{ID: "p:4", Provider: "p", Group: "US | News", Name: "Delta Channel"},
		{ID: "p:5", Provider: "p", Group: "EN | US | Peacock Original", Name: "Epsilon Channel"},
	}}
	rebuild(s, now)
	return s
}

func requireAliasCategory(t *testing.T, s *State, name, category string) {
	t.Helper()
	for _, ch := range s.Channels {
		if ch.Name == name {
			if !slices.Equal(ch.Categories, []string{category}) {
				t.Fatalf("%s categories = %v, want [%s]", name, ch.Categories, category)
			}
			return
		}
	}
	t.Fatalf("missing %s", name)
}

func TestDevicePlaylistFollowsCategoryAliasByName(t *testing.T) {
	now := time.Now()
	s := peacockMergeFixture(now)
	s.DeviceProfiles["box"] = []string{peacockVariant}
	playlist := func() string {
		return string(playlistPayload(deviceLineup(s, "box", now), "http://fixture.test", "box", "fixture", ".ts"))
	}
	requireAliasCategory(t, s, "Beta Channel", peacockVariant)
	if !strings.Contains(playlist(), "Beta Channel") {
		t.Fatal("the device did not receive its selected channel before the merge")
	}
	if err := applyCategoryMerge(s, categoryMergeForm{Sources: []string{peacockSource}, Target: peacockTarget}, now); err != nil {
		t.Fatal(err)
	}
	rebuild(s, now)
	requireAliasCategory(t, s, "Beta Channel", peacockTarget)
	if !strings.Contains(playlist(), `group-title="Peacock",Beta Channel`) {
		t.Fatal("the device lost its selected category after a name-only merge")
	}
}

func TestManualPlacementFollowsCategoryAliasByName(t *testing.T) {
	now := time.Now()
	s := peacockMergeFixture(now)
	var assigned int
	for _, ch := range s.Channels {
		if ch.Name == "Delta Channel" {
			assigned = ch.ID
		}
	}
	s.ChannelCategories[assigned] = peacockVariant
	rebuild(s, now)
	requireAliasCategory(t, s, "Delta Channel", peacockVariant)
	if err := applyCategoryMerge(s, categoryMergeForm{Sources: []string{peacockSource}, Target: peacockTarget}, now); err != nil {
		t.Fatal(err)
	}
	rebuild(s, now)
	requireAliasCategory(t, s, "Beta Channel", peacockTarget)
	requireAliasCategory(t, s, "Delta Channel", peacockTarget)

	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	store.state = s
	app := &App{store: store}
	w := httptest.NewRecorder()
	app.api(w, httptest.NewRequest("PUT", fmt.Sprintf("/api/channels/%d", assigned), strings.NewReader(`{"Category":"provider:uk peacock original"}`)))
	waitAdminJob(t, app, decodeAdminJob(t, w))
	s, _ = store.snapshot()
	requireAliasCategory(t, s, "Delta Channel", peacockTarget)
}

func TestCategoryUnmergeKeepsOtherSameNameAliases(t *testing.T) {
	now := time.Now()
	s := peacockMergeFixture(now)
	if err := applyCategoryMerge(s, categoryMergeForm{Sources: []string{peacockSource, peacockVariant}, Target: peacockTarget}, now); err != nil {
		t.Fatal(err)
	}
	rebuild(s, now)
	for _, name := range []string{"Alpha Channel", "Beta Channel", "Epsilon Channel"} {
		requireAliasCategory(t, s, name, peacockTarget)
	}
	dir := t.TempDir()
	store, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	store.state = s
	app := &App{store: store}
	w := httptest.NewRecorder()
	app.api(w, httptest.NewRequest("DELETE", "/api/category-merges", strings.NewReader(`{"Source":"provider:uk peacock original"}`)))
	waitAdminJob(t, app, decodeAdminJob(t, w))
	if err := store.db.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	s, _ = store.snapshot()
	rebuild(s, now)
	requireAliasCategory(t, s, "Beta Channel", peacockVariant)
	requireAliasCategory(t, s, "Alpha Channel", peacockTarget)
	requireAliasCategory(t, s, "Epsilon Channel", peacockTarget)
	if err := applyCategoryMerge(s, categoryMergeForm{Sources: []string{peacockVariant}, Target: peacockTarget}, now); err != nil {
		t.Fatal(err)
	}
	rebuild(s, now)
	requireAliasCategory(t, s, "Beta Channel", peacockTarget)
}
