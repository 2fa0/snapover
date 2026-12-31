package main

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"strings"

	"github.com/2fa0/snapover/internal/clip"
	"github.com/2fa0/snapover/internal/history"
	"github.com/2fa0/snapover/internal/lan"
	"github.com/2fa0/snapover/internal/webclip"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"rsc.io/qr"
)

// webSource answers the page from the history store. It runs on HTTP
// goroutines, so it only reads state that is safe off the UI thread: the
// release-published snapshot list and the store's own file reads. The gate
// itself (privacy mode, single-machine mode) lives in the service lifecycle.
type webSource struct{ a *app }

func (s webSource) Items(limit int) []webclip.Item {
	entries := s.a.historyStore().List()
	if limit > 0 && len(entries) > limit {
		entries = entries[:limit]
	}
	items := make([]webclip.Item, 0, len(entries))
	for _, entry := range entries {
		items = append(items, webItem(entry))
	}
	return items
}

func webItem(entry history.Entry) webclip.Item {
	return webclip.Item{
		Truncated: history.TitleTruncated(entry),
		ID:        entry.ID,
		Kind:      entry.Kind,
		Title:     history.Title(entry),
		Width:     entry.Width,
		Height:    entry.Height,
		Size:      int64(entry.Size),
		Count:     entry.FileCount,
		Folder:    entry.Folder && entry.FileCount == 1,
		At:        entry.At.UnixMilli(),
	}
}

func (s webSource) Text(id string) (string, error) {
	store := s.a.historyStore()
	entry, ok := store.Find(id)
	if !ok || entry.Kind != string(clip.KindText) {
		return "", os.ErrNotExist
	}
	item, err := store.PasteItem(id)
	if err != nil {
		return "", err
	}
	if item.Kind != clip.KindText {
		return "", os.ErrNotExist
	}
	return item.Text, nil
}

func (s webSource) Thumb(id string) ([]byte, error) {
	return s.a.historyStore().Thumb(id)
}

func (s webSource) Image(id string) ([]byte, error) {
	return s.a.historyStore().ImageBytes(id)
}

func (s webSource) Files(id string) ([]webclip.File, error) {
	entry, ok := s.a.historyStore().Find(id)
	if !ok || entry.Kind != string(clip.KindFiles) {
		return nil, os.ErrNotExist
	}
	paths := history.ActiveFilePaths(entry)
	if len(paths) == 0 {
		paths = entry.FilePaths
	}
	files := make([]webclip.File, 0, len(paths))
	for index, path := range paths {
		info, err := os.Lstat(path)
		if err != nil || (!info.Mode().IsRegular() && !info.IsDir()) {
			continue
		}
		files = append(files, webclip.File{Folder: info.IsDir(), Index: index, Name: filepath.Base(path), Size: info.Size(), Path: path})
	}
	if len(files) == 0 {
		return nil, os.ErrNotExist
	}
	return files, nil
}

func (s webSource) archivePaths(id string) ([]string, error) {
	entry, ok := s.a.historyStore().Find(id)
	if !ok || entry.Kind != string(clip.KindFiles) || (!entry.Folder && entry.FileCount < 2) {
		return nil, os.ErrNotExist
	}
	paths := history.ActiveFilePaths(entry)
	if len(paths) == 0 || len(paths) != entry.FileCount {
		return nil, os.ErrNotExist
	}
	// A previously ordinary file must not silently expose a replacement
	// directory and all its descendants.
	for i, path := range paths {
		info, err := os.Lstat(path)
		if err != nil || (!info.IsDir() && !info.Mode().IsRegular()) {
			return nil, os.ErrNotExist
		}
		if info.IsDir() && !(len(paths) == 1 && entry.Folder) {
			if i >= len(entry.FileTree) || !entry.FileTree[i].Directory || entry.FileTree[i].Name != filepath.Base(path) {
				return nil, os.ErrNotExist
			}
		}
	}
	return paths, nil
}

