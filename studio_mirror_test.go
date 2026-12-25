package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStudioMirror(t *testing.T) {
	src, exchange := t.TempDir(), t.TempDir()
	prod, err := openStore(src)
	if err != nil {
		t.Fatal(err)
	}
	defer prod.db.Close()
	at := time.Now().Add(-2 * time.Hour)
	err = prod.update(func(s *State) error {
		s.Providers = collectionFixture().Providers
		p := s.Providers["one"]
		p.LastSuccess = at
		p.Username = "EXCLUDED-user"
		p.Password = "EXCLUDED-secret"
		p.URL = "EXCLUDED-host"
		p.GuideError = "EXCLUDED-error"
		p.Streams[0].URL = "EXCLUDED-playback"
		p.Streams[0].Logo = "EXCLUDED-logo"
		p.Guide = map[string][]Programme{"station": {{Title: "Saved guide", Start: at, Stop: at.Add(time.Hour)}}}
		s.Rules = map[string]string{"EXCLUDED-rule": "disabled"}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	c, m, err := mirrorRead(src, "")
	if err != nil {
		t.Fatal(err)
	}
	if c2, _, err := mirrorRead(src, m); err != nil || c2 != nil {
		t.Fatal("unchanged revision read again", err)
	}
	if err := writeMirror(exchange, c); err != nil {
		t.Fatal(err)
	}
	clean, err := readMirror(exchange)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(clean)
	if strings.Contains(string(raw), "EXCLUDED") || !strings.Contains(string(raw), "Saved guide") {
		t.Fatal("unexpected projection")
	}
	draft, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer draft.db.Close()
	if _, err = draft.db.Exec("CREATE TABLE studio_draft (id INTEGER PRIMARY KEY, payload BLOB NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	first := makeStudio(collectionFixture(), at, "")
	first.store = draft
	first.draft.Focus = 95
	first.draft.Manual = true
	first.draft.Routes["retained"] = "Hidden"
	f := &studioFeed{current: first, dir: exchange}
	f.poll()
	if f.current == first || f.current.raw != 10 || !f.current.draft.Manual || f.current.draft.Focus != 95 || f.current.draft.Routes["retained"] != "Hidden" {
		t.Fatal("first import or draft failed")
	}
	err = prod.update(func(s *State) error {
		p := s.Providers["one"]
		p.LastSuccess = at.Add(time.Hour)
		p.Streams = append(p.Streams, Source{ID: "new", Provider: "one", Group: "New league", Name: "NHL 10"})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	c, _, err = mirrorRead(src, m)
	if err != nil || c == nil {
		t.Fatal("missed update", err)
	}
	if err = writeMirror(exchange, c); err != nil {
		t.Fatal(err)
	}
	f.poll()
	if f.current.raw != 11 || f.status.NewGroups != 1 || f.current.draft.Revision != 2 {
		t.Fatal("new group not discovered")
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/studio/edit", strings.NewReader(`{"Action":"clear","Revision":1}`))
	f.serve((*studioIndex).edit)(w, req)
	if w.Code != 409 {
		t.Fatal("accepted stale edit", w.Code)
	}
	good := f.current
	if err = os.WriteFile(filepath.Join(exchange, "catalog.gz"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	f.poll()
	if f.current != good || !f.status.Held {
		t.Fatal("bad data replaced last good guide")
	}
	for j := range good.providers {
		if good.providers[j].ID == "one" {
			good.providers[j].Enabled = true
			good.providers[j].Count = 100
		}
	}
	if f.replace(c) == nil || f.current != good {
		t.Fatal("accepted collapsed provider")
	}
}
