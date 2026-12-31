package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/2fa0/snapover/internal/filetransfer"
	"github.com/2fa0/snapover/internal/localsend"
	"github.com/2fa0/snapover/internal/settings"
	clipsync "github.com/2fa0/snapover/internal/sync"
	"github.com/2fa0/snapover/internal/webclip"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *app) openFiles() {
	if a.standalone {
		a.reveal(pageHistory)
		return
	}
	if a.lsEnabled && a.lsService != nil {
		a.lsService.Refresh()
	}
	a.reveal(pageFiles)
}

func (a *app) filesPageVisible() bool {
	return a.page == pageFiles && a.win != nil && a.win.IsVisible() && !a.win.IsMinimized()
}

func (a *app) clearFileSelection() {
	a.fileScanSeq++
	a.fileChoosing, a.fileScanning = false, false
	a.filePaths, a.fileItems, a.fileIsDir = nil, nil, nil
	a.fileSize, a.fileDone = 0, 0
	a.fileHasFolders, a.fileDirCount = false, 0
	a.fileSpeed.Reset()
	a.fileProgressActive = false
	a.lsHistoryEntry = nil
	a.fileSent, a.fileRecipient = false, ""
	a.fileMessage, a.fileCommandHint = "", ""
	a.clearLocalSendPIN()
}

func (a *app) filesView(c *ui.Context) {
	a.windowShortcuts(c)
	ui.Column(c).Fill().Background(c.Theme().Background).Children(func() {
		pageScroll(c.Key("files-scroll"), func() { a.filesPage(c) })
	})
}

func (a *app) filesPage(c *ui.Context) {
	link, online := a.engine.Link()
	var lsPeer *localsend.Peer
	if a.lsEnabled {
		lsPeer = a.findLocalSendPeer(a.lsTargetFP)
		if a.lsTargetFP == "" && a.webTargetID == "" && !online && len(a.lsPeers) == 1 {
			a.selectLocalSendTarget(a.lsPeers[0].Info.Fingerprint)
			lsPeer = &a.lsPeers[0]
		}
	}
	var webPhones []webclip.Phone
	var webPhone *webclip.Phone
	if a.lsHistoryEntry == nil {
		webPhones = a.webPhones()
		webPhone = findWebPhone(webPhones, a.webTargetID)
		if a.webTargetID == "" && a.lsTargetFP == "" && !online && lsPeer == nil && len(webPhones) == 1 {
			a.selectWebTarget(webPhones[0].ID)
			webPhone = &webPhones[0]
		}
	}
	pairedTarget := online && a.lsTargetFP == "" && a.webTargetID == "" && a.lsHistoryEntry == nil
	contentSelected := a.fileSelected() || a.lsHistoryEntry != nil

	a.filesTargetCard(c, link, online, lsPeer, webPhones, webPhone, pairedTarget)
	a.filesContentCard(c, link, online, lsPeer, webPhone, pairedTarget, contentSelected)
	a.transferLogCard(c)
}

func (a *app) filesTargetCard(c *ui.Context, link clipsync.Link, online bool, lsPeer *localsend.Peer, webPhones []webclip.Phone, webPhone *webclip.Phone, pairedTarget bool) {
	t := c.Theme()
	ui.Column(c.Key("files-target-card")).AlignSelf(ui.Stretch).Radius(12).Border(1, t.Border).Background(t.Surface).Children(func() {
		ui.Row(c).Padding(12, 16).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.tr("发送到")).FontSize(16).FontWeight(600)
			ui.Spacer(c)
			if a.lsEnabled && !a.fileBusy {
				if capsulePillButton(c, a.tr("刷新"), false, false).Label(a.tr("刷新附近 LocalSend 设备")).Clicked() {
					if a.lsService != nil {
						a.lsService.Refresh()
					}
				}
			}
			if !online && !a.fileBusy && !a.fileSent && lsPeer == nil && webPhone == nil && a.lsHistoryEntry == nil {
				if capsulePillButton(c, a.tr("连接设备"), false, false).Clicked() {
					a.show(pageDevices)
				}
			}
		})
		cardDivider(c)
		ui.Column(c).Padding(16).Gap(12).AlignSelf(ui.Stretch).Children(func() {
			switch {
			case a.fileRecipient != "" && (a.fileBusy || a.fileSent):
				ringColor := t.Accent
				if a.fileSent {
					ringColor = t.Success
				}
				ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Size(44, 44).Radius(22).
						Background(ringColor.Alpha(0.14)).Border(2, ringColor).
						AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
						ui.Icon(c, deviceIcon).FontSize(20).TextColor(ringColor)
					})
					ui.Text(c, a.trf("发送到 %s", "Sending to %s", a.fileRecipient)).FontSize(14).FontWeight(600).MaxLines(2).Grow(1).MinWidth(0)
					if a.fileSent {
						statusLabel(c, a.tr("已发送"), t.Success, false)
					}
				})
			case a.lsEnabled || len(webPhones) > 0 || (online && a.lsHistoryEntry == nil && (a.lsTargetFP != "" || a.webTargetID != "")):
				a.filesTargetPicker(c, link, online, lsPeer, webPhones, webPhone)
			case pairedTarget:
				ui.Row(c).Gap(12).Wrap().AlignItems(ui.Start).Children(func() {
					airDropTargetTile(c, "target-paired", platformIcon(link.Platform), a.displayName(link.Name, link.ID), a.tr(link.Route.Label()), t.Success, true)
				})
			default:
				airDropEmptyTargets(c, a.tr("未连接设备"))
			}
			if lsPeer != nil && a.lsSendPINFor == lsPeer.Info.Fingerprint && !a.fileBusy {
				cardDivider(c)
				settingRow(c, a.tr("对方 PIN 码"), "", func() {
					ui.TextInput(c.Key("ls-send-pin"), &a.lsSendPIN).
						Label(a.tr("对方 PIN 码")).Password().
						Placeholder(a.tr("输入对方 PIN")).Width(140)
				})
			}
		})
	})
}

