package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Admin sign-in for people. Scripts and other services keep using HTTP Basic
// with the same password; browsers get a page and a session cookie instead of
// the browser's built-in prompt.

const sessionDays = 180

type adminSessions struct {
	once     sync.Once
	fallback [32]byte
	mu       sync.Mutex
	fails    map[string][]time.Time
}

func (a *App) sessionCookie() string {
	// Cookies are shared across ports on one host, so a separate Guide Studio
	// service must not overwrite the main session.
	if a.studioOnly {
		return "chanmesh_studio_session"
	}
	return "chanmesh_session"
}

// sessionKey changes whenever the admin password changes, which signs every
// browser out.
func (a *App) sessionKey(state *State) []byte {
	base := a.store.sessionKey
	if base == ([32]byte{}) {
		a.sessions.once.Do(func() { _, _ = rand.Read(a.sessions.fallback[:]) })
		base = a.sessions.fallback
	}
	password := a.admin
	if state.AdminPasswordHash != nil {
		password = *state.AdminPasswordHash
	}
	m := hmac.New(sha256.New, base[:])
	m.Write(password[:])
	return m.Sum(nil)
}

func (a *App) signSession(state *State, expires string) string {
	m := hmac.New(sha256.New, a.sessionKey(state))
	m.Write([]byte("v1." + expires))
	return hex.EncodeToString(m.Sum(nil))
}

func (a *App) validSession(state *State, r *http.Request) bool {
	c, err := r.Cookie(a.sessionCookie())
	if err != nil {
		return false
	}
	expires, sig, ok := strings.Cut(c.Value, ".")
	if !ok {
		return false
	}
	at, err := strconv.ParseInt(expires, 10, 64)
	if err != nil || time.Now().Unix() > at {
		return false
	}
	return hmac.Equal([]byte(sig), []byte(a.signSession(state, expires)))
}

// adminRequest accepts a signed-in browser or Basic credentials from a script.
func (a *App) adminRequest(state *State, r *http.Request) bool {
	// A browser keeps offering a Basic password it remembers from an older
	// version, which would make Sign out meaningless, so a browser is only
	// ever admitted by its session.
	if !fromBrowser(r) {
		if name, pass, ok := r.BasicAuth(); ok && name == "admin" && a.validAdminPassword(state, pass) {
			return true
		}
	}
	return a.validSession(state, r)
}

// fromBrowser reports whether a browser made the request. Plain LAN HTTP
// carries no fetch metadata, so the agent name is the only signal.
func fromBrowser(r *http.Request) bool {
	return strings.Contains(r.Header.Get("User-Agent"), "Mozilla/")
}

func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func (a *App) startSession(w http.ResponseWriter, r *http.Request, state *State) {
	expires := strconv.FormatInt(time.Now().Add(sessionDays*24*time.Hour).Unix(), 10)
	http.SetCookie(w, &http.Cookie{Name: a.sessionCookie(), Value: expires + "." + a.signSession(state, expires), Path: "/",
		HttpOnly: true, Secure: isHTTPS(r), SameSite: http.SameSiteLaxMode, MaxAge: sessionDays * 24 * 3600})
}

func (a *App) endSession(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: a.sessionCookie(), Value: "", Path: "/", HttpOnly: true, Secure: isHTTPS(r),
		SameSite: http.SameSiteLaxMode, MaxAge: -1})
}

// sameOrigin rejects requests a page on another site or port asked the
// browser to make. Browsers send Origin on those; scripts usually send none.
func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	forwarded := r.Header.Get("X-Forwarded-Host")
	return u.Host == r.Host || (forwarded != "" && u.Host == forwarded)
}

// signInNext keeps a post-sign-in destination on this site.
func signInNext(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\\\r\n") || strings.HasPrefix(next, "/login") {
		return "/"
	}
	return next
}

func (a *App) denyAdmin(w http.ResponseWriter, r *http.Request) {
	page := (r.Method == "GET" || r.Method == "HEAD") && strings.Contains(r.Header.Get("Accept"), "text/html") &&
		!strings.HasPrefix(r.URL.Path, "/api/") && !strings.HasPrefix(r.URL.Path, "/studio/") && !strings.HasPrefix(r.URL.Path, "/debug/")
	if page {
		target := "/login"
		if next := signInNext(r.URL.RequestURI()); next != "/" {
			target += "?next=" + url.QueryEscape(next)
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
		return
	}
	// Browsers show their own password box when challenged, so only command
	// line tools and other services are asked for Basic credentials.
	if !fromBrowser(r) {
		w.Header().Set("WWW-Authenticate", `Basic realm="ChanMesh Admin", charset="UTF-8"`)
	}
	textJSON(w, 401, map[string]string{"error": "Admin authentication required"})
}

func signInClient(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *adminSessions) lockedOut(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	recent := s.fails[key][:0]
	for _, t := range s.fails[key] {
		if time.Since(t) < 15*time.Minute {
			recent = append(recent, t)
		}
	}
	if len(recent) == 0 {
		delete(s.fails, key)
	} else {
		s.fails[key] = recent
	}
	return len(recent) >= 5
}

func (s *adminSessions) failed(key string) {
	s.mu.Lock()
	if s.fails == nil {
		s.fails = map[string][]time.Time{}
	}
	if len(s.fails) < 4096 || s.fails[key] != nil {
		s.fails[key] = append(s.fails[key], time.Now())
	}
	s.mu.Unlock()
}

func (a *App) registerSignIn(m *http.ServeMux) {
	m.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		state, _ := a.store.snapshot()
		if a.validSession(state, r) {
			http.Redirect(w, r, signInNext(r.URL.Query().Get("next")), http.StatusSeeOther)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; img-src 'self' data:; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		_, _ = w.Write([]byte(signInPage))
	})
	m.HandleFunc("POST /api/session", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !sameOrigin(r) || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			textJSON(w, 403, map[string]string{"error": "Expected a same-origin JSON request"})
			return
		}
		key := signInClient(r)
		if a.sessions.lockedOut(key) {
			textJSON(w, http.StatusTooManyRequests, map[string]string{"error": "Too many wrong passwords. Try again in 15 minutes."})
			return
		}
		var form struct{ Password string }
		if decode(w, r, &form) != nil {
			textJSON(w, 400, map[string]string{"error": "Enter the admin password."})
			return
		}
		state, _ := a.store.snapshot()
		if !a.validAdminPassword(state, form.Password) {
			a.sessions.failed(key)
			select {
			case <-time.After(700 * time.Millisecond):
			case <-r.Context().Done():
			}
			textJSON(w, 401, map[string]string{"error": "That password is not right."})
			return
		}
		a.startSession(w, r, state)
		textJSON(w, 200, map[string]bool{"ok": true})
	})
	m.HandleFunc("DELETE /api/session", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !sameOrigin(r) {
			textJSON(w, 403, map[string]string{"error": "Expected a same-origin request"})
			return
		}
		a.endSession(w, r)
		textJSON(w, 200, map[string]bool{"ok": true})
	})
}
