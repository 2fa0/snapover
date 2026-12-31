package filetransfer

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/zeebo/blake3"
)

func TestScanAndReceiveFolderPreservesStructureAndAvoidsOverwrite(t *testing.T) {
	srcRoot := t.TempDir()
	srcDir := filepath.Join(srcRoot, "project")
	emptyDir := filepath.Join(srcDir, "empty-sub")
	nestedDir := filepath.Join(srcDir, "nested", "deep")
	if err := os.MkdirAll(emptyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(nestedDir, 0o700); err != nil {
		t.Fatal(err)
	}
	emptyFile := filepath.Join(nestedDir, "empty.txt")
	if err := os.WriteFile(emptyFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	scriptFile := filepath.Join(srcDir, "run.sh")
	scriptData := []byte("#!/bin/sh\necho ok\n")
	if err := os.WriteFile(scriptFile, scriptData, 0o755); err != nil {
		t.Fatal(err)
	}
	plan, err := ScanFolder(srcDir)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Name != "project" || plan.TotalSize != int64(len(scriptData)) {
		t.Fatalf("unexpected plan: name=%q total=%d count=%d", plan.Name, plan.TotalSize, len(plan.Entries))
	}

	recvDir := t.TempDir()
	// Pre-create a folder with the same name to verify non-overwriting publish.
	existing := filepath.Join(recvDir, "project")
	if err := os.Mkdir(existing, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(existing, "keep.txt"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}

	inc, err := BeginFolder(recvDir, plan.Name, plan.TotalSize, len(plan.Entries))
	if err != nil {
		t.Fatal(err)
	}
	manifest := blake3.New()
	for _, entry := range plan.Entries {
		if err := inc.AddEntry(entry.Index, entry.Path, entry.Directory, entry.Size, entry.Exec, entry.ModTime.UnixNano()); err != nil {
			inc.Abort()
			t.Fatal(err)
		}
		if entry.Directory {
			FeedFolderManifest(manifest, entry.Index, entry.Path, true, 0, nil)
			continue
		}
		data, err := os.ReadFile(filepath.Join(srcDir, filepath.FromSlash(entry.Path)))
		if err != nil {
			inc.Abort()
			t.Fatal(err)
		}
		if len(data) > 0 {
			if err := inc.AppendChunk(entry.Index, 0, data); err != nil {
				inc.Abort()
				t.Fatal(err)
			}
		}
		h := blake3.Sum256(data)
		if err := inc.FinishEntry(entry.Index, h[:]); err != nil {
			inc.Abort()
			t.Fatal(err)
		}
		FeedFolderManifest(manifest, entry.Index, entry.Path, false, entry.Size, h[:])
	}
	published, err := inc.Finish(len(plan.Entries), plan.TotalSize, manifest.Sum(nil))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(published) != "project (1)" {
		t.Fatalf("expected renamed folder, got %q", published)
	}
	// Original folder stayed intact.
	if b, err := os.ReadFile(filepath.Join(existing, "keep.txt")); err != nil || string(b) != "keep" {
		t.Fatalf("existing folder modified: %q %v", b, err)
	}
	// Empty dir and empty file preserved.
	if st, err := os.Stat(filepath.Join(published, "empty-sub")); err != nil || !st.IsDir() {
		t.Fatalf("empty dir missing: %v %v", st, err)
	}
	if b, err := os.ReadFile(filepath.Join(published, "nested", "deep", "empty.txt")); err != nil || len(b) != 0 {
		t.Fatalf("empty file mismatch: %v %v", len(b), err)
	}
	gotScript, err := os.ReadFile(filepath.Join(published, "run.sh"))
	if err != nil || !bytes.Equal(gotScript, scriptData) {
		t.Fatalf("script content mismatch: %v", err)
	}
	if runtime.GOOS != "windows" {
		st, err := os.Stat(filepath.Join(published, "run.sh"))
		if err != nil || st.Mode().Perm()&0o100 == 0 {
			t.Fatalf("exec bit lost: %v %v", st, err)
		}
	}
}

func TestFolderRejectsBadPathsAndCleansStage(t *testing.T) {
	recvDir := t.TempDir()
	inc, err := BeginFolder(recvDir, "safe", 10, 2)
	if err != nil {
		t.Fatal(err)
	}
	if err := inc.AddEntry(0, "", true, 0, false, 0); err != nil {
		t.Fatal(err)
	}
	if err := inc.AddEntry(1, "../escape.txt", false, 1, false, 0); err == nil {
		t.Fatal("accepted path traversal")
	}
	if err := inc.AddEntry(1, "missing/file.txt", false, 1, false, 0); err == nil {
		t.Fatal("accepted entry without parent dir")
	}
	if err := inc.AddEntry(1, "sub/", true, 0, false, 0); err == nil {
		t.Fatal("accepted entry with trailing slash")
	}
	inc.Abort()
	entries, err := os.ReadDir(recvDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("staging dir left behind: %v %v", entries, err)
	}
}

func TestFolderCorruptHashRefusesPublish(t *testing.T) {
	recvDir := t.TempDir()
	inc, err := BeginFolder(recvDir, "broken", 4, 2)
	if err != nil {
		t.Fatal(err)
	}
	if err := inc.AddEntry(0, "", true, 0, false, 0); err != nil {
		t.Fatal(err)
	}
	if err := inc.AddEntry(1, "data.bin", false, 4, false, 0); err != nil {
		t.Fatal(err)
	}
	if err := inc.AppendChunk(1, 0, []byte("abcd")); err != nil {
		t.Fatal(err)
	}
	bad := make([]byte, 32)
	if err := inc.FinishEntry(1, bad); err == nil {
		t.Fatal("accepted wrong file hash")
	}
	inc.Abort()
	entries, err := os.ReadDir(recvDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("staging dir leaked after hash failure: %v %v", entries, err)
	}
}

func TestScanFolderRejectsSymlinkAndInspectsMixed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation may require privileges on Windows")
	}
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(target, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(sub, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := ScanFolder(sub); err == nil || !strings.Contains(err.Error(), "符号链接") {
		t.Fatalf("expected symlink rejection, got %v", err)
	}

	okDir := filepath.Join(dir, "ok")
	if err := os.Mkdir(okDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(okDir, "a.txt"), []byte("12"), 0o600); err != nil {
		t.Fatal(err)
	}
	items, total, hasFolders, err := InspectPaths([]string{target, okDir})
	if err != nil || !hasFolders || len(items) != 2 || total != 7 {
		t.Fatalf("InspectPaths = items:%+v total:%d hasFolders:%v err:%v", items, total, hasFolders, err)
	}
}

func TestCleanStaleTransfersHandlesFolderMarker(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-25 * time.Hour)

	withMarker := filepath.Join(dir, folderStagePrefix+"12345")
	if err := os.MkdirAll(filepath.Join(withMarker, "root"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(withMarker, folderMarkerName), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(withMarker, old, old)

	withoutMarker := filepath.Join(dir, folderStagePrefix+"67890")
	if err := os.MkdirAll(filepath.Join(withoutMarker, "root"), 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(withoutMarker, old, old)

	if err := CleanStaleTransfers(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(withMarker); !os.IsNotExist(err) {
		t.Fatal("stale marked folder stage was not removed")
	}
	if _, err := os.Stat(withoutMarker); err != nil {
		t.Fatal("unmarked directory was unexpectedly removed")
	}
}

func TestFolderResumePointTracksOpenFileOffset(t *testing.T) {
	recvDir := t.TempDir()
	inc, err := BeginFolder(recvDir, "mid", 8, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer inc.Abort()
	if err := inc.AddEntry(0, "", true, 0, false, 0); err != nil {
		t.Fatal(err)
	}
	if idx, off, open := inc.ResumePoint(); idx != 1 || off != 0 || open {
		t.Fatalf("after root: idx=%d off=%d open=%v", idx, off, open)
	}
	if err := inc.AddEntry(1, "part.bin", false, 8, false, 0); err != nil {
		t.Fatal(err)
	}
	if idx, off, open := inc.ResumePoint(); idx != 1 || off != 0 || !open {
		t.Fatalf("after open: idx=%d off=%d open=%v", idx, off, open)
	}
	if err := inc.AppendChunk(1, 0, []byte("abc")); err != nil {
		t.Fatal(err)
	}
	if idx, off, open := inc.ResumePoint(); idx != 1 || off != 3 || !open {
		t.Fatalf("after chunk: idx=%d off=%d open=%v", idx, off, open)
	}
}

func TestPublishedFoldersSurviveStaleCleanup(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{folderStagePrefix + "123", ".snapover-incoming-123"} {
		f, err := BeginFolder(dir, name, 0, 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.AddEntry(0, "", true, 0, false, 0); err != nil {
			t.Fatal(err)
		}
		h := blake3.New()
		FeedFolderManifest(h, 0, "", true, 0, nil)
		saved, err := f.Finish(1, 0, h.Sum(nil))
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(name, folderStagePrefix) {
			if err := os.WriteFile(filepath.Join(saved, folderMarkerName), nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
		old := time.Now().Add(-25 * time.Hour)
		if err := os.Chtimes(saved, old, old); err != nil {
			t.Fatal(err)
		}
		if err := CleanStaleTransfers(dir); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(saved); err != nil {
			t.Fatalf("published folder removed: %v", err)
		}
	}
}
