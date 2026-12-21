package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"syscall"
	"testing"
	"time"
)

func profileCPU(t *testing.T) time.Duration {
	t.Helper()
	var usage syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &usage); err != nil {
		t.Fatal(err)
	}
	return time.Duration(usage.Utime.Nano() + usage.Stime.Nano())
}

func TestPrivateResourceProfile(t *testing.T) {
	if os.Getenv("CHANMESH_RESOURCE_PROFILE") == "" {
		t.Skip("set CHANMESH_RESOURCE_PROFILE to measure resource use")
	}
	s, now, sources := loadPrivateCatalog(t)
	rebuild(s, now)
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	store.state, s = s, nil
	runtime.GC()
	runtime.GC()
	var live runtime.MemStats
	runtime.ReadMemStats(&live)
	stop, peak := make(chan struct{}), make(chan uint64, 1)
	go func() {
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		high := live.HeapAlloc
		for {
			select {
			case <-stop:
				peak <- high
				return
			case <-ticker.C:
				var m runtime.MemStats
				runtime.ReadMemStats(&m)
				high = max(high, m.HeapAlloc)
			}
		}
	}()
	cpu, start := profileCPU(t), time.Now()
	err = store.update(func(next *State) error {
		rebuild(next, now)
		return nil
	})
	cpu, elapsed := profileCPU(t)-cpu, time.Since(start)
	close(stop)
	high := <-peak
	if err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&live)
	s, _ = store.snapshot()
	t.Logf("catalog sources=%d channels=%d heap_post_gc_mib=%.1f peak_heap_mib=%.1f rebuild_cpu=%v rebuild_wall=%v",
		sources, len(s.Channels), float64(live.HeapAlloc)/(1<<20), float64(high)/(1<<20), cpu.Round(time.Millisecond), elapsed.Round(time.Millisecond))
}

func TestLiveResourceProfile(t *testing.T) {
	if os.Getenv("CHANMESH_RESOURCE_PROFILE") == "" {
		t.Skip("set CHANMESH_RESOURCE_PROFILE to measure resource use")
	}
	raw := generatedTS(t)
	for _, viewers := range []int{1, 4} {
		t.Run(fmt.Sprint(viewers), func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			upstream, hits, _ := mediaFixture(t, raw, 0xaa, nil, false)
			defer upstream.Close()
			app, _ := streamFixtureApp(ctx, upstream.URL, "")
			server := httptest.NewServer(app.handler())
			defer server.Close()
			playback, stop := context.WithCancel(ctx)
			defer stop()
			done := make(chan int64, viewers)
			client := &http.Client{Timeout: 15 * time.Second}
			for range viewers {
				req, err := http.NewRequestWithContext(playback, "GET", server.URL+"/live/one/fixture-only/1.ts", nil)
				if err != nil {
					t.Fatal(err)
				}
				resp, err := client.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				if resp.StatusCode != http.StatusOK {
					resp.Body.Close()
					t.Fatalf("playback HTTP %d", resp.StatusCode)
				}
				go func() {
					defer resp.Body.Close()
					n, _ := io.Copy(io.Discard, resp.Body)
					done <- n
				}()
			}
			start, cpu := time.Now(), profileCPU(t)
			time.Sleep(5 * time.Second)
			cpu, wall := profileCPU(t)-cpu, time.Since(start)
			stop()
			for range viewers {
				if <-done == 0 {
					t.Fatal("viewer received no stream data")
				}
			}
			if hits.Load() != 1 {
				t.Fatalf("expected one shared upstream, got %d", hits.Load())
			}
			t.Logf("shared TS viewers=%d cpu_ms_per_wall_sec=%.1f", viewers, float64(cpu)/float64(time.Millisecond)/wall.Seconds())
		})
	}
}
