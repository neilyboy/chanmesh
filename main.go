package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/http/pprof"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed all:web/dist
var assets embed.FS

type App struct {
	preview        bool
	store          *Store
	scheduler      *Scheduler
	exports        GuideCache
	admin          [32]byte
	tuner          Tuner
	hls            *HLS
	vod            *vodLibrary
	logoOnce       sync.Once
	logoCache      *vodImages
	adminJobs      adminJobs
	deviceReceipts deviceReceipts
	deviceActivity deviceActivity
}

func main() {
	checkProvider := flag.String("check-provider-origin", "", "offline saved Xtream base URL comparison; outputs timing and counts only")
	gameCheck := flag.String("check-game-routes", "", "offline check of origin:affiliate pairs against the current guide")
	clockCheck := flag.Bool("check-clock-pilot", false, "verify scoped live clock edition offline")
	pinClock := flag.Bool("pin-clock-pilot", false, "verify and create a private clock release pin offline")
	favorites := flag.Bool("check-favorites", false, "offline pilot ID continuity and evidence summary")
	audit := flag.Bool("audit-catalog", false, "offline inventory and fixture review; no provider access")
	fixtures := flag.String("fixtures", "", "optional private fixture JSON file, America/Chicago clocks")
	rehearse := flag.Bool("rehearse", false, "compare saved and rebuilt lineups locally, without writes or network services")
	addr := flag.String("listen", "127.0.0.1:8080", "HTTP listen address")
	dir := flag.String("data", "data", "private database directory")
	flag.Parse()
	if *checkProvider != "" {
		log.SetOutput(io.Discard)
		s, err := rehearsalSnapshot(*dir)
		if err != nil || providerOriginReport(s, *checkProvider, os.Stdout) != nil {
			os.Stderr.WriteString("Cannot check saved provider origin. Use a bare server URL.\n")
			os.Exit(1)
		}
		return
	}
	if *gameCheck != "" {
		log.SetOutput(io.Discard)
		s, err := rehearsalSnapshot(*dir)
		if err != nil {
			os.Stderr.WriteString("Cannot read local snapshot.\n")
			os.Exit(1)
		}
		now := time.Now()
		var results []bool
		for _, pair := range strings.Split(*gameCheck, ",") {
			ok := false
			for origin, target := range parseGameRoutes(pair) {
				if ch := findChannel(s, origin); ch != nil && len(ch.Sources) == 1 {
					_, event, match := gamePair(s, origin, target, ch.Sources[0], now)
					ok = match && event.Stop.Sub(now) >= 15*time.Second
				}
			}
			results = append(results, ok)
		}
		if json.NewEncoder(os.Stdout).Encode(results) != nil {
			os.Exit(1)
		}
		return
	}
	if *pinClock {
		log.SetOutput(io.Discard)
		if !pinClockRelease(*dir, time.Now(), os.Stdout) {
			os.Exit(1)
		}
		return
	}
	if *clockCheck {
		log.SetOutput(io.Discard)
		if !verifyClockPilot(*dir, time.Now(), os.Stdout) {
			os.Exit(1)
		}
		return
	}
	if *favorites {
		log.SetOutput(io.Discard)
		if favoriteDryRun(*dir, time.Now(), os.Stdout) != nil {
			os.Stderr.WriteString("Unable to check the pilot snapshot.\n")
			os.Exit(1)
		}
		return
	}
	if *audit {
		log.SetOutput(io.Discard)
		if err := offlineAudit(*dir, *fixtures, time.Now(), os.Stdout); err != nil {
			os.Stderr.WriteString("Read-only catalog audit failed. Check mount and fixture format.\n")
			os.Exit(1)
		}
		return
	}
	if *rehearse {
		log.SetOutput(io.Discard)
		result, err := rehearseCatalog(*dir, time.Now())
		if err != nil {
			os.Stderr.WriteString("Offline rehearsal failed; no data was changed.\n")
			os.Exit(1)
		}
		if json.NewEncoder(os.Stdout).Encode(result) != nil {
			os.Exit(1)
		}
		return
	}
	if os.Getenv("CHANMESH_MIRROR") == "1" {
		runCatalogMirror("/source", "/exchange")
		return
	}
	pass := os.Getenv("CHANMESH_ADMIN_PASSWORD")
	store, err := openStore(*dir)
	if err != nil {
		log.Fatal(err)
	}
	defer store.db.Close()
	// Keep the shared catalog on its existing matching rules. Candidate
	// routing is never implicitly enabled by installing a new binary.
	store.state.stableCatalog = true
	store.state.prepareClock(time.Now())
	if state, _ := store.snapshot(); state.AdminPasswordHash == nil && len(pass) < 12 {
		log.Fatal("set CHANMESH_ADMIN_PASSWORD to at least 12 characters")
	}
	if os.Getenv("CHANMESH_STUDIO") == "1" {
		runStudio(store, *addr, pass)
		return
	}
	if state, _ := store.snapshot(); state.CatalogVersion != catalogVersion && len(state.Providers) > 0 {
		if err := store.update(func(s *State) error { rebuild(s, time.Now()); return nil }); err != nil {
			log.Fatal(err)
		}
	}
	scheduler := &Scheduler{store: store, fetcher: newFetcher(), wake: make(chan struct{}, 1)}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	app := &App{store: store, scheduler: scheduler, admin: sha256.Sum256([]byte(pass)), tuner: DisabledTuner{}, vod: newVODLibrary()}
	app.preview = os.Getenv("CHANMESH_PREVIEW") == "1"
	if !app.preview && os.Getenv("CHANMESH_DISABLE_PLAYBACK") != "1" {
		engine := newStreamEngine(ctx, func() *State { s, _ := store.snapshot(); return s })
		defer engine.checkpoint(store)()
		go engine.trackTraffic()
		app.tuner = engine
		app.hls = newHLS(engine, os.Getenv("CHANMESH_ENABLE_NVENC") == "1")
	}
	if !app.preview {
		app.vod.restoreCatalog(store, time.Now())
		go scheduler.run(ctx)
		go app.vod.run(ctx, store)
		go app.watch(ctx)
	}
	srv := &http.Server{Addr: *addr, Handler: app.handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second, BaseContext: func(_ net.Listener) context.Context { return ctx }}
	go func() {
		<-ctx.Done()
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(closeCtx)
	}()
	log.Printf("ChanMesh listening on %s", *addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func (a *App) handler() http.Handler {
	m := http.NewServeMux()
	m.Handle("/studio/", a.integratedStudio())
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { textJSON(w, 200, map[string]string{"status": "ok"}) })
	m.Handle("GET /output/m3u", http.HandlerFunc(a.playlist))
	m.Handle("GET /get.php", http.HandlerFunc(a.playlist))
	m.Handle("GET /output/epg", http.HandlerFunc(a.epg))
	m.Handle("GET /xmltv.php", http.HandlerFunc(a.epg))
	m.Handle("GET /player_api.php", http.HandlerFunc(a.xtream))
	m.Handle("GET /logo/{id}", http.HandlerFunc(a.logo))
	m.HandleFunc("GET /channel-sources/{id}", a.channelSources)
	m.HandleFunc("GET /adaptive-quality/{id}", a.adaptiveQuality)
	m.HandleFunc("GET /img/{id}", a.vodImage)
	m.Handle("GET /live/{user}/{pass}/{stream}", http.HandlerFunc(a.live))
	m.HandleFunc("GET /timeshift/{user}/{pass}/{duration}/{start}/{stream}", a.timeshift)
	m.HandleFunc("GET /movie/{user}/{pass}/{stream}", a.vodPlayback)
	m.HandleFunc("GET /series/{user}/{pass}/{stream}", a.vodPlayback)
	m.Handle("GET /stream/{stream}", http.HandlerFunc(a.live))
	m.Handle("GET /hls/{user}/{pass}/{channel}/{profile}/{file}", http.HandlerFunc(a.hlsOutput))
	m.Handle("GET /api/events", a.authorize(http.HandlerFunc(a.events)))
	m.Handle("GET /api/edition-status", a.authorize(http.HandlerFunc(a.editionStatus)))
	m.HandleFunc("GET /player/status", a.playerStatus)
	m.Handle("GET /api/workspace", a.authorize(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		textJSON(w, 200, map[string]any{"fleetPort": os.Getenv("CHANMESH_FLEET_PORT"), "links": suiteLinks(os.Getenv("SUITE_LINKS"))})
	})))
	m.Handle("GET /api/clock-status", a.authorize(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, _ := a.store.snapshot()
		count := 0
		for _, c := range s.clockRows {
			if c.Event != nil && c.pilotClock {
				count++
			}
		}
		textJSON(w, 200, map[string]any{"active": s.clockScope != "" && s.forViewer(s.clockScope) != s, "edition": s.EditionNumber, "corrected": count})
	})))
	m.Handle("/api/", a.authorize(http.HandlerFunc(a.api)))
	m.Handle("GET /debug/pprof/", a.authorize(http.HandlerFunc(pprof.Index)))
	m.Handle("GET /debug/pprof/cmdline", a.authorize(http.HandlerFunc(pprof.Cmdline)))
	m.Handle("GET /debug/pprof/profile", a.authorize(http.HandlerFunc(pprof.Profile)))
	m.Handle("GET /debug/pprof/symbol", a.authorize(http.HandlerFunc(pprof.Symbol)))
	m.Handle("GET /debug/pprof/trace", a.authorize(http.HandlerFunc(pprof.Trace)))
	web, _ := fs.Sub(assets, "web/dist")
	files := http.FileServer(http.FS(web))
	m.Handle("/", a.authorize(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			index, err := fs.ReadFile(web, "index.html")
			if err != nil {
				http.Error(w, "Build the web UI before compiling ChanMesh", 503)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(index)
			return
		}
		files.ServeHTTP(w, r)
	})))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if a.preview {
			// Expose only local administration, not player, image or debug routes.
			p := r.URL.Path
			if p != "/" && p != "/healthz" && p != "/mesh.svg" && p != "/studio.html" && !strings.HasPrefix(p, "/studio/") && !strings.HasPrefix(p, "/assets/") && !strings.HasPrefix(p, "/api/") {
				http.NotFound(w, r)
				return
			}
			if strings.HasPrefix(p, "/api/refresh/") || p == "/api/catalog/logo" {
				textJSON(w, 403, map[string]string{"error": "Provider requests are disabled in preview mode"})
				return
			}
		}
		m.ServeHTTP(w, r)
	})
}

