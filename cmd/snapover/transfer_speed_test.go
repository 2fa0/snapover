package main

import (
	"strings"
	"testing"
	"time"
)

func TestSpeedTrackerSmoothingAndETA(t *testing.T) {
	var s speedTracker
	base := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

	// Anchor sample produces neither speed nor ETA.
	s.Sample(base, 0)
	if got := s.Suffix(base, 0, 100<<20, false); got != "" {
		t.Fatalf("anchor sample produced suffix %q", got)
	}

	// First rate sample shows speed, hides ETA until enough samples and time pass.
	t1 := base.Add(500 * time.Millisecond)
	s.Sample(t1, 5<<20)
	rate, ok := s.Rate(t1)
	if !ok || rate < 9.9*(1<<20) || rate > 10.1*(1<<20) {
		t.Fatalf("unexpected initial rate: %v ok=%v", rate, ok)
	}
	if _, ok := s.ETA(t1, 5<<20, 100<<20); ok {
		t.Fatal("ETA appeared with insufficient samples/elapsed time")
	}
	if got := s.Suffix(t1, 5<<20, 100<<20, false); got != " · 10.0 MB/s" {
		t.Fatalf("unexpected suffix before ETA: %q", got)
	}

	// Second sample after >=1s enables ETA.
	t2 := base.Add(1500 * time.Millisecond)
	s.Sample(t2, 15<<20)
	eta, ok := s.ETA(t2, 15<<20, 35<<20)
	if !ok || eta != 2*time.Second {
		t.Fatalf("unexpected ETA: %v ok=%v", eta, ok)
	}
	if got := s.Suffix(t2, 15<<20, 35<<20, false); got != " · 10.0 MB/s · 剩余 2 秒" {
		t.Fatalf("zh suffix = %q", got)
	}
	if got := s.Suffix(t2, 15<<20, 35<<20, true); got != " · 10.0 MB/s · 2s left" {
		t.Fatalf("en suffix = %q", got)
	}

	// At 100%, speed and ETA are hidden while waiting for confirmation.
	if got := s.Suffix(t2, 35<<20, 35<<20, false); got != "" {
		t.Fatalf("completed suffix should be empty, got %q", got)
	}

	// Stall hides both after timeout.
	if got := s.Suffix(t2.Add(5*time.Second), 15<<20, 35<<20, false); got != "" {
		t.Fatalf("stalled suffix should be empty, got %q", got)
	}

	// Reset (pause / reconnect) hides both and restarts cleanly.
	s.Reset()
	if got := s.Suffix(t2, 15<<20, 35<<20, false); got != "" {
		t.Fatalf("reset suffix should be empty, got %q", got)
	}

	// Backward progress resets anchor cleanly.
	s.Sample(t2, 15<<20)
	s.Sample(t2.Add(500*time.Millisecond), 20<<20)
	s.Sample(t2.Add(time.Second), 10<<20)
	if got := s.Suffix(t2.Add(time.Second), 10<<20, 35<<20, false); got != "" {
		t.Fatalf("backward offset should reset, got %q", got)
	}
}

func TestFormatBytesAndETA(t *testing.T) {
	if got := formatBytes(2 << 30); got != "2.00 GB" {
		t.Fatalf("formatBytes 2GB = %q", got)
	}
	if got := formatETA(90*time.Second, false); got != "剩余 1 分 30 秒" {
		t.Fatalf("zh 90s = %q", got)
	}
	if got := formatETA(90*time.Second, true); got != "1m 30s left" {
		t.Fatalf("en 90s = %q", got)
	}
	if got := formatETA(3600*time.Second, false); !strings.Contains(got, "1 小时") {
		t.Fatalf("zh 1h = %q", got)
	}
	if got := formatETA(3660*time.Second, true); got != "1h 1m left" {
		t.Fatalf("en 61m = %q", got)
	}
}
