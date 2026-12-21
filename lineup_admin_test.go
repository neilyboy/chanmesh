package main

import (
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestHiddenExplorerAndSourceActions(t *testing.T) {
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	if err := store.update(func(s *State) error {
		s.Devices["bedroom"] = sha256.Sum256([]byte("fixture"))
		s.DeviceHideIdleSlots["bedroom"] = true
		s.DeviceProfiles["bedroom"] = []string{"news"}
		s.Providers["a"] = &Provider{ID: "a", Enabled: true, Streams: []Source{
			{ID: "a1", Provider: "a", Name: "Anchor Channel", Group: "US News"},
			{ID: "a2", Provider: "a", Name: "Meridian Channel", Group: "France", URL: "http://fixture.test/private-path"},
			{ID: "a3", Provider: "a", Name: "Unrecognized Channel", Group: "Unidentified Package"},
			{ID: "a4", Provider: "a", Name: "NFHS 4: Off Air", Group: "US NFHS"},
			{ID: "a5", Provider: "a", Name: "Novel Channel", Group: "US | Specialty Package"},
			{ID: "a6", Provider: "a", Name: "Unplaced Channel", Group: "US |"},
		}}
		s.Providers["b"] = &Provider{ID: "b", Enabled: true, Streams: []Source{
			{ID: "b1", Provider: "b", Name: "Anchor Channel FHD", Group: "US News"},
		}}
		rebuild(s, time.Now())
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h := (&App{store: store, admin: sha256.Sum256([]byte("fixture-admin"))}).handler()
	request := func(method, path, body string, auth bool) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if auth {
			r.SetBasicAuth("admin", "fixture-admin")
		}
		h.ServeHTTP(w, r)
		return w
	}
	if w := request("GET", "/api/hidden", "", false); w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated explorer status = %d", w.Code)
	}
	read := func(filter string) map[string]hiddenSource {
		t.Helper()
		w := request("GET", "/api/hidden?"+filter, "", true)
		if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "private-path") {
			t.Fatalf("unexpected hidden response: %d %s", w.Code, w.Body)
		}
		var response struct{ Items []hiddenSource }
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		result := map[string]hiddenSource{}
		for _, row := range response.Items {
			result[row.ID] = row
		}
		return result
	}
	rows := read("")
	if rows["b1"].Reason != "backup" || rows["b1"].Canonical != "Anchor Channel" || rows["a2"].Reason != "language" ||
		rows["a3"].Reason != "review" || rows["a4"].ID != "" || rows["a5"].ID != "" || rows["a6"].ID != "" {
		t.Fatalf("unexpected default reasons: %+v", rows)
	}
	if got := read("device=bedroom"); got["a4"].Reason != "idle-toggle" || got["a5"].Reason != "category" {
		t.Fatalf("unexpected per-device reasons: %+v", got)
	}
	if got := read("device=bedroom&reason=category&q=novel&provider=a"); len(got) != 1 || got["a5"].ID != "a5" {
		t.Fatalf("unexpected filtered results: %+v", got)
	}
	s, _ := store.snapshot()
	if len(s.Reviews) != 2 || s.Categories["unsorted"] == nil {
		t.Fatal("expected an Unsorted category and a separate categorization review")
	}
	post := func(body string) {
		t.Helper()
		if w := request("POST", "/api/hidden", body, true); w.Code != http.StatusOK {
			t.Fatalf("hidden action: %d %s", w.Code, w.Body)
		}
	}
	post(`{"Source":"a3","Action":"category","Category":"news"}`)
	if got := read("device=bedroom"); got["a3"].ID != "" {
		t.Fatal("category assignment did not make the channel visible")
	}
	post(`{"Source":"a2","Action":"merge","Target":` + strconv.Itoa(rows["b1"].Channel) + `}`)
	if got := read(""); got["a2"].Reason != "backup" || got["a2"].Canonical != "Anchor Channel" {
		t.Fatalf("restored feed did not become a backup: %+v", got)
	}
	s, _ = store.snapshot()
	ch := findChannel(s, rows["b1"].Channel)
	if ch == nil || ch.Matches["a2"] != "forced" || len(ch.Sources) != 3 {
		t.Fatal("merged channel did not record how the source matched")
	}
}

