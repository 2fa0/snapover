package main

import (
	"net"
	"runtime"
	"strings"
	"time"

	"github.com/2fa0/snapover/internal/clip"
	"github.com/2fa0/snapover/internal/discovery"
	"github.com/2fa0/snapover/internal/identity"
	"github.com/2fa0/snapover/internal/lan"
	"github.com/2fa0/snapover/internal/settings"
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
			if capsulePrimaryButton(c, tabPlusIcon, a.tr("添加设备"), false).Clicked() {
				a.engine.SetPairing(true)
				a.pairSearchStarted = time.Now()
				a.wakeDiscovery()
				a.retryDiscovery()
				a.status = "正在添加设备"
			}
		} else if capsulePillButton(c, a.tr("取消添加"), false, false).Clicked() {
			a.engine.SetPairing(false)
			a.wakeDiscovery()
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

	addrs := lan.IPv4()
	if len(a.devices) > 0 || a.lsEnabled || a.webAccessActive() {
		a.deviceTopologyCard(c, addrs)
	}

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
						if !online && capsulePillButton(c, a.tr("连接"), false, len(endpoints) == 0).Clicked() {
							a.connectDevice(dev.ID, endpoints[0].Addr)
						}
						if capsulePillButton(c, a.tr("详情"), false, false).Clicked() {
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
								fp := identity.FormatFingerprint(dev.Peer.Fingerprint)
								ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
									ui.Text(c, fp).Selectable().FontSize(12).FontFeatures("tnum").Grow(1).MinWidth(0)
									a.copyValueButton(c, "fp-"+dev.ID, fp, a.tr("复制"))
								})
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
					if capsulePillButton(c, a.tr("重新搜索"), false, remaining > 0 && a.discoveryMessage == "").Clicked() {
						a.pairSearchStarted = time.Now()
						a.retryDiscovery()
					}
					if !a.showAddress && capsulePillButton(c, a.tr("手填地址"), false, false).Clicked() {
						a.showAddress = true
					}
				})
			}
			if a.discoveryMessage != "" {
				ui.Text(c, a.tr(a.discoveryMessage)).FontSize(12).TextColor(t.TextMuted)
			}
		})
	}
	settingCardDisclosure(c, a.tr("通过地址连接"), &a.showAddress, func() {
		ui.Column(c).Gap(12).AlignSelf(ui.Stretch).Children(func() {
			if (len(a.devices) == 0 || adding) && a.addressRoute == 0 {
				for _, addr := range addrs {
					if !addr.Virtual {
						a.kvCopy(c, a.tr("本机地址"), net.JoinHostPort(addr.IP.String(), portOf(a.listen)))
					}
				}
			}
			placeholder := a.tr("192.168.1.20，端口可省略")
			if a.addressRoute == 1 {
				placeholder = a.tr("100.x.y.z，端口可省略")
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).AlignSelf(ui.Stretch).Children(func() {
				capsuleSegmented(c, &a.addressRoute, a.tr("连接方式"), a.tr("局域网"), "Tailscale")
				submit := ui.TextInput(c.Key("peer"), &a.peer).Label(a.tr("对端地址")).
					Placeholder(placeholder).Grow(1).MinWidth(180).Submitted()
				if capsulePillButton(c, a.tr("连接地址"), false, false).Clicked() || submit {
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
					if capsulePillButton(c, label, true, false).Clicked() {
						if !a.confirm {
							a.confirm = true
						} else {
							a.clearPairs()
						}
					}
					if a.confirm && capsulePillButton(c, a.tr("取消"), false, false).Clicked() {
						a.confirm = false
					}
				})
			}
		})
	})
}

func localPlatformKey() string {
	switch runtime.GOOS {
	case "darwin":
		return "macos"
	case "windows":
		return "windows"
	default:
		return ""
	}
}

