package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTransferLogRetentionLimitAndClear(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	l := newTransferLog(dir)
	l.now = func() time.Time { return now }

	// Old entry beyond 30 days is pruned.
	if err := l.append(transferRecord{
		At:        now.Add(-31 * 24 * time.Hour).UnixMilli(),
		Direction: "receive",
		Channel:   "snapover",
		Name:      "expired.txt",
		Status:    "complete",
	}); err != nil {
		t.Fatal(err)
	}
	if got := l.list(); len(got) != 0 {
		t.Fatalf("expired entry not pruned: %+v", got)
	}

	// Cap at maxTransferLogEntries keeping newest first.
	for i := 0; i < maxTransferLogEntries+10; i++ {
		if err := l.append(transferRecord{
			ID:        fmt.Sprintf("id-%d", i),
			At:        now.Add(time.Duration(i) * time.Second).UnixMilli(),
			Direction: "send",
			Channel:   "snapover",
			Name:      fmt.Sprintf("f-%d.txt", i),
			Size:      int64(i * 10),
			Status:    "complete",
		}); err != nil {
			t.Fatal(err)
		}
	}
	l.flush()

	// Reload from disk verifies persistence and pruning.
	reloaded := newTransferLog(dir)
	reloaded.now = func() time.Time { return now.Add(time.Hour) }
	entries := reloaded.list()
	if len(entries) != maxTransferLogEntries {
		t.Fatalf("len = %d, want %d", len(entries), maxTransferLogEntries)
	}
	if entries[0].Name != fmt.Sprintf("f-%d.txt", maxTransferLogEntries+9) {
		t.Fatalf("newest entry = %q", entries[0].Name)
	}
	if err := reloaded.clear(); err != nil {
		t.Fatal(err)
	}
	reloaded.flush()
	if got := reloaded.list(); len(got) != 0 {
		t.Fatalf("log not cleared: %+v", got)
	}
	// Clearing also removes file cleanly.
	if _, err := os.Stat(filepath.Join(dir, "transfers.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected transfers.json to be removed, stat err = %v", err)
	}
}

func TestTransferLogWebSessionAndExpiry(t *testing.T) {
	l := newTransferLog(t.TempDir())
	now := time.Now()
	l.now = func() time.Time { return now }
	if err := l.append(transferRecord{Channel: "web", PeerID: "demo-session", Status: "offered"}); err != nil {
		t.Fatal(err)
	}
	l.flush()
	data, err := os.ReadFile(l.path)
	if err != nil || bytes.Contains(data, []byte("demo-session")) || !bytes.Contains(data, []byte("offered")) {
		t.Fatalf("unexpected web record, read error %v", err)
	}
	now = now.Add(transferLogRetention + time.Second)
	if len(l.list()) != 0 {
		t.Fatal("expired record still visible")
	}
	l.flush()
}
