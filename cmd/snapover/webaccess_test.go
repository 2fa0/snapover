package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"testing"

	"github.com/2fa0/snapover/internal/clip"
	"github.com/2fa0/snapover/internal/history"
	"github.com/2fa0/snapover/internal/lan"
	clipsync "github.com/2fa0/snapover/internal/sync"
	"github.com/2fa0/snapover/internal/webclip"
	"github.com/egoist/mygo/ui"
	"rsc.io/qr"
)

func TestWebAccessSettingsCard(t *testing.T) {
	a := interfaceTestApp(t)
	a.page = pageSettings
	a.settingsTab = settingsTabInterop
	tt := ui.NewTester(a.settingsPage, 960, 1400)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if !tt.HasText("手机访问") || !tt.HasText("网页访问") {
		t.Fatal("interop settings missing the phone access card")
	}
	if tt.HasText("没有可用的局域网 IPv4 地址") {
		t.Fatal("disabled web access should hide the address row")
	}

	a.webEnabled = true
	tt.Frame()
	if !tt.HasText("没有可用的局域网 IPv4 地址") {
		t.Fatal("enabled web access without a listener should say why there is no address")
	}
	if tt.HasText("二维码") {
		t.Fatal("no code can be offered without a running listener")
	}

	a.privacyMode = true
	tt.Frame()
	if !tt.HasText("隐私模式开启时暂停访问") || tt.HasText("没有可用的局域网 IPv4 地址") {
		t.Fatal("privacy mode should replace the address row instead of leaving a dead one")
	}
}

func TestWebAccessTogglePersists(t *testing.T) {
	a := interfaceTestApp(t)
	a.webEnabled = true
	a.applyWebAccessToggle()
	if !a.cfg.Values.WebAccessEnabled {
		t.Fatal("enabling web access was not saved")
	}
	a.webEnabled = false
	a.applyWebAccessToggle()
	if a.cfg.Values.WebAccessEnabled {
		t.Fatal("disabling web access was not saved")
	}
}

func TestWebAccessSegmentPersists(t *testing.T) {
	a := interfaceTestApp(t)
	key := "hotspot0/192.168.137.0/24"
	a.setWebAccessSegment("  " + key + "  ")
	if a.cfg.Values.WebAccessSegment != key || a.preferredWebSegment() != key {
		t.Fatalf("saved segment = %q / %q, want %q", a.cfg.Values.WebAccessSegment, a.preferredWebSegment(), key)
	}
	// Repeating the same segment is a no-op and does not fail even if disk is unwritable.
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	origPath := a.cfg.Path
	a.cfg.Path = filepath.Join(blocked, "settings.json")
	a.setWebAccessSegment(key)
	if a.webError != "" {
		t.Fatalf("unchanged segment should not rewrite settings: %q", a.webError)
	}
	a.setWebAccessSegment("")
	if a.webError == "" || a.cfg.Values.WebAccessSegment != key || a.preferredWebSegment() != key {
		t.Fatal("failed save must retain the saved and active segment")
	}
	a.cfg.Path = origPath

	a.setWebAccessSegment("")
	if a.cfg.Values.WebAccessSegment != "" || a.preferredWebSegment() != "" {
		t.Fatalf("cleared segment = %q / %q, want empty", a.cfg.Values.WebAccessSegment, a.preferredWebSegment())
	}
}

func TestWebAccessSegmentOptionsDeduplicatesSameSegment(t *testing.T) {
	_, lanNet, _ := net.ParseCIDR("192.168.1.0/24")
	_, hotspotNet, _ := net.ParseCIDR("192.168.137.0/24")
	_, loNet, _ := net.ParseCIDR("127.0.0.0/8")
	options := webAccessSegmentOptions([]lan.Addr{
		{Name: "lo0", IP: net.ParseIP("127.0.0.1"), Net: loNet},
		{Name: "utun0", Virtual: true, IP: net.ParseIP("100.64.0.1"), Net: lanNet},
		{Name: "en0", IP: net.ParseIP("192.168.1.10"), Net: lanNet},
		{Name: "en0", IP: net.ParseIP("192.168.1.11"), Net: lanNet},
		{Name: "hotspot0", IP: net.ParseIP("192.168.137.1"), Net: hotspotNet},
	})
	if len(options) != 2 {
		t.Fatalf("options = %+v, want 2 deduplicated segments", options)
	}
	if options[0].key != "en0/192.168.1.0/24" || options[0].label != "192.168.1.10 · en0" {
		t.Fatalf("first option = %+v", options[0])
	}
	if options[1].key != "hotspot0/192.168.137.0/24" || options[1].label != "192.168.137.1 · hotspot0" {
		t.Fatalf("second option = %+v", options[1])
	}
}

