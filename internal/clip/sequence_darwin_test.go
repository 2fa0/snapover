//go:build darwin

package clip

import (
	"errors"
	"testing"
)

func TestPlatformSequenceRunsOnClipboardThread(t *testing.T) {
	originalRun := runOnClipboardThread
	originalRead := readDarwinSequence
	t.Cleanup(func() {
		runOnClipboardThread = originalRun
		readDarwinSequence = originalRead
	})

	inside := false
	callbacks := 0
	runOnClipboardThread = func(fn func()) {
		callbacks++
		inside = true
		fn()
		inside = false
	}
	readDarwinSequence = func() (uint64, error) {
		if !inside {
			t.Fatal("changeCount read escaped the clipboard thread")
		}
		return 42, nil
	}

	seq, err := (MyGoBoard{}).Sequence()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if seq != 42 || callbacks != 1 {
		t.Fatalf("seq=%d callbacks=%d, want 42, 1", seq, callbacks)
	}

	readErr := errors.New("NSPasteboard 不可用")
	readDarwinSequence = func() (uint64, error) {
		if !inside {
			t.Fatal("changeCount read escaped the clipboard thread")
		}
		return 0, readErr
	}
	if _, err := (MyGoBoard{}).Sequence(); !errors.Is(err, readErr) {
		t.Fatalf("read error was lost: %v", err)
	}
}

func TestPlatformSequenceReportsStoppedClipboardThread(t *testing.T) {
	originalRun := runOnClipboardThread
	originalRead := readDarwinSequence
	t.Cleanup(func() {
		runOnClipboardThread = originalRun
		readDarwinSequence = originalRead
	})

	runOnClipboardThread = func(func()) {}
	readDarwinSequence = func() (uint64, error) {
		t.Fatal("should not run when clipboard thread is stopped")
		return 1, nil
	}

	if seq, err := (MyGoBoard{}).Sequence(); err == nil || seq != 0 {
		t.Fatalf("seq=%d err=%v, want 0 and non-nil error", seq, err)
	}
}
