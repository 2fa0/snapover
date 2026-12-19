package main

import (
	"net"
	"time"

	"github.com/2fa0/snapover/internal/clip"
	"github.com/2fa0/snapover/internal/discovery"
	"github.com/2fa0/snapover/internal/identity"
	"github.com/2fa0/snapover/internal/lan"
	clipsync "github.com/2fa0/snapover/internal/sync"
	"github.com/egoist/mygo/ui"
)

func (a *app) devicesPage(c *ui.Context, pending clipsync.PendingPair, waiting bool) {
	t := c.Theme()
	until := a.engine.PairingUntil()
	adding := time.Now().Before(until)
	if a.firstCopySession != "" {
		link, up := a.engine.Link()
		if adding || waiting || !up || link.SessionID != a.firstCopySession || !a.canTryCopy() {
			a.firstCopySession = ""
		} else {
			a.firstCopyCard(c, link)
		}
	}
	if adding || waiting {
		c.After(time.Second)
	}
	ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			if len(a.devices) == 0 && !waiting {
				ui.Text(c, a.trf("本机 · %s", "This computer · %s", a.name)).Bold().SingleLine()
				if !adding {
					ui.Text(c, a.tr("两台电脑接入同一局域网，分别点击「添加设备」。"))
				}
			}
			if adding && !waiting {
				ui.Text(c, a.trf("等待配对 · %d 秒", "Waiting to pair · %ds", max(0, int(time.Until(until).Seconds())+1))).FontSize(12).TextColor(t.TextMuted)
			}
		})
		a.networkHelp(c)
		if !adding && !waiting {
			if press(ui.PrimaryButton(c, a.tr("添加设备"))).Clicked() {
				a.engine.SetPairing(true)
				a.pairSearchStarted = time.Now()
				a.retryDiscovery()
				a.status = "正在添加设备"
			}
		} else if ui.Button(c, a.tr("取消添加")).Clicked() {
			a.engine.SetPairing(false)
			if !a.isPaired(a.targetPeerID) {
				a.stopDial()
			}
			a.status = "已取消添加设备"
		}
	})
	if waiting {
		a.pairConfirmation(c, pending)
		return
	}
	a.networkSetupHint(c)

	if len(a.devices) > 0 {
		settingsGroup(c, a.tr("已配对设备"), func() {
			link, up := a.engine.Link()
			for _, dev := range a.devices {
				online := up && link.ID == dev.ID
				ui.Column(c.Key("paired-" + dev.ID)).Gap(12).Children(func() {
					ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, platformIcon(dev.Peer.Platform)).FontSize(26).TextColor(t.TextMuted).
							Label(a.tr(platformLabel(dev.Peer.Platform)))
						ui.Row(c).Grow(1).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Text(c, a.displayName(dev.Peer.Name, dev.ID)).Bold().SingleLine().Shrink(1)
							a.unknownPlatformLabel(c, dev.Peer.Platform)
						})
						state, color, pending := "离线", t.TextMuted, false
						if online {
							state, color = "已连接 · "+link.Route.Label(), t.Success
						} else if a.targetPeerID == dev.ID && a.dialCancel != nil {
							state, pending = "正在重连", true
						}
						statusLabel(c, a.tr(state), color, pending)
						endpoints := dev.Peer.Endpoints(a.allowTailscale)
						if !online && ui.Button(c, a.tr("连接")).Disabled(len(endpoints) == 0).Clicked() {
							a.connectDevice(dev.ID, endpoints[0].Addr)
						}
						if ui.Button(c, a.tr("详情")).Clicked() {
							if a.deviceDetails == dev.ID {
								a.deviceDetails = ""
							} else {
								a.deviceDetails = dev.ID
							}
						}
					})
					if a.deviceDetails == dev.ID {
						ui.Column(c.Key("details")).Gap(10).Padding(12).Radius(8).Background(t.Background).
							Transition(ui.ElementTransition{
								Duration: 160 * time.Millisecond,
								Enter:    &ui.Motion{Collapse: true},
								Exit:     &ui.Motion{Collapse: true},
							}).Children(func() {
							a.tailscaleDeviceAddress(c, dev)
							ui.Column(c).Gap(4).Children(func() {
								ui.Text(c, a.tr("证书指纹")).FontSize(12).TextColor(t.TextMuted)
								ui.Text(c, identity.FormatFingerprint(dev.Peer.Fingerprint)).Selectable().FontSize(12).FontFeatures("tnum")
							})
							if a.confirmRemove == dev.ID {
								ui.Row(c).Gap(8).Children(func() {
									if ui.Button(c, a.tr("确认解除配对")).TextColor(t.Danger).Clicked() {
										a.forget(dev.ID)
									}
									if ui.Button(c, a.tr("取消")).Clicked() {
										a.confirmRemove = ""
									}
								})
							} else {
								// The details column stretches its children; the button
								// is an action, so it keeps the width of its label.
								ui.Row(c).Children(func() {
									if ui.Button(c, a.tr("解除配对")).TextColor(t.Danger).Clicked() {
										a.confirmRemove = dev.ID
									}
								})
							}
						})
					}
				})
			}
		})
	}

	if len(a.devices) == 0 || adding || a.discoveryMessage != "" {
		settingsGroup(c, a.tr("附近的设备"), func() {
			stopped := a.selection().Stopped()
			count := 0
			for _, dev := range a.discovered {
				if a.isPaired(dev.ID) {
					continue
				}
				if count == 0 && adding {
					ui.Text(c, a.tr("只需在一台电脑上选择对方，点击「配对」。")).TextColor(t.TextMuted)
				}
				count++
				ui.Row(c.Key("found-"+dev.ID)).Gap(12).Padding(4, 0).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, platformIcon(dev.Platform)).FontSize(24).TextColor(t.TextMuted).
						Label(a.tr(platformLabel(dev.Platform)))
					ui.Row(c).Grow(1).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, a.displayName(dev.Name, dev.ID)).Bold().SingleLine().Shrink(1)
						a.unknownPlatformLabel(c, dev.Platform)
					})
					connecting := a.dialCancel != nil && a.targetPeerID == dev.ID
					label := a.tr("配对")
					if connecting {
						label = a.tr("正在连接")
					}
					if ui.Button(c, label).Disabled(connecting).Clicked() {
						a.connectDevice(dev.ID, dev.Addr)
					}
				})
			}
			if count == 0 && stopped && a.discoveryMessage == "" {
				ui.Text(c, a.tr("发现已停止。勾选网段或通过地址连接。")).TextColor(t.TextMuted)
			}
			if count == 0 && !stopped {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					remaining := networkGuideSearchDelay - time.Since(a.pairSearchStarted)
					if remaining > 0 && a.discoveryMessage == "" {
						c.After(remaining)
						ui.Text(c, a.tr("正在搜索同一网络内的电脑…")).TextColor(t.TextMuted)
					} else if a.discoveryMessage == "" {
						ui.Text(c, a.tr("暂未发现其他电脑")).TextColor(t.TextMuted)
					}
					ui.Spacer(c)
					if ui.Button(c, a.tr("重新搜索")).Disabled(remaining > 0 && a.discoveryMessage == "").Clicked() {
						a.pairSearchStarted = time.Now()
						a.retryDiscovery()
					}
					if !a.showAddress && ui.Button(c, a.tr("手填地址")).Clicked() {
						a.showAddress = true
					}
				})
			}
			if a.discoveryMessage != "" {
				ui.Text(c, a.tr(a.discoveryMessage)).FontSize(12).TextColor(t.TextMuted)
			}
		})
	}
	addrs := lan.IPv4()
	settingCardDisclosure(c, a.tr("通过地址连接"), &a.showAddress, func() {
		ui.Column(c).Gap(12).AlignSelf(ui.Stretch).Children(func() {
			if (len(a.devices) == 0 || adding) && a.addressRoute == 0 {
				for _, addr := range addrs {
					if !addr.Virtual {
						kv(c, a.tr("本机地址"), net.JoinHostPort(addr.IP.String(), portOf(a.listen)))
					}
				}
			}
			placeholder := a.tr("192.168.1.20，端口可省略")
			if a.addressRoute == 1 {
				placeholder = a.tr("100.x.y.z，端口可省略")
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).AlignSelf(ui.Stretch).Children(func() {
				ui.Segmented(c, &a.addressRoute, a.tr("局域网"), "Tailscale").Label(a.tr("连接方式")).Shrink(0)
				submit := ui.TextInput(c.Key("peer"), &a.peer).Label(a.tr("对端地址")).
					Placeholder(placeholder).Grow(1).MinWidth(180).Submitted()
				if ui.Button(c, a.tr("连接地址")).Shrink(0).Clicked() || submit {
					a.connectAddress()
				}
			})
		})
	})
	settingCardDisclosure(c, a.tr("广播网段与配对管理"), &a.showNetwork, func() {
		ui.Column(c).Gap(14).Children(func() {
			a.broadcastSection(c, segmentRows(addrs))
			cardDivider(c)
			a.tailscaleSettings(c)
			if len(a.devices) > 0 {
				cardDivider(c)
				settingRow(c, a.tr("全部配对"), "", func() {
					label := a.tr("解除全部配对")
					if a.confirm {
						label = a.tr("确认解除全部配对")
					}
					if ui.Button(c, label).TextColor(t.Danger).Clicked() {
						if !a.confirm {
							a.confirm = true
						} else {
							a.clearPairs()
						}
					}
					if a.confirm && ui.Button(c, a.tr("取消")).Clicked() {
						a.confirm = false
					}
				})
			}
		})
	})
}

