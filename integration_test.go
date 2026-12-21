package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neilyboy/chanmesh/internal/testprovider"
)

func TestManualRefreshReportsAndPersistsConnectionFailure(t *testing.T) {
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	offline := httptest.NewServer(http.NotFoundHandler())
	offline.Close()
	if err := store.update(func(s *State) error {
		s.Providers["offline"] = &Provider{ID: "offline", Name: "Offline fixture", Kind: "m3u", URL: offline.URL, Enabled: true, RefreshMinutes: 60}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	app := &App{store: store, scheduler: &Scheduler{store: store, fetcher: newFetcher()}, admin: sha256.Sum256([]byte("fictional-test-admin"))}
	r := httptest.NewRequest("POST", "/api/refresh/offline", strings.NewReader("{}"))
	r.SetBasicAuth("admin", "fictional-test-admin")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	app.handler().ServeHTTP(w, r)
	const failure = "metadata connection failed or timed out"
	var body map[string]string
	if w.Code != http.StatusBadRequest || json.Unmarshal(w.Body.Bytes(), &body) != nil || body["error"] != failure {
		t.Fatalf("expected refresh error, got %d %s", w.Code, w.Body)
	}
	s, _ := store.snapshot()
	p := s.Providers["offline"]
	if p.Error != failure || p.Failures != 1 || !p.Next.After(p.LastAttempt) {
		t.Fatalf("provider failure wasn't saved with backoff: %q, %d", p.Error, p.Failures)
	}
}

func TestSettingsHomeMarket(t *testing.T) {
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	const admin = "fictional-test-admin"
	app := &App{store: store, admin: sha256.Sum256([]byte(admin))}
	for _, tc := range []struct {
		body, market string
		status       int
	}{
		{`{"GuideDays":3,"ZIP":"99999"}`, "", 400},
		{`{"GuideDays":3,"ZIP":"99999","Market":"Peoria–Bloomington"}`, "Peoria–Bloomington", 200},
		{`{"GuideDays":3,"ZIP":" 61602 "}`, "Peoria–Bloomington", 200},
		{`{"GuideDays":3,"ZIP":"61602-1234"}`, "Peoria–Bloomington", 200},
		{`{"GuideDays":3,"Market":"Invented"}`, "", 400},
		{`{"GuideDays":3}`, "", 200},
	} {
		r := httptest.NewRequest("PUT", "/api/settings", strings.NewReader(tc.body))
		r.SetBasicAuth("admin", admin)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.handler().ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%s: got %d %s", tc.body, w.Code, w.Body)
		}
		if w.Code == 200 {
			s, _ := store.snapshot()
			if got := homeMarket(s.Settings); got != tc.market {
				t.Fatalf("market=%q, want %q", got, tc.market)
			}
		}
	}
	r := httptest.NewRequest("GET", "/api/markets?q=metmaora+il", nil)
	r.SetBasicAuth("admin", admin)
	w := httptest.NewRecorder()
	app.handler().ServeHTTP(w, r)
	var matches []string
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &matches) != nil ||
		len(matches) == 0 || matches[0] != "Peoria–Bloomington" {
		t.Fatalf("market search: HTTP %d, %s", w.Code, w.Body)
	}
}

func TestAdminPasswordStoreRejectsMismatchedCurrentState(t *testing.T) {
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	hash := sha256.Sum256([]byte("fixture-password"))
	if err := store.updateAdminPasswordHash(hash, func(s *State) bool { return s.AdminPasswordHash == nil }); err != nil {
		t.Fatal(err)
	}
	if err := store.updateAdminPasswordHash([32]byte{}, func(s *State) bool { return s.AdminPasswordHash == nil }); err == nil {
		t.Fatal("expected update to reject a mismatched current state")
	}
	state, _ := store.snapshot()
	if state.AdminPasswordHash == nil || *state.AdminPasswordHash != hash {
		t.Fatal("rejected update changed the stored hash")
	}
}

func TestAdminPasswordChangeSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	store, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	const original, updated = "fictional-test-admin", "updated-fixture-admin"
	app := &App{store: store, admin: sha256.Sum256([]byte(original))}
	if err := store.update(func(s *State) error { s.Settings.PublicURL = "https://example.invalid"; return nil }); err != nil {
		t.Fatal(err)
	}
	var catalogBefore []byte
	if err := store.db.QueryRow("SELECT payload FROM state WHERE id=1").Scan(&catalogBefore); err != nil {
		t.Fatal(err)
	}
	request := func(method, path, password, body string) int {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.SetBasicAuth("admin", password)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.handler().ServeHTTP(w, r)
		return w.Code
	}
	path := "/api/settings/password"
	if code := request("PUT", path, original, `{"CurrentPassword":"wrong","NewPassword":"updated-fixture-admin"}`); code != 400 {
		t.Fatalf("wrong current password: HTTP %d", code)
	}
	if code := request("PUT", path, original, `{"CurrentPassword":"fictional-test-admin","NewPassword":"updated-fixture-admin"}`); code != 200 {
		t.Fatalf("password change: HTTP %d", code)
	}
	var catalogAfter []byte
	if err := store.db.QueryRow("SELECT payload FROM state WHERE id=1").Scan(&catalogAfter); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(catalogBefore, catalogAfter) {
		t.Fatal("password change rewrote the catalog state payload")
	}
	verify := func() {
		if code := request("GET", "/api/state", original, ""); code != 401 {
			t.Fatalf("original password still accepted: HTTP %d", code)
		}
		if code := request("GET", "/api/state", updated, ""); code != 200 {
			t.Fatalf("new password not accepted: HTTP %d", code)
		}
	}
	verify()
	if err := store.db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.db.Close()
	app = &App{store: reopened, admin: sha256.Sum256([]byte(original))}
	verify()
}

func TestXtreamAccountMetadataAndAlerts(t *testing.T) {
	for _, status := range []string{"Active", "Expired", "Disabled"} {
		t.Run(status, func(t *testing.T) {
			var accountCalls atomic.Int32
			now := time.Now()
			expiry := now.Add(30 * 24 * time.Hour).Unix()
			if status == "Expired" {
				expiry = now.Add(-time.Hour).Unix()
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Query().Get("action") {
				case "":
					accountCalls.Add(1)
					fmt.Fprintf(w, `{"user_info":{"auth":1,"status":%q,"exp_date":%d,"active_cons":"1","max_connections":"3","is_trial":"1"}}`, status, expiry)
				default:
					io.WriteString(w, "[]")
				}
			}))
			defer server.Close()
			store, err := openStore(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer store.db.Close()
			p, err := updateProvider(nil, "fixture", providerForm{Name: "Fixture", Kind: "xtream", URL: server.URL, Username: "fixture", Password: "fixture", Enabled: true})
			if err != nil || p.MaxConnections != 0 {
				t.Fatalf("blank limit did not enable automatic mode: %v", err)
			}
			if err := store.update(func(s *State) error { s.Providers[p.ID] = p; return nil }); err != nil {
				t.Fatal(err)
			}
			scheduler := &Scheduler{store: store, fetcher: newFetcher()}
			if err := scheduler.refresh(context.Background(), p.ID, true); (err == nil) != (status == "Active") {
				t.Fatalf("unexpected refresh result: %v", err)
			}
			s, _ := store.snapshot()
			view := publicProvider(s.Providers[p.ID])
			if accountCalls.Load() != 1 || view.AccountMax != 3 || view.Active != 1 || view.Expiry != expiry || view.AccountStatus != status || !view.AccountTrial {
				t.Fatalf("account metadata missing: calls=%d, view=%+v", accountCalls.Load(), view)
			}
			if status != "Active" {
				want := "Fixture subscription has expired"
				if status == "Disabled" {
					want = "Fixture subscription is disabled"
				}
				for _, alert := range s.Alerts {
					if alert.Text == want {
						return
					}
				}
				t.Fatalf("missing alert %q", want)
			}
		})
	}
}