// deviceTopologyCard summarizes the single active peer link at a glance: local
// computer on the left, live route pill in the middle, peer on the right.
func (a *app) deviceTopologyCard(c *ui.Context, addrs []lan.Addr) {
	t := c.Theme()
	link, up := a.engine.Link()
	connecting := !up && a.dialCancel != nil
	peerName := a.tr("未连接设备")
	peerPlatform := ""
	if up {
		peerName = a.displayName(link.Name, link.ID)
		peerPlatform = link.Platform
	} else if len(a.devices) > 0 {
		target := a.devices[0]
		for _, dev := range a.devices {
			if dev.ID == a.targetPeerID {
				target = dev
				break
			}
		}
		peerName = a.displayName(target.Peer.Name, target.ID)
		peerPlatform = target.Peer.Platform
	}
	dotColor := t.TextMuted
	routeText := a.tr("离线")
	if up {
		dotColor = t.Success
		routeText = a.tr(link.Route.Label())
	} else if connecting {
		dotColor = t.Accent
		routeText = a.tr("正在连接")
	}

	nodeBox := func(key string, icon *ui.SVG, name string, highlighted bool) {
		ui.Column(c.Key(key)).Width(124).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
			ring := ui.Column(c).Size(46, 46).Radius(23).
				AlignItems(ui.Center).Justify(ui.Center)
			iconColor := t.TextMuted
			if highlighted {
				ring.Background(t.Success.Alpha(0.10)).Border(1.5, t.Success.Alpha(0.65))
				iconColor = t.Success
			} else {
				ring.Background(t.Background).Border(1, t.Border)
			}
			ring.Children(func() {
				ui.Icon(c, icon).FontSize(22).TextColor(iconColor)
			})
			ui.Text(c, name).FontSize(12).FontWeight(500).TextColor(t.Text).
				TextAlign(ui.Center).SingleLine().MaxWidth(124).Tooltip(name)
		})
	}

	lineColor := t.Border
	if up {
		lineColor = t.Success.Alpha(0.50)
	} else if connecting {
		lineColor = t.Accent.Alpha(0.45)
	}

	ui.Column(c.Key("device-topology")).AlignSelf(ui.Stretch).Padding(20, 24).Gap(16).
		Radius(12).Border(1, t.Border).Background(t.Surface).Children(func() {
		if len(a.devices) > 0 {
			ui.Row(c).AlignSelf(ui.Stretch).Gap(12).AlignItems(ui.Center).Children(func() {
				nodeBox("topo-local", platformIcon(localPlatformKey()), a.name, false)
				ui.Row(c).Grow(1).MinWidth(80).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Grow(1).Height(1.5).Background(lineColor)
					ui.Row(c).Padding(4, 10).Gap(6).Radius(999).
						Background(t.Background).Border(1, lineColor).AlignItems(ui.Center).Shrink(0).Children(func() {
						sidebarStatusDot(c, dotColor, connecting)
						ui.Text(c, routeText).FontSize(11).FontWeight(500).TextColor(dotColor).SingleLine()
					})
					ui.Box(c).Grow(1).Height(1.5).Background(lineColor)
				})
				nodeBox("topo-peer", platformIcon(peerPlatform), peerName, up)
			})
		}
		if a.lsEnabled {
			if len(a.devices) > 0 {
				cardDivider(c)
			}
			a.localSendTopologyRow(c)
		}
		if a.webAccessActive() {
			if len(a.devices) > 0 || a.lsEnabled {
				cardDivider(c)
			}
			a.webAccessTopologyRow(c, addrs)
		}
	})
}

