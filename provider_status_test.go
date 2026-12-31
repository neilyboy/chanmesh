package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestManualEligibilityAndChangedHost(t *testing.T) {
	now := time.Now()
	p := &Provider{Kind: "m3u", URL: "https://old.invalid/list", LastAttempt: now, LastSuccess: now.Add(-time.Hour), Next: now.Add(time.Hour), RefreshMinutes: 60}
	if !p.manualEligible().Equal(now.Add(30 * time.Minute)) {
		t.Fatal("normal cooldown")
	}
	p.Failures = 1
	if !p.manualEligible().Equal(p.Next) {
		t.Fatal("failure delay")
	}
	p.MetadataPause = now.Add(2 * time.Hour)
	n, err := updateProvider(p, "demo", providerForm{Name: "Fixture", Kind: "m3u", URL: "https://new.invalid/list?private=example", Enabled: true})
	if err != nil || !n.AwaitingCatalog || n.SettingsSaved.IsZero() || !n.manualEligible().Equal(p.MetadataPause) || publicProvider(n).Origin != "new.invalid" {
		t.Fatal("new host incorrectly marked ready")
	}
}

func TestOfflineProviderComparisonDoesNotEchoConfiguration(t *testing.T) {
	s := newState()
	s.Providers["fixture"] = &Provider{Kind: "xtream", Name: "hidden-name", URL: "https://fixture.invalid/list?private=example", Error: "HTTP 522 hidden-error"}
	var b bytes.Buffer
	if err := providerOriginReport(s, "https://fixture.invalid", &b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), `"HTTP522":true`) || strings.Contains(b.String(), "hidden") || strings.Contains(b.String(), "example") || strings.Contains(b.String(), "fixture") {
		t.Fatal("unexpected diagnostic output")
	}
}
