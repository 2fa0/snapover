package main

import (
	"github.com/2fa0/snapover/internal/settings"
	clipsync "github.com/2fa0/snapover/internal/sync"
	"github.com/2fa0/snapover/internal/webclip"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestFilesViewFollowsTransferState(t *testing.T) {
	a := interfaceTestApp(t)
	a.receiveMessage = "收到 other.pdf，已保存到接收文件夹"
	tt := ui.NewTester(a.filesView, 460, 310)
	if !tt.HasText("选择文件…") || !tt.HasText("连接设备") {
		t.Fatal("empty window needs file selection and a way to connect")
	}
	for _, label := range []string{"发送", "完成", "收到 other.pdf", "接收位置", "打开接收文件夹"} {
		if _, ok := tt.Find(label); ok {
			t.Fatalf("empty window includes unrelated action or receiving information: %s", label)
		}
	}
	if tt.HasText("收到 other.pdf") || tt.HasText(a.engine.ReceiveDir()) {
		t.Fatal("receiving information leaked into the sending window")
	}

	a.filePaths, a.fileSize = []string{"报告.pdf"}, 1024
	a.fileBusy, a.fileRecipient = true, "office-mac"
	a.fileMessage = "已传输 512 B / 1 KB"
	tt.Frame()
	if !tt.HasText("发送到 office-mac") || !tt.HasText("文件发送进度") || !tt.HasText(a.fileMessage) {
		t.Fatal("active transfer lost its recipient or progress")
	}
	for _, label := range []string{"更换…", "发送", "连接设备", "完成"} {
		if _, ok := tt.Find(label); ok {
			t.Fatalf("active transfer exposes an unavailable action: %s", label)
		}
	}

	// The success receipt still names the recipient even after it disconnects.
	a.fileBusy, a.fileSent, a.fileMessage = false, true, "已发送"
	tt.Frame()
	if !tt.HasText("发送到 office-mac") || !tt.HasText("已发送") || !tt.HasText("完成") {
		t.Fatal("completed transfer lost its receipt")
	}
	if tt.HasText("连接设备") || tt.HasText("文件发送进度") {
		t.Fatal("completed transfer still shows connection or progress controls")
	}

	path := filepath.Join(t.TempDir(), "next.txt")
	if err := os.WriteFile(path, []byte("next"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.selectFile([]string{path})
	tt.Frame()
	if a.fileSent || a.fileRecipient != "" || tt.HasText("已发送") || tt.HasText("完成") {
		t.Fatal("selecting another file retained the previous success state")
	}
	if !tt.HasText("next.txt") || !tt.HasText("更换…") {
		t.Fatal("selected file is missing its summary or replacement action")
	}
}

func TestFilesViewSummarizesBatchSelection(t *testing.T) {
	a := interfaceTestApp(t)
	tt := ui.NewTester(a.filesView, 460, 310)
	dir := t.TempDir()
	var paths []string
	for _, name := range []string{"一.txt", "二.txt", "三.txt", "四.txt"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	a.selectFile(paths)
	if len(a.filePaths) != 4 || a.fileSize != 28 {
		t.Fatalf("batch not selected: %v %d", a.filePaths, a.fileSize)
	}
	tt.Frame()
	// The narrow drop zone names a few entries and counts the rest.
	if !tt.HasText("4 个文件：一.txt、二.txt、三.txt 等") || !tt.HasText("28 B") || !tt.HasText("更换…") {
		t.Fatal("batch selection is missing its summary or size")
	}
	// Selecting a folder with files is now accepted and marked for capability checks.
	a.selectFile([]string{paths[0], dir})
	if !a.fileSelected() || !a.fileHasFolders || a.fileDirCount != 1 {
		t.Fatalf("mixed folder selection not tracked: selected=%v hasFolders=%v dirCount=%d msg=%q", a.fileSelected(), a.fileHasFolders, a.fileDirCount, a.fileMessage)
	}
	tt.Frame()
	if !tt.HasText("移除文件夹") || !tt.HasText("2 项：一.txt") {
		t.Fatal("mixed selection missing remove-folders action or summary")
	}
	clickInterface(t, tt, "移除文件夹")
	if a.fileHasFolders || len(a.filePaths) != 1 || a.filePaths[0] != paths[0] {
		t.Fatalf("remove folders failed: paths=%v hasFolders=%v", a.filePaths, a.fileHasFolders)
	}
	// A missing path still clears the selection with a reason.
	a.selectFile([]string{filepath.Join(dir, "missing.txt")})
	if a.fileSelected() || a.fileMessage == "" {
		t.Fatal("invalid batch replaced the selection without a reason")
	}
	tt.Frame()
	if a.fileMessage == "" {
		t.Fatal("invalid batch did not report a reason")
	}
}

func TestExplicitFilesHaveNoSizeLimitControl(t *testing.T) {
	a := interfaceTestApp(t)
	a.settingsTab = settingsTabSync
	tt := ui.NewTester(a.settingsPage, 960, 1200)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	clickInterface(t, tt, "大小限制")
	if tt.HasText("文件大小上限，MB") {
		t.Fatal("obsolete file size control")
	}
	view := ui.NewTester(a.filesView, 460, 340)
	if !view.HasText("选择文件…") {
		t.Fatal("drop zone lost its file picker")
	}
}

func TestFileTransferControls(t *testing.T) {
	a := interfaceTestApp(t)
	a.filePaths = []string{"large.bin"}
	a.fileSize = 30 << 20
	a.fileBusy = true
	a.fileControl = clipsync.NewFileControl()
	cancelled := false
	a.fileCancel = func() { cancelled = true }
	tt := ui.NewTester(a.filesView, 460, 500)
	clickInterface(t, tt, "暂停")
	if !a.fileControl.Paused() {
		t.Fatal("pause button did not pause")
	}
	clickInterface(t, tt, "继续发送")
	if a.fileControl.Paused() {
		t.Fatal("resume button did not resume")
	}
	clickInterface(t, tt, "取消传输")
	if !cancelled {
		t.Fatal("cancel button did not cancel")
	}
}

func TestFileClipboardLimitSetting(t *testing.T) {
	a := interfaceTestApp(t)
	if a.maxFileText != "20" || a.engine.FileLimit() != 20<<20 {
		t.Fatal("clipboard default is not 20 MB")
	}
	a.settingsTab = settingsTabSync
	tt := ui.NewTester(a.settingsPage, 960, 1200)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	clickInterface(t, tt, "大小限制")
	clickInterface(t, tt, "文件复制同步上限，MB")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("64")
	clickInterface(t, tt, "应用文件复制同步上限")
	cfg, err := settings.Load(filepath.Dir(a.cfg.Path))
	if err != nil || cfg.Values.MaxFileMB != 64 || a.engine.FileLimit() != 64<<20 {
		t.Fatalf("clipboard limit not saved: %+v %v", cfg, err)
	}
	// Explicit selection must ignore even a tiny clipboard limit.
	a.engine.SetFileLimit(1)
	path := filepath.Join(t.TempDir(), "explicit.bin")
	if err := os.WriteFile(path, []byte("larger than clipboard limit"), 0600); err != nil {
		t.Fatal(err)
	}
	a.selectFile([]string{path})
	if !a.fileSelected() {
		t.Fatal("clipboard limit restricted explicit send")
	}
	a.maxFileText = "0"
	a.saveFileLimit()
	if a.maxFileError == "" || a.cfg.Values.MaxFileMB != 64 || a.engine.FileLimit() != 1 {
		t.Fatal("invalid value changed clipboard limit")
	}
}

func TestFileClipboardLimitSaveFailure(t *testing.T) {
	a := interfaceTestApp(t)
	if err := os.Mkdir(a.cfg.Path, 0700); err != nil {
		t.Fatal(err)
	}
	a.maxFileText = "64"
	a.saveFileLimit()
	if a.maxFileError == "" || a.cfg.Values.MaxFileMB != 20 || a.engine.FileLimit() != 20<<20 {
		t.Fatal("failed save changed clipboard limit")
	}
}

func TestFilesViewShowsQRAndWebPhoneTargets(t *testing.T) {
	a := interfaceTestApp(t)
	a.root = t.Context()
	a.webAccess = webclip.New(webclip.Options{})
	path := filepath.Join(t.TempDir(), "deck.pdf")
	if err := os.WriteFile(path, []byte("pdf-data"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Empty state hides the QR pickup button.
	tt := ui.NewTester(a.filesView, 460, 420)
	if tt.HasText("扫码获取") {
		t.Fatal("empty files view should not show QR pickup button")
	}

	// Selecting a file offers QR pickup even with no device connected.
	a.selectFile([]string{path})
	tt.Frame()
	if !tt.HasText("扫码获取") {
		t.Fatal("selected file should offer QR pickup without a connected device")
	}

	// Privacy mode hides QR pickup.
	a.privacyMode = true
	tt.Frame()
	if tt.HasText("扫码获取") {
		t.Fatal("privacy mode should hide QR pickup button")
	}
	a.privacyMode = false

	// When a web phone is connected, it appears as a target in the files page.
	if err := a.webAccess.Start(a.root); err != nil {
		t.Skipf("listener unavailable: %v", err)
	}
	defer a.webAccess.Stop()
	a.webEnabled = true
	tt.Frame()
	if a.webTargetID != "" || tt.HasText("网页访问") {
		t.Fatal("no web phone target should appear before a phone connects")
	}
}

func TestFilePickupSourceDoesNotTouchHistory(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "a.txt")
	second := filepath.Join(dir, "b.txt")
	if err := os.WriteFile(first, []byte("alpha"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(second, []byte("beta"), 0o600); err != nil {
		t.Fatal(err)
	}
	i1, err := os.Lstat(first)
	if err != nil {
		t.Fatal(err)
	}
	i2, err := os.Lstat(second)
	if err != nil {
		t.Fatal(err)
	}
	src := filePickupSource{
		id: filePickupID,
		files: []webclip.File{
			{Index: 0, Name: "a.txt", Size: i1.Size(), Path: first},
			{Index: 1, Name: "b.txt", Size: i2.Size(), Path: second},
		},
		infos: []os.FileInfo{i1, i2},
	}
	got, err := src.Files(filePickupID)
	if err != nil || len(got) != 2 {
		t.Fatalf("files = %+v, err = %v", got, err)
	}
	if paths, err := src.archivePaths(filePickupID); err != nil || len(paths) != 2 {
		t.Fatalf("archivePaths = %v, err = %v", paths, err)
	}
	// Modifying a file after opening pickup invalidates it.
	if err := os.WriteFile(first, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := src.archivePaths(filePickupID); err == nil {
		t.Fatal("modified file was still allowed for archive pickup")
	}
}
