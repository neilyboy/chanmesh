package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

var segmentFile = regexp.MustCompile(`^segment-[0-9]{1,20}\.ts$`)

type hlsKey struct {
	channel int
	profile string
}
type hlsSession struct {
	ctx        context.Context
	stop       context.CancelFunc
	done       chan struct{}
	timer      *time.Timer
	dir        string
	broadcast  atomic.Pointer[broadcast]
	pin        string
	idleSlot   bool
	sourceBusy atomic.Bool
}

func (s *hlsSession) active() bool {
	b := s.broadcast.Load()
	return s.ctx.Err() == nil && (b == nil || b.ctx.Err() == nil)
}

type HLS struct {
	engine   *StreamEngine
	ffmpeg   string
	nvenc    bool
	idle     time.Duration
	mu       sync.Mutex
	sessions map[hlsKey]*hlsSession
}

func newHLS(engine *StreamEngine, nvenc bool) *HLS {
	binary, _ := exec.LookPath("ffmpeg")
	if nvenc && binary != "" {
		ctx, cancel := context.WithTimeout(engine.root, 4*time.Second)
		defer cancel()
		nvenc = exec.CommandContext(ctx, binary, "-nostdin", "-v", "error", "-f", "lavfi", "-i", "color=size=128x128", "-frames:v", "1", "-c:v", "h264_nvenc", "-f", "null", "-").Run() == nil
	}
	return &HLS{engine: engine, ffmpeg: binary, nvenc: nvenc, idle: 25 * time.Second, sessions: map[hlsKey]*hlsSession{}}
}

func (h *HLS) get(ctx context.Context, ch Channel, profile, pin string) (*hlsSession, error) {
	key := hlsKey{ch.ID, profile}
	for {
		h.mu.Lock()
		if existing := h.sessions[key]; existing != nil {
			if existing.idleSlot != (ch.IdleSlot != nil) {
				existing.stop()
			}
			if existing.active() {
				if pin != "" && existing.pin != pin {
					h.mu.Unlock()
					return nil, errSourceBusy
				}
				existing.timer.Reset(h.idle)
				h.mu.Unlock()
				return existing, nil
			}
			h.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-existing.done:
				continue
			}
		}
		dir, err := os.MkdirTemp("", "chanmesh-hls-")
		if err != nil {
			h.mu.Unlock()
			return nil, err
		}
		instance, cancel := context.WithCancel(h.engine.root)
		session := &hlsSession{ctx: instance, stop: cancel, done: make(chan struct{}), dir: dir, pin: pin, idleSlot: ch.IdleSlot != nil}
		session.timer = time.AfterFunc(h.idle, cancel)
		h.sessions[key] = session
		h.mu.Unlock()
		go h.run(key, ch, session)
		return session, nil
	}
}

func (h *HLS) run(key hlsKey, ch Channel, session *hlsSession) {
	defer func() {
		session.stop()
		session.timer.Stop()
		_ = os.RemoveAll(session.dir)
		h.mu.Lock()
		delete(h.sessions, key)
		close(session.done)
		h.mu.Unlock()
	}()
	broadcast, detach, err := h.engine.attachSource(session.ctx, ch, "", session.pin)
	if err != nil {
		session.sourceBusy.Store(errors.Is(err, errSourceBusy))
		return
	}
	defer detach()
	session.broadcast.Store(broadcast)
	stopOnClose := context.AfterFunc(broadcast.ctx, session.stop)
	defer stopOnClose()
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-fflags", "+genpts+discardcorrupt", "-analyzeduration", "1800000", "-probesize", "900000", "-f", "mpegts", "-i", "pipe:0", "-map", "0:v:0?", "-map", "0:a:0?"}
	if key.profile == "nvenc" {
		args = append(args, "-vf", "scale=-2:720", "-c:v", "h264_nvenc", "-preset", "fast", "-b:v", "3M", "-maxrate", "3M", "-bufsize", "6M", "-force_key_frames", "expr:gte(t,n_forced*2)", "-c:a", "aac")
	} else if height := qualityHeight(key.profile); height > 0 {
		rate := map[int]string{1080: "6M", 720: "3M", 480: "1500k"}[height]
		encoder, preset := "libx264", "veryfast"
		if h.nvenc {
			encoder, preset = "h264_nvenc", "fast"
		}
		args = append(args, "-vf", fmt.Sprintf("scale=-2:'trunc(min(ih,%d)/2)*2'", height), "-c:v", encoder, "-preset", preset,
			"-pix_fmt", "yuv420p", "-b:v", rate, "-maxrate", rate, "-bufsize", rate, "-force_key_frames", "expr:gte(t,n_forced*2)", "-c:a", "aac")
	} else {
		args = append(args, "-c", "copy")
	}
	args = append(args, "-f", "hls", "-hls_time", "2", "-hls_list_size", "6", "-hls_flags", "delete_segments+temp_file+omit_endlist",
		"-start_number", strconv.FormatInt(time.Now().Unix(), 10), "-hls_segment_filename", "segment-%d.ts", "index.m3u8")
	cmd := exec.CommandContext(session.ctx, h.ffmpeg, args...)
	cmd.Dir = session.dir
	input, err := cmd.StdinPipe()
	if err != nil {
		return
	}
	if cmd.Start() != nil {
		_ = input.Close()
		return
	}
	writing := make(chan struct{})
	go func() {
		defer close(writing)
		defer input.Close()
		seq := broadcast.startAt()
		for {
			packet, next, err := broadcast.packet(session.ctx, seq)
			if err != nil {
				return
			}
			if _, err = input.Write(packet); err != nil {
				return
			}
			seq = next
		}
	}()
	_ = cmd.Wait()
	session.stop()
	<-writing
}

