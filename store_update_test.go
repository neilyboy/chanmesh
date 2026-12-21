package main

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func TestStoreUpdateKeepsPublishedSnapshotUnchanged(t *testing.T) {
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	if err := store.update(func(s *State) error {
		s.Providers["p"] = &Provider{Name: "Before", Streams: []Source{{ID: "p:1"}}, Guide: map[string][]Programme{"test": {{Title: "Guide"}}}}
		s.Categories["cat"] = &Category{Key: "cat", Order: 80}
		s.Channels = []Channel{{ID: 1, Categories: []string{"cat"}}}
		s.DeviceProfiles["test"] = []string{"cat"}
		s.DeviceVOD["test"] = vodProfile{Hidden: []string{"movies"}}
		s.alert(time.Now(), "original")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before, _ := store.snapshot()
	abort := errors.New("abort write")
	if err := store.update(func(s *State) error {
		s.Providers["p"].Name = "After"
		s.Providers["p"].Streams = []Source{{ID: "p:2"}}
		s.Categories["cat"].Order = 20
		s.Channels[0].Categories = []string{"other"}
		s.DeviceProfiles["test"][0] = "other"
		s.DeviceVOD["test"].Hidden[0] = "series"
		s.Alerts[0].Text = "changed"
		return abort
	}); !errors.Is(err, abort) {
		t.Fatalf("update returned %v, want %v", err, abort)
	}
	after, _ := store.snapshot()
	if before != after || before.Providers["p"].Name != "Before" || before.Providers["p"].Streams[0].ID != "p:1" ||
		before.Categories["cat"].Order != 80 || !slices.Equal(before.Channels[0].Categories, []string{"cat"}) ||
		before.DeviceProfiles["test"][0] != "cat" || before.DeviceVOD["test"].Hidden[0] != "movies" || before.Alerts[0].Text != "original" {
		t.Fatal("aborted update changed the published snapshot")
	}
}