func targetGroupHeader(c *ui.Context, dotColor ui.Color, title string) {
	t := c.Theme()
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		sidebarStatusDot(c, dotColor, false)
		ui.Text(c, title).FontSize(12).FontWeight(500).TextColor(t.TextMuted).SingleLine()
	})
}

func airDropTargetTile(c *ui.Context, key string, icon *ui.SVG, name, badge string, accent ui.Color, selected bool) bool {
	t := c.Theme()
	tile := ui.ButtonBase(c.Key(key)).Label(name).Tooltip(name).
		Width(108).Padding(12, 8).Radius(12).Cursor(ui.CursorPointer).Transition(navMotion)
	switch {
	case selected:
		tile.Background(accent.Alpha(0.08))
	case tile.Hovered():
		tile.Background(t.SurfaceHover)
	}
	tile.Children(func() {
		ui.Column(c).AlignSelf(ui.Stretch).AlignItems(ui.Center).Gap(6).Children(func() {
			avatar := ui.Column(c).Size(52, 52).Radius(26).
				AlignItems(ui.Center).Justify(ui.Center).Transition(navMotion)
			iconColor := t.TextMuted
			if selected {
				avatar.Background(accent.Alpha(0.14)).Border(2, accent)
				iconColor = accent
			} else {
				avatar.Background(t.Background).Border(1, t.Border)
			}
			avatar.Children(func() {
				ui.Icon(c, icon).FontSize(24).TextColor(iconColor)
			})
			weight := 500
			if selected {
				weight = 600
			}
			ui.Text(c, name).FontSize(13).FontWeight(weight).TextAlign(ui.Center).MaxLines(2)
			if badge != "" {
				badgeColor := t.TextMuted
				if selected {
					badgeColor = accent
				}
				ui.Text(c, badge).FontSize(11).TextColor(badgeColor).TextAlign(ui.Center).SingleLine()
			}
		})
	})
	return tile.Clicked()
}

func airDropEmptyTargets(c *ui.Context, text string) {
	t := c.Theme()
	ui.Column(c).AlignSelf(ui.Stretch).Padding(12, 8).Gap(10).AlignItems(ui.Center).Children(func() {
		ring := ui.Column(c).Size(52, 52).Radius(26).AlignItems(ui.Center).Justify(ui.Center)
		ring.Draw(func(p *ui.Painter, r ui.Rect) {
			box := ui.Rect{X: r.X + 0.5, Y: r.Y + 0.5, W: r.W - 1, H: r.H - 1}
			p.StrokeDashed(box, t.Border, 26, 1)
		})
		ring.Children(func() {
			ui.Icon(c, deviceIcon).FontSize(22).TextColor(t.TextMuted)
		})
		ui.Text(c, text).FontSize(13).TextColor(t.TextMuted).TextAlign(ui.Center).MaxLines(2)
	})
}

