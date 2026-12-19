package main

import (
	"context"
	"time"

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
	a.closePickup()
	ctx, cancel := context.WithTimeout(a.root, 5*time.Minute)
	item := webItem(entry)
	source := webSource{a: a}
	lang := a.lang()
	service := webclip.New(webclip.Options{Single: &item, Source: source, ArchivePaths: source.archivePaths, FileLimit: a.engine.FileLimit, Lang: func() string { return lang }})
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
