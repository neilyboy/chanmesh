package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	tsPacket     = 188
	ringSlots    = 4096
	ringMaxBytes = 24 << 20
	ringHistory  = 12 * time.Second
	probeBytes   = 1 << 20
)

var (
	errClosed      = errors.New("stream ended")
	errUnavailable = errors.New("no available upstream")
)

type SourceHealth struct {
	identity           [32]byte
	provider           string
	observed           time.Time
	credit             float64
	Width, Height      int
	FPS                float64
	Codec              string
	Bitrate, StartupMS int64
	Failures, Stalls   int
	Gaps               int
	lastGap            time.Time
	gapWeight          float64
	RetryAt            time.Time
	Watched            time.Duration
	lastFailure        time.Time
	failureWeight      float64
}

type StreamEngine struct {
	gameRoutes     map[int]int
	history        []trafficSample
	incidents      []relayIncident
	root           context.Context
	state          func() *State
	client         *http.Client
	stall, startup time.Duration
	outageTimeout  time.Duration
	probe          string
	probeSlots     chan struct{}
	mu             sync.Mutex
	sessions       map[int]*broadcast
	inUse          map[string]int
	devices        map[string]int
	hlsDevices     map[deviceHLSLease]time.Time
	health         map[string]SourceHealth
	vodPins        map[vodPinKey]*vodPin
}

type broadcast struct {
	// Only the latest interruption for active login diagnostics, guarded by engine.mu.
	lastIssue      relayIssue
	providerID     string // guarded by engine.mu
	channel        Channel
	ctx            context.Context
	cancel         context.CancelFunc
	done           chan struct{}
	viewers        int
	devices        map[string]int
	mu             sync.Mutex
	ring           [ringSlots]streamChunk
	ringStart      uint64
	replayStart    uint64
	ringBytes      int
	seq            uint64
	wake           chan struct{}
	err            error
	source         string
	pin            string
	sourceSince    time.Time
	lastTS         time.Time
	gaps, switches int
	packetBudget   time.Duration
}

type streamChunk struct {
	data []byte
	at   time.Time
}

func newStreamEngine(ctx context.Context, state func() *State) *StreamEngine {
	dialer := net.Dialer{Timeout: 4 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: 4 * time.Second, ResponseHeaderTimeout: 5 * time.Second, IdleConnTimeout: 30 * time.Second, DisableCompression: true}
	client := &http.Client{Transport: transport, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) >= 4 || via[0].URL.Scheme == "https" && r.URL.Scheme != "https" {
			return http.ErrUseLastResponse
		}
		if _, err := webURL(r.URL.String()); err != nil {
			return http.ErrUseLastResponse
		}
		r.Header.Del("Referer")
		return nil
	}}
	probe, _ := exec.LookPath("ffprobe")
	return &StreamEngine{gameRoutes: parseGameRoutes(os.Getenv("CHANMESH_GAME_ROUTES")), root: ctx, state: state, client: client, stall: 10 * time.Second, startup: 15 * time.Second, outageTimeout: time.Minute, probe: probe, probeSlots: make(chan struct{}, 2),
		sessions: map[int]*broadcast{}, inUse: map[string]int{}, devices: map[string]int{}, hlsDevices: map[deviceHLSLease]time.Time{}, health: map[string]SourceHealth{}, vodPins: map[vodPinKey]*vodPin{}}
}

func (e *StreamEngine) attach(ctx context.Context, ch Channel, device string) (*broadcast, func(), error) {
	return e.attachSource(ctx, ch, device, "")
}

