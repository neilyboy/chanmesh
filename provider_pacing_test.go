package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestProviderPacing(t *testing.T) {
	at := time.Now().UTC().Truncate(time.Second)
	for _, tc := range []struct {
		status int
		header string
		hours  int
	}{
		{429, "", 8}, {429, "60", 8}, {429, "43200", 12}, {503, at.Add(36 * time.Hour).Format(http.TimeFormat), 36}, {401, "", 24}, {403, "invalid", 24}, {500, "", 0},
	} {
		resp := &http.Response{StatusCode: tc.status, Header: http.Header{}}
		resp.Header.Set("Retry-After", tc.header)
		p := Provider{}
		p.honorWait(responseFailure("guide", resp, at))
		if tc.hours == 0 && !p.MetadataPause.IsZero() || tc.hours != 0 && !p.MetadataPause.Equal(at.Add(time.Duration(tc.hours)*time.Hour)) {
			t.Errorf("%+v => %s", tc, p.MetadataPause)
		}
	}
	for n, h := range []int{8, 2, 4, 8, 16, 24, 24} {
		p := Provider{LastGuideAttempt: at, GuideFailures: n}
		if n > 0 {
			p.GuideError = "offline"
		}
		if p.guideEligible().Sub(at) != time.Duration(h)*time.Hour {
			t.Errorf("failure %d: %s", n, p.guideEligible())
		}
	}
}

func TestCooldownAcrossJobsAndRestart(t *testing.T) {
	for _, kind := range []string{"guide", "catalog", "vod"} {
		t.Run(kind, func(t *testing.T) {
			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				if kind == "guide" && r.URL.Path != "/xmltv.php" {
					switch r.URL.Query().Get("action") {
					case "get_live_categories":
						fmt.Fprint(w, "[]")
					case "get_live_streams":
						fmt.Fprint(w, `[{"stream_id":2,"name":"Channel","epg_channel_id":"test"}]`)
					default:
						fmt.Fprint(w, `{"user_info":{"auth":1,"status":"Active"}}`)
					}
					return
				}
				w.Header().Set("Retry-After", "54000")
				w.WriteHeader(429)
			}))
			defer srv.Close()
			dir := t.TempDir()
			db, err := openStore(dir)
			if err != nil {
				t.Fatal(err)
			}
			p, err := updateProvider(nil, "demo", providerForm{Kind: "xtream", URL: srv.URL, Name: "Demo", Username: "demo", Password: "fixture", Enabled: true})
			if err != nil || p.RefreshMinutes != 180 {
				t.Fatalf("default: %v", err)
			}
			if err = db.update(func(s *State) error { s.Providers[p.ID] = p; return nil }); err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			start := time.Now()
			if kind == "vod" {
				newVODLibrary().refresh(ctx, db, newFetcher(), start)
			} else {
				_ = (&Scheduler{store: db, fetcher: newFetcher()}).refresh(ctx, p.ID, false)
			}
			if err = db.db.Close(); err != nil {
				t.Fatal(err)
			}
			db, err = openStore(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer db.db.Close()
			s, _ := db.snapshot()
			saved := s.Providers[p.ID]
			if saved.MetadataPause.Before(start.Add(15*time.Hour)) || saved.Next.Before(saved.MetadataPause) {
				t.Fatalf("pause missing: %s %s", saved.MetadataPause, saved.Next)
			}
			sch := &Scheduler{store: db, fetcher: newFetcher()}
			if sch.refresh(ctx, p.ID, true) == nil {
				t.Fatal("manual bypass")
			}
			_ = sch.refresh(ctx, p.ID, false)
			newVODLibrary().refresh(ctx, db, newFetcher(), time.Now())
			want := int32(1)
			if kind == "guide" {
				want = 4
			}
			if hits.Load() != want {
				t.Fatalf("got %d requests; expected %d", hits.Load(), want)
			}
		})
	}
}
func TestKeepLastGoodGuide(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<tv></tv>") }))
	defer srv.Close()
	p := &Provider{ID: "demo", Guide: map[string][]Programme{"test": {{Title: "Saved"}}}}
	err := newFetcher().getGuide(context.Background(), srv.URL, p, map[string]bool{"test": true}, time.Now())
	if err == nil || len(p.Guide["test"]) != 1 {
		t.Fatal("empty XML replaced saved guide")
	}
}