func TestProviderToDevice(t *testing.T) {
	dir := t.TempDir()
	store, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	scheduler := &Scheduler{store: store, fetcher: newFetcher(), wake: make(chan struct{}, 1)}
	app := &App{store: store, scheduler: scheduler, admin: sha256.Sum256([]byte("fictional-test-admin")), tuner: DisabledTuner{}}
	var media, conditional atomic.Int32
	now := time.Now()
	fixture := func(v string) *httptest.Server {
		upstream := testprovider.Handler(v, now)
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/live/") {
				media.Add(1)
			}
			if r.Header.Get("If-None-Match") != "" && r.Header.Get("If-Modified-Since") != "" {
				conditional.Add(1)
			}
			upstream.ServeHTTP(w, r)
		}))
	}
	p1, p2 := fixture("primary"), fixture("alternate")
	defer p1.Close()
	defer p2.Close()
	request := func(method, path, body, encoding, etag string, admin bool) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "http://chanmesh.test"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if encoding != "" {
			req.Header.Set("Accept-Encoding", encoding)
		}
		if etag != "" {
			req.Header.Set("If-None-Match", etag)
		}
		if admin {
			req.SetBasicAuth("admin", "fictional-test-admin")
		}
		w := httptest.NewRecorder()
		app.handler().ServeHTTP(w, req)
		return w
	}
	for i, f := range []*httptest.Server{p1, p2} {
		body, _ := json.Marshal(providerForm{Name: fmt.Sprintf("Synthetic %d", i+1), Kind: "xtream", URL: f.URL, Username: testprovider.Username, Password: testprovider.Password, Enabled: true, Priority: 10 - i})
		if r := request("POST", "/api/providers", string(body), "", "", true); r.Code != 200 {
			t.Fatalf("create provider: %d %s", r.Code, r.Body)
		}
	}
	state, _ := store.snapshot()
	for id := range state.Providers {
		if err := scheduler.refresh(context.Background(), id, false); err != nil {
			t.Fatal(err)
		}
	}
	state, _ = store.snapshot()
	if len(state.Channels) != 3 || len(state.Reviews) != 2 {
		t.Fatalf("channels=%d review=%d", len(state.Channels), len(state.Reviews))
	}
	first := state.Channels[0]
	if first.Name != "Northstar" || len(first.Sources) != 2 || len(first.Guide) != 5 {
		t.Fatalf("expected renamed schedule match: %s %d %d", first.Name, len(first.Sources), len(first.Guide))
	}
	p := *state.Providers[first.Sources[0].Provider]
	if err := scheduler.fetcher.ingest(context.Background(), &p, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if conditional.Load() != 3 || len(p.Streams) != 5 {
		t.Fatalf("conditional requests=%d, retained streams=%d", conditional.Load(), len(p.Streams))
	}
	if r := request("POST", "/api/refresh/"+p.ID, "{}", "", "", true); r.Code != 400 {
		t.Fatalf("manual refresh did not respect cooldown: %d", r.Code)
	}

	r := request("POST", "/api/devices", `{"Name":"Demo tablet","Username":"demo-tablet"}`, "", "", true)
	var creds map[string]string
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &creds) != nil || creds["password"] == "" {
		t.Fatal("creating device failed")
	}
	q := url.Values{"username": {creds["username"]}, "password": {creds["password"]}}.Encode()
	r = request("GET", "/output/m3u?"+q, "", "", "", false)
	if r.Code != 200 || !strings.Contains(r.Body.String(), `tvg-id="chanmesh.1"`) || !strings.Contains(r.Body.String(), "/output/epg?") ||
		!strings.Contains(r.Body.String(), "http://chanmesh.test/live/") || strings.Contains(r.Body.String(), testprovider.Password) || strings.Contains(r.Body.String(), "Foreign station") {
		t.Fatalf("unexpected playlist: %d %s", r.Code, r.Body)
	}
	r = request("GET", "/xmltv.php?"+q, "", "gzip", "", false)
	if r.Code != 200 || r.Header().Get("Content-Encoding") != "gzip" || r.Header().Get("ETag") == "" {
		t.Fatal("XMLTV missing gzip or ETag")
	}
	zr, err := gzip.NewReader(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	guide, err := io.ReadAll(zr)
	_ = zr.Close()
	if err != nil || strings.Count(string(guide), `<channel id="chanmesh.1"`) != 1 || !strings.Contains(string(guide), `channel="chanmesh.1"`) {
		t.Fatal("guide ID or programme mismatch")
	}
	if w := request("GET", "/xmltv.php?"+q, "", "gzip", r.Header().Get("ETag"), false); w.Code != 304 || w.Body.Len() != 0 {
		t.Fatalf("XMLTV not conditional: %d", w.Code)
	}
	if w := request("GET", "/xmltv.php?"+q, "", "gzip;q=0", "", false); w.Code != 200 || w.Header().Get("Content-Encoding") != "" {
		t.Fatal("gzip refusal not respected")
	} else {
		sum := sha256.Sum256(guide)
		if !bytes.Equal(w.Body.Bytes(), guide) || w.Header().Get("ETag") != fmt.Sprintf("\"%x\"", sum[:16]) ||
			w.Header().Get("Content-Length") != strconv.Itoa(len(guide)) {
			t.Fatal("uncompressed guide bytes, ETag or content length do not match")
		}
		if cached := request("HEAD", "/xmltv.php?"+q, "", "", w.Header().Get("ETag"), false); cached.Code != 304 || cached.Body.Len() != 0 {
			t.Fatalf("uncompressed guide HEAD was not conditional: %d", cached.Code)
		}
	}
	if w := request("GET", "/player_api.php?"+q+"&action=get_live_streams", "", "", "", false); w.Code != 200 || !strings.Contains(w.Body.String(), `"epg_channel_id":"chanmesh.1"`) {
		t.Fatal("Xtream stream export failed")
	}
	if w := request("GET", "/player_api.php?"+q+"&action=get_short_epg&stream_id=1&limit=1", "", "", "", false); w.Code != 200 || strings.Count(w.Body.String(), `"title"`) != 1 {
		t.Fatal("Xtream short EPG failed")
	}
	if w := request("GET", "/stream/1.ts?"+q, "", "", "", false); w.Code != 503 || media.Load() != 0 {
		t.Fatal("phase 1 opened a stream")
	}
	if w := request("GET", "/api/state", "", "", "", true); w.Code != 200 || strings.Contains(w.Body.String(), testprovider.Password) {
		t.Fatal("admin state exposes provider credentials")
	}
	if w := request("PUT", "/api/devices/"+creds["username"], `{"Categories":[]}`, "", "", true); w.Code != 200 {
		t.Fatalf("save empty device profile: %d %s", w.Code, w.Body)
	}
	for _, path := range []string{"/output/m3u?", "/xmltv.php?", "/player_api.php?action=get_live_streams&"} {
		if w := request("GET", path+q, "", "", "", false); w.Code != 200 || strings.Contains(w.Body.String(), "chanmesh.1") {
			t.Fatalf("empty profile leaked a channel on %s: %d", path, w.Code)
		}
	}
	if w := request("GET", "/stream/1.ts?"+q, "", "", "", false); w.Code != 404 {
		t.Fatalf("profile did not restrict playback: %d", w.Code)
	}
	restore, _ := json.Marshal(map[string][]string{"Categories": first.Categories})
	if w := request("PUT", "/api/devices/"+creds["username"], string(restore), "", "", true); w.Code != 200 {
		t.Fatalf("save selected categories: %d %s", w.Code, w.Body)
	}
	if w := request("GET", "/xmltv.php?"+q, "", "", "", false); w.Code != 200 || !strings.Contains(w.Body.String(), "chanmesh.1") {
		t.Fatal("selected category did not restore its guide")
	}
	if w := request("PUT", "/api/devices/"+creds["username"], `{"Categories":null}`, "", "", true); w.Code != 200 {
		t.Fatalf("restore default profile: %d %s", w.Code, w.Body)
	}

	splitBody, _ := json.Marshal(map[string]any{"Channel": first.ID, "Source": first.Sources[1].ID})
	if w := request("POST", "/api/split", string(splitBody), "", "", true); w.Code != 200 {
		t.Fatalf("split: %d", w.Code)
	}
	state, _ = store.snapshot()
	if ch := findChannel(state, first.ID); ch == nil || len(ch.Sources) != 1 {
		t.Fatal("split failed to keep original ID")
	}
	if w := request("POST", "/api/merge", fmt.Sprintf(`{"Target":%d,"Other":%d}`, first.ID, state.NextChannel-1), "", "", true); w.Code != 200 {
		t.Fatalf("merge: %d", w.Code)
	}
	if w := request("DELETE", "/api/devices/"+creds["username"], "{}", "", "", true); w.Code != 200 {
		t.Fatal("device deletion failed")
	}
	if w := request("GET", "/output/m3u?"+q, "", "", "", false); w.Code != 401 {
		t.Fatal("revoked device retained access")
	}
	for _, name := range []string{"chanmesh.db", "chanmesh.db-wal"} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), testprovider.Password) || strings.Contains(string(raw), creds["password"]) {
			t.Fatal("database stored cleartext credentials")
		}
	}
	reopened, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.db.Close()
	loaded, _ := reopened.snapshot()
	if len(loaded.Channels) != 3 || loaded.Channels[0].ID != first.ID {
		t.Fatal("persisted lineup did not reopen")
	}

	for i, decision := range []string{"keep", "drop"} {
		w := request("GET", "/api/review", "", "", "", true)
		var queue struct {
			Total int
			Items []Review
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &queue) != nil || queue.Total != 2-i || len(queue.Items) != queue.Total {
			t.Fatalf("unexpected review queue: %d %s", w.Code, w.Body)
		}
		id := queue.Items[0].ID
		body := fmt.Sprintf(`{"ID":%q,"Decision":%q}`, id, decision)
		if w := request("POST", "/api/rules", body, "", "", true); w.Code != 200 {
			t.Fatalf("resolve review: %d %s", w.Code, w.Body)
		}
		body = fmt.Sprintf(`{"ID":%q,"Decision":%q}`, id, []string{"drop", "keep"}[i])
		if w := request("POST", "/api/rules", body, "", "", true); w.Code != 404 {
			t.Fatalf("stale review decision: %d %s", w.Code, w.Body)
		}
		state, _ = store.snapshot()
		if state.Rules[id] != decision || len(state.Reviews) != 1-i {
			t.Fatalf("stale decision changed the saved rule or queue for %q", id)
		}
	}
}