func (a *app) filesContentCard(c *ui.Context, link clipsync.Link, online bool, lsPeer *localsend.Peer, webPhone *webclip.Phone, pairedTarget, contentSelected bool) {
	t := c.Theme()
	message := a.fileMessage
	folderUnsupported := pairedTarget && a.fileHasFolders && !link.FolderTransfer
	targetNoFolder := (lsPeer != nil || webPhone != nil) && a.fileHasFolders
	switch {
	case a.fileCommandHint != "":
		message = a.fileCommandHint
	case pairedTarget && !a.fileBusy && !a.fileSent && !link.FileTransfer:
		message = "对方暂不支持接收文件，请更新对方的 Snapover"
	case folderUnsupported && !a.fileBusy && !a.fileSent:
		message = "对方暂不支持主动接收文件夹，请更新对方的 Snapover，或移除文件夹后发送"
		if link.FileClipboard && a.fileSize <= a.engine.FileLimit() {
			message += "（支持文件剪贴板，可手动复制粘贴）"
		}
	case targetNoFolder && !a.fileBusy && !a.fileSent:
		message = "此目标暂不支持发送文件夹"
	case a.lsEnabled && a.lsTargetFP != "" && lsPeer == nil && !a.fileBusy && !a.fileSent:
		message = "发送目标已离线，请重新选择"
	case a.webTargetID != "" && webPhone == nil && !a.fileBusy && !a.fileSent:
		message = "发送目标已离线，请重新选择"
	}

	zone := ui.Column(c.Key("file-drop")).AlignSelf(ui.Stretch).Radius(12)
	over := float32(0)
	if !a.fileBusy && !a.fileChoosing && zone.FileDragOver() {
		over = 1
	}
	over = zone.AnimateTo("over", over, ui.Snappy)
	zone.Background(t.Surface.Mix(t.Accent.Alpha(0.08), over))
	line := t.Border.Mix(t.Accent, over)
	width := 1 + over
	empty := !contentSelected
	zone.Draw(func(p *ui.Painter, r ui.Rect) {
		box := ui.Rect{X: r.X + width/2, Y: r.Y + width/2, W: r.W - width, H: r.H - width}
		if empty {
			p.StrokeDashed(box, line, 12, width)
			return
		}
		p.Stroke(box, line, 12, width)
	})
	if paths := zone.DroppedFiles(); len(paths) > 0 && !a.fileBusy && !a.fileChoosing {
		a.handleDroppedPaths(paths, false)
	}
	zone.Children(func() {
		if !contentSelected {
			ui.Column(c).AlignSelf(ui.Stretch).Padding(36, 24).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, sendFileIcon).FontSize(32).TextColor(t.TextMuted.Mix(t.Accent, over))
				ui.Text(c, a.tr("把文件或文件夹拖到这里")).FontSize(15).FontWeight(500).TextAlign(ui.Center)
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					if capsulePillButton(c, a.tr("选择文件…"), false, a.fileBusy || a.fileChoosing).Label(a.tr("选择要发送的文件，可多选")).Clicked() {
						a.chooseFile()
					}
					if capsulePillButton(c, a.tr("选择文件夹…"), false, a.fileBusy || a.fileChoosing).Label(a.tr("选择要发送的文件夹，可多选")).Clicked() {
						a.chooseFolder()
					}
				})
			})
			return
		}

		// Selected file or history item summary.
		ui.Row(c).Padding(16).Gap(12).AlignItems(ui.Center).AlignSelf(ui.Stretch).Children(func() {
			icon := fileIcon
			if a.lsHistoryEntry != nil {
				icon = historyKindIcon(*a.lsHistoryEntry)
			} else if a.fileHasFolders && a.fileDirCount == len(a.filePaths) {
				icon = folderIcon
			}
			ui.Column(c).Size(40, 40).Radius(8).Background(t.Background).
				AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
				ui.Icon(c, icon).FontSize(20).TextColor(t.TextMuted)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				if a.lsHistoryEntry != nil {
					ui.Text(c, a.entryTitle(*a.lsHistoryEntry)).FontSize(14).Bold().MaxLines(2)
				} else {
					ui.Text(c, a.fileTitle()).FontSize(14).Bold().MaxLines(2).Tooltip(strings.Join(a.filePaths, "\n"))
				}
				ui.Text(c, formatBytes(a.fileSize)).FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum")
			})
			if !a.fileBusy {
				ui.Row(c).Gap(8).Shrink(0).Children(func() {
					if a.fileHasFolders && a.fileDirCount < len(a.filePaths) {
						if capsulePillButton(c, a.tr("移除文件夹"), false, a.fileChoosing).Clicked() {
							a.removeFoldersFromSelection()
						}
					}
					if capsulePillButton(c, a.tr("更换…"), false, a.fileChoosing).Clicked() {
						if a.fileHasFolders && a.fileDirCount == len(a.filePaths) {
							a.chooseFolder()
						} else {
							a.chooseFile()
						}
					}
					if capsulePillButton(c, a.tr("清空"), false, a.fileChoosing).Clicked() {
						a.clearFileSelection()
					}
				})
			}
		})

		if len(a.filePaths) > 1 && !a.fileBusy {
			cardDivider(c)
			ui.Column(c).Padding(10, 16).Gap(6).AlignSelf(ui.Stretch).Children(func() {
				limit := min(5, len(a.filePaths))
				for idx, path := range a.filePaths[:limit] {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						rowIcon := fileIcon
						if idx < len(a.fileIsDir) && a.fileIsDir[idx] {
							rowIcon = folderIcon
						}
						ui.Icon(c, rowIcon).FontSize(14).TextColor(t.TextMuted).Shrink(0)
						ui.Text(c, filepath.Base(path)).FontSize(12).TextColor(t.TextMuted).SingleLine().Grow(1).MinWidth(0)
					})
				}
				if len(a.filePaths) > limit {
					rem := len(a.filePaths) - limit
					label := a.trf("其余 %d 个文件", "%d more files", rem)
					if a.fileHasFolders {
						label = a.trf("其余 %d 项", "%d more items", rem)
					}
					ui.Text(c, label).FontSize(12).TextColor(t.TextMuted)
				}
			})
		}

		if a.fileBusy {
			cardDivider(c)
			ui.Column(c).Padding(14, 16).Gap(10).AlignSelf(ui.Stretch).Children(func() {
				if !a.fileWaiting {
					value := float64(0)
					if a.fileSize > 0 {
						value = float64(a.fileDone) / float64(a.fileSize)
					}
					progressBar(c, value, toneRunning, a.tr("文件发送进度"))
				}
				busyMessage := ""
				if a.fileProgressActive {
					now := time.Now()
					busyMessage = a.trf("正在发送 %d/%d：%s · %s / %s%s", "Sending %d/%d: %s · %s / %s%s",
						a.fileProgressIdx, a.fileProgressTotal, a.fileProgressName,
						formatBytes(a.fileDone), formatBytes(a.fileSize),
						a.fileSpeed.Suffix(now, a.fileDone, a.fileSize, a.isEN()))
					if d, ok := a.fileSpeed.StallIn(now); ok {
						c.After(d)
					}
				} else if message != "" {
					busyMessage = a.tr(message)
				}
				if busyMessage != "" {
					ui.Text(c, busyMessage).FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum").MaxLines(3)
				}
				ui.Row(c).Gap(10).AlignItems(ui.Center).AlignSelf(ui.Stretch).Children(func() {
					ui.Text(c, a.tr("关闭窗口后仍会继续传输")).FontSize(12).TextColor(t.TextMuted).Grow(1).MinWidth(0)
					if a.fileControl != nil {
						label := "暂停"
						if a.fileControl.Paused() {
							label = "继续发送"
						}
						if ui.Button(c, a.tr(label)).Clicked() {
							a.fileControl.Pause(!a.fileControl.Paused())
							a.fileSpeed.Reset()
							a.fileProgressActive = false
							if a.fileControl.Paused() {
								a.fileMessage = "已暂停，点击继续发送可从当前位置恢复"
							} else {
								a.fileMessage = "正在恢复发送…"
							}
						}
					}
					if a.fileCancel != nil && ui.Button(c, a.tr("取消传输")).Clicked() {
						a.fileCancel()
					}
				})
			})
			return
		}

		canSendWeb := webPhone != nil && a.fileSelected() && a.lsHistoryEntry == nil
		canSendLS := lsPeer != nil && lsPeer.Info.Fingerprint == a.lsTargetFP
		canSendPaired := pairedTarget && a.fileSelected() && a.lsTargetFP == "" && a.webTargetID == ""
		canPickup := a.fileSelected() && !a.fileHasFolders && !a.standalone && !a.privacyMode && a.webAccess != nil && a.root != nil
		if message != "" || a.fileSent || canPickup || canSendWeb || canSendLS || canSendPaired {
			cardDivider(c)
			ui.Row(c).Padding(12, 16).Gap(12).AlignItems(ui.Center).AlignSelf(ui.Stretch).Children(func() {
				if message != "" {
					color := t.TextMuted
					if a.fileSent {
						color = t.Success
					}
					ui.Text(c, a.tr(message)).FontSize(13).TextColor(color).MaxLines(3).Grow(1).MinWidth(0)
				} else {
					ui.Spacer(c)
				}
				if a.fileSent {
					if capsulePrimaryButton(c, nil, a.tr("完成"), false).Clicked() {
						a.clearFileSelection()
					}
				} else {
					if canPickup {
						if capsulePillButton(c, a.trf("扫码获取", "Scan QR"), false, a.fileChoosing).Clicked() {
							a.openFilePickup(a.filePaths)
						}
					}
					switch {
					case canSendWeb:
						if capsulePrimaryButton(c, sendFileIcon, a.tr("发送"), a.fileHasFolders || a.fileChoosing).Clicked() {
							a.sendSelectedToWebPhone(*webPhone)
						}
					case canSendLS:
						if capsulePrimaryButton(c, sendFileIcon, a.tr("发送"), a.fileHasFolders || a.fileChoosing).Clicked() {
							a.sendSelectedToLocalSend(*lsPeer)
						}
					case canSendPaired:
						disabled := !link.FileTransfer || (a.fileHasFolders && !link.FolderTransfer) || a.fileChoosing
						if capsulePrimaryButton(c, sendFileIcon, a.tr("发送"), disabled).Clicked() {
							a.sendSelectedFile(false, link)
						}
					}
				}
			})
		}
	})

	if !contentSelected && message != "" {
		ui.Text(c, a.tr(message)).FontSize(13).TextColor(t.TextMuted).MaxLines(4)
	}
}