func (a *app) initWebAccess() {
	if a.id == nil {
		return
	}
	a.webLang.Store(a.lang())
	if a.cfg != nil {
		a.webSegment.Store(a.cfg.Values.WebAccessSegment)
	}
	a.webAccess = webclip.New(webclip.Options{
		Source:       webSource{a: a},
		ListChanged:  func() <-chan struct{} { return a.historyStore().ListChanged() },
		ArchivePaths: webSource{a: a}.archivePaths,
		FileLimit:    a.engine.FileLimit,
		TextLimit:    a.engine.TextLimit,
		ReceiveDir:   a.engine.ReceiveDir,
		ReceiveText: func(ctx context.Context, text string, allowed func() bool) error {
			return a.receiveRemoteText(ctx, "Snapover Web", "Snapover Web", text, true, func() bool {
				return a.webReceive && a.webEnabled && !a.standalone && allowed()
			})
		},
		Log:  a.engine.Log,
		Lang: func() string { return a.webLang.Load().(string) },
		// A connecting phone changes the settings row, so redraw it.
		OnSessions:       func(int) { a.update(func() {}) },
		AllowSegment:     a.allowWebSegment,
		PreferredSegment: a.preferredWebSegment,
	})
}

func (a *app) allowWebSegment(addr lan.Addr) bool {
	return a.currentDiscoveryScope().Allows(lan.SegmentKey(addr))
}

func (a *app) preferredWebSegment() string {
	loaded := a.webSegment.Load()
	if loaded == nil {
		return ""
	}
	return loaded.(string)
}

type webAccessSegmentOption struct {
	key   string
	label string
}

func webAccessSegmentOptions(addrs []lan.Addr) []webAccessSegmentOption {
	seen := make(map[string]bool, len(addrs))
	out := make([]webAccessSegmentOption, 0, len(addrs))
	for _, addr := range addrs {
		if addr.Virtual || addr.IP.To4() == nil || addr.IP.IsLoopback() {
			continue
		}
		key := lan.SegmentKey(addr)
		if seen[key] {
			continue
		}
		seen[key] = true
		label := addr.IP.String()
		if addr.Name != "" {
			label += " · " + addr.Name
		}
		out = append(out, webAccessSegmentOption{key: key, label: label})
	}
	return out
}

func (a *app) setWebAccessSegment(key string) {
	if a.cfg == nil {
		return
	}
	key = strings.TrimSpace(key)
	previous := a.cfg.Values.WebAccessSegment
	if previous == key {
		a.webError = ""
		return
	}
	a.cfg.Values.WebAccessSegment = key
	if err := a.cfg.Save(); err != nil {
		a.cfg.Values.WebAccessSegment = previous
		a.webError = "保存设置失败，请检查数据目录权限后重试"
		return
	}
	a.webSegment.Store(key)
	a.webError = ""
	if a.webWin != nil {
		a.openWebAccessQR()
	}
}

// startWebAccess binds the page listener. It lives with the other LAN
// services, so single-machine mode never opens the port.
func (a *app) startWebAccess() {
	if a.webAccess == nil || !a.webEnabled || a.standalone || a.privacyMode || a.root == nil || a.webCancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(a.root)
	if err := a.webAccess.Start(ctx); err != nil {
		cancel()
		a.webError = a.tr("启动网页访问失败：") + err.Error()
		return
	}
	a.webCancel = cancel
	a.webError = ""
	a.refreshTray()
}

func (a *app) stopWebAccess() {
	a.closePickup()
	a.webReceive = false
	a.webTargetID = ""
	if a.webCancel != nil {
		a.webCancel()
		a.webCancel = nil
	}
	if a.webAccess != nil {
		a.webAccess.Stop()
	}
	a.webQR = nil
	a.webAddress = ""
	if a.webWin != nil {
		a.webWin.Close()
		a.webWin = nil
	}
	a.refreshTray()
}