func (e *StreamEngine) attachSource(ctx context.Context, ch Channel, device, pin string) (*broadcast, func(), error) {
	for {
		state := e.state()
		e.mu.Lock()
		if device != "" && state.DevicePlayback[device].Quality == "" {
			for lease := range e.hlsDevices {
				if lease.device == device && lease.key.channel == ch.ID && qualityHeight(lease.key.profile) > 0 {
					delete(e.hlsDevices, lease)
				}
			}
		}
		if device != "" && !e.deviceHasCapacity(device, state.DevicePlayback[device].MaxStreams) {
			e.mu.Unlock()
			return nil, nil, errDeviceLimit
		}
		b := e.sessions[ch.ID]
		if b != nil && (b.channel.IdleSlot != nil) != (ch.IdleSlot != nil) {
			b.cancel()
		}
		// An event and its idle slot can be visible in opposite editions.
		if b == nil && state.clockScope != "" && len(ch.Sources) == 1 {
			for _, live := range e.sessions {
				v := live.channel
				if len(v.Sources) != 1 || (!v.pilotClock && !ch.pilotClock) {
					continue
				}
				if !(v.Event != nil && ch.IdleSlot != nil || ch.Event != nil && v.IdleSlot != nil) {
					continue
				}
				if baseFeed(v.Sources[0]) == baseFeed(ch.Sources[0]) && v.Sources[0].URL == ch.Sources[0].URL {
					b = live
					break
				}
			}
		}
		if b == nil {
			if e.root.Err() != nil {
				e.mu.Unlock()
				return nil, nil, errClosed
			}
			var draining *broadcast
			now := time.Now()
			for _, running := range e.sessions {
				event := running.channel.Event
				if event == nil {
					continue
				}
				scope := state
				if running.channel.pilotClock {
					scope = state.forViewer(state.clockScope)
				}
				current := findChannel(scope, running.channel.ID)
				if current != nil && running.channel.sameEvent(*current) {
					event = current.Event
				}
				if !event.Stop.After(now) {
					draining = running
					break
				}
			}
			if draining != nil {
				draining.cancel()
				e.mu.Unlock()
				select {
				case <-ctx.Done():
					return nil, nil, ctx.Err()
				case <-draining.done:
					continue
				}
			}
			child, cancel := context.WithCancel(e.root)
			b = &broadcast{channel: ch, ctx: child, cancel: cancel, done: make(chan struct{}), wake: make(chan struct{}), pin: pin}
			e.sessions[ch.ID] = b
			go e.run(b)
		} else if b.ctx.Err() != nil {
			e.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			case <-b.done:
				continue
			}
		}
		// The first viewer chooses routing. A later valid source selection
		// joins the same broadcast without repinning or opening a second feed.
		b.viewers++
		if device != "" {
			e.devices[device]++
			if b.devices == nil {
				b.devices = make(map[string]int)
			}
			b.devices[device]++
		}
		e.mu.Unlock()
		var once sync.Once
		return b, func() {
			once.Do(func() {
				e.mu.Lock()
				defer e.mu.Unlock()
				if device != "" {
					e.releaseDevice(device)
					b.devices[device]--
					if b.devices[device] == 0 {
						delete(b.devices, device)
					}
				}
				b.viewers--
				if b.viewers == 0 {
					b.cancel()
				}
			})
		}, nil
	}
}

func (b *broadcast) startAt() uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.trimHistory(time.Now(), 0)
	if b.source == "" {
		return b.seq
	}
	return max(b.ringStart, b.replayStart)
}

func (b *broadcast) packet(ctx context.Context, seq uint64) ([]byte, uint64, error) {
	for {
		b.mu.Lock()
		if b.seq > seq {
			if seq < b.ringStart {
				seq = max(b.ringStart, b.seq-min(b.seq, 16))
			}
			if seq < b.seq {
				data := b.ring[seq%ringSlots].data
				b.mu.Unlock()
				return data, seq + 1, nil
			}
		}
		wake, err := b.wake, b.err
		b.mu.Unlock()
		if err != nil {
			return nil, seq, err
		}
		select {
		case <-wake:
		case <-ctx.Done():
			return nil, seq, ctx.Err()
		}
	}
}

func (b *broadcast) publish(data []byte, source string) {
	b.publishAt(data, source, time.Now())
}

