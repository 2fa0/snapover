package main

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	clipsync "github.com/2fa0/snapover/internal/sync"
)

func TestSmallFileTransferStaysQuiet(t *testing.T) {
	a := interfaceTestApp(t)
	a.status = "已连接"
	a.apply(clipsync.Notice{
		Kind:          clipsync.NoticeFile,
		FileClipboard: true,
		FileSending:   true,
		FileState:     phaseSending,
		FileName:      "note.txt",
		FileDone:      1200,
		FileTotal:     4000,
	}, nil)
	if a.transfer.kind != transferClipboardSend || a.transfer.glanced {
		t.Fatalf("small send should stay in the background: %+v", a.transfer)
	}
	tt := ui.NewTester(a.view, 960, 640)
	if tt.HasText("正在同步 note.txt") || tt.HasText("文件同步进度") {
		t.Fatal("small transfer appeared in the sidebar")
	}
	a.apply(clipsync.Notice{Kind: clipsync.NoticeFile, FileClipboard: true, FileSending: true, FileState: phaseComplete, FileName: "note.txt", FileDone: 4000, FileTotal: 4000}, nil)
	if _, ok := a.transferStatusText(); ok || a.flash != "" {
		t.Fatalf("small success was noisy: transfer=%+v flash=%q", a.transfer, a.flash)
	}
}

func TestLargeFileTransferShowsProgressUntilPasteable(t *testing.T) {
	a := interfaceTestApp(t)
	a.status = "已连接"
	a.apply(clipsync.Notice{
		Kind:          clipsync.NoticeFile,
		FileClipboard: true,
		FileSending:   true,
		FileState:     phaseSending,
		FileName:      "movie.mp4",
		FileDone:      10 << 20,
		FileTotal:     40 << 20,
	}, nil)
	label, ok := a.transferStatusText()
	if !ok || label != "正在同步 movie.mp4…" {
		t.Fatalf("large send label: %q", label)
	}
	// The bar shows the share, so the label does not repeat the percentage;
	// the numbers beside the bar carry what a share cannot.
	if detail := a.transfer.detail(); detail != "10.0 MB / 40.0 MB" {
		t.Fatalf("progress detail: %q", detail)
	}
	tt := ui.NewTester(a.view, 960, 640)
	if !tt.HasText("正在同步 movie.mp4…") || !tt.HasText("文件同步进度") {
		t.Fatal("large transfer missing from sidebar")
	}
	a.apply(clipsync.Notice{Kind: clipsync.NoticeFile, FileClipboard: true, FileSending: true, FileState: phaseWaiting, FileName: "movie.mp4", FileDone: 40 << 20, FileTotal: 40 << 20}, nil)
	label, ok = a.transferStatusText()
	if !ok || label != "对方处理中…" {
		t.Fatalf("waiting at full progress still looks finished: %q", label)
	}
	a.apply(clipsync.Notice{Kind: clipsync.NoticeFile, FileClipboard: true, FileSending: true, FileState: phaseComplete, FileName: "movie.mp4", FileDone: 40 << 20, FileTotal: 40 << 20}, nil)
	label, ok = a.transferStatusText()
	if !ok || label != "对方已可粘贴 movie.mp4" {
		t.Fatalf("completion label: %q", label)
	}
	if a.flash != "" {
		t.Fatal("clipboard completion used receive-folder messaging")
	}
	a.transfer.hideAt = time.Now().Add(-time.Second)
	a.clearTransfer()
	if _, ok = a.transferStatusText(); ok {
		t.Fatal("lingering transfer was not cleared")
	}
}

func TestSlowSmallFileBecomesGlanceable(t *testing.T) {
	a := interfaceTestApp(t)
	a.apply(clipsync.Notice{
		Kind:          clipsync.NoticeFile,
		FileClipboard: true,
		FileSending:   true,
		FileState:     phasePacking,
		FileName:      "bundle.zip",
		FileTotal:     3 << 20,
	}, nil)
	a.transfer.started = time.Now().Add(-2 * time.Second)
	if !a.transfer.glanceable(time.Now()) {
		t.Fatal("slow small transfer stayed hidden")
	}
	label, ok := a.transferStatusText()
	if !ok || !strings.HasPrefix(label, "正在打包 bundle.zip") {
		t.Fatalf("packing label: %q", label)
	}
}

func TestCancelledFileTransferClearsQuietly(t *testing.T) {
	a := interfaceTestApp(t)
	a.status = "已连接"
	a.apply(clipsync.Notice{
		ItemID:        "sending",
		Kind:          clipsync.NoticeFile,
		FileClipboard: true,
		FileSending:   true,
		FileState:     phaseSending,
		FileName:      "movie.mp4",
		FileDone:      10 << 20,
		FileTotal:     40 << 20,
	}, nil)
	a.apply(clipsync.Notice{Kind: clipsync.NoticeSync, ItemID: "sending", ClipboardState: "cancelled"}, nil)
	if a.transfer.phase != "" || a.flash != "" || a.syncFailure != "" || a.displayStatus() != "已连接" {
		t.Fatalf("cancel left UI dirty: transfer=%+v flash=%q status=%q", a.transfer, a.flash, a.displayStatus())
	}
}

