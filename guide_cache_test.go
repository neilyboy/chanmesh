package main

import (
	"bytes"
	"compress/gzip"
	"io"
	"time"
)

func (g *GuideCache) get(s *State, now time.Time, profile []string) ([]byte, []byte) {
	return g.getLineup(newLineup(s, profile, now), profile)
}

func (g *GuideCache) getLineup(l lineup, profile []string) ([]byte, []byte) {
	payload := g.guideFor(l, profile)
	r, err := gzip.NewReader(bytes.NewReader(payload.zipped))
	if err != nil {
		panic(err)
	}
	defer r.Close()
	raw, err := io.ReadAll(r)
	if err != nil {
		panic(err)
	}
	return raw, payload.zipped
}