func (b *broadcast) trimHistory(now time.Time, incoming int) {
	for b.ringStart < b.seq {
		oldest := &b.ring[b.ringStart%ringSlots]
		if now.Sub(oldest.at) <= ringHistory && b.ringBytes+incoming <= ringMaxBytes &&
			(incoming == 0 || b.seq-b.ringStart < ringSlots) {
			break
		}
		b.ringBytes -= len(oldest.data)
		*oldest = streamChunk{}
		b.ringStart++
	}
}

func (b *broadcast) publishAt(data []byte, source string, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ctx.Err() != nil {
		return
	}
	if b.sourceSince.IsZero() || b.source != source {
		if b.seq > 0 {
			b.switches++
		}
		b.sourceSince = now
		b.replayStart = b.seq
	}
	b.source = source
	b.lastTS = now
	b.trimHistory(now, len(data))
	b.ring[b.seq%ringSlots] = streamChunk{bytes.Clone(data), now}
	b.ringBytes += len(data)
	b.seq++
	close(b.wake)
	b.wake = make(chan struct{})
}

func (b *broadcast) watchOutage(limit time.Duration) {
	start := time.Now()
	timer := time.NewTimer(limit)
	defer timer.Stop()
	for {
		select {
		case <-b.ctx.Done():
			return
		case <-timer.C:
			b.mu.Lock()
			last := b.lastTS
			if last.IsZero() {
				last = start
			}
			remaining := time.Until(last.Add(limit))
			if remaining <= 0 {
				b.cancel()
				b.mu.Unlock()
				return
			}
			b.mu.Unlock()
			timer.Reset(remaining)
		}
	}
}

type tsSplice struct {
	waitPAT bool
	seen    [8192]bool
}

func (s *tsSplice) packets(data []byte) []byte {
	var out []byte
	start := 0
	for offset := 0; offset < len(data); offset += tsPacket {
		p := data[offset : offset+tsPacket]
		pid := int(p[1]&0x1f)<<8 | int(p[2])
		if s.waitPAT {
			if pid != 0 || p[1]&0x40 == 0 || p[3]&0x10 == 0 {
				start = offset + tsPacket
				continue
			}
			s.waitPAT = false
		}
		if pid != 0x1fff && !s.seen[pid] {
			// A PAT only starts the program table. Audio and video may still
			// be continuations of PES units that started before this feed.
			// Never join those bytes to the previous source's partial frame.
			if p[1]&0x80 != 0 || p[1]&0x40 == 0 || p[3]&0x10 == 0 ||
				(p[3]&0x20 != 0 && int(p[4])+5 >= tsPacket) {
				out = append(out, data[start:offset]...)
				start = offset + tsPacket
				continue
			}
			s.seen[pid] = true
			var discontinuity [tsPacket]byte
			for i := 6; i < tsPacket; i++ {
				discontinuity[i] = 0xff
			}
			cc := p[3] & 0x0f
			if p[3]&0x10 != 0 {
				cc = (cc - 1) & 0x0f
			}
			copy(discontinuity[:], []byte{0x47, p[1] & 0x1f, p[2], 0x20 | cc, 183, 0x80})
			out = append(out, data[start:offset]...)
			out = append(out, discontinuity[:]...)
			start = offset
		}
	}
	if out == nil {
		return data[start:]
	}
	return append(out, data[start:]...)
}