func (h *HLS) serve(w http.ResponseWriter, r *http.Request, ch Channel, user string, policy devicePlayback) {
	profile, file := r.PathValue("profile"), r.PathValue("file")
	allowed := profile == "copy" || profile == "nvenc" && h.nvenc
	key := hlsKey{ch.ID, profile}
	lease := deviceHLSLease{user, key}
	if required := policy.hlsProfile(); required != "" {
		allowed = profile == required
	}
	if policy.Quality == "" && qualityHeight(profile) != 0 {
		now := time.Now()
		allowed = h.engine.hasHLSLease(lease, now) ||
			file == "index.m3u8" && profile == h.engine.adaptiveProfile(ch.ID, user, r.URL.Query().Get("from"), now)
	}
	if !allowed {
		http.NotFound(w, r)
		return
	}
	if file != "index.m3u8" && !segmentFile.MatchString(file) {
		http.NotFound(w, r)
		return
	}
	if h.ffmpeg == "" {
		http.Error(w, "HLS requires ffmpeg", 503)
		return
	}
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	pin := r.URL.Query().Get("source")
	if pin != "" && !hasChannelSource(ch, pin) {
		http.NotFound(w, r)
		return
	}
	// Segment requests only read an already established HLS session.
	if file != "index.m3u8" {
		h.mu.Lock()
		session := h.sessions[key]
		if session != nil && session.idleSlot == (ch.IdleSlot != nil) && session.active() {
			session.timer.Reset(h.idle)
		} else {
			session = nil
		}
		h.mu.Unlock()
		if session == nil {
			http.NotFound(w, r)
			return
		}
		if !h.engine.refreshHLSSegment(lease, policy.MaxStreams, h.idle, policy.Quality == "" && qualityHeight(profile) > 0) {
			writeDeviceLimit(w)
			return
		}
		if !serveHLSFile(w, session.dir, file, "video/mp2t") {
			http.NotFound(w, r)
		}
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if !h.engine.switchHLSDevice(lease, policy.MaxStreams, h.idle, policy.Quality == "") {
		writeDeviceLimit(w)
		return
	}
	session, err := h.get(ctx, ch, profile, pin)
	if err != nil {
		if errors.Is(err, errSourceBusy) {
			http.Error(w, errSourceBusy.Error(), http.StatusConflict)
			return
		}
		http.Error(w, "HLS unavailable", 503)
		return
	}
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		if !session.active() {
			if session.sourceBusy.Load() {
				http.Error(w, errSourceBusy.Error(), http.StatusConflict)
				return
			}
			http.Error(w, "HLS source unavailable", 503)
			return
		}
		if serveHLSFile(w, session.dir, file, "application/vnd.apple.mpegurl") {
			return
		}
		select {
		case <-ctx.Done():
			http.Error(w, "HLS not ready", 503)
			return
		case <-session.ctx.Done():
			continue
		case <-tick.C:
		}
	}
}

func serveHLSFile(w http.ResponseWriter, dir, file, contentType string) bool {
	f, err := os.Open(filepath.Join(dir, file))
	if err != nil {
		return false
	}
	defer f.Close()
	meta, err := f.Stat()
	if err != nil || meta.Size() == 0 {
		return false
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", fmt.Sprint(meta.Size()))
	_, _ = io.Copy(w, f)
	return true
}
