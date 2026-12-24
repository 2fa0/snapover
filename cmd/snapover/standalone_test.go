package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/2fa0/snapover/internal/control"
	"github.com/2fa0/snapover/internal/settings"
	clipsync "github.com/2fa0/snapover/internal/sync"
	"github.com/egoist/mygo/ui"
)

func TestStandaloneSkipsNetworkStart(t *testing.T) {
	a := interfaceTestApp(t)
	a.root = context.Background()
	a.standalone = true
	a.discoveryWake = make(chan struct{}, 1)
	a.startNetwork()
	if a.netCancel != nil {
		t.Fatal("standalone started the network")
	}
}

func TestNewAppStartsWithHistoryInStandalone(t *testing.T) {
	base := interfaceTestApp(t)
	base.cfg.Values.Standalone = true
	a := newApp(base.engine, base.hist, base.cfg, base.id, base.listen, nil, "192.168.1.20:47821")
	if a.page != pageHistory {
		t.Fatalf("standalone opened on %q", a.page)
	}
	if a.peer != "" {
		t.Fatalf("standalone kept a peer address %q", a.peer)
	}
}

func TestSetStandalonePersistsAndHidesNetworkPages(t *testing.T) {
	a := interfaceTestApp(t)
	a.page = pageDevices
	a.setStandalone(true)
	cfg, err := settings.Load(filepath.Dir(a.cfg.Path))
	if err != nil || !cfg.Values.Standalone || !a.standalone {
		t.Fatalf("standalone not saved: %+v %v", cfg, err)
	}
	if a.page != pageHistory {
		t.Fatalf("devices page stayed open in standalone: %q", a.page)
	}
	if a.displayStatus() != "单机模式" {
		t.Fatalf("status = %q", a.displayStatus())
	}
}

func TestStandaloneHidesNetworkNavigation(t *testing.T) {
	a := interfaceTestApp(t)
	a.standalone = true
	a.page = pageHistory
	tt := ui.NewTester(a.view, 960, 640)
	if _, ok := tt.Find("连接设备"); ok {
		t.Fatal("devices page is still in the sidebar")
	}
	if _, ok := tt.Find("发送文件"); ok {
		t.Fatal("send page is still in the sidebar")
	}
	if _, ok := tt.Find("复制历史"); !ok {
		t.Fatal("history page is missing")
	}
	if _, ok := tt.Find("单机模式"); !ok {
		t.Fatal("sidebar does not show the standalone state")
	}
}

func TestStandaloneSettingsHideSyncRows(t *testing.T) {
	a := interfaceTestApp(t)
	a.standalone = true
	a.settingsTab = settingsTabSync
	tt := ui.NewTester(a.settingsPage, 800, 900)
	if _, ok := tt.Find("单机模式"); !ok {
		t.Fatal("standalone switch is missing")
	}
	for _, text := range []string{"暂停同步", "只同步文本", "复制并同步"} {
		if _, ok := tt.Find(text); ok {
			t.Fatalf("%q is still shown in standalone", text)
		}
	}
}

func TestStandaloneCopyDoesNotReportNoPeer(t *testing.T) {
	a := interfaceTestApp(t)
	a.standalone = true
	a.apply(clipsync.Notice{Kind: clipsync.NoticeLocal, Message: "已复制，未连接"}, nil)
	if a.syncFailure != "" || a.flash != "" {
		t.Fatalf("standalone copy reported a failure: %q %q", a.syncFailure, a.flash)
	}
}

func TestStandaloneFileRequestIsRejected(t *testing.T) {
	a := interfaceTestApp(t)
	a.standalone = true
	a.handleFileRequest([]string{filepath.Join(t.TempDir(), "demo.txt")}, false)
	if a.statusError == "" {
		t.Fatal("standalone silently accepted a file request")
	}
}

func TestCLIReadDuringStandaloneSwitch(t *testing.T) {
	a := interfaceTestApp(t)
	start := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-start
		for i := 0; i < 100; i++ {
			_, _ = a.handleCLI(context.Background(), control.Request{}, nil)
		}
	}()
	close(start)
	a.setStandalone(true)
	<-done
	if _, err := a.handleCLI(context.Background(), control.Request{}, nil); err == nil || err.Error() != "单机模式已开启，没有可发送的设备" {
		t.Fatal(err)
	}
}