func (e *StreamEngine) run(b *broadcast) {
	go b.watchOutage(e.outageTimeout)
	defer func() {
		b.cancel()
		b.mu.Lock()
		b.err = errUnavailable
		close(b.wake)
		b.mu.Unlock()
		e.mu.Lock()
		delete(e.sessions, b.channel.ID)
		close(b.done)
		e.mu.Unlock()
	}()
	tried := map[string]bool{}
	for b.ctx.Err() == nil {
		source, retryAt, ok := e.reserveOrRetry(b.channel, tried, b.pin)
		if !ok && len(tried) != 0 {
			clear(tried)
			source, retryAt, ok = e.reserveOrRetry(b.channel, tried, b.pin)
		}
		if !ok {
			if retryAt.IsZero() {
				return
			}
			timer := time.NewTimer(time.Until(retryAt))
			select {
			case <-timer.C:
				continue
			case <-b.ctx.Done():
				timer.Stop()
				return
			}
		}
		tried[source.ID] = true
		e.mu.Lock()
		b.providerID = source.Provider
		e.mu.Unlock()
		start := time.Now()
		stalled, reason := e.relay(b, source)
		b.mu.Lock()
		var watched time.Duration
		delivered := !b.sourceSince.IsZero()
		if delivered {
			watched = b.lastTS.Sub(b.sourceSince)
		}
		b.source, b.sourceSince = "", time.Time{}
		b.mu.Unlock()
		e.mu.Lock()
		e.releaseProvider(source.Provider)
		b.providerID = ""
		health := e.health[source.ID]
		if health.identity != sourceFingerprint(source) {
			// A catalog replacement reused this ID while the old feed was open.
			e.mu.Unlock()
			continue
		}
		now := time.Now()
		health.credit = min(120, health.minutes(now)+max(0, watched.Minutes()))
		health.observed = now
		health.Watched += max(0, watched)
		failed := b.ctx.Err() == nil
		if failed {
			health.Failures++
			if stalled {
				health.Stalls++
			}
			health.failureWeight = health.recentFailures(now) + 1
			health.lastFailure = now
			health.RetryAt = now.Add(time.Duration(1<<min(int(math.Ceil(health.failureWeight)), 5)) * time.Second)
		}
		e.health[source.ID] = health
		e.mu.Unlock()
		if failed {
			e.recordIncident(b, source, reason, time.Since(start))
			// relay has closed the old response and released the provider slot.
			if stalled && delivered && b.pin == "" && len(b.channel.Sources) == 1 && e.gameRoutes[b.channel.ID] != 0 {
				e.bridgeGame(b, source)
			}
		}
	}
}

func (e *StreamEngine) reserve(original Channel, tried map[string]bool) (Source, bool) {
	source, _, ok := e.reserveOrRetry(original, tried, "")
	return source, ok
}

func (h SourceHealth) recentFailures(now time.Time) float64 {
	return h.failureWeight * math.Exp2(-now.Sub(h.lastFailure).Hours()/24)
}