func (a *app) updateFiles(fn func()) {
	a.update(fn)
}

func (a *app) fileSelected() bool {
	return len(a.filePaths) > 0
}

// fileTitle keeps a batch summary readable in the narrow drop zone.
func (a *app) fileTitle() string {
	if len(a.filePaths) == 1 {
		return filepath.Base(a.filePaths[0])
	}
	shown := min(3, len(a.filePaths))
	names := make([]string, 0, shown)
	for _, path := range a.filePaths[:shown] {
		names = append(names, filepath.Base(path))
	}
	separator := "、"
	if a.isEN() {
		separator = ", "
	}
	var title string
	switch {
	case a.fileHasFolders && a.fileDirCount == len(a.filePaths):
		title = a.trf("%d 个文件夹：%s", "%d folders: %s", len(a.filePaths), strings.Join(names, separator))
	case a.fileHasFolders:
		title = a.trf("%d 项：%s", "%d items: %s", len(a.filePaths), strings.Join(names, separator))
	default:
		title = a.trf("%d 个文件：%s", "%d files: %s", len(a.filePaths), strings.Join(names, separator))
	}
	if len(a.filePaths) > shown {
		if a.isEN() {
			title += ", etc."
		} else {
			title += " 等"
		}
	}
	return title
}

func (a *app) handleDroppedPaths(paths []string, switchToFiles bool) {
	if a.standalone || a.fileBusy || a.fileChoosing || len(paths) == 0 {
		return
	}
	if switchToFiles {
		a.confirm = false
		a.setPage(pageFiles)
	}
	a.selectFileAsync(paths, nil)
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *app) selectFile(paths []string) {
	a.fileScanSeq++
	a.fileChoosing, a.fileScanning = false, false
	a.lsHistoryEntry = nil
	a.clearLocalSendPIN()
	a.fileCommandHint = ""
	a.fileSent, a.fileRecipient = false, ""
	a.fileSpeed.Reset()
	a.fileProgressActive = false
	if len(paths) == 0 {
		a.filePaths, a.fileItems, a.fileIsDir = nil, nil, nil
		a.fileSize = 0
		a.fileHasFolders, a.fileDirCount = false, 0
		a.fileMessage = "请选择要发送的文件"
		return
	}
	items, total, hasFolders, err := filetransfer.InspectPaths(paths)
	if err != nil {
		a.filePaths, a.fileItems, a.fileIsDir = nil, nil, nil
		a.fileSize = 0
		a.fileHasFolders, a.fileDirCount = false, 0
		a.fileMessage = err.Error()
		return
	}
	a.applyInspectedSelection(paths, items, total, hasFolders)
}

