package main

import (
	"github.com/egoist/mygo/ui"
)

const sendToEntryName = "Windows「发送到」入口"

func refreshSendTo() error { return nil }

func (a *app) initSendTo() {
	a.setNetworkSendTo(!a.cfg.Values.DisableSendTo && !a.standalone)
}

// setNetworkSendTo installs or removes the "Send to" entry. Single-machine mode
// removes it without touching the saved preference.
func (a *app) setNetworkSendTo(on bool) { a.setSendTo(on, false) }

func (a *app) sendToSettings(c *ui.Context) {
	on := !a.cfg.Values.DisableSendTo
	title := a.tr("在 Windows「发送到」菜单中显示 Snapover")
	settingRow(c, title, "", func() {
		if ui.Switch(c, &on).Label(switchLabel(title)).Disabled(a.sendToBusy).Changed() {
			a.setSendTo(on, true)
		}
	})
}
