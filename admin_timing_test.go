package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestPrivateAdminTiming(t *testing.T) {
	if os.Getenv("CHANMESH_ADMIN_TIMING") == "" {
		t.Skip("set CHANMESH_ADMIN_TIMING to measure admin requests")
	}
	s, now, sources := loadPrivateCatalog(t)
	rebuild(s, now)
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	store.state = s
	a := &App{store: store}
	var id string
	for _, v := range s.Reviews {
		if strings.HasPrefix(v.ID, "provider-group:") {
			id = v.ID
			break
		}
	}
	if id == "" || s.Categories["sports"] == nil {
		t.Fatal("missing review or Sports category")
	}
	measure := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		w := httptest.NewRecorder()
		start := time.Now()
		a.api(w, r)
		t.Logf("%s %s: status=%d response=%s", method, path, w.Code, time.Since(start).Round(time.Millisecond))
		if w.Code < 200 || w.Code >= 300 {
			t.Fatalf("unexpected response: %s", w.Body.String())
		}
		return w
	}
	t.Logf("private catalog: sources=%d channels=%d", sources, len(s.Channels))
	c := s.Categories["sports"]
	edit, _ := json.Marshal(map[string]any{"Name": c.Override, "Order": c.Order, "Hidden": c.Hidden})
	measure("PUT", fmt.Sprintf("/api/categories/%d", c.Number), string(edit))
	started := time.Now()
	w := measure("POST", "/api/rules?async=1", fmt.Sprintf(`{"ID":%q,"Decision":"keep"}`, id))
	job := decodeAdminJob(t, w)
	waitAdminJob(t, a, job)
	t.Logf("review committed after %s", time.Since(started).Round(time.Millisecond))
}