func (a *app) webAccessActive() bool {
	return !a.standalone && !a.privacyMode && a.webEnabled && a.webAccess != nil && a.webAccess.Running()
}

func (a *app) applyWebAccessToggle() {
	enabled := a.webEnabled
	// A failed disk write must not leave an active share behind.
	if !enabled {
		a.stopWebAccess()
	}
	a.cfg.Values.WebAccessEnabled = enabled
	if err := a.cfg.Save(); err != nil {
		a.cfg.Values.WebAccessEnabled = false
		a.webEnabled = false
		a.webError = "保存设置失败，请检查数据目录权限后重试"
		a.refreshTray()
		return
	}
	a.webError = ""
	if enabled {
		a.startWebAccess()
	}
	a.refreshTray()
}

func (a *app) webAccessSettings(c *ui.Context) {
	if settingSwitch(c, &a.webEnabled, a.tr("网页访问"), a.tr("通过明文 HTTP 分享历史，仅在可信局域网开启")) {
		a.applyWebAccessToggle()
	}
	if a.webError != "" {
		errorMessage(c, a.tr(a.webError))
	}
	if !a.webEnabled {
		return
	}
	cardDivider(c)
	if a.privacyMode {
		ui.Text(c, a.tr("隐私模式开启时暂停访问")).FontSize(13).TextColor(c.Theme().TextMuted)
		return
	}
	if a.webAccess != nil && a.webAccess.Running() {
		if settingSwitch(c, &a.webReceive, a.trf("允许手机发送文字和文件", "Allow text and files from phones"), a.trf("所有已连接手机均可写入剪贴板和接收文件夹，关闭网页访问后重置", "All connected phones can write to the clipboard and receive folder until web access stops")) {
			a.webAccess.SetReceive(a.webReceive)
		}
		cardDivider(c)
	}
	address := ""
	var addrs []lan.Addr
	if a.webAccess != nil {
		addrs = a.webAccess.PhysicalAddrs()
		address = a.webAccess.AddressFor(addrs)
	}
	settingRow(c, a.tr("地址"), "", func() {
		if address == "" {
			ui.Text(c, a.tr("没有可用的局域网 IPv4 地址")).FontSize(13).TextColor(c.Theme().TextMuted)
			return
		}
		ui.Text(c, address).Selectable().FontSize(13)
		options := webAccessSegmentOptions(addrs)
		saved := a.preferredWebSegment()
		if len(options) > 1 || saved != "" {
			ui.Button(c, a.trf("切换", "Switch")).Label(a.trf("选择手机访问网卡", "Choose phone access adapter")).PopoverMenuButton(func(m *ui.Menu) {
				if m.Item(a.trf("自动", "Auto")).Checked(saved == "").Chosen() {
					a.setWebAccessSegment("")
				}
				m.Separator()
				matched := false
				for _, opt := range options {
					checked := saved == opt.key
					if checked {
						matched = true
					}
					if m.Item(opt.label).Checked(checked).Chosen() {
						a.setWebAccessSegment(opt.key)
					}
				}
				if saved != "" && !matched {
					m.Item(saved + " · " + a.tr("离线")).Checked(true).Disabled(true)
				}
			})
		}
		if ui.Button(c, a.tr("二维码")).Label(a.tr("显示手机扫码的二维码")).Clicked() {
			a.openWebAccessQR()
		}
	})
	// Reading the live count also drops sessions whose phone stopped polling.
	sessions := 0
	if a.webAccess != nil {
		sessions = a.webAccess.Sessions()
	}
	if sessions == 0 {
		return
	}
	cardDivider(c)
	settingRow(c, a.trf("%d 台设备已连接", "%d devices connected", sessions), "", func() {
		if ui.Button(c, a.tr("断开")).Label(a.tr("断开所有已连接的设备")).Clicked() {
			a.webAccess.RevokeAll()
			if a.webWin != nil {
				a.webWin.Close()
			}
		}
	})
	for _, phone := range a.webAccess.Phones() {
		cardDivider(c)
		pending := phone.Pending
		if phone.PendingCount > 1 {
			pending = a.trf("%s 等 %d 个文件", "%s (%d files)", phone.Pending, phone.PendingCount)
		}
		settingRow(c, phone.Address, pending, func() {
			if a.webReceive {
				if ui.Checkbox(c, &phone.Receive, a.trf("允许发送", "Can send")).Changed() {
					a.webAccess.SetPhoneReceive(phone.ID, phone.Receive)
				}
			}
			if ui.Button(c, a.tr("断开")).Clicked() {
				a.webAccess.Disconnect(phone.ID)
			}
			if ui.Button(c, a.trf("发送到手机", "Send to phone")).Clicked() {
				a.offerPhoneFile(phone.ID, phone.Address)
			}
		})
	}
}