func (a *app) selectFileAsync(paths []string, finished func()) {
	if len(paths) == 0 {
		a.selectFile(nil)
		if finished != nil {
			finished()
		}
		return
	}
	copied := append([]string(nil), paths...)
	a.fileScanSeq++
	seq := a.fileScanSeq
	a.fileChoosing, a.fileScanning = true, true
	a.fileCommandHint = ""
	a.fileMessage = "正在检查文件…"
	go func() {
		items, total, hasFolders, err := filetransfer.InspectPaths(copied)
		a.updateFiles(func() {
			if seq != a.fileScanSeq || a.standalone {
				return
			}
			if finished != nil {
				defer finished()
			}
			a.fileChoosing, a.fileScanning = false, false
			a.lsHistoryEntry = nil
			a.clearLocalSendPIN()
			a.fileCommandHint = ""
			a.fileSent, a.fileRecipient = false, ""
			a.fileSpeed.Reset()
			a.fileProgressActive = false
			if err != nil {
				a.filePaths, a.fileItems, a.fileIsDir = nil, nil, nil
				a.fileSize = 0
				a.fileHasFolders, a.fileDirCount = false, 0
				a.fileMessage = err.Error()
				return
			}
			a.applyInspectedSelection(copied, items, total, hasFolders)
		})
	}()
}