func TestHiddenActionsRestoreSourceDroppedInReview(t *testing.T) {
	for _, action := range []string{"keep", "category", "merge"} {
		t.Run(action, func(t *testing.T) {
			now := time.Now()
			s := newState()
			s.Providers["p"] = &Provider{ID: "p", Name: "Fixture", Enabled: true, Streams: []Source{
				{ID: "reviewed", Provider: "p", Name: "Meridian Channel", Group: "US |"},
				{ID: "anchor", Provider: "p", Name: "Anchor Channel", Group: "US News"},
			}}
			rebuild(s, now)
			review := "unsorted:" + providerGroupID("p", "US |")
			if err := applyLiveReviewSource(s, reviewSourceAction{Review: review, Source: "reviewed", Action: "drop"}); err != nil {
				t.Fatal(err)
			}
			rebuild(s, now)
			r := httptest.NewRequest("GET", "/api/hidden?q=meridian", nil)
			rows, err := hiddenSources(s, r, now)
			if err != nil || len(rows) != 1 || rows[0].ID != "reviewed" {
				t.Fatalf("review Hide did not put the source in Hidden: %v %v", rows, err)
			}
			target := s.Identities["source:anchor"]
			category := ""
			if action == "category" {
				category = "news"
			}
			if err := applyHiddenSourceAction(s, "reviewed", action, category, target); err != nil {
				t.Fatal(err)
			}
			rebuild(s, now)
			rows, err = hiddenSources(s, r, now)
			if err != nil {
				t.Fatal(err)
			}
			if action == "merge" {
				if len(rows) != 1 || rows[0].Reason != "backup" || rows[0].Channel != target {
					t.Fatalf("source was not restored as a backup: %+v", rows)
				}
			} else if len(rows) != 0 {
				t.Fatalf("restored source still in Hidden: %+v", rows)
			} else if action == "category" {
				ch := findChannel(s, s.Identities["source:reviewed"])
				if ch == nil || ch.Categories[0] != category {
					t.Fatalf("source not assigned to %s: %+v", category, ch)
				}
			}
		})
	}
}

func TestLineupRulesSurviveProviderReplacement(t *testing.T) {
	s := newState()
	s.Categories["news"] = &Category{Key: "news", Name: "News", Number: 99, Order: 25}
	for _, rule := range []lineupRule{
		{Kind: "group", Pattern: "US | Specialty Package", Decision: "keep", Category: "news"},
		{Kind: "regex", Pattern: "^Demo", Decision: "drop"},
		{Kind: "network", Pattern: "NBC", Decision: "keep"},
	} {
		if err := saveLineupRule(s, rule); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"original", "replacement"} {
		s.Providers = map[string]*Provider{id: {ID: id, Enabled: true, Streams: []Source{
			{ID: id + "1", Provider: id, Name: "Unfamiliar Channel", Group: "UK | Specialty-Package"},
			{ID: id + "2", Provider: id, Name: "Demo Channel", Group: "US News"},
			{ID: id + "3", Provider: id, Name: "WNBC", Group: "Unidentified"},
		}}}
		rebuild(s, time.Now())
		l := newLineup(s, nil, time.Now())
		channels := l.channels()
		if len(channels) != 2 {
			t.Fatalf("%s: got %d visible channels", id, len(channels))
		}
		for _, c := range channels {
			src := c.Sources[0]
			switch src.ID {
			case id + "1":
				if l.category(c).Key != "news" || c.Placements[src.ID] != "group: specialty package" {
					t.Fatal("replacement did not inherit the category placement")
				}
			case id + "3":
				if c.Placements[src.ID] != "network: nbc" {
					t.Fatal("replacement did not inherit the network rule")
				}
			default:
				t.Fatal("regex hide rule was ignored")
			}
		}
	}
}
