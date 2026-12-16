package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func decodeAdminJob(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var payload struct{ Job string }
	if w.Code != http.StatusAccepted || json.Unmarshal(w.Body.Bytes(), &payload) != nil || payload.Job == "" {
		t.Fatalf("expected job acknowledgement: %d %s", w.Code, w.Body.String())
	}
	return payload.Job
}

func waitAdminJob(t *testing.T, a *App, id string) {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		w := httptest.NewRecorder()
		a.adminJobStatus(w, httptest.NewRequest("GET", "/api/jobs/"+id, nil))
		var result adminJob
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatalf("could not read job: %s", w.Body.String())
		}
		if result.Done {
			if result.Error != "" || result.Missing {
				t.Fatalf("job did not apply: %+v", result)
			}
			return
		}
	}
	t.Fatal("job timed out")
}

func TestAdminWorkspaceBatchesReviewAndBrowsesEmojiCategories(t *testing.T) {
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	if err := store.update(func(s *State) error {
		s.Providers["p"] = &Provider{ID: "p", Name: "Fixture", Enabled: true, Guide: map[string][]Programme{"example": {{Title: "Guide sample"}}}, Streams: []Source{
			{ID: "one", Provider: "p", Group: "US |", Name: "First Channel", TVG: "example"},
			{ID: "two", Provider: "p", Group: "US |", Name: "Second Channel"},
			{ID: "three", Provider: "p", Group: "US |", Name: "Third Channel"},
		}}
		rebuild(s, time.Now())
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	a := &App{store: store}
	call := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		a.api(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w
	}
	s, _ := store.snapshot()
	review := "unsorted:" + providerGroupID("p", "US |")
	c := s.Categories["unsorted"]
	if w := call("PUT", fmt.Sprintf("/api/categories/%d", c.Number), fmt.Sprintf(`{"Order":%d}`, c.Order)); w.Code != 200 || !strings.Contains(w.Body.String(), "unchanged") {
		t.Fatalf("no-op save was not skipped: %s", w.Body.String())
	}
	w := call("GET", "/api/review/sources?id="+review+"&q=first", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"total":1`) || !strings.Contains(w.Body.String(), "Guide sample") {
		t.Fatalf("review did not reveal the filtered source: %s", w.Body.String())
	}

	a.adminJobs.active = true
	create := decodeAdminJob(t, call("POST", "/api/categories", `{"Name":"⭐ Picks","Order":3}`))
	key := fmt.Sprintf("custom:%d", s.NextCategory)
	assign := decodeAdminJob(t, call("POST", "/api/review/source", fmt.Sprintf(`{"Review":%q,"Source":"one","Action":"category","Category":%q}`, review, key)))
	hide := decodeAdminJob(t, call("POST", "/api/review/source", fmt.Sprintf(`{"Review":%q,"Source":"two","Action":"drop"}`, review)))
	before, _ := store.snapshot()
	if before.Revision != s.Revision {
		t.Fatal("unsubmitted changes were already published")
	}
	a.applyAdminChanges()
	for _, id := range []string{create, assign, hide} {
		waitAdminJob(t, a, id)
	}
	next, _ := store.snapshot()
	if next.Revision != before.Revision+1 || len(next.Reviews) != 1 || next.Reviews[0].Count != 1 || next.Categories[key].Name != "⭐ Picks" {
		t.Fatal("expected one revision for the batch with one unresolved source")
	}
	playlist := string(playlistPayload(newLineup(next, nil, time.Now()), "http://fixture.test", "fixture", "token", ".ts"))
	if !strings.Contains(playlist, `group-title="⭐ Picks"`) || strings.Contains(playlist, "Second Channel") {
		t.Fatal("assigned or hidden source was exported incorrectly")
	}
	id := next.Identities["source:one"]
	move := decodeAdminJob(t, call("PUT", fmt.Sprintf("/api/channels/%d", id), `{"Category":"unsorted","Order":-1,"Hidden":true}`))
	waitAdminJob(t, a, move)
	next, _ = store.snapshot()
	ch := findChannel(next, id)
	if ch == nil || ch.Categories[0] != "unsorted" || channelOrder(next, *ch) != -1 || newLineup(next, nil, time.Now()).category(*ch) != nil {
		t.Fatal("channel move, order or visibility was not applied")
	}
}
