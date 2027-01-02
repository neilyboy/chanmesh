package main

import (
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func signInApp(t *testing.T) (*App, http.Handler) {
	t.Helper()
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.db.Close() })
	app := &App{store: store, scheduler: &Scheduler{store: store, fetcher: newFetcher()}, admin: sha256.Sum256([]byte("fictional-admin-password")), tuner: DisabledTuner{}, vod: newVODLibrary()}
	return app, app.handler()
}

func signIn(t *testing.T, h http.Handler, password string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("POST", "/api/session", strings.NewReader(`{"Password":"`+password+`"}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestBrowserIsSentToSignInPage(t *testing.T) {
	_, h := signInApp(t)
	r := httptest.NewRequest("GET", "/studio.html", nil)
	r.Header.Set("Accept", "text/html,application/xhtml+xml")
	r.Header.Set("User-Agent", "Mozilla/5.0")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/login?next=%2Fstudio.html" {
		t.Fatalf("got %d to %q", w.Code, w.Header().Get("Location"))
	}
	if w.Header().Get("WWW-Authenticate") != "" {
		t.Fatal("a browser must not be shown the built-in password box")
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/login", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "<h1>Sign in</h1>") {
		t.Fatalf("sign-in page: %d", w.Code)
	}
}

func TestApiAnswersWithoutBrowserPrompt(t *testing.T) {
	_, h := signInApp(t)
	r := httptest.NewRequest("GET", "/api/state", nil)
	r.Header.Set("User-Agent", "Mozilla/5.0")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 401 || w.Header().Get("WWW-Authenticate") != "" {
		t.Fatalf("browser fetch: %d %q", w.Code, w.Header().Get("WWW-Authenticate"))
	}
	// Scripts still get the Basic challenge and can answer it.
	r = httptest.NewRequest("GET", "/api/state", nil)
	r.Header.Set("User-Agent", "curl/8.5.0")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 401 || !strings.HasPrefix(w.Header().Get("WWW-Authenticate"), "Basic ") {
		t.Fatalf("script: %d %q", w.Code, w.Header().Get("WWW-Authenticate"))
	}
	r = httptest.NewRequest("GET", "/api/workspace", nil)
	r.SetBasicAuth("admin", "fictional-admin-password")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("Basic credentials: %d", w.Code)
	}
}

func TestSignInSessionLifecycle(t *testing.T) {
	app, h := signInApp(t)
	if w := signIn(t, h, "not-the-password"); w.Code != 401 || len(w.Result().Cookies()) != 0 {
		t.Fatalf("wrong password: %d", w.Code)
	}
	w := signIn(t, h, "fictional-admin-password")
	if w.Code != 200 || len(w.Result().Cookies()) != 1 {
		t.Fatalf("sign in: %d %s", w.Code, w.Body)
	}
	cookie := w.Result().Cookies()[0]
	if cookie.Name != "chanmesh_session" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || strings.Contains(cookie.Value, "fictional") {
		t.Fatalf("cookie %+v", cookie)
	}
	get := func(c *http.Cookie) int {
		r := httptest.NewRequest("GET", "/api/workspace", nil)
		r.AddCookie(c)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if code := get(cookie); code != 200 {
		t.Fatalf("session request: %d", code)
	}
	stale := httptest.NewRequest("GET", "/api/workspace", nil)
	stale.SetBasicAuth("admin", "a-password-the-browser-remembered")
	stale.AddCookie(cookie)
	staleAnswer := httptest.NewRecorder()
	h.ServeHTTP(staleAnswer, stale)
	if staleAnswer.Code != 200 {
		t.Fatalf("session beside an old Basic password: %d", staleAnswer.Code)
	}
	forged := *cookie
	forged.Value = "99999999999." + strings.SplitN(cookie.Value, ".", 2)[1]
	if code := get(&forged); code != 401 {
		t.Fatalf("a changed expiry was accepted: %d", code)
	}
	// A page on another port of the same host cannot act with the session.
	r := httptest.NewRequest("PUT", "/api/settings", strings.NewReader(`{}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "http://example.com:8780")
	r.AddCookie(cookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if rec.Code != 403 {
		t.Fatalf("cross-origin write: %d", rec.Code)
	}
	// A restart keeps people signed in; a new password signs them out.
	restarted := &App{store: app.store, scheduler: app.scheduler, admin: app.admin, tuner: DisabledTuner{}, vod: newVODLibrary()}
	h = restarted.handler()
	if code := get(cookie); code != 200 {
		t.Fatalf("after restart: %d", code)
	}
	r = httptest.NewRequest("PUT", "/api/settings/password", strings.NewReader(`{"CurrentPassword":"fictional-admin-password","NewPassword":"another-fictional-password"}`))
	r.Header.Set("Content-Type", "application/json")
	r.AddCookie(cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if rec.Code != 200 || len(rec.Result().Cookies()) != 1 {
		t.Fatalf("password change: %d %s", rec.Code, rec.Body)
	}
	if code := get(cookie); code != 401 {
		t.Fatalf("old session after password change: %d", code)
	}
	if code := get(rec.Result().Cookies()[0]); code != 200 {
		t.Fatalf("this browser should stay signed in: %d", code)
	}
	r = httptest.NewRequest("DELETE", "/api/session", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if c := rec.Result().Cookies(); rec.Code != 200 || len(c) != 1 || c[0].MaxAge >= 0 {
		t.Fatalf("sign out: %d %+v", rec.Code, c)
	}
}

func TestSignInLocksAfterRepeatedFailures(t *testing.T) {
	app, h := signInApp(t)
	app.sessions.fails = map[string][]time.Time{"192.0.2.1": {time.Now(), time.Now(), time.Now(), time.Now(), time.Now()}}
	if w := signIn(t, h, "fictional-admin-password"); w.Code != http.StatusTooManyRequests {
		t.Fatalf("locked client: %d", w.Code)
	}
	app.sessions.fails["192.0.2.1"] = []time.Time{time.Now().Add(-16 * time.Minute)}
	if w := signIn(t, h, "fictional-admin-password"); w.Code != 200 {
		t.Fatalf("after the wait: %d", w.Code)
	}
}

func TestSignInNextStaysLocal(t *testing.T) {
	for in, want := range map[string]string{"/studio.html": "/studio.html", "//example.com": "/", "https://example.com": "/", "/login?next=/": "/", "": "/", "/\\example.com": "/"} {
		if got := signInNext(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestBrowserRememberedBasicPasswordDoesNotBypassSignIn(t *testing.T) {
	_, h := signInApp(t)
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept", "text/html,application/xhtml+xml")
	r.Header.Set("User-Agent", "Mozilla/5.0")
	r.SetBasicAuth("admin", "fictional-admin-password")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/login" {
		t.Fatalf("page: %d to %q", w.Code, w.Header().Get("Location"))
	}
	r = httptest.NewRequest("GET", "/api/workspace", nil)
	r.Header.Set("User-Agent", "Mozilla/5.0")
	r.SetBasicAuth("admin", "fictional-admin-password")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatalf("browser fetch with a remembered password: %d", w.Code)
	}
}