func (e *StreamEngine) reserveOrRetry(original Channel, tried map[string]bool, pin string) (Source, time.Time, bool) {
	state := e.state()
	if original.pilotClock {
		state = state.forViewer(state.clockScope)
	}
	ch := findChannel(state, original.ID)
	if original.pilotClock && (ch == nil || !ch.pilotClock || original.Event != nil && !original.sameEvent(*ch) || original.IdleSlot != nil && (ch.IdleSlot == nil || len(ch.Sources) != 1 || baseFeed(ch.Sources[0]) != baseFeed(original.Sources[0]))) {
		return Source{}, time.Time{}, false
	}
	if ch == nil || primaryCategory(state, *ch) == nil {
		return Source{}, time.Time{}, false
	}
	now := time.Now()
	if ch.Event != nil && (!ch.Event.Stop.After(now) || ch.Event.Start.After(now)) {
		return Source{}, time.Time{}, false
	}
	candidates := append([]Source(nil), gameSafeSources(state, *ch, now)...)
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, src := range candidates {
		if h, ok := e.health[src.ID]; ok && h.identity != [32]byte{} && h.identity != sourceFingerprint(src) {
			delete(e.health, src.ID)
		}
	}
	// Apply a consistent total ordering even when a provider disappeared.
	if state.LiveRouting != "" {
		candidates = slices.DeleteFunc(candidates, func(s Source) bool { return state.Providers[s.Provider] == nil })
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := e.health[candidates[i].ID], e.health[candidates[j].ID]
		if state.LiveRouting != "" {
			x, y := state.Providers[candidates[i].Provider], state.Providers[candidates[j].Provider]
			if state.LiveRouting == "priority" && x.Priority != y.Priority {
				return x.Priority > y.Priority
			}
			if state.LiveRouting == "balanced" {
				// Avoid recently failing sources before comparing fractional utilization.
				if badA, badB := now.Sub(a.lastFailure) < 10*time.Minute, now.Sub(b.lastFailure) < 10*time.Minute; badA != badB {
					return !badA
				}
				lx, ly := float64(e.inUse[x.ID])/float64(providerLimit(x)), float64(e.inUse[y.ID])/float64(providerLimit(y))
				if lx != ly {
					return lx < ly
				}
				if x.Priority != y.Priority {
					return x.Priority > y.Priority
				}
			}
		}
		stability := func(h SourceHealth) float64 {
			return (1 + math.Log1p(h.minutes(now))) / (1 + 10*h.recentFailures(now) + 2*h.gapPenalty(now))
		}
		if sa, sb := stability(a), stability(b); sa != sb {
			return sa > sb
		}
		// Prefer measured picture quality within the same configured priority.
		pa, pb := state.Providers[candidates[i].Provider], state.Providers[candidates[j].Provider]
		if pa != nil && pb != nil && pa.Priority != pb.Priority {
			return pa.Priority > pb.Priority
		}
		score := func(v SourceHealth) float64 {
			if v.Height == 0 {
				return 0
			}
			return float64(v.Height) + min(v.FPS, 60)*3 + float64(min(v.Bitrate, 20_000_000))/1_000_000
		}
		return score(a) > score(b)
	})
	var earliestRetry time.Time
	for _, source := range candidates {
		if window, scheduled := ch.EventWindows[source.ID]; scheduled && !window.covers(now) {
			continue
		}
		provider := state.Providers[source.Provider]
		if provider == nil || !provider.Enabled || tried[source.ID] || pin != "" && source.ID != pin {
			continue
		}
		if _, err := webURL(source.URL); err != nil {
			continue
		}
		if retry := e.health[source.ID].RetryAt; now.Before(retry) {
			if earliestRetry.IsZero() || retry.Before(earliestRetry) {
				earliestRetry = retry
			}
			continue
		}
		if e.reserveProvider(provider) {
			h := e.health[source.ID]
			h.identity, h.provider = sourceFingerprint(source), source.Provider
			e.health[source.ID] = h
			return source, time.Time{}, true
		}
	}
	return Source{}, earliestRetry, false
}

func providerLimit(p *Provider) int {
	limit := p.MaxConnections
	if p.AccountMax > 0 && (limit == 0 || limit > p.AccountMax) {
		limit = p.AccountMax
	}
	return max(1, limit)
}

func (e *StreamEngine) reserveProvider(p *Provider) bool {
	if p.Draining || e.inUse[p.ID] >= providerLimit(p) {
		return false
	}
	e.inUse[p.ID]++
	return true
}

func (e *StreamEngine) releaseProvider(id string) {
	if e.inUse[id] <= 1 {
		delete(e.inUse, id)
	} else {
		e.inUse[id]--
	}
}