func TestPublicGuideDialRejectsPrivateDNSAnswersAndPinsPublicIP(t *testing.T) {
	for _, answers := range [][]string{
		{"192.168.0.1"}, {"::ffff:127.0.0.1"}, {"169.254.169.254"}, {"fe80::1"}, {"1.1.1.1", "fc00::1"}, {"1.1.1.1"},
	} {
		didDial := false
		lookup := func(_ context.Context, _, host string) ([]netip.Addr, error) {
			if host != "guide.test" {
				t.Fatalf("unexpected lookup of %q", host)
			}
			var ips []netip.Addr
			for _, ip := range answers {
				ips = append(ips, netip.MustParseAddr(ip))
			}
			return ips, nil
		}
		dial := func(_ context.Context, _, addr string) (net.Conn, error) {
			didDial = true
			if addr != "1.1.1.1:443" {
				t.Fatalf("dial was not pinned to the checked IP: %q", addr)
			}
			client, peer := net.Pipe()
			peer.Close()
			return client, nil
		}
		conn, err := dialPublicGuide(context.Background(), "tcp", "guide.test:443", lookup, dial)
		wantDial := len(answers) == 1 && answers[0] == "1.1.1.1"
		if didDial != wantDial || (err == nil) != wantDial {
			t.Fatalf("DNS answers %v: dial=%t, err=%v", answers, didDial, err)
		}
		if conn != nil {
			conn.Close()
		}
	}
}