func (a *app) webPhones() []webclip.Phone {
	if !a.webAccessActive() {
		return nil
	}
	return a.webAccess.Phones()
}

func findWebPhone(phones []webclip.Phone, id string) *webclip.Phone {
	if id == "" {
		return nil
	}
	for i := range phones {
		if phones[i].ID == id {
			return &phones[i]
		}
	}
	return nil
}

func (a *app) selectWebTarget(id string) {
	a.lsTargetFP = ""
	a.clearLocalSendPIN()
	a.webTargetID = id
	a.fileSent = false
}

func (a *app) sendSelectedToWebPhone(phone webclip.Phone) {
	if a.fileBusy || !a.fileSelected() || a.webAccess == nil || !a.webAccess.Running() {
		return
	}
	if a.fileHasFolders {
		a.fileMessage = "此目标暂不支持发送文件夹"
		return
	}
	paths := append([]string(nil), a.filePaths...)
	service := a.webAccess
	a.fileCommandHint = ""
	a.fileSent = false
	a.fileBusy = true
	a.fileMessage = "正在推送到手机网页…"
	a.fileRecipient = phone.Address
	go func() {
		err := service.OfferFiles(phone.ID, paths)
		a.updateFiles(func() {
			a.fileBusy = false
			if err != nil {
				a.fileSent = false
				a.fileMessage = "发送失败，请检查手机连接和文件状态"
				a.recordTransfer(transferRecord{
					Direction: "send",
					Channel:   "web",
					PeerName:  phone.Address,
					Name:      filepath.Base(paths[0]),
					Count:     len(paths),
					Size:      a.fileSize,
					Status:    "error",
					Message:   err.Error(),
				})
				return
			}
			a.fileSent = true
			a.fileMessage = "已推送到手机网页，等待下载"
			a.recordTransfer(transferRecord{
				Direction: "send",
				Channel:   "web",
				PeerName:  phone.Address,
				Name:      filepath.Base(paths[0]),
				Count:     len(paths),
				Size:      a.fileSize,
				Status:    "offered",
			})
		})
	}()
}

func (a *app) offerPhoneFile(id, phoneAddr string) {
	parent, title, service := a.win, a.tr("选择要发送的文件"), a.webAccess
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: parent, Title: title, Multiple: true})
		if err == nil && len(paths) == 0 {
			return
		}
		var totalSize int64
		if err == nil {
			for _, p := range paths {
				if info, statErr := os.Stat(p); statErr == nil && info.Mode().IsRegular() {
					totalSize += info.Size()
				}
			}
			err = service.OfferFiles(id, paths)
		}
		a.update(func() {
			a.webError = ""
			if err != nil {
				a.webError = a.trf("发送失败，请检查手机连接和文件状态", "Could not send. Check the phone connection and selected files.")
				if len(paths) > 0 {
					a.recordTransfer(transferRecord{
						Direction: "send",
						Channel:   "web",
						PeerName:  phoneAddr,
						Name:      filepath.Base(paths[0]),
						Count:     len(paths),
						Size:      totalSize,
						Status:    "error",
						Message:   err.Error(),
					})
				}
				return
			}
			a.recordTransfer(transferRecord{
				Direction: "send",
				Channel:   "web",
				PeerName:  phoneAddr,
				Name:      filepath.Base(paths[0]),
				Count:     len(paths),
				Size:      totalSize,
				Status:    "offered",
			})
		})
	}()
}

