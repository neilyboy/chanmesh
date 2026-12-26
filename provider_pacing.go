package main

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type upstreamWait struct {
	reason string
	until  time.Time
}

func (e *upstreamWait) Error() string { return e.reason }
func responseFailure(kind string, r *http.Response, now time.Time) error {
	msg := fmt.Sprintf("%s HTTP %d", kind, r.StatusCode)
	until := now
	switch r.StatusCode {
	case 401, 403:
		until = now.Add(24 * time.Hour)
	case 429:
		until = now.Add(8 * time.Hour)
	}
	header := strings.TrimSpace(r.Header.Get("Retry-After"))
	if sec, err := strconv.ParseInt(header, 10, 64); err == nil && sec > 0 {
		until = maxTime(until, now.Add(time.Duration(min(sec, int64(9223372036)))*time.Second))
	} else if date, err := http.ParseTime(header); err == nil {
		until = maxTime(until, date)
	}
	if until.After(now) {
		return &upstreamWait{msg, until}
	}
	return errors.New(msg)
}
func (p *Provider) honorWait(err error) bool {
	var wait *upstreamWait
	if !errors.As(err, &wait) {
		return false
	}
	if wait.until.After(p.MetadataPause) {
		p.MetadataPause, p.PauseReason = wait.until, wait.reason
	}
	p.Next = maxTime(p.Next, p.MetadataPause)
	return true
}
func (p *Provider) guideEligible() time.Time {
	wait := 8 * time.Hour
	if p.GuideError != "" {
		wait = min(24*time.Hour, 2*time.Hour<<min(max(p.GuideFailures-1, 0), 4))
	}
	if p.LastGuideAttempt.IsZero() {
		return p.MetadataPause
	}
	return maxTime(p.MetadataPause, p.LastGuideAttempt.Add(wait))
}