func TestProxiedGuideChecksRedirectBeforeSending(t *testing.T) {
	for _, tc := range []struct {
		name, origin, target string
		wantHits             int32
	}{
		{"public redirect", "http://192.0.2.1", "http://192.0.2.2", 2},
		{"blocked private redirect", "http://192.0.2.1", "http://127.0.0.1", 1},
		{"local origin", "http://127.0.0.1", "http://127.0.0.2", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if hits.Add(1) == 1 {
					if r.URL.String() != tc.origin+"/xmltv.php" {
						t.Errorf("unexpected proxy origin: %s", r.URL)
					}
					http.Redirect(w, r, tc.target+"/guide.xml", http.StatusFound)
					return
				}
				if r.URL.String() != tc.target+"/guide.xml" {
					t.Errorf("unexpected proxy destination: %s", r.URL)
				}
				io.WriteString(w, "<tv></tv>")
			}))
			defer server.Close()
			proxy, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			f := newFetcher()
			f.client.Transport = &http.Transport{Proxy: http.ProxyURL(proxy)}
			err = f.getGuide(context.Background(), tc.origin+"/xmltv.php", &Provider{ID: "fixture"}, nil, time.Now())
			if tc.wantHits == 1 {
				if err == nil || err.Error() != "guide redirect resolves to a private or local address (redirects: 302 → "+tc.target+")" {
					t.Fatalf("expected blocked redirect, got %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if got := hits.Load(); got != tc.wantHits {
				t.Fatalf("proxy received %d requests, want %d", got, tc.wantHits)
			}
		})
	}
}

