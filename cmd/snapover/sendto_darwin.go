//go:build darwin

package main

import (
	"errors"

	"github.com/2fa0/snapover/internal/sendto"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const sendToEntryName = "Finder 服务"

func refreshSendTo() error { return sendto.Refresh() }

func (a *app) initSendTo() {
	a.sendToColdLaunch = sendto.WasOpenedForService()
	cold := a.sendToColdLaunch
	if err := sendto.Register(func(paths []string) error {
		err := a.receiveFinderFiles(paths, cold)
		if err == nil {
			cold = false
		}
		return err
	}); err != nil {
		a.reportStatusError("注册 Finder 服务失败：" + err.Error())
		if a.engine.Log != nil {
			a.engine.Log.Error("注册 Finder 服务失败", "err", err)
		}
		return
	}
	a.setNetworkSendTo(!a.cfg.Values.DisableSendTo && !a.standalone)
}

// setNetworkSendTo installs or removes the Finder entry. Single-machine mode
// turns it off without touching the saved preference; the native service itself
// is declared in the signed bundle, so macOS may still list it and the app
// rejects the request instead.
func (a *app) setNetworkSendTo(on bool) {
	if mygo.App.IsPackaged() {
		a.setSendTo(on, false)
	}
}

func (a *app) receiveFinderFiles(paths []string, cold bool) error {
	if a.standalone {
		return errors.New("单机模式已开启，请先在设置中关闭单机模式再发送文件")
	}
	if a.quitting || a.cfg.Values.DisableSendTo {
		return errors.New("请在 Snapover 设置中启用 Finder 发送文件服务")
	}
	a.handleFileRequest(paths, cold)
	return nil
}

func (a *app) sendToSettings(c *ui.Context) {
	on := !a.cfg.Values.DisableSendTo
	title := a.tr("允许从 Finder 发送文件")
	help := a.tr("右键文件 → 服务 → Snapover 发送文件。菜单是否显示可在系统设置的「服务」中调整。")
	settingRowHelp(c, title, "", help, func() {
		if ui.Button(c, a.tr("刷新服务")).Label(a.tr("刷新 Finder 服务")).Disabled(a.sendToBusy || !on).Clicked() {
			a.setSendTo(true, true)
		}
		if ui.Switch(c, &on).Label(switchLabel(title)).Disabled(a.sendToBusy).Changed() {
			a.setSendTo(on, true)
		}
	})
}
