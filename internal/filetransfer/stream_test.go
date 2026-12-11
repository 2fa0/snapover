package filetransfer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSaveStreamSuccessAndDeduplicate(t *testing.T) {
	dir := t.TempDir()
	payload := []byte("hello localsend stream")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	var lastDone, lastTotal int64
	first, err := SaveStream(context.Background(), dir, "note.txt", int64(len(payload)), bytes.NewReader(payload), hexSum, func(done, total int64) {
		lastDone, lastTotal = done, total
	})
	if err != nil {
		t.Fatalf("SaveStream failed: %v", err)
	}
	if filepath.Base(first) != "note.txt" {
		t.Fatalf("unexpected first path: %s", first)
	}
	if lastDone != int64(len(payload)) || lastTotal != int64(len(payload)) {
		t.Fatalf("unexpected progress: %d/%d", lastDone, lastTotal)
	}
	got, err := os.ReadFile(first)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("unexpected content: %q err=%v", got, err)
	}

	second, err := SaveStream(context.Background(), dir, "note.txt", int64(len(payload)), bytes.NewReader(payload), "", nil)
	if err != nil {
		t.Fatalf("second SaveStream failed: %v", err)
	}
	if filepath.Base(second) != "note (1).txt" {
		t.Fatalf("expected deduplicated name, got %s", second)
	}
}

func TestSaveStreamChecksumMismatch(t *testing.T) {
	dir := t.TempDir()
	payload := []byte("corrupted")
	_, err := SaveStream(context.Background(), dir, "bad.bin", int64(len(payload)), bytes.NewReader(payload), "0000000000000000000000000000000000000000000000000000000000000000", nil)
	if !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("expected ErrChecksumMismatch, got %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir failed: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected empty dir after failure, got %d entries", len(entries))
	}
}

func TestSaveStreamEmptyFile(t *testing.T) {
	dir := t.TempDir()
	if _, err := SaveStream(t.Context(), dir, "invalid.bin", 0, bytes.NewReader([]byte("extra")), "", nil); err == nil {
		t.Fatal("accepted an inconsistent size")
	}
	path, err := SaveStream(t.Context(), dir, "empty.bin", 0, bytes.NewReader(nil), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(path) {
		t.Fatalf("receive folder contains %v, err = %v", entries, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() != 0 {
		t.Fatalf("expected an empty file, got %v, err = %v", info, err)
	}
}
