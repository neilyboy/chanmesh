package main

import (
	"crypto/sha256"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestReleaseScopeAndRollback(t *testing.T) {
	root := t.TempDir()
	db, err := openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	s := directoryFixture()
	s.Devices["one"] = sha256.Sum256([]byte("fixture"))
	s.Devices["two"] = s.Devices["one"]
	s.Categories["demo"] = &Category{Key: "demo", Name: "Original", Number: 7}
	s.Channels = []Channel{{ID: 42, Name: "Old name", Categories: []string{"demo"}, Sources: []Source{s.Providers["0"].Streams[2]}}}
	db.state = s
	a := App{store: db, admin: sha256.Sum256([]byte("admin-fixture"))}
	i := makeStudio(s, time.Now(), "")
	call := func(method, action string, rev uint64, want int) {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/studio/release?account=one", strings.NewReader(fmt.Sprintf(`{"Action":%q,"Revision":%d,"Draft":%d}`, action, rev, i.draft.Revision)))
		a.release(i, w, req)
		if w.Code != want {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	call("GET", "", 0, 200)
	call("POST", "publish", s.Revision, 200)
	call("POST", "publish", s.Revision, 409)
	db.db.Close()
	db, err = openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer db.db.Close()
	a.store = db
	s, _ = db.snapshot()
	if s.Edition == nil || s.EditionNumber != 1 {
		t.Fatal("not durable")
	}
	for _, user := range []string{"one", "two"} {
		for _, path := range []string{"/output/playlist", "/output/epg", "/player_api.php?action=get_live_categories", "/player_api.php?action=get_live_streams"} {
			r := httptest.NewRequest("GET", path, nil)
			r.SetBasicAuth(user, "fixture")
			w := httptest.NewRecorder()
			if path == "/output/playlist" {
				a.playlist(w, r)
			} else if path == "/output/epg" {
				a.epg(w, r)
			} else {
				a.xtream(w, r)
			}
			if w.Code != 200 {
				t.Fatal(w.Code)
			}
			original := strings.Contains(w.Body.String(), "Old name") || strings.Contains(w.Body.String(), "Original")
			if original != (user == "two") {
				t.Fatalf("incorrect %s response for %s: %.300s", path, user, w.Body.String())
			}
		}
	}
	if len(a.deviceActivity.exports["one"]) != 3 {
		t.Fatal("missing export checks")
	}
	l := deviceLineup(s, "one", time.Now())
	c := s.Channels[0]
	c.Name = "New identity"
	if l.display(c) != c.Name {
		t.Fatal("stale mapping reused")
	}
	l.allowed = map[string]bool{}
	if l.outputCategory(s.Channels[0]) != nil {
		t.Fatal("bypassed category filter")
	}
	call("POST", "rollback", s.Revision, 200)
	s, _ = db.snapshot()
	if s.Edition != nil || s.EditionNumber != 2 {
		t.Fatal("rollback failed")
	}
}

func TestEditionConservativeFollow(t *testing.T) {
	s := newState()
	original := &guideEdition{Labels: map[int]editionLabel{}, Folders: map[string]*Category{"x": {Key: "x"}}, Auto: map[string]string{"p\x00a": "x"}}
	s.Edition = original
	good := Source{Provider: "p", Group: "a", Name: "Demo"}
	other := Source{Provider: "p", Group: "b", Name: "Other"}
	s.Channels = []Channel{{ID: 1, Sources: []Source{good}}, {ID: 2, Sources: []Source{good, other}}, {ID: 3, Sources: []Source{good}, Categories: []string{"adult"}}}
	s.extendEdition()
	s.extendEdition()
	if len(original.Labels) != 0 || len(s.Edition.Labels) != 1 || s.Edition.Labels[1].Folder != "x" || s.EditionNumber != 1 {
		t.Fatal("incorrect automatic extension")
	}
}