func (a *app) applyInspectedSelection(paths []string, items []filetransfer.PathSummary, total int64, hasFolders bool) {
	isDir := make([]bool, len(items))
	dirCount := 0
	for i, item := range items {
		isDir[i] = item.IsDir
		if item.IsDir {
			dirCount++
		}
	}
	a.filePaths = append([]string(nil), paths...)
	a.fileItems = items
	a.fileIsDir = isDir
	a.fileSize = total
	a.fileHasFolders, a.fileDirCount = hasFolders, dirCount
	a.fileDone, a.fileMessage = 0, ""
}

func (a *app) removeFoldersFromSelection() {
	a.fileScanSeq++
	a.fileChoosing, a.fileScanning = false, false
	var paths []string
	var items []filetransfer.PathSummary
	var isDir []bool
	var total int64
	for i, p := range a.filePaths {
		dir := false
		if i < len(a.fileIsDir) {
			dir = a.fileIsDir[i]
		} else if info, err := os.Lstat(p); err == nil && info.IsDir() {
			dir = true
		}
		if dir {
			continue
		}
		paths = append(paths, p)
		isDir = append(isDir, false)
		if i < len(a.fileItems) {
			items = append(items, a.fileItems[i])
			total += a.fileItems[i].Size
		}
	}
	if len(paths) == 0 {
		a.clearFileSelection()
		return
	}
	if len(items) == len(paths) {
		a.lsHistoryEntry = nil
		a.clearLocalSendPIN()
		a.fileCommandHint = ""
		a.fileSent, a.fileRecipient = false, ""
		a.fileSpeed.Reset()
		a.fileProgressActive = false
		a.filePaths = paths
		a.fileItems = items
		a.fileIsDir = isDir
		a.fileSize = total
		a.fileHasFolders, a.fileDirCount = false, 0
		a.fileDone, a.fileMessage = 0, ""
		return
	}
	a.selectFile(paths)
}

func (a *app) chooseFolder() { a.choosePaths(true) }

func (a *app) chooseFile() { a.choosePaths(false) }

func (a *app) choosePaths(folder bool) {
	a.fileScanSeq++
	seq := a.fileScanSeq
	a.fileChoosing = true
	title, failure := "选择要发送的文件", "选择文件失败："
	if folder {
		title, failure = "选择要发送的文件夹", "选择文件夹失败："
	}
	options := mygo.OpenDialogOptions{Parent: a.win, Title: a.tr(title), Directory: folder, Multiple: true}
	go func() {
		paths, err := mygo.Dialog.Open(options)
		a.updateFiles(func() {
			if seq != a.fileScanSeq || a.standalone {
				return
			}
			a.fileChoosing = false
			if err != nil {
				a.fileMessage = failure + err.Error()
			} else if len(paths) > 0 {
				a.selectFileAsync(paths, nil)
			}
		})
	}()
}