func (a *app) webAccessTopologyRow(c *ui.Context, addrs []lan.Addr) {
	t := c.Theme()
	phones := a.webAccess.Phones()
	hasPhones := len(phones) > 0
	address := a.webAccess.AddressFor(addrs)
	noAddress := address == ""
	dotColor := t.TextMuted
	lineColor := t.Border
	if hasPhones {
		dotColor = t.Accent
		lineColor = t.Accent.Alpha(0.45)
	}
	ui.Row(c.Key("topo-webaccess")).AlignSelf(ui.Stretch).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Width(124).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Row(c).Padding(4, 10).Gap(6).Radius(999).
				Background(t.Background).Border(1, lineColor).AlignItems(ui.Center).Children(func() {
				sidebarStatusDot(c, dotColor, false)
				ui.Text(c, a.tr("手机访问")).FontSize(11).FontWeight(500).TextColor(dotColor).SingleLine()
			})
		})
		ui.Box(c).Width(24).Height(1.5).Background(lineColor).Shrink(0)
		if !hasPhones {
			ui.Row(c).Grow(1).MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
				if noAddress {
					ui.Text(c, a.tr("没有可用的局域网 IPv4 地址")).FontSize(12).TextColor(t.TextMuted).Grow(1).MinWidth(0).SingleLine()
				} else {
					ui.Text(c, address).Selectable().FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum").Grow(1).MinWidth(0).SingleLine()
				}
				if capsulePillButton(c, a.tr("二维码"), false, noAddress).Label(a.tr("显示手机扫码的二维码")).Clicked() {
					a.openWebAccessQR()
				}
			})
			return
		}
		ui.Row(c).Grow(1).MinWidth(0).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Grow(1).MinWidth(0).Gap(12).Wrap().AlignItems(ui.Start).Children(func() {
				for _, phone := range phones {
					p := phone
					tip := p.Address
					if p.Pending != "" {
						if p.PendingCount > 1 {
							tip += " · " + a.trf("%s 等 %d 个文件", "%s (%d files)", p.Pending, p.PendingCount)
						} else {
							tip += " · " + p.Pending
						}
					}
					node := ui.ButtonBase(c.Key("topo-web-"+p.ID)).Width(104).
						Padding(8, 6).Radius(12).Cursor(ui.CursorPointer).Transition(navMotion).
						Shrink(0).Label(p.Address).Tooltip(tip).Disabled(a.fileBusy || a.fileChoosing)
					if node.Hovered() {
						node.Background(t.SurfaceHover)
					}
					node.Children(func() {
						ui.Column(c).AlignItems(ui.Center).Gap(6).Children(func() {
							ui.Column(c).Size(46, 46).Radius(23).
								AlignItems(ui.Center).Justify(ui.Center).
								Background(t.Accent.Alpha(0.08)).Border(1.5, t.Accent.Alpha(0.55)).
								Children(func() {
									ui.Icon(c, tabPhoneIcon).FontSize(22).TextColor(t.Accent)
								})
							ip, number, _ := strings.Cut(p.Address, " · ")
							ui.Text(c, number).FontSize(12).FontWeight(500).TextColor(t.Text)
							ui.Text(c, ip).FontSize(11).TextColor(t.TextMuted).
								FontFeatures("tnum").TextAlign(ui.Center).SingleLine().MaxWidth(92)
						})
					})
					if node.Clicked() {
						if a.lsHistoryEntry != nil {
							a.clearFileSelection()
						}
						a.selectWebTarget(p.ID)
						a.setPage(pageFiles)
					}
				}
			})
			if capsulePillButton(c, a.tr("二维码"), false, noAddress).Label(a.tr("显示手机扫码的二维码")).Clicked() {
				a.openWebAccessQR()
			}
		})
	})
}

func (a *app) localSendTopologyRow(c *ui.Context) {
	t := c.Theme()
	hasPeers := len(a.lsPeers) > 0
	dotColor := t.TextMuted
	lineColor := t.Border
	if hasPeers {
		dotColor = t.Accent
		lineColor = t.Accent.Alpha(0.45)
	}
	ui.Row(c.Key("topo-localsend")).AlignSelf(ui.Stretch).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Width(124).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Row(c).Padding(4, 10).Gap(6).Radius(999).
				Background(t.Background).Border(1, lineColor).AlignItems(ui.Center).Children(func() {
				sidebarStatusDot(c, dotColor, false)
				ui.Text(c, "LocalSend").FontSize(11).FontWeight(500).TextColor(dotColor).SingleLine()
			})
		})
		ui.Box(c).Width(24).Height(1.5).Background(lineColor).Shrink(0)
		if !hasPeers {
			ui.Row(c).Grow(1).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.tr("未发现附近 LocalSend 设备，请确认在同一局域网且对方版本为 1.9+")).FontSize(12).TextColor(t.TextMuted).Grow(1).MinWidth(0)
				if capsulePillButton(c, a.tr("刷新"), false, false).Label(a.tr("刷新附近 LocalSend 设备")).Clicked() && a.lsService != nil {
					a.lsService.Refresh()
				}
			})
			return
		}
		ui.Row(c).Grow(1).MinWidth(0).Gap(12).Wrap().AlignItems(ui.Start).Children(func() {
			for _, peer := range a.lsPeers {
				p := peer
				name := p.DisplayName()
				tip := name
				if p.IP != "" {
					tip = name + " · " + p.IP
				}
				node := ui.ButtonBase(c.Key("topo-ls-"+p.Info.Fingerprint)).Width(96).
					Padding(8, 6).Radius(12).Cursor(ui.CursorPointer).Transition(navMotion).
					Shrink(0).Label(name).Tooltip(tip)
				if node.Hovered() {
					node.Background(t.SurfaceHover)
				}
				node.Children(func() {
					ui.Column(c).AlignItems(ui.Center).Gap(6).Children(func() {
						ui.Column(c).Size(46, 46).Radius(23).
							AlignItems(ui.Center).Justify(ui.Center).
							Background(t.Accent.Alpha(0.08)).Border(1.5, t.Accent.Alpha(0.55)).
							Children(func() {
								ui.Icon(c, localSendPeerIcon(p)).FontSize(22).TextColor(t.Accent)
							})
						ui.Text(c, name).FontSize(12).FontWeight(500).TextColor(t.Text).
							TextAlign(ui.Center).SingleLine().MaxWidth(84)
					})
				})
				if node.Clicked() {
					a.selectLocalSendTarget(p.Info.Fingerprint)
					a.lsHistoryEntry = nil
					a.setPage(pageFiles)
					if a.lsService != nil {
						a.lsService.Refresh()
					}
				}
			}
		})
	})
}