func TestReceiveFolderStaysSilent(t *testing.T) {
	a := interfaceTestApp(t)
	defer a.transferLogStore().flush()
	a.apply(clipsync.Notice{Kind: clipsync.NoticeFile, FileState: "receiving", FileName: "archive.zip", FileDone: 30 << 20, FileTotal: 60 << 20}, nil)
	if _, ok := a.transferStatusText(); ok {
		t.Fatal("receive opened transfer progress")
	}
	a.apply(clipsync.Notice{Kind: clipsync.NoticeFile, FileState: "complete", FileName: "archive.zip", FilePath: "/tmp/archive.zip", FileTotal: 60 << 20}, nil)
	if a.receiveMessage != "收到 archive.zip，已保存到接收文件夹" {
		t.Fatal(a.receiveMessage)
	}
}

func TestFileClipboardHistoryOnlyUsesDoneToneAndNoSendErrorPrefix(t *testing.T) {
	sender := interfaceTestApp(t)
	sender.status = "已连接"
	sender.apply(clipsync.Notice{
		Kind:          clipsync.NoticeFile,
		FileClipboard: true,
		FileSending:   true,
		FileState:     phaseSending,
		FileName:      "movie.mp4",
		FileDone:      10 << 20,
		FileTotal:     40 << 20,
	}, nil)
	sender.apply(clipsync.Notice{
		Kind:          clipsync.NoticeFile,
		FileClipboard: true,
		FileSending:   true,
		FileState:     phaseHistory,
		FileName:      "movie.mp4",
		FileDone:      40 << 20,
		FileTotal:     40 << 20,
		Message:       "对端刚复制过内容，已存入对端历史，未覆盖剪贴板",
	}, nil)
	if sender.transfer.tone() != toneDone {
		t.Fatalf("sender history tone=%v want toneDone", sender.transfer.tone())
	}
	if label, ok := sender.transferStatusText(); !ok || label != "已到对方历史，未覆盖剪贴板" {
		t.Fatalf("sender history label=%q ok=%v", label, ok)
	}

	receiver := interfaceTestApp(t)
	receiver.status = "已连接"
	receiver.apply(clipsync.Notice{
		Kind:          clipsync.NoticeFile,
		FileClipboard: true,
		FileState:     phaseReceiving,
		FileName:      "movie.mp4",
		FileDone:      10 << 20,
		FileTotal:     40 << 20,
	}, nil)
	receiver.apply(clipsync.Notice{
		Kind:          clipsync.NoticeFile,
		FileClipboard: true,
		FileState:     phaseHistory,
		FileName:      "movie.mp4",
		FileDone:      40 << 20,
		FileTotal:     40 << 20,
		Message:       "已存入历史，未覆盖剪贴板",
	}, nil)
	if receiver.transfer.tone() != toneDone {
		t.Fatalf("receiver history tone=%v want toneDone", receiver.transfer.tone())
	}
	if label, ok := receiver.transferStatusText(); !ok || label != "已存入历史，未覆盖剪贴板" {
		t.Fatalf("receiver history label=%q ok=%v", label, ok)
	}
	if receiver.syncFailure != "" {
		t.Fatalf("receiver history set syncFailure=%q", receiver.syncFailure)
	}

	receiver.apply(clipsync.Notice{
		Kind:          clipsync.NoticeFile,
		FileClipboard: true,
		FileState:     phaseError,
		FileName:      "movie.mp4",
		Message:       "磁盘空间不足",
	}, nil)
	if receiver.syncFailure != "磁盘空间不足" {
		t.Fatalf("receiver file error should not have send prefix: %q", receiver.syncFailure)
	}
}

func TestConcurrentClipboardTransfersKeepTheirOwnResults(t *testing.T) {
	a := interfaceTestApp(t)
	send := clipsync.Notice{Kind: clipsync.NoticeFile, FileSending: true, FileClipboard: true, FileState: phaseSending, ItemID: "out", FileName: "send", FileTotal: 50 << 20}
	recv := clipsync.Notice{Kind: clipsync.NoticeFile, FileClipboard: true, FileState: phaseReceiving, ItemID: "in", FileName: "receive", FileTotal: 40 << 20}
	a.apply(send, nil)
	a.apply(recv, nil)
	for _, state := range []string{"complete", "cancelled", "history"} {
		a.apply(clipsync.Notice{Kind: clipsync.NoticeSync, ItemID: "text", ClipboardState: state}, nil)
		if a.transfer.itemID != "out" || a.transfer.phase != phaseSending {
			t.Fatal("unrelated ACK changed file progress", state)
		}
	}
	stale := send
	stale.ItemID = "old"
	stale.FileState = phaseComplete
	a.apply(stale, nil)
	if a.transfer.phase != phaseSending {
		t.Fatal("stale completion accepted")
	}
	send.FileState = phaseComplete
	a.apply(send, nil)
	if a.transfer.itemID != "in" || a.transfer.kind != transferClipboardReceive || a.transfer.phase != phaseReceiving {
		t.Fatalf("lost receive: %+v", a.transfer)
	}
	recv.FileState = phaseHistory
	a.apply(recv, nil)
	if a.transfer.label() != "已存入历史，未覆盖剪贴板" {
		t.Fatal(a.transfer.label())
	}
}