func (a *app) sendSelectedFile(background bool, link clipsync.Link) {
	if a.fileBusy || !a.fileSelected() {
		return
	}
	paths := append([]string(nil), a.filePaths...)
	items := append([]filetransfer.PathSummary(nil), a.fileItems...)
	hasFolders := a.fileHasFolders
	if hasFolders && !link.FolderTransfer {
		a.fileMessage = "对方暂不支持主动接收文件夹，请更新对方的 Snapover，或移除文件夹后发送"
		return
	}
	if len(items) == 0 {
		var total int64
		var err error
		items, total, hasFolders, err = filetransfer.InspectPaths(paths)
		if err != nil {
			a.fileMessage = err.Error()
			return
		}
		a.applyInspectedSelection(paths, items, total, hasFolders)
		if hasFolders && !link.FolderTransfer {
			a.fileMessage = "对方暂不支持主动接收文件夹，请更新对方的 Snapover，或移除文件夹后发送"
			return
		}
	}
	a.fileCommandHint = ""
	a.fileSent = false
	a.fileBusy, a.fileDone = true, 0
	a.fileSpeed.Reset()
	a.fileProgressActive = false
	a.fileMessage = "正在等待对方接收…"
	a.fileRecipient = displayName(link.Name, link.ID)
	large := a.fileSize > largeTransferBytes
	if large {
		a.openFiles()
	}
	a.fileControl = nil
	if large {
		a.fileControl = clipsync.NewFileControl()
	}
	ctx := a.root
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithCancel(ctx)
	a.fileCancel = cancel
	control := a.fileControl
	totalSize := a.fileSize
	go func() {
		defer cancel()
		var saved []string
		var err error
		var base int64
		for index, item := range items {
			path := item.Path
			if large && index > 0 {
				next := clipsync.NewFileControl()
				a.updateFiles(func() {
					if a.fileControl != nil {
						next.Pause(a.fileControl.Paused())
					}
					a.fileControl = next
					a.fileSpeed.Reset()
				})
				control = next
			}
			var name string
			var itemSize = item.Size
			onProgress := func(done, total int64) {
				if total > 0 {
					itemSize = total
				}
				done += base
				total = totalSize
				now := time.Now()
				a.updateFiles(func() {
					a.fileDone, a.fileSize = done, total
					if a.fileControl != nil && a.fileControl.Paused() {
						a.fileSpeed.Reset()
						a.fileProgressActive = false
						a.fileMessage = "已暂停，点击继续发送可从当前位置恢复"
						return
					}
					if index == len(items)-1 && total > 0 && done >= total {
						a.fileSpeed.Reset()
						a.fileProgressActive = false
						a.fileMessage = "传输完成，正在等待对方确认保存…"
						return
					}
					a.fileSpeed.Sample(now, done)
					a.fileProgressActive = true
					a.fileProgressIdx = index + 1
					a.fileProgressTotal = len(items)
					a.fileProgressName = filepath.Base(path)
					a.fileMessage = ""
				})
			}
			waiting := func() {
				a.updateFiles(func() {
					a.fileSpeed.Reset()
					a.fileProgressActive = false
					a.fileMessage = "连接已断开，正在等待原设备重连后续传…"
				})
			}
			switch {
			case item.IsDir && large:
				name, err = a.engine.SendFolderControlled(ctx, link.ID, path, control, onProgress, waiting)
			case item.IsDir:
				name, err = a.engine.SendFolder(ctx, link.ID, path, onProgress)
			case large:
				name, err = a.engine.SendFileControlled(ctx, link.ID, path, control, onProgress, waiting)
			default:
				name, err = a.engine.SendFile(ctx, link.ID, path, onProgress)
			}
			if err != nil {
				break
			}
			saved = append(saved, name)
			base += itemSize
		}
		a.updateFiles(func() {
			a.fileBusy = false
			a.fileCancel, a.fileControl = nil, nil
			a.fileSpeed.Reset()
			a.fileProgressActive = false
			if err != nil {
				unit := "个文件"
				if hasFolders {
					unit = "项"
				}
				status := "error"
				a.fileMessage = "发送失败：" + err.Error() + "。请检查连接后重试"
				if len(saved) > 0 {
					a.fileMessage = fmt.Sprintf("已发送 %d/%d %s后失败：%s。请检查连接后重试", len(saved), len(paths), unit, err)
				}
				if errors.Is(err, context.Canceled) {
					status = "cancelled"
					a.fileMessage = "已取消传输"
				} else if errors.Is(err, clipsync.ErrFileOutcomeUnknown) {
					status = "unknown"
					a.fileMessage = err.Error()
				}
				if len(saved) > 0 && (errors.Is(err, context.Canceled) || errors.Is(err, clipsync.ErrFileOutcomeUnknown)) {
					a.fileMessage = fmt.Sprintf("已发送 %d/%d %s。%s", len(saved), len(paths), unit, a.fileMessage)
				}
				a.recordTransfer(transferRecord{
					Direction: "send",
					Channel:   "snapover",
					PeerID:    link.ID,
					PeerName:  displayName(link.Name, link.ID),
					Name:      filepath.Base(paths[0]),
					IsFolder:  hasFolders && len(paths) == 1,
					Count:     len(paths),
					Size:      totalSize,
					Status:    status,
					Message:   err.Error(),
				})
				if !a.filesPageVisible() && (large || !background) {
					title := "文件发送失败 · Snapover"
					if errors.Is(err, context.Canceled) {
						title = "传输已取消 · Snapover"
					}
					a.queueFileNotification(fileNotification{title: title, body: a.fileMessage})
				} else if background {
					a.openFiles()
				}
				return
			}
			a.fileSent = true
			a.recordTransfer(transferRecord{
				Direction: "send",
				Channel:   "snapover",
				PeerID:    link.ID,
				PeerName:  displayName(link.Name, link.ID),
				Name:      saved[0],
				IsFolder:  hasFolders && len(paths) == 1,
				Count:     len(saved),
				Size:      totalSize,
				Status:    "complete",
			})
			switch {
			case len(paths) == 1:
				a.fileMessage = "已发送"
			case hasFolders:
				a.fileMessage = fmt.Sprintf("已发送 %d 项", len(saved))
			default:
				a.fileMessage = fmt.Sprintf("已发送 %d 个文件", len(saved))
			}
			if !large || !a.filesPageVisible() {
				a.sentFilesNotification(saved, displayName(link.Name, link.ID), hasFolders)
			}
		})
	}()
}