func (a *app) broadcastSection(c *ui.Context, rows []segmentRow) {
	t := c.Theme()
	vis := settings.DiscoveryVisibilityAll
	hideName := false
	if a.cfg != nil {
		vis = a.cfg.Values.DiscoveryVisibility
		hideName = a.cfg.Values.HideBroadcastName
	}
	visIndex := 0
	switch vis {
	case settings.DiscoveryVisibilityPaired:
		visIndex = 1
	case settings.DiscoveryVisibilityOff:
		visIndex = 2
	}
	settingRow(c, a.tr("发现可见性"), "", func() {
		seg := capsuleSegmented(c, &visIndex, a.tr("发现可见性"), a.tr("所有人"), a.tr("仅已配对"), a.tr("关闭")).
			Tooltip(a.tr("所有人：局域网互相发现；仅已配对：只在添加设备时广播；关闭：停止广播与搜索，仍可手填地址"))
		if seg.Changed() {
			next := settings.DiscoveryVisibilityAll
			switch visIndex {
			case 1:
				next = settings.DiscoveryVisibilityPaired
			case 2:
				next = settings.DiscoveryVisibilityOff
			}
			a.setDiscoveryVisibility(next)
			vis = next
		}
	})
	if vis == settings.DiscoveryVisibilityAll {
		checked := hideName
		if ui.Checkbox(c.Key("hide-broadcast-name"), &checked, a.tr("隐藏广播设备名")).
			Tooltip(a.tr("仅隐藏 mDNS 广播中的名称，设备 ID 与平台仍会广播")).Changed() {
			a.setHideBroadcastName(checked)
		}
	} else if vis == settings.DiscoveryVisibilityOff {
		return
	}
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
		if capsulePillButton(c, a.tr("全选"), false, sel.All()).Clicked() {
			a.setDiscovery(discovery.SelectAll())
		}
		if capsulePillButton(c, a.tr("全不选"), false, sel.Stopped()).Clicked() {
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

func (a *app) pairedDiscovered(devices []discovery.Device) []discovery.Device {
	filtered := make([]discovery.Device, 0, len(devices))
	for _, dev := range devices {
		if a.isPaired(dev.ID) {
			filtered = append(filtered, dev)
		}
	}
	return filtered
}

func (a *app) applyDiscovery(snapshot discovery.Snapshot) {
	if a.standalone {
		return
	}
	if snapshot.Scope != nil && !snapshot.Scope.Equal(a.currentDiscoveryScope()) {
		return
	}
	pol := a.currentDiscoveryPolicy()
	if pol.Off {
		a.discovered = nil
		a.discoveryMessage = "已停止广播和搜索，仍可手填地址"
		return
	}
	devices := snapshot.Devices
	if pol.PairedOnly && !pol.Pairing {
		devices = a.pairedDiscovered(devices)
	}
	a.discovered = devices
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
	if a.currentDiscoveryPolicy().PairedOnly {
		a.discovered = nil
		a.wakeDiscovery()
	}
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
			if capsulePrimaryButton(c, nil, a.tr("确认配对"), false).Clicked() {
				a.engine.ConfirmPair(pending.Token, true)
			}
			if capsulePillButton(c, a.tr("拒绝配对"), false, false).Clicked() {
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
			if capsulePrimaryButton(c, tabCopyIcon, a.tr("复制测试文本"), false).Clicked() {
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
