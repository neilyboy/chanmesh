package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func startupProfileDir(t *testing.T) string {
	t.Helper()
	if dir := os.Getenv("CHANMESH_STARTUP_PROFILE"); dir != "" {
		return dir
	}
	t.Skip("set CHANMESH_STARTUP_PROFILE to a local profiling directory")
	return ""
}

func TestPreparePrivateStartupProfile(t *testing.T) {
	dir := startupProfileDir(t)
	s, now, _ := loadPrivateCatalog(t)
	rebuild(s, now)
	store, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	if err := store.update(func(next *State) error { *next = *s; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "fixture-time"), []byte(now.Format(time.RFC3339Nano)), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestPrivateStartupRSSProfile(t *testing.T) {
	dir := startupProfileDir(t)
	rss := func() uint64 {
		data, _ := os.ReadFile("/proc/self/statm")
		fields := strings.Fields(string(data))
		if len(fields) < 2 {
			return 0
		}
		pages, _ := strconv.ParseUint(fields[1], 10, 64)
		return pages * uint64(os.Getpagesize())
	}
	mib := func(n uint64) float64 { return float64(n) / (1 << 20) }
	stop, stopped := make(chan struct{}), make(chan struct{})
	var peak atomic.Uint64
	go func() {
		defer close(stopped)
		poll := time.NewTicker(50 * time.Millisecond)
		defer poll.Stop()
		for {
			peak.Store(max(peak.Load(), rss()))
			select {
			case <-stop:
				return
			case <-poll.C:
			}
		}
	}()
	defer func() { close(stop); <-stopped }()
	measure := func(phase string) {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		t.Logf("%s RSS=%.1fMiB peak_RSS=%.1fMiB heap_alloc=%.1fMiB heap_idle_unreleased=%.1fMiB heap_sys=%.1fMiB",
			phase, mib(rss()), mib(peak.Load()), mib(m.HeapAlloc), mib(m.HeapIdle-m.HeapReleased), mib(m.HeapSys))
	}
	timeBytes, err := os.ReadFile(filepath.Join(dir, "fixture-time"))
	if err != nil {
		t.Fatal(err)
	}
	now, err := time.Parse(time.RFC3339Nano, string(timeBytes))
	if err != nil {
		t.Fatal(err)
	}
	vod := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch q.Get("action") {
		case "get_vod_categories", "get_series_categories":
			fmt.Fprint(w, `[{"category_id":"5","category_name":"UK | Action"}]`)
		case "get_vod_streams", "get_series":
			w.Header().Set("ETag", `"fixture-inventory"`)
			base, _ := strconv.Atoi(q.Get("username"))
			count, field := 45000, "stream_id"
			if q.Get("action") == "get_series" {
				count, field = 7750, "series_id"
			}
			// A typical long synopsis is irrelevant to catalog indexing.
			plot := strings.Repeat("Synthetic metadata for this fixture title. ", 24)
			out := bufio.NewWriterSize(w, 32<<10)
			fmt.Fprint(out, "[")
			for i := 1; i <= count; i++ {
				if i > 1 {
					fmt.Fprint(out, ",")
				}
				n := base*100000 + i
				fmt.Fprintf(out, `{%q:%d,"name":"Fixture title %d (2024)","category_id":5,"tmdb_id":%d,"container_extension":"mp4","stream_icon":"https://image.tmdb.org/t/p/w500/title-%d.jpg","plot":%q}`, field, n, n, n, n, plot)
			}
			fmt.Fprint(out, "]")
			_ = out.Flush()
		default:
			http.NotFound(w, r)
		}
	}))
	defer vod.Close()
	measure("cold")
	store, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	measure("state_loaded")
	if err := store.update(func(s *State) error {
		rebuild(s, now)
		for i := 1; i <= 4; i++ {
			id := "fixture-vod-" + strconv.Itoa(i)
			s.Providers[id] = &Provider{ID: id, Enabled: true, Kind: "xtream", URL: vod.URL, Username: strconv.Itoa(i)}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	measure("rebuilt")
	fetcher, library := newFetcher(), newVODLibrary()
	library.refresh(context.Background(), store, fetcher, now)
	if len(library.entries) != 211000 {
		t.Fatalf("fixture imported %d VOD entries, want 211000", len(library.entries))
	}
	measure("vod_loaded")
	s, _ := store.snapshot()
	categories := sortedCategories(s)
	app := &App{store: store, vod: library}
	app.exports.guideFor(newLineup(s, nil, now), nil)
	measure("default_guide")
	for i := range 4 {
		user := "fixture-box-" + strconv.Itoa(i)
		s.Devices[user] = sha256.Sum256([]byte("fixture"))
		var keys []string
		for j, c := range categories {
			if i == 0 || j%12 != i {
				keys = append(keys, c.Key)
			}
		}
		s.DeviceProfiles[user] = keys
		l := deviceLineup(s, user, now)
		m3u := playlistPayload(l, "http://fixture.test", user, "fixture", ".ts")
		guide := app.exports.guideFor(l, keys)
		if len(m3u) == 0 || guide.rawSize == 0 {
			t.Fatal("empty device export")
		}
		measure("exports_" + strconv.Itoa(i+1))
	}
	time.Sleep(20 * time.Second)
	measure("steady")
	runtime.GC()
	runtime.GC()
	measure("steady_after_gc")
	if path := os.Getenv("CHANMESH_HEAP_PROFILE"); path != "" {
		out, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer out.Close()
		if err := pprof.WriteHeapProfile(out); err != nil {
			t.Fatal(err)
		}
	}
	runtime.KeepAlive(fetcher)
	runtime.KeepAlive(app)
	runtime.KeepAlive(store)
}
