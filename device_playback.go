package main

import (
	"errors"
	"net/http"
	"time"
)

type devicePlayback struct {
	MaxStreams int
	Quality    string
}

func qualityHeight(profile string) int {
	switch profile {
	case "1080p":
		return 1080
	case "720p":
		return 720
	case "480p":
		return 480
	}
	return 0
}

var errDeviceLimit = errors.New("device stream limit reached")

func writeDeviceLimit(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	http.Error(w, "Device stream limit reached. Stop another stream and try again.", http.StatusTooManyRequests)
}

type deviceHLSLease struct {
	device string
	key    hlsKey
}

func (e *StreamEngine) deviceTotal(device string, now time.Time) int {
	total := e.devices[device]
	for lease, expires := range e.hlsDevices {
		if !now.Before(expires) {
			delete(e.hlsDevices, lease)
		} else if lease.device == device {
			total++
		}
	}
	return total
}

func (e *StreamEngine) deviceHasCapacity(device string, limit int) bool {
	return limit == 0 || e.deviceTotal(device, time.Now()) < limit
}

func (e *StreamEngine) reserveDevice(device string, limit int) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.deviceHasCapacity(device, limit) {
		return false
	}
	e.devices[device]++
	return true
}

func (e *StreamEngine) releaseDevice(device string) {
	if e.devices[device] <= 1 {
		delete(e.devices, device)
	} else {
		e.devices[device]--
	}
}

func (e *StreamEngine) reserveHLSDevice(lease deviceHLSLease, limit int, ttl time.Duration) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	total := e.deviceTotal(lease.device, now)
	if _, active := e.hlsDevices[lease]; !active && limit > 0 && total >= limit {
		return false
	}
	e.hlsDevices[lease] = now.Add(ttl)
	return true
}