func (a *app) sentFilesNotification(names []string, peer string, hasFolders bool) {
	body := fmt.Sprintf("%d 个文件已保存到 %s 的接收文件夹", len(names), peer)
	if hasFolders && len(names) > 1 {
		body = fmt.Sprintf("%d 项已保存到 %s 的接收文件夹", len(names), peer)
	}
	if len(names) == 1 {
		body = names[0] + " 已保存到 " + peer + " 的接收文件夹"
	}
	a.queueFileNotification(fileNotification{title: "文件已发送 · Snapover", body: body})
}

func receivedMessage(n clipsync.Notice) string {
	if n.FileState == "complete" {
		if n.FileIsFolder {
			return "收到文件夹 " + n.FileName + "，已保存到接收文件夹"
		}
		return "收到 " + n.FileName + "，已保存到接收文件夹"
	}
	if n.FileState == "error" {
		return "接收失败：" + n.Message
	}
	if n.FileState == "waiting" {
		if n.Message != "" {
			return n.Message
		}
		return "连接已断开，等待重连续传"
	}
	if n.FileIsFolder {
		return fmt.Sprintf("正在接收文件夹 %s · %s / %s", n.FileName, formatBytes(n.FileDone), formatBytes(n.FileTotal))
	}
	return fmt.Sprintf("正在接收 %s · %s / %s", n.FileName, formatBytes(n.FileDone), formatBytes(n.FileTotal))
}

func (a *app) receivedNotification(n clipsync.Notice) {
	a.recvNotifyOnce.Do(func() {
		a.recvNotify = newReceiveNotifier(a.root, receiveNotifyWindow, receiveNotifyMaxWait, func(notice fileNotification) {
			a.update(func() { a.queueFileNotification(notice) })
		})
	})
	a.recvNotify.add(n)
}

func (a *app) openReceiveFolder() {
	dir := a.engine.ReceiveDir()
	go func() {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			a.shellResult(err)
			return
		}
		a.shellResult(mygo.Shell.OpenPath(dir))
	}()
}

func (a *app) shellResult(err error) {
	if err != nil {
		a.updateFiles(func() {
			a.reportStatusError("打开接收位置失败：" + err.Error() + "。请从文件管理器打开接收文件夹")
		})
	}
}

func (a *app) fileTransferSettings(c *ui.Context) {
	a.receiveSettings(c)
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		cardDivider(c)
		a.sendToSettings(c)
	}
}

func (a *app) receiveSettings(c *ui.Context) {
	ui.Row(c).Gap(12).AlignItems(ui.Center).AlignSelf(ui.Stretch).Children(func() {
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, a.tr("接收文件夹")).FontSize(14).FontWeight(500)
			ui.Text(c, a.engine.ReceiveDir()).Selectable().FontSize(12).TextColor(c.Theme().TextMuted).MaxLines(2)
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
			if ui.Button(c, a.tr("打开")).Label(a.tr("打开接收文件夹")).Clicked() {
				a.openReceiveFolder()
			}
			if ui.Button(c, a.tr("更改…")).Label(a.tr("更改接收文件夹…")).Clicked() {
				parent := a.win
				title := a.tr("选择接收文件夹")
				go func() {
					paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: parent, Title: title, Directory: true})
					if err == nil && len(paths) > 0 {
						err = filetransfer.CheckReceiveDir(paths[0])
					}
					a.updateFiles(func() {
						if err != nil {
							a.reportStatusError("选择接收文件夹失败：" + err.Error())
							return
						}
						if len(paths) == 0 {
							return
						}
						old := a.cfg.Values.ReceiveDir
						a.cfg.Values.ReceiveDir = paths[0]
						if err := a.cfg.Save(); err != nil {
							a.cfg.Values.ReceiveDir = old
							a.reportStatusError("保存接收位置失败：" + err.Error())
							return
						}
						a.engine.SetReceiveDir(paths[0])
						a.updateLocalSendConfig()
						a.status = "已更改接收文件夹，下一次接收生效"
					})
				}()
			}
		})
	})
}

func (a *app) saveFileLimit() {
	n, err := strconv.ParseInt(strings.TrimSpace(a.maxFileText), 10, 64)
	if err != nil || n < 1 || n > settings.MaxFileMB {
		a.maxFileError = "文件复制同步上限须为有效的正整数，单位 MB"
		return
	}
	previous := a.cfg.Values.MaxFileMB
	a.cfg.Values.MaxFileMB = n
	if err := a.cfg.Save(); err != nil {
		a.cfg.Values.MaxFileMB = previous
		a.maxFileError = "文件复制同步上限保存失败，请检查数据目录权限后重试"
		return
	}
	a.engine.SetFileLimit(n << 20)
	a.updateLocalSendConfig()
	a.maxFileText = strconv.FormatInt(n, 10)
	a.maxFileError = ""
	a.status = fmt.Sprintf("文件复制同步上限已设为 %d MB，下一次复制同步生效", n)
}