func TestDevicesPageShowsWebAccessTopologyRowWhenRunning(t *testing.T) {
	a := interfaceTestApp(t)
	a.webAccess = webclip.New(webclip.Options{})
	if err := a.webAccess.Start(context.Background()); err != nil {
		t.Skipf("listener unavailable: %v", err)
	}
	t.Cleanup(a.webAccess.Stop)
	a.webEnabled = true
	a.page = pageDevices
	tt := ui.NewTester(func(c *ui.Context) { a.devicesPage(c, clipsync.PendingPair{}, false) }, 960, 1000)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if !tt.HasText("手机访问") || !tt.HasText("二维码") {
		t.Fatal("devices page should show web access row and QR button when running")
	}
	a.privacyMode = true
	tt.Frame()
	if tt.HasText("手机访问") {
		t.Fatal("privacy mode should hide web access row on devices page")
	}
}

func TestOpenWebAccessQRFailureClearsStaleQRAndShowsError(t *testing.T) {
	a := interfaceTestApp(t)
	code, err := qr.Encode("snapover-test-qr", qr.M)
	if err != nil {
		t.Fatal(err)
	}
	a.webQR = qrBitmap(code)
	a.webAddress = "192.168.1.10:53350"

	a.openWebAccessQR()
	if a.webQR != nil || a.webAddress != "" {
		t.Fatalf("failed QR refresh left stale state: qr=%v addr=%q", a.webQR != nil, a.webAddress)
	}
	if a.webError != "网页访问没有在运行" || a.pendingToast.text != "网页访问没有在运行" {
		t.Fatalf("unexpected error/toast: err=%q toast=%+v", a.webError, a.pendingToast)
	}

	tt := ui.NewTester(a.webAccessView, 320, 396)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if !tt.HasText("网页访问没有在运行") || !tt.HasText("刷新二维码") {
		t.Fatal("webAccessView should show the error message and refresh button when QR generation fails")
	}
}