func (e *StreamEngine) relay(b *broadcast, source Source) (stalled bool, reason string) {
	reason = "Request failed"
	ctx, cancel := context.WithCancel(b.ctx)
	defer cancel()
	var expired atomic.Bool
	timer := time.AfterFunc(e.stall, func() { expired.Store(true); cancel() })
	defer timer.Stop()
	defer func() {
		if expired.Load() {
			stalled = true
			reason = "Packet timeout"
		}
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source.URL, nil)
	if err != nil {
		return
	}
	req.Header.Set("User-Agent", "ChanMesh/0.2")
	start := time.Now()
	resp, err := e.client.Do(req)
	if err != nil {
		if timeout, ok := err.(net.Error); ok && timeout.Timeout() {
			reason = "Connect or header timeout"
		}
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		reason = "HTTP " + strconv.Itoa(resp.StatusCode)
		return
	}
	reason = "No usable TS"
	var lastPacket time.Time
	var cadence packetCadence
	var aligned bool
	var sample, pending []byte
	e.mu.Lock()
	old := e.health[source.ID]
	e.mu.Unlock()
	collect := e.probe != "" && old.Height == 0
	buf := make([]byte, tsPacket*128)
	lastRate := start
	var recent int64
	started := false
	budget := e.stall
	var nextCheck time.Time
	var splice *tsSplice
	b.mu.Lock()
	if b.seq > 0 {
		splice = &tsSplice{waitPAT: true}
	}
	b.mu.Unlock()
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			pending = append(pending, buf[:n]...)
			if !aligned {
				for len(pending) >= 3*tsPacket {
					if pending[0] == 0x47 && pending[tsPacket] == 0x47 && pending[tsPacket*2] == 0x47 {
						aligned = true
						break
					}
					pending = pending[1:]
				}
			}
			if aligned && len(pending) >= tsPacket {
				end := len(pending) - len(pending)%tsPacket
				for i := 0; i < end; i += tsPacket {
					if pending[i] != 0x47 {
						end = i
						aligned = false
						break
					}
				}
				if end > 0 {
					data := pending[:end]
					if splice != nil {
						data = splice.packets(data)
					}
					if len(data) == 0 {
						pending = append(pending[:0], pending[end:]...)
						if err != nil {
							return
						}
						continue
					}
					if !started {
						e.mu.Lock()
						h := e.health[source.ID]
						h.StartupMS = time.Since(start).Milliseconds()
						e.health[source.ID] = h
						e.mu.Unlock()
						started = true
					}
					now := time.Now()
					if !lastPacket.IsZero() && now.Sub(lastPacket) >= 3*time.Second && b.ctx.Err() == nil {
						cadence.recovered(now, now.Sub(lastPacket))
						e.noteGap(b, source, now)
						nextCheck = time.Time{}
						e.recordIncident(b, source, "Recovered packet gap", now.Sub(lastPacket))
					}
					if !now.Before(nextCheck) {
						budget = cadence.budget(now, e.packetTimeout(b, source, now), e.stall)
						nextCheck = now.Add(15 * time.Second)
						b.mu.Lock()
						b.packetBudget = budget
						b.mu.Unlock()
					}
					lastPacket = now
					reason = "Stream ended"
					timer.Reset(budget)
					b.publish(data, source.ID)
					recent += int64(end)
					if collect {
						sample = append(sample, pending[:min(end, probeBytes-len(sample))]...)
						if len(sample) >= probeBytes || time.Since(start) > 3*time.Second {
							e.measure(source.ID, sample)
							collect = false
						}
					}
					if elapsed := time.Since(lastRate); elapsed >= 10*time.Second {
						bitrate := int64(float64(recent*8) / elapsed.Seconds())
						e.mu.Lock()
						h := e.health[source.ID]
						if h.Bitrate == 0 {
							h.Bitrate = bitrate
						} else {
							h.Bitrate = (h.Bitrate*3 + bitrate) / 4
						}
						e.health[source.ID] = h
						e.mu.Unlock()
						lastRate = time.Now()
						recent = 0
					}
					pending = append(pending[:0], pending[end:]...)
				}
			}
		}
		if err != nil {
			if collect && len(sample) > 8*1024 {
				e.measure(source.ID, sample)
			}
			return
		}
	}
}

