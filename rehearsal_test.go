package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOfflineRehearsal(t *testing.T) {
	dir := t.TempDir()
	db, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	err = db.update(func(s *State) error {
		s.Providers = directoryFixture().Providers
		s.Providers["0"].Name = "EXCLUDED-fixture"
		s.Devices["EXCLUDED-user"] = [32]byte{}
		rebuild(s, now)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer db.db.Close()
	var before, after string
	marker := func(dst *string) {
		if db.db.QueryRow("select hex(payload) from state").Scan(dst) != nil {
			t.Fatal("state read failed")
		}
	}
	marker(&before)
	r, err := rehearseCatalog(dir, now)
	if err != nil {
		t.Fatal(err)
	}
	marker(&after)
	raw, _ := json.Marshal(r)
	if before != after || !r.InventoryExact || r.Listings != 10 || r.Devices != 1 || r.MalformedPlaylists != 0 || strings.Contains(string(raw), "EXCLUDED") {
		t.Fatalf("invalid rehearsal %s", raw)
	}
	empty := t.TempDir()
	if _, err := rehearseCatalog(empty, now); err == nil {
		t.Fatal("missing snapshot accepted")
	}
	if _, err := os.Stat(filepath.Join(empty, "chanmesh.db")); !os.IsNotExist(err) {
		t.Fatal("database created")
	}
}

func TestRehearsalDetectsReassignedChannel(t *testing.T) {
	before := newState()
	before.Categories["tv"] = &Category{Key: "tv"}
	before.Channels = []Channel{{ID: 1, Categories: []string{"tv"}, Sources: []Source{{ID: "a"}, {ID: "b"}}, Guide: []Programme{{Title: "demo"}}}}
	after := before.copyForUpdate()
	after.Channels[0].Sources = []Source{{ID: "x", Group: "Adult"}}
	after.Channels[0].Guide = nil
	r := rehearsalReport{}
	r.compare(newLineup(before, nil, time.Now()), newLineup(after, nil, time.Now()))
	if r.Reassigned != 1 || r.RestrictedEntries != 1 || r.LostGuide != 1 || r.LostBackup != 1 {
		t.Fatalf("missing safety signals: %+v", r)
	}
}