func TestGuideRedirects(t *testing.T) {
	now := time.Now().UTC()
	const credentials = "?username=fixture-user&password=fixture-pass"
	var externalHits atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		externalHits.Add(1)
		if r.URL.Query().Has("username") || r.URL.Query().Has("password") || r.Referer() != "" {
			t.Error("redirect forwarded credentials to a different origin")
		}
		http.Error(w, "fixture upstream error", http.StatusBadGateway)
	}))
	defer destination.Close()
	externalURL := strings.Replace(destination.URL, "127.0.0.1", "localhost", 1)
	xmltv := fmt.Sprintf(`<tv><programme channel="fixture" start="%s" stop="%s"><title>Fictional Show</title></programme></tv>`,
		now.Format(time.RFC3339), now.Add(time.Hour).Format(time.RFC3339))
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/xmltv.php":
			http.Redirect(w, r, "/final", http.StatusFound)
		case "/panel/xmltv.php":
			if cookie, err := r.Cookie("guide_session"); err != nil || cookie.Value != "fixture-session" {
				http.SetCookie(w, &http.Cookie{Name: "guide_session", Value: "fixture-session", Path: "/panel/"})
				http.Redirect(w, r, "xmltv.php", http.StatusFound)
				return
			}
			if r.URL.Query().Get("password") != "fixture-pass" {
				t.Error("relative self-redirect lost credentials")
			}
			io.WriteString(w, xmltv)
		case "/signed":
			http.Redirect(w, r, "/signed-final?z=%2f&username=fixture-user&password=fixture-pass&a=x%20y", http.StatusFound)
		case "/signed-final":
			if r.URL.RawQuery != "z=%2f&username=fixture-user&password=fixture-pass&a=x%20y" {
				t.Error("signed redirect query was rewritten")
			}
			io.WriteString(w, xmltv)
		case "/final":
			if r.URL.Query().Get("username") != "fixture-user" || r.URL.Query().Get("password") != "fixture-pass" || r.Referer() != "" {
				t.Error("same-origin redirect did not retain credentials safely")
			}
			io.WriteString(w, xmltv)
		case "/external":
			http.Redirect(w, r, externalURL, http.StatusFound)
		case "/external-with-credentials":
			http.Redirect(w, r, externalURL+credentials, http.StatusFound)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/missing":
			w.WriteHeader(http.StatusFound)
		case "/invalid":
			w.Header().Set("Location", "/%zz?token=fixture-token")
			w.WriteHeader(http.StatusFound)
		case "/diagnostic/xmltv.php":
			http.Redirect(w, r, "../diagnostic/unknown-path-token?token=fixture-token", http.StatusFound)
		case "/diagnostic/unknown-path-token":
			w.WriteHeader(http.StatusFound)
		}
	}))
	defer origin.Close()
	for _, tc := range []struct{ path, want string }{
		{"/xmltv.php", ""},
		{"/panel/xmltv.php", ""},
		{"/signed", ""},
		{"/external", "guide HTTP 502 (redirects: 302 → " + externalURL + ")"},
		{"/external-with-credentials", "guide redirect would send credentials to a different origin (redirects: 302 → " + externalURL + ")"},
		{"/loop", "guide redirect limit exceeded (redirects: 302 → " + origin.URL + strings.Repeat(" → 302 → "+origin.URL, 3) + ")"},
		{"/missing", "guide HTTP 302 (redirects: 302 (no Location))"},
		{"/invalid", "guide connection failed or timed out (redirects: 302 (invalid Location))"},
		{"/diagnostic/xmltv.php", "guide HTTP 302 (redirects: 302 → " + origin.URL + " → 302 (no Location))"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			p := &Provider{ID: "fixture"}
			err := newFetcher().getGuide(context.Background(), origin.URL+tc.path+credentials, p, map[string]bool{"fixture": true}, now)
			if tc.want == "" {
				if err != nil || len(p.Guide["fixture"]) != 1 {
					t.Fatalf("guide redirect failed: %v", err)
				}
			} else if err == nil || err.Error() != tc.want {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
		})
	}
	if externalHits.Load() != 1 {
		t.Fatalf("unexpected requests to redirect destination: %d", externalHits.Load())
	}
}