func (a *App) authorize(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		name, pass, ok := r.BasicAuth()
		state, _ := a.store.snapshot()
		if !ok || name != "admin" || !a.validAdminPassword(state, pass) {
			w.Header().Set("WWW-Authenticate", `Basic realm="ChanMesh Admin", charset="UTF-8"`)
			textJSON(w, 401, map[string]string{"error": "Admin authentication required"})
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" && (r.Header.Get("Sec-Fetch-Site") == "cross-site" ||
			!strings.HasPrefix(r.Header.Get("Content-Type"), "application/json")) {
			textJSON(w, 403, map[string]string{"error": "Expected a same-origin JSON request"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *App) validAdminPassword(state *State, pass string) bool {
	want := a.admin
	if state.AdminPasswordHash != nil {
		want = *state.AdminPasswordHash
	}
	hash := sha256.Sum256([]byte(pass))
	return subtle.ConstantTimeCompare(hash[:], want[:]) == 1
}

func textJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func decode(w http.ResponseWriter, r *http.Request, v any) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		return errors.New("invalid request body")
	}
	return nil
}

func (a *App) events(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming not supported", 500)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		state, changed := a.store.snapshot()
		_, pass, _ := r.BasicAuth()
		if !a.validAdminPassword(state, pass) {
			return
		}
		if _, err := io.WriteString(w, "data: state\n\n"); err != nil {
			return
		}
		flusher.Flush()
		select {
		case <-r.Context().Done():
			return
		case <-changed:
		case <-ticker.C:
		}
	}
}

func (a *App) watch(ctx context.Context) {
	var lastAlert time.Time
	first := true
	for {
		state, changed := a.store.snapshot()
		threshold := lastAlert
		for _, alert := range state.Alerts {
			if alert.Time.After(lastAlert) {
				lastAlert = alert.Time
			}
			if !first && alert.Time.After(threshold) && state.Settings.NtfyURL != "" {
				req, err := http.NewRequestWithContext(ctx, http.MethodPost, state.Settings.NtfyURL, strings.NewReader(alert.Text))
				if err == nil {
					client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
					resp, e := client.Do(req)
					if e == nil {
						_ = resp.Body.Close()
					}
				}
			}
		}
		first = false
		select {
		case <-ctx.Done():
			return
		case <-changed:
		}
	}
}
