package main

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/2fa0/snapover/internal/clip"
	"github.com/2fa0/snapover/internal/history"
	"github.com/2fa0/snapover/internal/webclip"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"rsc.io/qr"
)

func (a *app) appendPickupMenu(m *ui.Menu, entry history.Entry, picker bool) {
	if a.standalone || a.privacyMode || a.webAccess == nil || a.root == nil {
		return
	}
	if m.Item(a.trf("手机扫码获取", "Scan to get on phone")).Chosen() {
		if picker {
			a.finishPick()
		}
		a.openPickup(entry)
	}
}

func (a *app) closePickup() {
	if a.pickupCancel != nil {
		a.pickupCancel()
		a.pickupCancel = nil
	}
	if win := a.pickupWin; win != nil {
		a.pickupWin = nil
		win.Close()
	}
}

func (a *app) openPickup(entry history.Entry) {
	item := webItem(entry)
	source := webSource{a: a}
	lang := a.lang()
	a.showPickup(webclip.Options{
		Single:       &item,
		Source:       source,
		ArchivePaths: source.archivePaths,
		FileLimit:    a.engine.FileLimit,
		Lang:         func() string { return lang },
	})
}

const filePickupID = "files"

type filePickupSource struct {
	id    string
	files []webclip.File
	infos []os.FileInfo
	item  webclip.Item
}

func (s filePickupSource) Items(int) []webclip.Item { return []webclip.Item{s.item} }
func (s filePickupSource) Text(string) (string, error) {
	return "", os.ErrNotExist
}
func (s filePickupSource) Thumb(string) ([]byte, error) {
	return nil, os.ErrNotExist
}
func (s filePickupSource) Image(string) ([]byte, error) {
	return nil, os.ErrNotExist
}
func (s filePickupSource) Files(id string) ([]webclip.File, error) {
	if id != s.id {
		return nil, os.ErrNotExist
	}
	out := make([]webclip.File, 0, len(s.files))
	for i, f := range s.files {
		info, err := os.Lstat(f.Path)
		if err != nil || !info.Mode().IsRegular() || !os.SameFile(info, s.infos[i]) || info.Size() != s.infos[i].Size() || !info.ModTime().Equal(s.infos[i].ModTime()) {
			continue
		}
		f.Size = info.Size()
		out = append(out, f)
	}
	if len(out) == 0 {
		return nil, os.ErrNotExist
	}
	return out, nil
}

func (s filePickupSource) archivePaths(id string) ([]string, error) {
	if id != s.id || len(s.files) < 2 {
		return nil, os.ErrNotExist
	}
	paths := make([]string, 0, len(s.files))
	for i, f := range s.files {
		info, err := os.Lstat(f.Path)
		if err != nil || !info.Mode().IsRegular() || !os.SameFile(info, s.infos[i]) || info.Size() != s.infos[i].Size() || !info.ModTime().Equal(s.infos[i].ModTime()) {
			return nil, os.ErrNotExist
		}
		paths = append(paths, f.Path)
	}
	return paths, nil
}

func (a *app) openFilePickup(paths []string) bool {
	if a.standalone || a.privacyMode || a.webAccess == nil || a.root == nil || len(paths) == 0 {
		return false
	}
	files := make([]webclip.File, 0, len(paths))
	infos := make([]os.FileInfo, 0, len(paths))
	var total int64
	for i, path := range paths {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() < 0 {
			a.fileMessage = "无法读取文件，请确认文件存在且为普通文件"
			return false
		}
		if info.Size() > (1<<63-1)-total {
			a.fileMessage = "文件批次总大小超出可表示范围，请分批发送"
			return false
		}
		total += info.Size()
		files = append(files, webclip.File{Index: i, Name: filepath.Base(path), Size: info.Size(), Path: path})
		infos = append(infos, info)
	}
	title := files[0].Name
	if len(files) > 1 {
		title = a.fileTitle()
	}
	item := webclip.Item{
		ID:    filePickupID,
		Kind:  string(clip.KindFiles),
		Title: title,
		Size:  total,
		Count: len(files),
		At:    time.Now().UnixMilli(),
	}
	source := filePickupSource{id: filePickupID, files: files, infos: infos, item: item}
	lang := a.lang()
	limit := total
	a.showPickup(webclip.Options{
		Single:       &item,
		Source:       source,
		ArchivePaths: source.archivePaths,
		FileLimit:    func() int64 { return limit },
		Lang:         func() string { return lang },
	})
	return true
}

func (a *app) showPickup(opts webclip.Options) {
	a.closePickup()
	if opts.AllowSegment == nil {
		opts.AllowSegment = a.allowWebSegment
	}
	if opts.PreferredSegment == nil {
		opts.PreferredSegment = a.preferredWebSegment
	}
	ctx, cancel := context.WithTimeout(a.root, 5*time.Minute)
	service := webclip.New(opts)
	a.pickupCancel = cancel
	var bitmap *ui.Bitmap
	var failed bool
	view := func(c *ui.Context) {
		ui.Column(c).Fill().Background(c.Theme().Background).Padding(20).Gap(12).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
			if failed {
				errorMessage(c, a.trf("无法生成二维码，请检查局域网连接", "Cannot create QR code. Check your LAN connection."))
				return
			}
			if bitmap == nil {
				return
			}
			ui.Box(c).Width(228).Height(228).Padding(14).Radius(14).Background(ui.RGB(255, 255, 255)).Children(func() {
				ui.Image(c, bitmap).Size(200, 200).Shrink(0).Fit(ui.Contain)
			})
			ui.Text(c, a.trf("明文 HTTP，仅限可信局域网", "Plain HTTP · Trusted LAN only")).FontSize(12).TextColor(c.Theme().TextMuted)
			ui.Text(c, a.trf("5 分钟后或关闭窗口时失效", "Expires in 5 minutes or on close")).FontSize(12)
		})
	}
	win := mygo.NewWindow(a.placeOnWorkingDisplay(mygo.WindowOptions{
		Title: a.trf("手机扫码获取 · Snapover", "Scan to get on phone · Snapover"), Width: 340, Height: 396, MinWidth: 310, MinHeight: 380, Content: appView(view),
	}))
	a.pickupWin = win
	win.OnClosed(func() {
		cancel()
		if a.pickupWin == win {
			a.pickupWin = nil
			a.pickupCancel = nil
		}
	})
	context.AfterFunc(ctx, func() {
		service.Stop()
		if a.root.Err() == nil {
			a.update(func() {
				if a.pickupWin == win {
					a.closePickup()
				}
			})
		}
	})
	go func() {
		var code *qr.Code
		if service.Start(ctx) == nil {
			address, token := service.Address(), service.IssueToken()
			if address != "" && token != "" {
				code, _ = qr.Encode(address+"/#t="+token, qr.M)
			}
		}
		if code == nil {
			service.Stop()
		}
		if ctx.Err() != nil {
			return
		}
		a.update(func() {
			if a.pickupWin != win {
				return
			}
			failed = code == nil
			if !failed {
				bitmap = qrBitmap(code)
			}
			win.Invalidate()
		})
	}()
}
