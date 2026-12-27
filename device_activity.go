package main

import (
	"context"
	"net"
	"net/http"
	"sort"
	"sync"
	"time"
)

type deviceSeen struct {
	At time.Time
	IP string
}

type deviceRequest struct {
	cancel        context.CancelFunc
	expiryTimer   *time.Timer
	expires       time.Time
	done          chan struct{}
	reconnect     string
	active        bool
	vod, provider string
}

type deviceActivity struct {
	exports  map[string]map[string]exportCheck
	mu       sync.Mutex
	seen     map[string]deviceSeen
	requests map[string]map[*deviceRequest]struct{}
}

func (a *App) authenticateDevice(s *State, r *http.Request) (user, pass, status string) {
	user, pass, ok := deviceAuth(s, r)
	if !ok {
		return user, "", ""
	}
	now := time.Now()
	status = s.DeviceSubscriptions[user].status(now)
	if status == "Active" {
		ip, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			ip = r.RemoteAddr
		}
		d := &a.deviceActivity
		d.mu.Lock()
		if d.seen == nil {
			d.seen = make(map[string]deviceSeen)
		}
		d.seen[user] = deviceSeen{now, ip}
		d.mu.Unlock()
	}
	return user, pass, status
}

func rejectDevice(w http.ResponseWriter, status string) {
	if status == "" {
		http.Error(w, "Invalid device credentials", http.StatusUnauthorized)
		return
	}
	http.Error(w, "Device subscription: "+status, http.StatusForbidden)
}

func deviceReconnectKey(r *http.Request, stream, variant string) string {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	return stream + "\x00" + ip + "\x00" + r.UserAgent() + "\x00" + variant
}

func (a *App) beginDeviceRequest(w http.ResponseWriter, r *http.Request, user, title, reconnect string) (*http.Request, *deviceRequest, func()) {
	d := &a.deviceActivity
	d.mu.Lock()
	defer d.mu.Unlock()
	var sub deviceSubscription
	for {
		if r.Context().Err() != nil {
			return nil, nil, nil
		}
		s, _ := a.store.snapshot()
		if _, _, valid := deviceAuth(s, r); !valid {
			rejectDevice(w, "")
			return nil, nil, nil
		}
		sub = s.DeviceSubscriptions[user]
		if status := sub.status(time.Now()); status != "Active" {
			rejectDevice(w, status)
			return nil, nil, nil
		}
		limit := s.DevicePlayback[user].MaxStreams
		engine, ok := a.tuner.(*StreamEngine)
		if reconnect == "" || limit == 0 || !ok || engine.deviceCount(user) < limit {
			break
		}
		var prior *deviceRequest
		for request := range d.requests[user] {
			if request.reconnect == reconnect {
				prior = request
				break
			}
		}
		if prior == nil {
			break
		}
		prior.cancel()
		d.mu.Unlock()
		select {
		case <-prior.done:
		case <-r.Context().Done():
		}
		d.mu.Lock()
	}
	ctx, cancel := context.WithCancel(r.Context())
	request := &deviceRequest{cancel: cancel, done: make(chan struct{}), vod: title, reconnect: reconnect}
	d.setRequestExpiry(request, sub.ends())
	if d.requests == nil {
		d.requests = make(map[string]map[*deviceRequest]struct{})
	}
	if d.requests[user] == nil {
		d.requests[user] = make(map[*deviceRequest]struct{})
	}
	d.requests[user][request] = struct{}{}
	return r.WithContext(ctx), request, func() {
		cancel()
		d.mu.Lock()
		defer d.mu.Unlock()
		d.setRequestExpiry(request, time.Time{})
		delete(d.requests[user], request)
		close(request.done)
		if len(d.requests[user]) == 0 {
			delete(d.requests, user)
		}
	}
}

// The caller holds d.mu.
func (d *deviceActivity) setRequestExpiry(request *deviceRequest, end time.Time) {
	if request.expires.Equal(end) {
		return
	}
	if request.expiryTimer != nil {
		request.expiryTimer.Stop()
		request.expiryTimer = nil
	}
	request.expires = end
	if !end.IsZero() {
		request.expiryTimer = time.AfterFunc(time.Until(end), func() {
			d.mu.Lock()
			defer d.mu.Unlock()
			if request.expires.Equal(end) {
				request.cancel()
			}
		})
	}
}

