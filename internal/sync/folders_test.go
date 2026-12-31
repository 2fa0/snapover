package sync

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/2fa0/snapover/internal/wire"
)

func TestSendFolderRoundTripPreservesTreeAndEmptyDirs(t *testing.T) {
	a, b := newPair(t)
	recvDir := t.TempDir()
	b.SetReceiveDir(recvDir)

	srcParent := t.TempDir()
	srcDir := filepath.Join(srcParent, "bundle")
	if err := os.MkdirAll(filepath.Join(srcDir, "empty"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(srcDir, "sub", "deep"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "sub", "deep", "zero.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	big := bytes.Repeat([]byte("snapover-folder-"), 32<<10) // 512 KiB (> 1 chunk)
	if err := os.WriteFile(filepath.Join(srcDir, "data.bin"), big, 0o600); err != nil {
		t.Fatal(err)
	}

	var gotNotice Notice
	noticeCh := make(chan Notice, 1)
	b.mu.Lock()
	b.OnNotice = func(n Notice) error {
		if n.Kind == NoticeFile && n.FileState == "complete" {
			noticeCh <- n
		}
		return nil
	}
	b.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	saved, err := a.SendFolder(ctx, b.LocalID, srcDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if saved != "bundle" {
		t.Fatalf("saved = %q, want bundle", saved)
	}
	select {
	case gotNotice = <-noticeCh:
	case <-time.After(3 * time.Second):
		t.Fatal("missing complete folder notice")
	}
	if !gotNotice.FileIsFolder || gotNotice.FileName != "bundle" || gotNotice.FilePath != filepath.Join(recvDir, "bundle") {
		t.Fatalf("unexpected notice: %+v", gotNotice)
	}
	if st, err := os.Stat(filepath.Join(recvDir, "bundle", "empty")); err != nil || !st.IsDir() {
		t.Fatalf("empty dir missing: %v %v", st, err)
	}
	if b, err := os.ReadFile(filepath.Join(recvDir, "bundle", "sub", "deep", "zero.txt")); err != nil || len(b) != 0 {
		t.Fatalf("empty file mismatch: %v %v", len(b), err)
	}
	if got, err := os.ReadFile(filepath.Join(recvDir, "bundle", "data.bin")); err != nil || !bytes.Equal(got, big) {
		t.Fatalf("data.bin mismatch: err=%v len=%d", err, len(got))
	}
}

func TestSendFolderRefusesPeerWithoutCapability(t *testing.T) {
	a, b := newPair(t)
	a.mu.Lock()
	a.sess.folderSupported = false
	a.mu.Unlock()

	srcDir := filepath.Join(t.TempDir(), "folder")
	if err := os.Mkdir(srcDir, 0o700); err != nil {
		t.Fatal(err)
	}
	recvDir := t.TempDir()
	b.SetReceiveDir(recvDir)

	if _, err := a.SendFolder(context.Background(), b.LocalID, srcDir, nil); err == nil {
		t.Fatal("expected error when peer lacks folder-transfer-v1")
	}
	entries, err := os.ReadDir(recvDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("receiver should not have staged anything: %v %v", entries, err)
	}
}

func TestReceiveFolderRejectsUnsupportedSession(t *testing.T) {
	_, b := newPair(t)
	recvDir := t.TempDir()
	b.SetReceiveDir(recvDir)
	b.mu.Lock()
	s := b.sess
	s.folderSupported = false
	b.mu.Unlock()

	payload, err := encodeForTest(wire.TypeFolderBegin, wire.FolderBegin{ItemID: "f1", Name: "x", TotalSize: 0, TotalCount: 1})
	if err != nil {
		t.Fatal(err)
	}
	if cur := s.receiveFile(wire.TypeFolderBegin, payload, nil); cur != nil {
		t.Fatal("expected unsupported folder begin to be rejected")
	}
	entries, err := os.ReadDir(recvDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("unexpected staging created: %v %v", entries, err)
	}
}

func TestSendFolderDisconnectResumesAndReportsChangedSource(t *testing.T) {
	left, right := newIdentities(t)
	a, b := engineFor(t, left, &memBoard{}), engineFor(t, right, &memBoard{})
	a.SetPairing(true)
	b.SetPairing(true)
	attach := func() {
		client, server := handshakePair(t, left, right)
		go a.Attach(server, false)
		go b.Attach(client, true)
	}
	attach()
	waitFor(t, func() bool { approvePair(t, a, b); return a.Connected() && b.Connected() })
	defer a.Stop()
	defer b.Stop()

	recvDir := t.TempDir()
	b.SetReceiveDir(recvDir)

	srcDir := filepath.Join(t.TempDir(), "resume-dir")
	if err := os.MkdirAll(filepath.Join(srcDir, "empty"), 0o700); err != nil {
		t.Fatal(err)
	}
	payload := bytes.Repeat([]byte("R"), 20<<20)
	if err := os.WriteFile(filepath.Join(srcDir, "a.bin"), payload, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "b.bin"), []byte("second"), 0o600); err != nil {
		t.Fatal(err)
	}

	ctrl := NewFileControl()
	ctrl.Pause(true)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var disconnected atomic.Bool
	reattached := false
	b.mu.Lock()
	b.OnNotice = func(n Notice) error {
		if n.Kind == NoticeFile && n.FileState == "receiving" && disconnected.CompareAndSwap(false, true) {
			a.Disconnect()
		}
		return nil
	}
	b.mu.Unlock()
	saved, err := a.SendFolderControlled(ctx, b.LocalID, srcDir, ctrl, nil, func() {
		if !reattached {
			reattached = true
			ctrl.Pause(false)
			attach()
		}
	})
	if err != nil {
		t.Fatalf("SendFolderControlled failed: %v", err)
	}
	if !disconnected.Load() || !reattached {
		t.Fatalf("resume path not exercised: disconnected=%v reattached=%v", disconnected.Load(), reattached)
	}
	if saved != "resume-dir" {
		t.Fatalf("saved = %q, want resume-dir", saved)
	}
	if got, err := os.ReadFile(filepath.Join(recvDir, "resume-dir", "a.bin")); err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("a.bin mismatch: err=%v len=%d", err, len(got))
	}
	if got, err := os.ReadFile(filepath.Join(recvDir, "resume-dir", "b.bin")); err != nil || string(got) != "second" {
		t.Fatalf("b.bin mismatch: err=%v got=%q", err, got)
	}
	if st, err := os.Stat(filepath.Join(recvDir, "resume-dir", "empty")); err != nil || !st.IsDir() {
		t.Fatalf("empty dir missing after resume: %v %v", st, err)
	}

	// Mutating a file while reconnecting reports ErrFileOutcomeUnknown.
	srcDir2 := filepath.Join(t.TempDir(), "changed-dir")
	if err := os.MkdirAll(srcDir2, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir2, "big.bin"), payload, 0o600); err != nil {
		t.Fatal(err)
	}
	ctrl2 := NewFileControl()
	ctrl2.Pause(true)
	var disconnected2 atomic.Bool
	reattached2 := false
	b.mu.Lock()
	b.OnNotice = func(n Notice) error {
		if n.Kind == NoticeFile && n.FileState == "receiving" && disconnected2.CompareAndSwap(false, true) {
			a.Disconnect()
		}
		return nil
	}
	b.mu.Unlock()
	_, err = a.SendFolderControlled(ctx, b.LocalID, srcDir2, ctrl2, nil, func() {
		if !reattached2 {
			reattached2 = true
			_ = os.WriteFile(filepath.Join(srcDir2, "big.bin"), []byte("changed"), 0o600)
			ctrl2.Pause(false)
			attach()
		}
	})
	if err != ErrFileOutcomeUnknown {
		t.Fatalf("changed folder source reported %v, want ErrFileOutcomeUnknown", err)
	}
}

func TestFileBeginResumeRejectsFolderEntry(t *testing.T) {
	_, b := newPair(t)
	recvDir := t.TempDir()
	b.SetReceiveDir(recvDir)
	b.mu.Lock()
	s := b.sess
	b.mu.Unlock()

	folderPayload, err := encodeForTest(wire.TypeFolderBegin, wire.FolderBegin{Resumable: true, ItemID: "mixed-1", Name: "dir", TotalSize: 4, TotalCount: 2})
	if err != nil {
		t.Fatal(err)
	}
	cur := s.receiveFile(wire.TypeFolderBegin, folderPayload, nil)
	if cur == nil || cur.folder == nil {
		t.Fatal("expected folder receive to start")
	}
	s.resumeFiles.put(s.resumePeer, cur, "")
	s.resumeFiles.release(s.resumePeer, cur.id)

	filePayload, err := encodeForTest(wire.TypeFileBegin, wire.FileBegin{Resumable: true, ItemID: "mixed-1", Name: "dir", TotalSize: 4})
	if err != nil {
		t.Fatal(err)
	}
	if got := s.receiveFile(wire.TypeFileBegin, filePayload, nil); got != nil {
		t.Fatal("expected file resume against parked folder to be rejected")
	}
}

func encodeForTest(typ byte, v any) ([]byte, error) {
	var buf bytes.Buffer
	if err := wire.WriteMsg(&buf, typ, v); err != nil {
		return nil, err
	}
	return buf.Bytes()[5:], nil
}

func TestFolderLostFinalAckDoesNotReplay(t *testing.T) {
	left, right := newIdentities(t)
	client, server := handshakePair(t, left, right)
	defer client.NetConn().Close()
	s := newSession(server, "peer", false, discardLog(), nil)
	defer s.Close()
	s.folderSupported, s.fileResumeSupported = true, true
	e := &Engine{sess: s}
	go s.readLoop()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	result := make(chan error, 1)
	ctrl := NewFileControl()
	src := t.TempDir()
	var retried atomic.Bool
	go func() {
		_, err := e.SendFolderControlled(ctx, "peer", src, ctrl, nil, func() { retried.Store(true); cancel() })
		result <- err
	}()
	_ = client.SetDeadline(time.Now().Add(4 * time.Second))
	for _, step := range []struct {
		typ   byte
		state string
	}{
		{wire.TypeFolderBegin, "ready"}, {wire.TypeFolderEntry, "entry"}, {wire.TypeFolderEnd, ""},
	} {
		typ, _, err := wire.ReadFrame(client)
		if err != nil || typ != step.typ {
			t.Fatalf("frame %d, expected %d: %v", typ, step.typ, err)
		}
		if step.state == "" {
			break
		}
		if err := wire.WriteMsg(client, wire.TypeFileResult, wire.FileResult{ItemID: ctrl.id, State: step.state}); err != nil {
			t.Fatal(err)
		}
	}
	client.NetConn().Close()
	if err := <-result; err != ErrFileOutcomeUnknown || retried.Load() {
		t.Fatalf("error %v, retried %v", err, retried.Load())
	}
}

func TestFolderChangedBeforePublish(t *testing.T) {
	a, b := newPair(t)
	dst, src := t.TempDir(), t.TempDir()
	b.SetReceiveDir(dst)
	path := filepath.Join(src, "demo.txt")
	if err := os.WriteFile(path, []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	changed := false
	_, err := a.SendFolder(t.Context(), b.LocalID, src, func(done, total int64) {
		if done == total && !changed {
			if err := os.WriteFile(path, []byte("updated"), 0600); err != nil {
				t.Fatal(err)
			}
			changed = true
		}
	})
	if err == nil || !changed {
		t.Fatalf("changed=%v, err=%v", changed, err)
	}
	if entries, err := os.ReadDir(dst); err != nil || len(entries) != 0 {
		t.Fatalf("unexpected entries %v, err=%v", entries, err)
	}
}
