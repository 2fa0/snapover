package main

import (
	"context"
	"errors"

	"github.com/2fa0/snapover/internal/clip"
	"github.com/2fa0/snapover/internal/history"
	"github.com/egoist/mygo"
	"os"
	"path/filepath"
	"testing"

	"github.com/2fa0/snapover/internal/lan"
	"github.com/2fa0/snapover/internal/localsend"
	clipsync "github.com/2fa0/snapover/internal/sync"
	"github.com/egoist/mygo/ui"
)

func TestLocalSendSettingsCard(t *testing.T) {
	a := interfaceTestApp(t)
	a.page = pageSettings
	a.settingsTab = settingsTabInterop
	tt := ui.NewTester(a.settingsPage, 960, 1200)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if !tt.HasText("LocalSend") || !tt.HasText("兼容 LocalSend") {
		t.Fatal("interop settings missing LocalSend card")
	}
	if tt.HasText("接收方式") {
		t.Fatal("disabled LocalSend should hide detail rows")
	}
	a.lsEnabled = true
	tt.Frame()
	for _, want := range []string{"设备名称", "接收方式", "每次确认", "PIN 保护", "监听端口", "允许接收纯文本"} {
		if !tt.HasText(want) {
			t.Fatalf("enabled LocalSend settings missing %q", want)
		}
	}
}

func TestLocalSendDevicesCardOnConnectionsPage(t *testing.T) {
	a := interfaceTestApp(t)
	a.page = pageDevices
	view := func(c *ui.Context) { a.devicesPage(c, clipsync.PendingPair{}, false) }
	tt := ui.NewTester(view, 960, 1200)
	if tt.HasText("LocalSend") {
		t.Fatal("disabled LocalSend should not show LocalSend topology")
	}
	a.lsEnabled = true
	tt.Frame()
	if !tt.HasText("LocalSend") || !tt.HasText("刷新") {
		t.Fatal("enabled LocalSend should show empty LocalSend topology row with refresh")
	}
	a.lsPeers = []localsend.Peer{
		{
			Info: localsend.DeviceInfo{
				Alias:       "Pocket Phone",
				Fingerprint: "fp-phone-2",
				DeviceModel: "iPhone",
				Port:        53317,
				Protocol:    "https",
			},
			IP: "192.168.1.42",
		},
	}
	tt.Frame()
	if !tt.HasText("Pocket Phone") {
		t.Fatal("topology missing discovered LocalSend device")
	}
	if err := tt.Click("Pocket Phone"); err != nil {
		t.Fatal(err)
	}
	if a.page != pageFiles || a.lsTargetFP != "fp-phone-2" {
		t.Fatalf("clicked LocalSend node: page=%q target=%q", a.page, a.lsTargetFP)
	}
}

