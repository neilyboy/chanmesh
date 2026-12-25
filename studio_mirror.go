package main

import (
	"compress/gzip"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"time"
)

// Explicit projections for BOTH decoding and writing. Never embed Provider
// or State: a future account field must not become part of the exchange.
type mirrorStream struct{ ID, Name, Group, TVG, Language string }
type mirrorProvider struct {
	Name                                            string
	Enabled                                         bool
	RefreshMinutes                                  int
	LastSuccess, LastGuideAttempt, LastGuideSuccess time.Time
	GuideError                                      string `json:",omitempty"`
	Streams                                         []mirrorStream
	Guide                                           map[string][]Programme
}
type mirrorCatalog struct {
	Providers map[string]*mirrorProvider
	Revision  uint64
}

func (c *mirrorCatalog) validate() (int, error) {
	count := 0
	for id, p := range c.Providers {
		if id == "" || p == nil {
			return 0, errors.New("invalid provider record")
		}
		if p.GuideError != "" {
			p.GuideError = "Guide unavailable"
		}
		count += len(p.Streams)
	}
	if count == 0 {
		return 0, errors.New("no sources")
	}
	return count, nil
}
func (c *mirrorCatalog) state() *State {
	s := newState()
	s.Revision = c.Revision
	for id, m := range c.Providers {
		p := &Provider{ID: id, Name: m.Name, Enabled: m.Enabled, RefreshMinutes: m.RefreshMinutes, LastSuccess: m.LastSuccess, LastGuideAttempt: m.LastGuideAttempt, LastGuideSuccess: m.LastGuideSuccess, GuideError: m.GuideError, Guide: m.Guide, Streams: make([]Source, len(m.Streams))}
		for j, v := range m.Streams {
			p.Streams[j] = Source{ID: v.ID, Provider: id, Name: v.Name, Group: v.Group, TVG: v.TVG, Language: v.Language}
		}
		s.Providers[id] = p
	}
	return s
}
func mirrorRead(dir, previous string) (*mirrorCatalog, string, error) {
	// Never call openStore on production: it creates tables and may migrate state.
	u := url.URL{Scheme: "file", Path: filepath.Join(dir, "chanmesh.db"), RawQuery: "mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(1500)"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, "", err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var marker string
	if err = db.QueryRow("SELECT hex(substr(payload,1,16)) FROM state WHERE id=1").Scan(&marker); err != nil {
		return nil, "", err
	}
	if marker == previous && previous != "" {
		return nil, marker, nil
	}
	key, err := os.ReadFile(filepath.Join(dir, "key"))
	if err != nil {
		return nil, "", err
	}
	box, err := storeBox(key)
	if err != nil {
		return nil, "", err
	}
	var c mirrorCatalog
	if err = (&Store{box: box}).readPayload(db.QueryRow("SELECT payload FROM state WHERE id=1"), &c); err != nil {
		return nil, "", err
	}
	if _, err = c.validate(); err != nil {
		return nil, "", err
	}
	return &c, marker, nil
}
func writeMirror(dir string, c *mirrorCatalog) error {
	n, err := c.validate()
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".update-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	z, _ := gzip.NewWriterLevel(f, gzip.BestSpeed)
	if err = json.NewEncoder(z).Encode(c); err != nil {
		return err
	}
	if err = z.Close(); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), filepath.Join(dir, "catalog.gz")); err != nil {
		return err
	}
	log.Printf("Mirror published: revision=%d providers=%d listings=%d", c.Revision, len(c.Providers), n)
	return nil
}
func runCatalogMirror(source, dir string) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	marker := ""
	for {
		c, next, err := mirrorRead(source, marker)
		if err == nil && c != nil {
			err = writeMirror(dir, c)
		}
		if err == nil {
			marker = next
			err = os.WriteFile(filepath.Join(dir, "checked"), []byte("ok"), 0600)
		}
		if err != nil {
			log.Printf("Mirror check failed (%T); retaining previous catalog", err)
		}
		if c != nil {
			c = nil
			debug.FreeOSMemory()
		}
		<-ticker.C
	}
}
func readMirror(dir string) (*mirrorCatalog, error) {
	f, err := os.Open(filepath.Join(dir, "catalog.gz"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	var c mirrorCatalog
	reader := json.NewDecoder(io.LimitReader(z, 768<<20))
	if err = reader.Decode(&c); err != nil {
		return nil, err
	}
	if reader.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("incomplete mirror")
	}
	_, err = c.validate()
	return &c, err
}
