package main

import (
	"context"

	"github.com/2fa0/snapover/internal/discovery"
	clipsync "github.com/2fa0/snapover/internal/sync"
)

// startNetwork starts everything that listens on or scans the LAN: the TLS
// listener, mDNS discovery and LocalSend. Single-machine mode never reaches it,
// so no port is bound and no local-network or firewall prompt appears until the
// user turns the mode off.
func (a *app) startNetwork() {
	if a.standalone || a.root == nil || a.netCancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(a.root)
	a.netCancel = cancel
	a.startDiscovery(ctx)
	if a.lsService != nil && a.lsEnabled {
		if err := a.lsService.Start(ctx); err != nil {
			a.lsError = "启动 LocalSend 失败：" + err.Error()
		} else {
			a.lsError = ""
		}
	}
	a.startWebAccess()
	go func() {
		if err := clipsync.Listen(ctx, a.listen, a.engine); err != nil && ctx.Err() == nil {
			if a.engine.Log != nil {
				a.engine.Log.Error("监听失败", "addr", a.listen, "err", err)
			}
			a.onNotice(clipsync.Notice{Kind: clipsync.NoticeError, Message: "监听失败：" + err.Error()})
		}
	}()
}

func (a *app) startDiscovery(ctx context.Context) {
	a.storeDiscoveryPolicy()
	var lastError string
	go discovery.RunWithPolicy(ctx, discovery.Device{ID: a.deviceID, Name: a.name, Platform: a.engine.Platform, Addr: portOf(a.listen)}, a.listen, a.currentDiscoveryPolicy, a.discoveryWake, func(snapshot discovery.Snapshot) {
		errText := ""
		if snapshot.Err != nil {
			errText = snapshot.Err.Error()
		}
		if errText != "" && errText != lastError && a.engine.Log != nil {
			a.engine.Log.Warn("局域网发现失败", "message", snapshot.Message, "err", snapshot.Err)
		}
		lastError = errText
		a.update(func() { a.applyDiscovery(snapshot) })
	})
}

// stopNetwork closes the listener, discovery sockets, LocalSend and the shell
// send entries. Pairing, history and identity stay on disk, and resumable file
// state stays in the engine, so turning single-machine mode off restores sync
// without pairing again.
func (a *app) stopNetwork() {
	a.stopDial()
	a.cancelProbe()
	if a.netCancel != nil {
		a.netCancel()
		a.netCancel = nil
	}
	a.engine.StopListening()
	a.stopLocalSend()
	a.stopWebAccess()
	a.setNetworkSendTo(false)
	a.unregisterCopyShortcut()
	a.discovered = nil
	a.discoveryMessage = ""
	a.lsPeers = nil
	a.lsTargetFP = ""
	a.fileScanSeq++
	a.fileChoosing, a.fileScanning = false, false
	if a.page == pageDevices || a.page == pageFiles {
		a.setPage(pageHistory)
	}
}

func (a *app) resumeNetwork() {
	a.startNetwork()
	a.setNetworkSendTo(!a.cfg.Values.DisableSendTo)
	a.registerCopyShortcut()
}

func (a *app) setStandalone(on bool) {
	if on == a.standalone {
		return
	}
	previous := a.cfg.Values.Standalone
	a.cfg.Values.Standalone = on
	if err := a.cfg.Save(); err != nil {
		a.cfg.Values.Standalone = previous
		a.reportStatusError("保存设置失败，单机模式未切换，请检查数据目录权限后重试")
		return
	}
	a.standaloneMu.Lock()
	a.standalone = on
	a.standaloneMu.Unlock()
	if on {
		a.stopNetwork()
		a.status = "单机模式已开启"
	} else {
		a.resumeNetwork()
		a.status = "已关闭单机模式"
	}
	a.refreshTray()
	if a.win != nil {
		a.win.Invalidate()
	}
}