func (a *app) broadcastSection(c *ui.Context, rows []segmentRow) {
	t := c.Theme()
	sel := a.selection()
	var physical, virtual []segmentRow
	var keys []string
	for _, row := range rows {
		if row.virtual {
			virtual = append(virtual, row)
			continue
		}
		physical = append(physical, row)
		keys = append(keys, row.key)
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).AlignSelf(ui.Stretch).Children(func() {
		ui.Text(c, a.tr("发现网段")).FontSize(13).FontWeight(500).TextColor(t.TextMuted).Grow(1)
		if ui.Button(c, a.tr("全选")).Disabled(sel.All()).Clicked() {
			a.setDiscovery(discovery.SelectAll())
		}
		if ui.Button(c, a.tr("全不选")).Disabled(sel.Stopped()).Clicked() {
			a.setDiscovery(discovery.SelectNone(keys))
		}
	})
	sel = a.selection()
	if len(physical) == 0 {
		ui.Text(c, a.tr("没有可用的局域网网段。连接 Wi-Fi 或网线后会出现在这里。")).TextColor(t.TextMuted)
	}
	a.syncSegmentChecks(physical, sel)
	ui.Column(c).Gap(8).AlignSelf(ui.Stretch).Children(func() {
		for i := range a.segments {
			row := &a.segments[i]
			ui.Row(c.Key("seg-row-" + row.key)).Gap(12).AlignItems(ui.Center).AlignSelf(ui.Stretch).Children(func() {
				if ui.Checkbox(c.Key("seg-"+row.key), &row.checked, row.cidr).Changed() {
					a.setDiscovery(discovery.Toggle(sel, keys, row.key, row.checked))
					sel = a.selection()
				}
				ui.Spacer(c)
				ui.Text(c, row.meta).FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
			})
		}
	})
	if sel.HasNew(keys) {
		ui.Text(c, a.tr("有新网段未加入广播。")).FontSize(12).TextColor(t.TextMuted)
	} else if sel.Stopped() && len(physical) > 0 {
		ui.Text(c, a.tr("发现已停止。勾选网段或通过地址连接。")).FontSize(12).TextColor(t.TextMuted)
	}
	if len(virtual) > 0 {
		settingDisclosure(c, a.trf("已忽略的虚拟网卡 (%d)", "Ignored virtual adapters (%d)", len(virtual)), &a.showIgnoredSegments, func() {
			ui.Column(c).Gap(6).Padding(4, 0, 0, 0).AlignSelf(ui.Stretch).Children(func() {
				for _, row := range virtual {
					ui.Row(c.Key("vseg-" + row.key)).Gap(12).AlignItems(ui.Center).AlignSelf(ui.Stretch).Children(func() {
						ui.Text(c, row.cidr).FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
						if row.tailscale {
							ui.Text(c, a.tr("仅 Tailscale")).FontSize(12).TextColor(t.TextMuted).SingleLine()
						}
						ui.Spacer(c)
						ui.Text(c, row.meta).FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
					})
				}
			})
		})
	}
}