func (a *App) refreshDeviceExpiry(user string) {
	d := &a.deviceActivity
	d.mu.Lock()
	defer d.mu.Unlock()
	s, _ := a.store.snapshot()
	end := s.DeviceSubscriptions[user].ends()
	for request := range d.requests[user] {
		d.setRequestExpiry(request, end)
	}
}

func (a *App) kickDevice(user string) {
	d := &a.deviceActivity
	d.mu.Lock()
	for request := range d.requests[user] {
		request.cancel()
	}
	d.mu.Unlock()
	if e, ok := a.tuner.(*StreamEngine); ok {
		e.mu.Lock()
		for lease := range e.hlsDevices {
			if lease.device == user {
				delete(e.hlsDevices, lease)
			}
		}
		e.mu.Unlock()
	}
}

func (a *App) forgetDevice(user string) {
	a.kickDevice(user)
	d := &a.deviceActivity
	d.mu.Lock()
	delete(d.seen, user)
	d.mu.Unlock()
}

type deviceWatch struct {
	Kind, Title, Provider string
	Count                 int
}

type deviceAccountView struct {
	Username, Name, Status string
	deviceSubscription
	MaxStreams, ActiveStreams, LiveStreams, VODStreams int
	DaysLeft                                           *int
	LastSeen                                           *time.Time
	IP                                                 string
	Watching                                           []deviceWatch
}

func (a *App) accounts(s *State) map[string]any {
	now := time.Now()
	accounts := make(map[string]*deviceAccountView, len(s.Devices))
	for user := range s.Devices {
		sub := s.DeviceSubscriptions[user]
		row := &deviceAccountView{Username: user, Name: s.DeviceNames[user], Status: sub.status(now), deviceSubscription: sub,
			MaxStreams: s.DevicePlayback[user].MaxStreams, Watching: []deviceWatch{}}
		if end := sub.ends(); !end.IsZero() {
			days := int((max(0, end.Sub(now)) + 24*time.Hour - 1) / (24 * time.Hour))
			row.DaysLeft = &days
		}
		accounts[user] = row
	}
	providers := map[string]int{}
	if e, ok := a.tuner.(*StreamEngine); ok {
		e.mu.Lock()
		for id, n := range e.inUse {
			if p := s.Providers[id]; p != nil && n > 0 {
				providers[p.Name] += n
			}
		}
		for user, row := range accounts {
			row.ActiveStreams = e.deviceTotal(user, now)
		}
		type liveView struct{ name, provider string }
		live := make(map[int]liveView)
		for id, b := range e.sessions {
			b.mu.Lock()
			info := liveView{name: b.channel.Name}
			for _, source := range b.channel.Sources {
				if p := s.Providers[source.Provider]; source.ID == b.source && p != nil {
					info.provider = p.Name
					break
				}
			}
			b.mu.Unlock()
			live[id] = info
			for user, n := range b.devices {
				if row := accounts[user]; row != nil {
					row.LiveStreams += n
					row.Watching = append(row.Watching, deviceWatch{"Live", info.name, info.provider, n})
				}
			}
		}
		for lease, end := range e.hlsDevices {
			if row := accounts[lease.device]; row != nil && now.Before(end) {
				info := live[lease.key.channel]
				if info.name == "" {
					if ch := findChannel(s, lease.key.channel); ch != nil {
						info.name = ch.Name
					}
				}
				row.LiveStreams++
				row.Watching = append(row.Watching, deviceWatch{"HLS", info.name, info.provider, 1})
			}
		}
		e.mu.Unlock()
	}
	d := &a.deviceActivity
	d.mu.Lock()
	rows := make([]*deviceAccountView, 0, len(accounts))
	for user, row := range accounts {
		if seen, ok := d.seen[user]; ok {
			row.LastSeen, row.IP = &seen.At, seen.IP
		}
		for request := range d.requests[user] {
			if request.active {
				row.VODStreams++
				row.Watching = append(row.Watching, deviceWatch{"VOD", request.vod, request.provider, 1})
			}
		}
		rows = append(rows, row)
	}
	d.mu.Unlock()
	sort.Slice(rows, func(i, j int) bool { return rows[i].Username < rows[j].Username })
	return map[string]any{"accounts": rows, "providers": providers}
}