// openWebAccessQR issues a fresh one-time code and shows it. The code in the
// address expires, so reopening this window always mints a new one.
func (a *app) openWebAccessQR() {
	fail := func(msg string) {
		a.webError = msg
		a.webQR = nil
		a.webAddress = ""
		a.notify(toastFailure, msg)
		if a.webWin != nil {
			a.webWin.Invalidate()
		}
		if a.win != nil {
			a.win.Invalidate()
		}
	}
	if a.webAccess == nil || !a.webAccess.Running() {
		fail("网页访问没有在运行")
		return
	}
	// Check address before issuing a token so an offline refresh does not wipe
	// an existing token when no LAN IPv4 address is available.
	address := a.webAccess.Address()
	if address == "" {
		fail("没有可用的局域网 IPv4 地址")
		return
	}
	token := a.webAccess.IssueToken()
	if token == "" {
		fail("无法生成二维码")
		return
	}
	url := address + "/#t=" + token
	code, err := qr.Encode(url, qr.M)
	if err != nil {
		fail(a.tr("无法生成二维码：") + err.Error())
		return
	}
	a.webAddress = address
	a.webQR = qrBitmap(code)
	a.webError = ""
	if a.webWin != nil {
		a.webWin.Invalidate()
		a.webWin.Focus()
		return
	}
	a.webWin = mygo.NewWindow(a.placeOnWorkingDisplay(mygo.WindowOptions{
		Title:     a.tr("手机访问 · Snapover"),
		Width:     320,
		Height:    396,
		MinWidth:  280,
		MinHeight: 350,
		Content:   appView(a.webAccessView),
	}))
	win := a.webWin
	win.OnClosed(func() {
		if a.webWin != win {
			return
		}
		a.webWin = nil
		a.webQR = nil
		a.webAddress = ""
	})
}

// qrImage draws the modules at a fixed scale with the quiet zone a reader
// expects. Code.Image cannot be used: its pixels do not map through Scale, so
// only the modules in the top-left corner would be drawn.
func qrImage(code *qr.Code) *image.Gray {
	const scale, quiet = 6, 4
	side := (code.Size + 2*quiet) * scale
	img := image.NewGray(image.Rect(0, 0, side, side))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			if !code.Black(x, y) {
				continue
			}
			for dy := 0; dy < scale; dy++ {
				for dx := 0; dx < scale; dx++ {
					img.SetGray((x+quiet)*scale+dx, (y+quiet)*scale+dy, color.Gray{})
				}
			}
		}
	}
	return img
}

func qrBitmap(code *qr.Code) *ui.Bitmap { return ui.NewBitmap(qrImage(code)) }

func (a *app) webAccessView(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Background(t.Background).Padding(24).Gap(16).
		Justify(ui.Center).AlignItems(ui.Center).Children(func() {
		if a.webQR != nil {
			// The code stays black on white whatever the app theme is, and the
			// one-time token lives only in the image, never as selectable text.
			ui.Box(c).Width(228).Height(228).Padding(14).Radius(14).
				Background(ui.RGB(255, 255, 255)).Children(func() {
				ui.Image(c, a.webQR).Size(200, 200).Shrink(0).Fit(ui.Contain)
			})
		} else if a.webError != "" {
			errorMessage(c, a.tr(a.webError))
		}
		if a.webAddress != "" {
			ui.Text(c, a.webAddress).Selectable().FontSize(12).TextColor(t.TextMuted)
		}
		if ui.Button(c, a.tr("刷新二维码")).Label(a.tr("重新生成二维码")).Clicked() {
			a.openWebAccessQR()
		}
	})
}