// unknownPlatformLabel names the system only when the icon cannot: a peer that
// has not reported its platform yet.
func (a *app) unknownPlatformLabel(c *ui.Context, platform string) {
	if platform != "" {
		return
	}
	ui.Text(c, a.tr(platformLabel(platform))).FontSize(12).TextColor(c.Theme().TextMuted).Shrink(0)
}

func (a *app) isPaired(id string) bool {
	for _, dev := range a.devices {
		if dev.ID == id {
			return true
		}
	}
	return false
}

func (a *app) connectDevice(id, addr string) {
	a.startConnection(a.endpointForAddress(addr), id, true)
}

func (a *app) applyDiscovery(snapshot discovery.Snapshot) {
	if a.standalone {
		return
	}
	if snapshot.Scope != nil && !snapshot.Scope.Equal(a.currentDiscoveryScope()) {
		return
	}
	a.discovered = snapshot.Devices
	a.discoveryMessage = snapshot.Message
	if a.dialTarget != nil {
		a.refreshConnectionCandidates()
		return
	}
	if a.engine.Connected() {
		return
	}
	start := func(id, addr string) bool {
		if !a.isPaired(id) || addr == "" {
			return false
		}
		a.startConnection(lan.Endpoint{Addr: addr, Route: lan.RouteLAN}, id, false)
		return true
	}
	for _, dev := range snapshot.Devices {
		if dev.ID == a.targetPeerID && start(dev.ID, dev.Addr) {
			return
		}
	}
	if a.dialPinned {
		return
	}
	for _, dev := range snapshot.Devices {
		if start(dev.ID, dev.Addr) {
			return
		}
	}
}