func (e *StreamEngine) measure(id string, sample []byte) {
	select {
	case e.probeSlots <- struct{}{}:
	default:
		return
	}
	go func() {
		defer func() { <-e.probeSlots }()
		ctx, cancel := context.WithTimeout(e.root, 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, e.probe, "-v", "error", "-f", "mpegts", "-show_entries", "stream=codec_type,codec_name,width,height,avg_frame_rate", "-of", "json", "pipe:0")
		cmd.Stdin = bytes.NewReader(sample)
		raw, err := cmd.Output()
		if err != nil {
			return
		}
		var result struct {
			Streams []struct {
				Type          string `json:"codec_type"`
				Codec         string `json:"codec_name"`
				Width, Height int
				FrameRate     string `json:"avg_frame_rate"`
			}
		}
		if json.Unmarshal(raw, &result) != nil {
			return
		}
		for _, stream := range result.Streams {
			if stream.Type != "video" {
				continue
			}
			n, d, _ := strings.Cut(stream.FrameRate, "/")
			numerator, _ := strconv.ParseFloat(n, 64)
			denominator, _ := strconv.ParseFloat(d, 64)
			fps := 0.0
			if denominator > 0 {
				fps = numerator / denominator
			}
			e.mu.Lock()
			h := e.health[id]
			h.Width, h.Height, h.FPS, h.Codec = stream.Width, stream.Height, fps, stream.Codec
			e.health[id] = h
			e.mu.Unlock()
			return
		}
	}()
}

func (e *StreamEngine) ServeChannel(w http.ResponseWriter, r *http.Request, c Channel) {
	device := r.PathValue("user")
	if device == "" {
		device = r.URL.Query().Get("username")
	}
	if device == "" {
		device, _, _ = r.BasicAuth()
	}
	wait, cancel := context.WithTimeout(r.Context(), e.startup)
	defer cancel()
	pin := r.URL.Query().Get("source")
	if pin != "" && !hasChannelSource(c, pin) {
		http.NotFound(w, r)
		return
	}
	joinTime := time.Now()
	b, release, err := e.attachSource(wait, c, device, pin)
	if err != nil {
		if errors.Is(err, errDeviceLimit) {
			writeDeviceLimit(w)
			return
		}
		http.Error(w, "No upstream available", 503)
		return
	}
	defer release()
	var splice *tsSplice
	next := b.startAt()
	if r.URL.Query().Get("cm_join") == "fresh" {
		// Only this subscriber skips pre-request history. Never drain or
		// repin the shared session. Keep packets received during attach.
		b.mu.Lock()
		next = max(next, b.ringStart, b.replayStart)
		for next < b.seq && b.ring[next%ringSlots].at.Before(joinTime) {
			next++
		}
		b.mu.Unlock()
		splice = &tsSplice{waitPAT: true}
	}
	read := func(ctx context.Context) ([]byte, error) {
		for {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			data, n, err := b.packet(ctx, next)
			if err != nil {
				return nil, err
			}
			next = n
			if splice != nil {
				data = splice.packets(data)
				if len(data) == 0 {
					continue
				}
			}
			return data, nil
		}
	}
	packet, err := read(wait)
	if err != nil {
		http.Error(w, "No upstream available", 503)
		return
	}
	cancel()
	w.Header().Set("Content-Type", "video/mp2t")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	controller := http.NewResponseController(w)
	for {
		if r.Context().Err() != nil {
			return
		}
		_ = controller.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if _, err = w.Write(packet); err != nil {
			return
		}
		if err = controller.Flush(); err != nil {
			return
		}
		_ = controller.SetWriteDeadline(time.Time{})
		packet, err = read(r.Context())
		if err != nil {
			return
		}
	}
}

func (e *StreamEngine) deviceCount(username string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.deviceTotal(username, time.Now())
}

func (e *StreamEngine) activity() map[string]any {
	e.mu.Lock()
	defer e.mu.Unlock()
	providers := map[string]int{}
	for id, n := range e.inUse {
		providers[id] = n
	}
	channels := map[int]int{}
	for id, b := range e.sessions {
		channels[id] = b.viewers
	}
	health := map[string]SourceHealth{}
	for id, value := range e.health {
		health[id] = value
	}
	devices := map[string]int{}
	for id, count := range e.devices {
		devices[id] = count
	}
	now := time.Now()
	for lease, expires := range e.hlsDevices {
		if now.Before(expires) {
			devices[lease.device]++
		}
	}
	return map[string]any{"upstreams": providers, "viewers": channels, "quality": health, "devices": devices}
}