func TestGuideFollowsPublicStaticXMLRedirect(t *testing.T) {
	const origin = "http://192.0.2.1/xmltv.php?username=fixture-user&password=fixture-pass"
	const target = "http://192.0.2.2/epg.xml"
	now := time.Now().UTC()
	var hits atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch hits.Add(1) {
		case 1:
			if r.URL.String() != origin {
				t.Errorf("unexpected guide origin: %s", r.URL)
			}
			http.SetCookie(w, &http.Cookie{Name: "guide_session", Value: "fixture-session", Path: "/"})
			http.Redirect(w, r, target, http.StatusFound)
		case 2:
			if r.URL.String() != target || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.Referer() != "" {
				t.Error("static guide request changed the URL or forwarded origin credentials")
			}
			fmt.Fprintf(w, `<tv><programme channel="fixture" start="%s" stop="%s"><title>Fictional Show</title></programme></tv>`,
				now.Format(time.RFC3339), now.Add(time.Hour).Format(time.RFC3339))
		default:
			t.Error("unexpected additional request to the guide proxy")
			http.NotFound(w, r)
		}
	}))
	defer proxy.Close()
	proxyURL, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	f := newFetcher()
	f.client.Transport = &http.Transport{Proxy: http.ProxyURL(proxyURL)}
	p := &Provider{ID: "fixture"}
	err = f.getGuide(context.Background(), origin, p, map[string]bool{"fixture": true}, now)
	if err != nil || hits.Load() != 2 || len(p.Guide["fixture"]) != 1 {
		t.Fatalf("static guide was not loaded: requests=%d programmes=%d err=%v", hits.Load(), len(p.Guide["fixture"]), err)
	}
}

func TestGuideSameHostHTTPSUpgradeOnDifferentPort(t *testing.T) {
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("username") != "fixture-user" || r.URL.Query().Get("password") != "fixture-pass" || r.Referer() != "" {
			t.Error("same-host HTTPS redirect lost credentials or forwarded Referer")
		}
		io.WriteString(w, "<tv></tv>")
	}))
	defer target.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/guide.xml", http.StatusFound)
	}))
	defer origin.Close()
	f := newFetcher()
	f.client.Transport = target.Client().Transport
	if err := f.getGuide(context.Background(), origin.URL+"/xmltv.php?username=fixture-user&password=fixture-pass", &Provider{ID: "fixture"}, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestM3UWithExplicitGuide(t *testing.T) {
	now := time.Now().UTC()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index":
			fmt.Fprintf(w, `#EXTM3U url-tvg="http://invalid.test/ignore"
#EXTINF:-1 group-title="EN | News, National" tvg-id="good.test",Example News
http://media.invalid/watch
#EXTINF:-1 group-title="Latino",Example Spanish
http://media.invalid/spanish
`)
		case "/guide":
			fmt.Fprintf(w, `<tv><programme channel="good.test" start="%s" stop="%s"><title>Good Morning</title></programme></tv>`, now.Format("20060102150405 -0700"), now.Add(time.Hour).Format("20060102150405 -0700"))
		default:
			t.Error("unexpected metadata path")
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	p := Provider{ID: "p", Kind: "m3u", URL: server.URL + "/index", EPG: server.URL + "/guide"}
	if err := newFetcher().ingest(context.Background(), &p, now); err != nil {
		t.Fatal(err)
	}
	if len(p.Streams) != 2 || p.Streams[0].Name != "Example News" && p.Streams[1].Name != "Example News" || len(p.Guide["good.test"]) != 1 {
		t.Fatal("M3U/guide metadata did not parse")
	}
}