func TestLocalSendFilesTargetPicker(t *testing.T) {
	a := interfaceTestApp(t)
	a.lsEnabled = true
	a.lsPeers = []localsend.Peer{
		{
			Info: localsend.DeviceInfo{
				Alias:       "My Phone",
				Fingerprint: "fp-phone-1",
				Port:        53317,
				Protocol:    "https",
			},
			IP: "192.168.1.25",
		},
	}
	path := filepath.Join(t.TempDir(), "photo.jpg")
	if err := os.WriteFile(path, []byte("jpg"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.selectFile([]string{path})

	tt := ui.NewTester(a.filesView, 460, 420)
	if !tt.HasText("My Phone") || !tt.HasText("LocalSend") {
		t.Fatal("filesView missing discovered LocalSend target")
	}
	if !tt.HasText("发送") {
		t.Fatal("filesView should enable send when LocalSend peer is selected")
	}
}

func TestFilesTargetPickerGroupsSnapoverAndLocalSend(t *testing.T) {
	a := interfaceTestApp(t)
	a.lsEnabled = true
	a.lsPeers = []localsend.Peer{
		{
			Info: localsend.DeviceInfo{
				Alias:       "Pocket Phone",
				Fingerprint: "fp-phone-1",
				Port:        53317,
				Protocol:    "https",
			},
			IP: "192.168.1.25",
		},
	}
	link := clipsync.Link{
		ID:       "peer-1",
		Name:     "Desk PC",
		Platform: "windows",
		Route:    lan.RouteLAN,
	}
	view := func(c *ui.Context) {
		a.filesTargetPicker(c, link, true, a.findLocalSendPeer(a.lsTargetFP), nil, nil)
	}
	tt := ui.NewTester(view, 720, 240)
	for _, want := range []string{"Snapover", "Desk PC", "局域网", "LocalSend", "Pocket Phone"} {
		if !tt.HasText(want) {
			t.Fatalf("grouped target picker missing %q", want)
		}
	}
	clickInterface(t, tt, "Pocket Phone")
	if a.lsTargetFP != "fp-phone-1" {
		t.Fatalf("expected LocalSend target selected, got %q", a.lsTargetFP)
	}
	clickInterface(t, tt, "Desk PC")
	if a.lsTargetFP != "" {
		t.Fatalf("expected paired Snapover target selected, got %q", a.lsTargetFP)
	}
}

func TestLocalSendIncomingTextViewActions(t *testing.T) {
	a := interfaceTestApp(t)
	a.lsIncoming = &localsend.IncomingRequest{
		SessionID:   "sess-1",
		Sender:      localsend.DeviceInfo{Alias: "Phone", DeviceModel: "iOS"},
		RemoteIP:    "192.168.1.30",
		IsTextOnly:  true,
		TextContent: "hello from phone",
	}
	tt := ui.NewTester(a.localSendIncomingView, 440, 280)
	for _, want := range []string{"Phone 发来一段文本", "iOS · 192.168.1.30", "hello from phone", "拒绝", "存入历史", "复制并存入"} {
		if !tt.HasText(want) {
			t.Fatalf("incoming text view missing %q", want)
		}
	}
}

func TestMainSidebarShowsSendFileButton(t *testing.T) {
	a := interfaceTestApp(t)
	tt := ui.NewTester(a.view, 960, 640)
	if !tt.HasText("发送文件") {
		t.Fatal("main sidebar missing Send File button")
	}
}

func TestLocalSendPINUsesSavedSettingsAndClearsOnTargetChange(t *testing.T) {
	a := interfaceTestApp(t)
	a.lsReceiveMode, a.lsPIN = 1, ""
	a.applyLocalSendPIN()
	if cfg := a.localSendConfig(); cfg.RequirePIN || cfg.PIN != "" || a.lsError == "" {
		t.Fatal("incomplete PIN edit changed active protection")
	}
	a.lsPIN = "2468"
	a.applyLocalSendPIN()
	a.lsPIN = ""
	a.applyLocalSendPIN()
	if cfg := a.localSendConfig(); !cfg.RequirePIN || cfg.PIN != "2468" {
		t.Fatal("invalid edit removed the saved PIN")
	}

	a.lsTargetFP, a.lsSendPINFor, a.lsSendPIN = "first", "first", "2468"
	a.fileMessage = localSendPINRequiredMessage
	a.selectLocalSendTarget("second")
	if a.lsSendPIN != "" || a.lsSendPINFor != "" || a.fileMessage != "" {
		t.Fatal("new device inherited the previous device’s PIN or prompt")
	}
}

func TestLocalSendPINPromptSurvivesLeavingSendPage(t *testing.T) {
	for _, route := range []string{"sidebar", "pairing"} {
		t.Run(route, func(t *testing.T) {
			a := interfaceTestApp(t)
			a.page, a.lsEnabled = pageFiles, true
			a.lsPeers = []localsend.Peer{{Info: localsend.DeviceInfo{Alias: "Demo", Fingerprint: "peer"}}}
			a.lsTargetFP, a.lsSendPINFor, a.lsSendPIN = "peer", "peer", "2468"
			a.filePaths = []string{"sample.txt"}
			a.fileMessage = localSendPINRequiredMessage
			tt := ui.NewTester(a.view, 960, 640)

			if route == "sidebar" {
				clickInterface(t, tt, "设置")
			} else {
				a.apply(clipsync.Notice{Kind: clipsync.NoticePairing}, nil)
				tt.Frame()
			}
			if a.page == pageFiles || a.lsSendPIN != "" || a.lsSendPINFor != "peer" {
				t.Fatal("leaving the page should clear only the PIN value")
			}
			clickInterface(t, tt, "发送文件")
			if !tt.HasText("对方 PIN 码") || !tt.HasText(localSendPINRequiredMessage) {
				t.Fatal("returning to the send page lost the PIN field or prompt")
			}
		})
	}
}

func TestLocalSendOfflineTargetRequiresReselection(t *testing.T) {
	a := interfaceTestApp(t)
	a.lsEnabled = true
	a.lsTargetFP = "selected"
	a.lsPeers = []localsend.Peer{{Info: localsend.DeviceInfo{Fingerprint: "nearby", Alias: "Nearby"}}}
	path := filepath.Join(t.TempDir(), "photo.jpg")
	if err := os.WriteFile(path, []byte("jpg"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.selectFile([]string{path})
	tt := ui.NewTester(a.filesView, 460, 420)
	_, hasSendButton := tt.AccessByRole(ui.RoleButton, "发送")
	if a.lsTargetFP != "selected" || !tt.HasText("发送目标已离线，请重新选择") || hasSendButton {
		t.Fatal("the send window silently replaced an offline recipient")
	}
}

type localSendTestBoard struct {
	pasteTestBoard
	published  int
	publishErr error
}

func (b *localSendTestBoard) PrepareRemoteWrite(clip.Item) (clip.PreparedWrite, error) {
	return clip.PreparedWrite{Publish: func() error {
		b.published++
		return b.publishErr
	}}, nil
}

func TestLocalSendTextUsesRemoteClipboardAndReportsStorageFailure(t *testing.T) {
	if os.Getenv("SNAPOVER_TEST_UI") != "1" {
		t.Skip("requires the native UI dispatcher")
	}
	a := interfaceTestApp(t)
	board := &localSendTestBoard{}
	mygo.RunOnMain(func() {
		a.lsEnabled, a.board = true, board
	})
	event := localsend.TransferEvent{SenderName: "Phone", Text: "message from LocalSend", CopyText: true}
	if err := a.receiveLocalSendText(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	want := a.hist.List()
	if len(want) != 1 || want[0].Dir != history.DirRemote || board.published != 1 || len(board.writes) != 0 {
		t.Fatal("received text must enter remote history and use the remote clipboard path")
	}
	board.publishErr = errors.New("clipboard unavailable")
	if err := a.receiveLocalSendText(context.Background(), event); !errors.Is(err, board.publishErr) {
		t.Fatalf("clipboard failure was hidden: %v", err)
	}
	if err := a.hist.SetCapacity(1); err != nil {
		t.Fatal(err)
	}
	if err := a.receiveLocalSendText(context.Background(), event); err == nil || board.published != 2 {
		t.Fatal("storage failure was hidden or the clipboard changed")
	}
	mygo.RunOnMain(func() { a.privacyMode = true })
	if err := a.receiveLocalSendText(context.Background(), event); err == nil || board.published != 2 {
		t.Fatal("the disabled text path reached the clipboard")
	}
}