func (a *app) clearPairs() {
	a.confirm = false
	if err := a.engine.Revoke(""); err != nil {
		a.reportStatusError("解除全部配对失败，请重试")
		return
	}
	a.stopDial()
	a.devices = nil
	a.peer = ""
	a.targetPeerID = ""
	a.status = "已解除全部配对并断开连接"
}

func (a *app) pairConfirmation(c *ui.Context, pending clipsync.PendingPair) {
	t := c.Theme()
	ui.Column(c.Key("pair-confirmation")).Padding(24).Gap(14).Radius(12).
		Background(t.Surface).Border(1, t.Accent).Transition(ui.ElementTransition{
		Duration: 180 * time.Millisecond, Enter: &ui.Motion{Y: 6},
	}).Children(func() {
		ui.Text(c, a.tr("核对校验码")).FontSize(18).Bold()
		ui.Textf(c, "%s · %s", a.displayName(pending.Name, pending.PeerID), a.tr(platformLabel(pending.Platform))).TextColor(t.TextMuted)
		ui.Text(c, pending.Code).FontSize(40).Bold().FontFeatures("tnum").Selectable().Padding(6, 0)
		ui.Text(c, a.trf("剩余 %d 秒", "%ds remaining", max(0, int(time.Until(pending.Expires).Seconds())+1))).FontSize(12).TextColor(t.TextMuted)
		if pending.Confirmed {
			ui.Text(c, a.tr("请在另一台电脑上确认配对。"))
			return
		}
		ui.Text(c, a.tr("两台电脑上的六位码完全一致时，才在两端分别确认。"))
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if press(ui.PrimaryButton(c, a.tr("确认配对"))).Clicked() {
				a.engine.ConfirmPair(pending.Token, true)
			}
			if press(ui.Button(c, a.tr("拒绝配对"))).Clicked() {
				a.engine.ConfirmPair(pending.Token, false)
			}
		})
	})
}

func (a *app) canTryCopy() bool {
	return !a.standalone && !a.paused && !a.privacyMode && a.syncMode == 0
}

func (a *app) firstCopyCard(c *ui.Context, link clipsync.Link) {
	sample := a.tr("你好，Snapover！")
	ui.Column(c.Key("first-copy-"+link.SessionID)).Gap(12).Padding(16).Radius(12).
		Background(c.Theme().Surface).Border(1, c.Theme().Accent).Children(func() {
		ui.Text(c, sample).FontSize(18).Bold()
		ui.Row(c).Gap(8).Children(func() {
			if ui.PrimaryButton(c, a.tr("复制测试文本")).Clicked() {
				// A local write already goes through the clipboard watcher. Sending
				// separately would duplicate the copy and bypass normal filtering.
				item, err := clip.FromText(sample)
				if err == nil {
					err = a.board.Write(item)
				}
				if err != nil {
					a.notify(toastFailure, "复制失败，请重试")
					return
				}
				a.firstCopySession = ""
				switch link.Platform {
				case "macos":
					a.toast("已在本机复制，试试在另一台 Mac 上按 ⌘V")
				case "windows":
					a.toast("已在本机复制，试试在另一台电脑上按 Ctrl+V")
				default:
					a.toast("已在本机复制，试试在另一台电脑上粘贴")
				}
			}
			if ui.Button(c, a.tr("跳过")).Clicked() {
				a.firstCopySession = ""
			}
		})
	})
}