func TestWebSourceMapsHistory(t *testing.T) {
	a := interfaceTestApp(t)
	text, err := clip.FromText("网页能看到这段吗")
	if err != nil {
		t.Fatal(err)
	}
	textEntry, err := a.hist.Add(history.DirLocal, "", text)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(path, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	files, err := clip.FromFiles([]string{path})
	if err != nil {
		t.Fatal(err)
	}
	fileEntry, err := a.hist.Add(history.DirLocal, "", files)
	if err != nil {
		t.Fatal(err)
	}

	source := webSource{a: a}
	items := source.Items(10)
	if len(items) != 2 || items[0].ID != fileEntry.ID || items[1].ID != textEntry.ID {
		t.Fatalf("items = %+v", items)
	}
	if items[1].Kind != "text" || items[1].Title != "网页能看到这段吗" || items[1].At == 0 {
		t.Fatalf("text item = %+v", items[1])
	}
	if items[0].Kind != "files" || items[0].Count != 1 || items[0].Title == "" {
		t.Fatalf("file item = %+v", items[0])
	}
	if got := source.Items(1); len(got) != 1 || got[0].ID != fileEntry.ID {
		t.Fatalf("limited items = %+v", got)
	}

	body, err := source.Text(textEntry.ID)
	if err != nil || body != "网页能看到这段吗" {
		t.Fatalf("text = %q, err = %v", body, err)
	}
	if _, err := source.Text(fileEntry.ID); err == nil {
		t.Fatal("a file entry returned text")
	}

	list, err := source.Files(fileEntry.ID)
	if err != nil || len(list) != 1 || list[0].Name != "notes.txt" || list[0].Path != path || list[0].Size != 3 {
		t.Fatalf("files = %+v, err = %v", list, err)
	}
	if _, err := source.Files(textEntry.ID); err == nil {
		t.Fatal("a text entry returned files")
	}
}

func TestWebArchiveTracksRecordedDirectories(t *testing.T) {
	a := interfaceTestApp(t)
	source := webSource{a: a}
	root := t.TempDir()
	file, folder := filepath.Join(root, "demo.txt"), filepath.Join(root, "folder")
	if err := os.WriteFile(file, []byte("demo"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	for _, paths := range [][]string{{folder}, {file, folder}} {
		item, err := clip.FromFiles(paths)
		if err != nil {
			t.Fatal(err)
		}
		changed := a.hist.ListChanged()
		entry, err := a.hist.Add(history.DirLocal, "", item)
		if err != nil {
			t.Fatal(err)
		}
		select {
		case <-changed:
		default:
			t.Fatal("no history invalidation")
		}
		got, err := source.archivePaths(entry.ID)
		if err != nil || len(got) != len(paths) {
			t.Fatalf("archive paths: %v", err)
		}
		if len(paths) == 2 {
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(file, 0700); err != nil {
				t.Fatal(err)
			}
			if _, err := source.archivePaths(entry.ID); err == nil {
				t.Fatal("replacement directory shared")
			}
		}
	}
}

func TestWebAccessEndToEnd(t *testing.T) {
	a := interfaceTestApp(t)
	item, err := clip.FromText("端到端文本")
	if err != nil {
		t.Fatal(err)
	}
	entry, err := a.hist.Add(history.DirLocal, "", item)
	if err != nil {
		t.Fatal(err)
	}
	a.webAccess = webclip.New(webclip.Options{Source: webSource{a: a}, Lang: a.lang})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := a.webAccess.Start(ctx); err != nil {
		t.Skipf("listener unavailable: %v", err)
	}
	defer a.webAccess.Stop()

	base := fmt.Sprintf("http://127.0.0.1:%d", a.webAccess.Port())
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar}

	resp, err := client.Get(base + "/")
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !bytes.Contains(page, []byte("Snapover")) {
		t.Fatalf("page status = %d", resp.StatusCode)
	}

	// Without a session the list must stay closed.
	resp, err = client.Get(base + "/api/items")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("items before redeem = %d", resp.StatusCode)
	}

	body, _ := json.Marshal(map[string]string{"t": a.webAccess.IssueToken()})
	req, err := http.NewRequest(http.MethodPost, base+"/api/session", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Snapover", "1")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("session status = %d", resp.StatusCode)
	}

	resp, err = client.Get(base + "/api/items")
	if err != nil {
		t.Fatal(err)
	}
	var listing struct {
		Items []webclip.Item `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&listing); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(listing.Items) != 1 || listing.Items[0].ID != entry.ID || listing.Items[0].Kind != "text" {
		t.Fatalf("items = %+v", listing.Items)
	}

	resp, err = client.Get(base + "/api/text/" + entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	var text struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&text); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if text.Text != "端到端文本" {
		t.Fatalf("text = %q", text.Text)
	}
}

func TestQRImageMapsModules(t *testing.T) {
	code, err := qr.Encode("http://192.168.1.23:53350/#t=4f2c9a1b7d3e5068", qr.M)
	if err != nil {
		t.Fatal(err)
	}
	img := qrImage(code)
	const scale, quiet = 6, 4
	if side := (code.Size + 2*quiet) * scale; img.Bounds().Dx() != side || img.Bounds().Dy() != side {
		t.Fatalf("bounds = %v, want %d square", img.Bounds(), side)
	}
	// Every module must land where a reader looks for it: one pixel sample per
	// module is enough to catch an offset or a scale that is ignored.
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			gray := img.GrayAt((quiet+x)*scale+scale/2, (quiet+y)*scale+scale/2).Y
			if black := gray < 128; black != code.Black(x, y) {
				t.Fatalf("module %d,%d = %v, want %v", x, y, black, code.Black(x, y))
			}
		}
	}
	// The quiet zone stays white, otherwise a reader may not find the code.
	for i := 0; i < quiet*scale; i++ {
		if img.GrayAt(i, i).Y < 128 {
			t.Fatalf("quiet zone pixel %d is dark", i)
		}
	}
}

func TestWebSourceFilesSkipsMissingPaths(t *testing.T) {
	a := interfaceTestApp(t)
	dir := t.TempDir()
	kept := filepath.Join(dir, "kept.txt")
	if err := os.WriteFile(kept, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(dir, "gone.txt")
	if err := os.WriteFile(gone, []byte("bye"), 0o600); err != nil {
		t.Fatal(err)
	}
	files, err := clip.FromFiles([]string{gone, kept})
	if err != nil {
		t.Fatal(err)
	}
	entry, err := a.hist.Add(history.DirLocal, "", files)
	if err != nil {
		t.Fatal(err)
	}
	// The original can disappear after it was recorded; the page keeps the
	// remaining files instead of failing the entry.
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}

	list, err := webSource{a: a}.Files(entry.ID)
	if err != nil || len(list) != 1 || list[0].Index != 1 || list[0].Name != "kept.txt" {
		t.Fatalf("files = %+v, err = %v", list, err)
	}
}

func TestWebSourcePinnedFallback(t *testing.T) {
	a := interfaceTestApp(t)
	path := filepath.Join(t.TempDir(), "demo.txt")
	if err := os.WriteFile(path, []byte("demo"), 0600); err != nil {
		t.Fatal(err)
	}
	item, err := clip.FromFiles([]string{path})
	if err != nil {
		t.Fatal(err)
	}
	entry, err := a.hist.Add(history.DirLocal, "", item)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.hist.SetPinned(entry.ID, true); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	files, err := (webSource{a: a}).Files(entry.ID)
	if err != nil || len(files) != 1 || files[0].Size != 4 {
		t.Fatalf("pinned fallback: %v", err)
	}
}

func TestWebAccessDisableOnSaveError(t *testing.T) {
	a := interfaceTestApp(t)
	a.cfg.Path = filepath.Join(t.TempDir(), "blocked")
	if err := os.Mkdir(a.cfg.Path, 0700); err != nil {
		t.Fatal(err)
	}
	a.cfg.Values.WebAccessEnabled = true
	a.webAccess = webclip.New(webclip.Options{})
	if err := a.webAccess.Start(t.Context()); err != nil {
		t.Skip(err)
	}
	defer a.webAccess.Stop()
	a.webEnabled = false
	a.applyWebAccessToggle()
	if a.webError == "" || a.webEnabled || a.webAccess.Running() || a.cfg.Values.WebAccessEnabled {
		t.Fatal("save failure left sharing enabled")
	}
}

func TestFilesViewShowsConnectedWebPhone(t *testing.T) {
	a := interfaceTestApp(t)
	a.root = t.Context()
	a.webAccess = webclip.New(webclip.Options{Source: webSource{a: a}, Lang: a.lang})
	if err := a.webAccess.Start(a.root); err != nil {
		t.Skipf("listener unavailable: %v", err)
	}
	defer a.webAccess.Stop()
	a.webEnabled = true

	base := fmt.Sprintf("http://127.0.0.1:%d", a.webAccess.Port())
	body, _ := json.Marshal(map[string]string{"t": a.webAccess.IssueToken()})
	req, err := http.NewRequest(http.MethodPost, base+"/api/session", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Snapover", "1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("redeem status = %d", resp.StatusCode)
	}

	path := filepath.Join(t.TempDir(), "notes.pdf")
	if err := os.WriteFile(path, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.selectFile([]string{path})

	tt := ui.NewTester(a.filesView, 460, 420)
	if !tt.HasText("网页访问") || !tt.HasText("127.0.0.1 · #1") || !tt.HasText("发送") || !tt.HasText("扫码获取") {
		t.Fatal("connected web phone missing from files view")
	}
	if phones := a.webAccess.Phones(); len(phones) != 1 || a.webTargetID != phones[0].ID {
		t.Fatalf("single web phone was not auto-selected: phones=%+v target=%q", phones, a.webTargetID)
	}

	a.page = pageDevices
	a.selectLocalSendTarget("other")
	a.filePaths = nil
	a.lsHistoryEntry = &history.Entry{Size: 100}
	a.fileSize = 100
	view := ui.NewTester(func(c *ui.Context) { a.devicesPage(c, clipsync.PendingPair{}, false) }, 960, 1000)
	if !view.HasText("#1") {
		t.Fatal("phone number must be visible independently of the IP address")
	}
	a.fileBusy = true
	view.Frame()
	_ = view.Click("127.0.0.1 · #1")
	if a.page != pageDevices || a.lsHistoryEntry == nil || a.lsTargetFP != "other" {
		t.Fatal("phone node changed target during a transfer")
	}
	a.fileBusy = false
	view.Frame()
	clickInterface(t, view, "127.0.0.1 · #1")
	if a.page != pageFiles || a.lsHistoryEntry != nil || a.fileSize != 0 || a.webTargetID != a.webAccess.Phones()[0].ID {
		t.Fatal("phone node must exit LocalSend history mode and select the clicked phone")
	}
}

func TestStopWebAccessClearsTargetID(t *testing.T) {
	a := interfaceTestApp(t)
	a.webTargetID = "stale-phone"
	a.stopWebAccess()
	if a.webTargetID != "" {
		t.Fatalf("stopWebAccess left stale webTargetID = %q", a.webTargetID)
	}
}

func TestSaveFileLimitUpdatesLocalSendConfig(t *testing.T) {
	a := interfaceTestApp(t)
	a.maxFileText = "128"
	a.saveFileLimit()
	if a.maxFileError != "" {
		t.Fatalf("saveFileLimit error: %s", a.maxFileError)
	}
	if got := a.localSendConfig().MaxFileSize; got != 128<<20 {
		t.Fatalf("localSendConfig().MaxFileSize = %d, want %d", got, 128<<20)
	}
}
