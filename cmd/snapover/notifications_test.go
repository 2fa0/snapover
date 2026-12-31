package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	clipsync "github.com/2fa0/snapover/internal/sync"
)

type fakeFileNotification struct {
	id    string
	live  map[string]bool
	shown chan string
}

func (n *fakeFileNotification) Show() error { n.live[n.id] = true; n.shown <- n.id; return nil }
func (n *fakeFileNotification) Close()      { delete(n.live, n.id) }

func TestFileNotificationsAreBoundedAndReleasedAtShutdown(t *testing.T) {
	t.Run("windows", func(t *testing.T) { checkFileNotifications(t, "windows", 1) })
	t.Run("darwin", func(t *testing.T) { checkFileNotifications(t, "darwin", maxFileNotifications) })
}

func checkFileNotifications(t *testing.T, goos string, limit int) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	queue := make(chan fileNotification, maxFileNotifications)
	shown := make(chan string, 1)
	live := make(map[string]bool)
	done := make(chan struct{})
	go func() {
		defer close(done)
		runFileNotifications(ctx, queue, goos, func(id string, n fileNotification) notificationHandle {
			if len(live) >= limit {
				panic("old notification was not released")
			}
			return &fakeFileNotification{id: id, live: live, shown: shown}
		}, nil)
	}()
	for i := 0; i < 100; i++ {
		queue <- fileNotification{body: fmt.Sprint(i)}
		select {
		case id := <-shown:
			if id != fmt.Sprintf("snapover-file-%d", i%limit) {
				t.Fatal(id)
			}
		case <-time.After(time.Second):
			t.Fatal("notification stalled")
		}
	}
	cancel()
	<-done
	if len(live) != 0 {
		t.Fatal("notification callbacks retained at shutdown")
	}
}

func TestReceiveNotifierCoalescesSamePeerAndDir(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var mu sync.Mutex
	var got []fileNotification
	ch := make(chan fileNotification, 10)
	rn := newReceiveNotifier(ctx, 40*time.Millisecond, 200*time.Millisecond, func(n fileNotification) {
		mu.Lock()
		got = append(got, n)
		mu.Unlock()
		ch <- n
	})

	dirA := filepath.Join(t.TempDir(), "recv-a")
	dirB := filepath.Join(t.TempDir(), "recv-b")

	// Two files from peer1 into dirA coalesce into one summary opening dirA.
	rn.add(clipsync.Notice{PeerID: "peer1", FileName: "a.txt", FilePath: filepath.Join(dirA, "a.txt"), FileTotal: 1024})
	rn.add(clipsync.Notice{PeerID: "peer1", FileName: "b.txt", FilePath: filepath.Join(dirA, "b.txt"), FileTotal: 2048})

	// One file from peer2 into dirA stays separate and reveals the file.
	rn.add(clipsync.Notice{PeerID: "peer2", FileName: "c.txt", FilePath: filepath.Join(dirA, "c.txt"), FileTotal: 512})

	// One file from peer1 into dirB stays separate and reveals the file.
	rn.add(clipsync.Notice{PeerID: "peer1", FileName: "d.txt", FilePath: filepath.Join(dirB, "d.txt"), FileTotal: 256})

	for range 3 {
		select {
		case <-ch:
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for coalesced notifications")
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 3 {
		t.Fatalf("got %d notifications, want 3: %+v", len(got), got)
	}
	var sawBatch, sawPeer2, sawDirB bool
	for _, n := range got {
		switch {
		case n.dir == dirA && n.path == "":
			sawBatch = true
			if !strings.Contains(n.body, "2 个文件") || !strings.Contains(n.body, "3.0 KB") {
				t.Fatalf("unexpected batch body: %q", n.body)
			}
		case n.path == filepath.Join(dirA, "c.txt") && n.dir == "":
			sawPeer2 = true
		case n.path == filepath.Join(dirB, "d.txt") && n.dir == "":
			sawDirB = true
		default:
			t.Fatalf("unexpected notification: %+v", n)
		}
	}
	if !sawBatch || !sawPeer2 || !sawDirB {
		t.Fatalf("missing expected notifications: batch=%v peer2=%v dirB=%v", sawBatch, sawPeer2, sawDirB)
	}
}

func TestReceiveNotifierStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	fired := make(chan fileNotification, 1)
	rn := newReceiveNotifier(ctx, 80*time.Millisecond, 200*time.Millisecond, func(n fileNotification) {
		fired <- n
	})
	rn.add(clipsync.Notice{PeerID: "peer1", FileName: "a.txt", FilePath: "/tmp/a.txt", FileTotal: 10})
	cancel()
	select {
	case n := <-fired:
		t.Fatalf("notification fired after cancel: %+v", n)
	case <-time.After(140 * time.Millisecond):
	}
}
