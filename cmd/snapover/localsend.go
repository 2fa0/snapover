package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/2fa0/snapover/internal/clip"
	"github.com/2fa0/snapover/internal/history"
	"github.com/2fa0/snapover/internal/localsend"
	"github.com/2fa0/snapover/internal/settings"
	clipsync "github.com/2fa0/snapover/internal/sync"
	"github.com/2fa0/snapover/internal/webclip"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *app) initLocalSend() {
	if a.id == nil {
		return
	}
	a.lsService = localsend.NewService(localsend.Options{
		Certificate: a.id.TLS,
		Fingerprint: a.id.Fingerprint,
		Config:      a.localSendConfig(),
		Log:         a.engine.Log,
		OnPeers: func() {
			a.update(func() {
				a.lsPeers = a.lsService.Peers()
				if a.findLocalSendPeer(a.lsTargetFP) == nil {
					a.clearLocalSendPIN()
				}
			})
		},
		OnIncoming: func(req *localsend.IncomingRequest) {
			a.update(func() {
				if !a.lsEnabled || a.quitting || req.Cancelled() || (req.IsTextOnly && a.privacyMode) {
					req.Decide(localsend.DecisionReject)
					return
				}
				a.lsIncoming = req
				a.openLocalSendIncoming()
			})
		},
		OnText: a.receiveLocalSendText,
		OnTransfer: func(ev localsend.TransferEvent) {
			a.update(func() { a.handleLocalSendTransfer(ev) })
		},
	})
}

func (a *app) stopLocalSend() {
	if a.lsSending && a.fileCancel != nil {
		a.fileCancel()
	}
	a.clearLocalSendPIN()
	if a.lsIncoming != nil {
		a.lsIncoming.Decide(localsend.DecisionReject)
		a.lsIncoming = nil
	}
	if a.lsIncomingWin != nil {
		a.lsIncomingWin.Close()
	}
	if a.lsService != nil {
		a.lsService.Stop()
	}
}

func (a *app) localSendConfig() localsend.Config {
	saved := a.cfg.Values
	alias := strings.TrimSpace(saved.LocalSendAlias)
	if alias == "" {
		alias = a.name
	}
	pin := ""
	if saved.LocalSendRequirePIN {
		pin = strings.TrimSpace(saved.LocalSendPIN)
	}
	return localsend.Config{
		Alias:       alias,
		Port:        saved.LocalSendPort,
		PIN:         pin,
		RequirePIN:  saved.LocalSendRequirePIN,
		AllowText:   !saved.LocalSendDisableText && !saved.PrivacyMode,
		ReceiveDir:  a.engine.ReceiveDir(),
		MaxFileSize: a.engine.FileLimit(),
	}
}

func (a *app) updateLocalSendConfig() {
	if a.lsService != nil {
		a.lsService.UpdateConfig(a.localSendConfig())
	}
}

func (a *app) findLocalSendPeer(fp string) *localsend.Peer {
	for i := range a.lsPeers {
		if a.lsPeers[i].Info.Fingerprint == fp {
			return &a.lsPeers[i]
		}
	}
	return nil
}

func (a *app) localSendSettings(c *ui.Context) {
	t := c.Theme()
	if settingSwitch(c, &a.lsEnabled, a.tr("兼容 LocalSend"), a.tr("需要 LocalSend 1.9+（协议 v2）；使用 PIN 保护需要 1.15+")) {
		a.applyLocalSendToggle()
	}
	if a.lsError != "" {
		errorMessage(c, a.tr(a.lsError))
	}
	if !a.lsEnabled {
		return
	}
	cardDivider(c)
	settingRow(c, a.tr("设备名称"), "", func() {
		input := ui.TextInput(c.Key("ls-alias"), &a.lsAlias).
			Label(a.tr("LocalSend 设备名称")).
			Placeholder(a.name).
			Width(160)
		if input.Submitted() || ui.Button(c, a.tr("应用")).Label(a.tr("应用 LocalSend 设备名称")).Clicked() {
			a.saveLocalSendSettings(func(values *settings.Values) {
				values.LocalSendAlias = strings.TrimSpace(a.lsAlias)
			})
			a.lsAlias = a.cfg.Values.LocalSendAlias
		}
	})
	cardDivider(c)
	settingRow(c, a.tr("接收方式"), "", func() {
		if capsuleSegmented(c, &a.lsReceiveMode, a.tr("LocalSend 接收方式"), a.tr("每次确认"), a.tr("PIN 保护")).Changed() {
			if a.lsReceiveMode == 0 {
				a.applyLocalSendPIN()
			} else if !a.cfg.Values.LocalSendRequirePIN {
				a.lsPIN = a.cfg.Values.LocalSendPIN
			}
		}
	})
	if a.lsReceiveMode == 1 {
		settingRow(c, a.tr("接收 PIN 码"), "", func() {
			input := ui.TextInput(c.Key("ls-pin"), &a.lsPIN).
				Label(a.tr("LocalSend PIN 码")).Password().
				Placeholder(a.tr("4–6 位密码")).
				Width(120)
			if input.Submitted() || ui.Button(c, a.tr("应用")).Label(a.tr("应用 LocalSend PIN 码")).Clicked() {
				a.applyLocalSendPIN()
			}
		})
	}
	if a.lsReceiveMode == 1 && !a.cfg.Values.LocalSendRequirePIN {
		ui.Text(c, a.tr("应用 PIN 后启用保护")).FontSize(12).TextColor(t.TextMuted)
	}
	cardDivider(c)
	settingRow(c, a.tr("监听端口"), "", func() {
		if a.lsService != nil {
			actual := a.lsService.ActualPort()
			if actual > 0 && actual != a.cfg.Values.LocalSendPort {
				ui.Text(c, a.trf("实际端口 %d", "Active port %d", actual)).
					FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum")
			}
		}
		if a.numberInput(c.Key("ls-port"), &a.lsPortText, a.tr("LocalSend 监听端口"), 1024, 65535, 96).Submitted() {
			a.saveLocalSendPort()
		}
		if ui.Button(c, a.tr("应用")).Label(a.tr("应用 LocalSend 监听端口")).Clicked() {
			a.saveLocalSendPort()
		}
	})
	cardDivider(c)
	if settingSwitch(c, &a.lsAllowText, a.tr("允许接收纯文本"), "") {
		a.saveLocalSendSettings(func(values *settings.Values) {
			values.LocalSendDisableText = !a.lsAllowText
		})
		a.lsAllowText = !a.cfg.Values.LocalSendDisableText
	}
}

func (a *app) applyLocalSendToggle() {
	a.lsError = ""
	enabled := a.lsEnabled
	if enabled && a.lsService != nil {
		if err := a.startLocalSend(); err != nil {
			a.lsEnabled = a.cfg.Values.LocalSendEnabled
			a.lsError = "启动 LocalSend 失败：" + err.Error()
			return
		}
	}
	if !a.saveLocalSendSettings(func(values *settings.Values) { values.LocalSendEnabled = enabled }) {
		a.lsEnabled = a.cfg.Values.LocalSendEnabled
		if enabled && !a.lsEnabled {
			a.stopLocalSend()
		}
		return
	}
	if !enabled {
		a.stopLocalSend()
		a.lsPeers = nil
		a.selectLocalSendTarget("")
		a.lsHistoryEntry = nil
	}
}

func (a *app) startLocalSend() error {
	if a.standalone {
		return nil
	}
	a.lsService.UpdateConfig(a.localSendConfig())
	ctx := a.root
	if ctx == nil {
		ctx = context.Background()
	}
	return a.lsService.Start(ctx)
}

func (a *app) saveLocalSendSettings(change func(*settings.Values)) bool {
	a.lsError = ""
	previous := a.cfg.Values
	change(&a.cfg.Values)
	if err := a.cfg.Save(); err != nil {
		a.cfg.Values = previous
		a.lsError = "保存设置失败，请检查数据目录权限后重试"
		return false
	}
	a.updateLocalSendConfig()
	return true
}

func (a *app) applyLocalSendPIN() {
	required := a.lsReceiveMode == 1
	pin := strings.TrimSpace(a.lsPIN)
	if required && (utf8.RuneCountInString(pin) < 4 || utf8.RuneCountInString(pin) > 6) {
		a.lsError = "PIN 码须为 4–6 个字符"
		return
	}
	if !a.saveLocalSendSettings(func(values *settings.Values) {
		values.LocalSendRequirePIN = required
		values.LocalSendPIN = pin
	}) && a.cfg.Values.LocalSendRequirePIN {
		a.lsReceiveMode = 1
	}
}

func (a *app) saveLocalSendPort() {
	port, err := strconv.Atoi(strings.TrimSpace(a.lsPortText))
	if err != nil || port < 1024 || port > 65535 {
		a.lsError = "监听端口须为 1024–65535 的整数"
		return
	}
	oldPort := a.cfg.Values.LocalSendPort
	if !a.saveLocalSendSettings(func(values *settings.Values) { values.LocalSendPort = port }) {
		return
	}
	a.lsPortText = strconv.Itoa(port)
	if a.lsService == nil || !a.lsEnabled || (oldPort == port && a.lsService.Running()) {
		return
	}
	a.stopLocalSend()
	if err := a.startLocalSend(); err != nil {
		message := "重启 LocalSend 失败：" + err.Error()
		if a.saveLocalSendSettings(func(values *settings.Values) { values.LocalSendPort = oldPort }) {
			a.lsPortText = strconv.Itoa(oldPort)
			if restoreErr := a.startLocalSend(); restoreErr != nil {
				message += "；恢复原端口失败：" + restoreErr.Error()
			}
		} else {
			message += "；" + a.lsError
		}
		a.lsError = message
	}
}

func (a *app) openLocalSendIncoming() {
	if a.lsIncoming == nil {
		return
	}
	if a.lsIncomingWin != nil {
		a.lsIncomingWin.Show()
		a.lsIncomingWin.Focus()
		a.lsIncomingWin.Invalidate()
		return
	}
	a.lsIncomingWin = mygo.NewWindow(a.placeOnWorkingDisplay(mygo.WindowOptions{
		Title:     a.tr("来自 LocalSend · Snapover"),
		Width:     440,
		Height:    280,
		MinWidth:  380,
		MinHeight: 220,
		Content:   appView(a.localSendIncomingView),
	}))
	a.lsIncomingWin.OnClosed(func() {
		if req := a.lsIncoming; req != nil {
			a.lsIncoming = nil
			req.Decide(localsend.DecisionReject)
		}
		a.lsIncomingWin = nil
	})
}

func (a *app) localSendIncomingView(c *ui.Context) {
	a.windowShortcuts(c)
	t := c.Theme()
	req := a.lsIncoming
	if req == nil {
		return
	}
	sender := strings.TrimSpace(req.Sender.Alias)
	if sender == "" {
		sender = req.RemoteIP
	}
	meta := req.RemoteIP
	if req.Sender.DeviceModel != "" {
		meta = req.Sender.DeviceModel + " · " + req.RemoteIP
	}
	ui.Column(c).Fill().Background(t.Background).Padding(20).Gap(14).Children(func() {
		ui.Column(c).Gap(4).Children(func() {
			title := a.trf("%s 想发送文件", "%s wants to send files", sender)
			if req.IsTextOnly {
				title = a.trf("%s 发来一段文本", "%s sent a text message", sender)
			}
			ui.Text(c, title).FontSize(17).Bold().MaxLines(2)
			ui.Text(c, meta).FontSize(12).TextColor(t.TextMuted).SingleLine()
		})

		ui.Scroll(c).Grow(1).FillWidth().Radius(8).Border(1, t.Border).Background(t.Surface).Padding(12).Children(func() {
			if req.IsTextOnly {
				preview := req.TextContent
				if len(preview) > 2000 {
					for end := 2000; end < len(preview); end++ {
						if utf8.RuneStart(preview[end]) {
							preview = preview[:end] + "…"
							break
						}
					}
				}
				ui.Text(c, preview).Selectable().FontSize(13).LineHeight(1.45)
				return
			}
			ui.Column(c).Gap(6).FillWidth().Children(func() {
				if len(req.Files) > 1 {
					ui.Text(c, a.trf("%d 个文件 · %s", "%d files · %s", len(req.Files), formatSize(int(req.TotalSize)))).
						FontSize(12).Bold().TextColor(t.TextMuted)
				}
				for _, f := range req.Files {
					ui.Row(c).Gap(8).AlignItems(ui.Center).FillWidth().Children(func() {
						ui.Text(c, filepath.Base(strings.ReplaceAll(f.FileName, "\\", "/"))).
							FontSize(13).Grow(1).MinWidth(0).SingleLine()
						ui.Text(c, formatSize(int(f.Size))).
							FontSize(12).TextColor(t.TextMuted).SingleLine().Shrink(0)
					})
				}
			})
		})

		ui.Row(c).Gap(8).AlignItems(ui.Center).FillWidth().Children(func() {
			if capsulePillButton(c, a.tr("拒绝"), true, false).Clicked() {
				a.resolveLocalSendIncoming(localsend.DecisionReject)
			}
			ui.Spacer(c)
			if req.IsTextOnly {
				if capsulePillButton(c, a.tr("存入历史"), false, false).Clicked() {
					a.resolveLocalSendIncoming(localsend.DecisionAccept)
				}
				if capsulePrimaryButton(c, tabCopyIcon, a.tr("复制并存入"), false).Clicked() {
					a.resolveLocalSendIncoming(localsend.DecisionAcceptCopy)
				}
			} else {
				if capsulePrimaryButton(c, nil, a.tr("接收"), false).Clicked() {
					a.resolveLocalSendIncoming(localsend.DecisionAccept)
				}
			}
		})
	})
}

func (a *app) resolveLocalSendIncoming(decision localsend.IncomingDecision) {
	req := a.lsIncoming
	a.lsIncoming = nil
	if req != nil {
		req.Decide(decision)
	}
	if a.lsIncomingWin != nil {
		a.lsIncomingWin.Close()
	}
}

func (a *app) receiveLocalSendText(ctx context.Context, ev localsend.TransferEvent) error {
	return a.receiveRemoteText(ctx, "LocalSend", ev.SenderName, ev.Text, ev.CopyText, func() bool { return a.lsEnabled })
}

func (a *app) receiveRemoteText(ctx context.Context, source, sender, text string, copyText bool, enabled func() bool) error {
	var allowed bool
	var sequence uint64
	var sequenceErr error
	mygo.RunOnMain(func() {
		allowed = enabled() && !a.privacyMode && !a.quitting
		if allowed && copyText && a.board != nil {
			sequence, sequenceErr = a.board.Sequence()
		}
	})
	if !allowed || ctx.Err() != nil {
		return errors.New("当前不接收远程文本")
	}
	item, err := clip.FromTextWithLimit(text, a.engine.TextLimit())
	if err != nil {
		return err
	}
	item.SourceApp = source
	var stillAllowed bool
	mygo.RunOnMain(func() {
		stillAllowed = enabled() && !a.privacyMode && !a.quitting && ctx.Err() == nil
	})
	if !stillAllowed {
		return errors.New("当前不接收远程文本")
	}
	if _, err := a.historyStore().Add(history.DirRemote, sender, item); err != nil {
		return fmt.Errorf("存入历史失败：%w", err)
	}

	if copyText {
		err = errors.New("已存入历史，未写入剪贴板")
		mygo.RunOnMain(func() {
			if !enabled() || a.privacyMode || a.quitting || ctx.Err() != nil {
				return
			}
			if sequenceErr != nil || a.board == nil {
				return
			}
			current, readErr := a.board.Sequence()
			if readErr != nil || current != sequence {
				sequenceErr = errors.New("剪贴板已有新内容")
				return
			}
			board, ok := a.board.(interface {
				PrepareRemoteWrite(clip.Item) (clip.PreparedWrite, error)
			})
			if !ok {
				return
			}
			prepared, prepareErr := board.PrepareRemoteWrite(item)
			if prepareErr != nil {
				err = fmt.Errorf("已存入历史，复制失败：%w", prepareErr)
				return
			}
			defer prepared.Close()
			if publishErr := prepared.Publish(); publishErr != nil {
				err = fmt.Errorf("已存入历史，复制失败：%w", publishErr)
				return
			}
			err = nil
		})
	}
	if sequenceErr != nil && copyText {
		err = fmt.Errorf("已存入历史，复制失败：%w", sequenceErr)
	}
	a.update(a.refreshEntries)
	return err
}

func (a *app) handleLocalSendTransfer(ev localsend.TransferEvent) {
	if ev.State == "cancelled" {
		if a.lsIncoming != nil && a.lsIncoming.SessionID == ev.SessionID {
			a.lsIncoming = nil
			if a.lsIncomingWin != nil {
				a.lsIncomingWin.Close()
			}
		}
		if ev.Message != "" {
			a.flash = ev.Message
		}
		return
	}
	if ev.State == "error" {
		a.flash = "接收 LocalSend 失败：" + ev.Message
		if !ev.IsText {
			a.recordTransfer(transferRecord{
				Direction: "receive",
				Channel:   "localsend",
				PeerName:  ev.SenderName,
				Name:      ev.FileName,
				Count:     max(ev.FileCount, 1),
				Status:    "error",
				Message:   ev.Message,
			})
		}
		a.queueFileNotification(fileNotification{
			title: "接收失败 · Snapover",
			body:  ev.Message,
		})
		return
	}
	if ev.State != "complete" {
		return
	}
	if ev.IsText {
		if ev.CopyText {
			a.flash = "已复制并存入历史"
			a.queueFileNotification(fileNotification{
				title: "收到文本 · Snapover",
				body:  ev.SenderName + " 发来的文本已复制到剪贴板并存入历史",
			})
		} else {
			a.flash = "已存入复制历史"
			a.queueFileNotification(fileNotification{
				title: "收到文本 · Snapover",
				body:  ev.SenderName + " 发来的文本已存入复制历史",
			})
		}
		return
	}
	body := ev.FileName + " 已保存到接收文件夹"
	if ev.FileCount > 1 {
		body = fmt.Sprintf("已保存来自 %s 的 %d 个文件到接收文件夹", ev.SenderName, ev.FileCount)
	}
	a.flash = body
	a.recordTransfer(transferRecord{
		Direction: "receive",
		Channel:   "localsend",
		PeerName:  ev.SenderName,
		Name:      ev.FileName,
		Count:     max(ev.FileCount, 1),
		Status:    "complete",
		Path:      ev.FilePath,
	})
	a.queueFileNotification(fileNotification{
		title: "收到文件 · Snapover",
		body:  body,
		path:  ev.FilePath,
	})
}

const localSendPINRequiredMessage = "对方需要 PIN 码，请输入后重试"

func (a *app) clearLocalSendPIN() {
	a.lsSendPIN, a.lsSendPINFor = "", ""
	if a.fileMessage == localSendPINRequiredMessage {
		a.fileMessage = ""
	}
}

func (a *app) selectLocalSendTarget(fingerprint string) {
	a.lsTargetFP = fingerprint
	a.webTargetID = ""
	a.clearLocalSendPIN()
	a.fileSent = false
}

func (a *app) sendSelectedToLocalSend(peer localsend.Peer) {
	if a.fileBusy || !a.lsEnabled || a.lsService == nil || !a.lsService.Running() {
		return
	}
	paths := append([]string(nil), a.filePaths...)
	entry := a.lsHistoryEntry
	if len(paths) == 0 && entry == nil {
		return
	}
	if entry != nil && a.privacyMode && entry.Kind != string(clip.KindFiles) {
		a.fileMessage = "隐私模式下无法发送历史文本或图片"
		return
	}
	pin := ""
	if peer.Info.Protocol == "https" && a.lsSendPINFor == peer.Info.Fingerprint {
		pin = strings.TrimSpace(a.lsSendPIN)
	}
	confirmation := mygo.MessageOptions{
		Parent: a.win, Type: mygo.MessageWarning, Title: a.tr("确认明文发送"),
		Message: a.trf("向 %s 发送未加密的内容？", "Send unencrypted content to %s?", peer.DisplayName()),
		Buttons: []string{a.tr("取消"), a.tr("发送")}, DefaultButton: 0, CancelButton: 0,
	}
	if entry == nil && a.fileHasFolders {
		a.fileMessage = "此目标暂不支持发送文件夹"
		return
	}
	a.fileCommandHint = ""
	a.fileSent = false
	a.fileBusy, a.lsSending, a.fileDone = true, true, 0
	a.fileSpeed.Reset()
	a.fileProgressActive = false
	a.fileMessage = "正在等待对方接收…"
	a.fileRecipient = peer.DisplayName()
	a.fileControl = nil
	batchSize := a.fileSize
	ctx := a.root
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithCancel(ctx)
	a.fileCancel = cancel
	go func() {
		defer cancel()
		var sent, total int
		var err error
		if peer.Info.Protocol == "http" {
			var decision mygo.MessageResult
			decision, err = mygo.Dialog.Message(confirmation)
			if err == nil && decision.Button != 1 {
				err = localsend.ErrCancelled
			}
			peer.AllowHTTP = err == nil
		}
		if err == nil && ctx.Err() != nil {
			err = localsend.ErrCancelled
		}
		if err == nil {
			sent, total, err = a.sendLocalSendContent(ctx, peer, entry, paths, pin)
		}
		a.updateFiles(func() {
			a.fileBusy, a.lsSending = false, false
			a.fileCancel = nil
			a.fileSpeed.Reset()
			a.fileProgressActive = false
			a.clearLocalSendPIN()
			a.fileSent = err == nil
			logStatus := "complete"
			logMsg := ""
			if errors.Is(err, localsend.ErrCancelled) {
				logStatus = "cancelled"
			} else if err != nil {
				logStatus = "error"
				logMsg = err.Error()
			}
			logName := ""
			if entry != nil {
				logName = entry.FileName
			} else if len(paths) > 0 {
				logName = filepath.Base(paths[0])
			}
			if err == nil && sent < total {
				logStatus = "partial"
				logMsg = a.trf("对方接收了 %d/%d 个文件", "Recipient accepted %d of %d files", sent, total)
			}
			logSize := batchSize
			if logSize <= 0 {
				logSize = a.fileSize
			}
			if !errors.Is(err, localsend.ErrPINRequired) {
				a.recordTransfer(transferRecord{
					Direction: "send",
					Channel:   "localsend",
					PeerID:    peer.Info.Fingerprint,
					PeerName:  peer.DisplayName(),
					Name:      logName,
					Count:     max(total, len(paths)),
					Size:      logSize,
					Status:    logStatus,
					Message:   logMsg,
				})
			}
			switch {
			case errors.Is(err, localsend.ErrPINRequired) && a.lsEnabled && a.lsTargetFP == peer.Info.Fingerprint:
				a.lsSendPINFor = peer.Info.Fingerprint
				a.fileMessage = localSendPINRequiredMessage
			case err != nil && sent > 0:
				a.fileMessage = a.trf("已发送 %d/%d 个文件：%s", "%d/%d files sent: %s", sent, total, a.tr(err.Error()))
			case errors.Is(err, localsend.ErrCancelled):
				a.fileMessage = "已取消传输"
			case err != nil:
				a.fileMessage = "发送失败：" + err.Error()
			case sent < total:
				a.fileMessage = a.trf("对方接收了 %d/%d 个文件", "Recipient accepted %d of %d files", sent, total)
			case total > 1:
				a.fileMessage = fmt.Sprintf("已发送 %d 个文件", sent)
			default:
				a.fileMessage = "已发送"
			}
			if !a.filesPageVisible() {
				notice := fileNotification{title: "发送文件 · Snapover", body: peer.DisplayName()}
				if err != nil && a.lsSendPINFor == "" && !errors.Is(err, localsend.ErrCancelled) {
					notice.title = "文件发送失败 · Snapover"
				} else {
					notice.body += " · " + a.tr(a.fileMessage)
				}
				a.queueFileNotification(notice)
			}
		})
	}()
}

func (a *app) sendLocalSendContent(ctx context.Context, peer localsend.Peer, entry *history.Entry, paths []string, pin string) (int, int, error) {
	if entry != nil {
		item, err := a.historyStore().Item(entry.ID)
		if err != nil {
			return 0, 0, fmt.Errorf("读取历史记录失败：%w", err)
		}
		switch item.Kind {
		case clip.KindText:
			err = a.lsService.SendText(ctx, peer, item.Text, pin)
		case clip.KindImage:
			name := fmt.Sprintf("Snapover-%s.png", time.Now().Format("20060102-150405"))
			err = a.lsService.SendBytes(ctx, peer, name, "image/png", item.PNG, pin)
		case clip.KindFiles:
			if len(item.Files) != entry.FileCount && entry.FileCount > 0 {
				return 0, 0, errors.New("历史记录中有文件不可用，请重新选择文件")
			}
			paths = item.Files
		default:
			return 0, 0, errors.New("暂不支持发送此类记录")
		}
		if item.Kind != clip.KindFiles {
			if err != nil {
				return 0, 1, err
			}
			return 1, 1, nil
		}
	}
	sent, err := a.lsService.SendFiles(ctx, peer, paths, pin, func(index, totalFiles int, name string, done, total int64) {
		now := time.Now()
		a.updateFiles(func() {
			a.fileDone, a.fileSize = done, total
			a.fileSpeed.Sample(now, done)
			a.fileProgressActive = true
			a.fileProgressIdx = index + 1
			a.fileProgressTotal = totalFiles
			a.fileProgressName = name
			a.fileMessage = ""
		})
	})
	return sent, len(paths), err
}

func (a *app) appendLocalSendMenu(m *ui.Menu, entry history.Entry, fromPicker bool) {
	if !a.lsEnabled || a.lsService == nil || len(a.lsPeers) == 0 ||
		(a.privacyMode && entry.Kind != string(clip.KindFiles)) {
		return
	}
	if entry.Kind == string(clip.KindFiles) && !a.cachedFilesAvailable(entry) {
		return
	}
	m.Separator()
	m.Submenu(a.tr("发送到 LocalSend"), func(sub *ui.Menu) {
		for _, peer := range a.lsPeers {
			if sub.Item(peer.DisplayName()).Disabled(a.fileBusy || a.fileChoosing).Chosen() {
				if fromPicker && a.picker != nil {
					a.finishPick()
				}
				a.selectLocalSendTarget(peer.Info.Fingerprint)
				a.clearFileSelection()
				a.lsHistoryEntry = &entry
				a.fileSize, a.fileDone = int64(entry.Size), 0
				a.fileMessage, a.fileCommandHint = "", ""
				a.openFiles()
			}
		}
	})
}

func localSendPeerIcon(peer localsend.Peer) *ui.SVG {
	model := strings.ToLower(peer.Info.DeviceModel)
	switch {
	case strings.Contains(model, "iphone"), strings.Contains(model, "ipad"),
		strings.Contains(model, "macos"), strings.Contains(model, "apple"), strings.Contains(model, "ios"):
		return appleIcon
	case strings.Contains(model, "windows"):
		return windowsIcon
	default:
		return deviceIcon
	}
}

func (a *app) filesTargetPicker(c *ui.Context, link clipsync.Link, online bool, selected *localsend.Peer, webPhones []webclip.Phone, selectedWeb *webclip.Phone) {
	t := c.Theme()
	hasPaired := online && a.lsHistoryEntry == nil
	hasLS := a.lsEnabled && len(a.lsPeers) > 0
	hasWeb := a.lsHistoryEntry == nil && len(webPhones) > 0
	if !hasPaired && !hasLS && !hasWeb {
		airDropEmptyTargets(c, a.tr("未发现附近 LocalSend 设备，请确认在同一局域网且对方版本为 1.9+"))
		return
	}
	if hasPaired && !hasLS && !hasWeb {
		ui.Row(c.Key("ls-targets")).Gap(12).Wrap().AlignItems(ui.Start).Children(func() {
			isSelected := selected == nil && selectedWeb == nil && a.lsTargetFP == "" && a.webTargetID == ""
			if airDropTargetTile(c, "target-paired", platformIcon(link.Platform), a.displayName(link.Name, link.ID), a.tr(link.Route.Label()), t.Success, isSelected) {
				a.selectLocalSendTarget("")
			}
		})
		return
	}

	renderPairedGroup := func() {
		ui.Column(c.Key("target-group-paired")).Gap(8).Shrink(0).Children(func() {
			targetGroupHeader(c, t.Success, "Snapover")
			isSelected := selected == nil && selectedWeb == nil && a.lsTargetFP == "" && a.webTargetID == ""
			if airDropTargetTile(c, "target-paired", platformIcon(link.Platform), a.displayName(link.Name, link.ID), a.tr(link.Route.Label()), t.Success, isSelected) {
				a.selectLocalSendTarget("")
			}
		})
	}
	renderLocalSendGroup := func() {
		ui.Column(c.Key("target-group-localsend")).Grow(1).MinWidth(0).Gap(8).Children(func() {
			targetGroupHeader(c, t.Accent, "LocalSend")
			ui.Row(c).Gap(12).Wrap().AlignItems(ui.Start).Children(func() {
				for _, peer := range a.lsPeers {
					p := peer
					isSelected := selected != nil && selected.Info.Fingerprint == p.Info.Fingerprint
					if airDropTargetTile(c, "ls-"+p.Info.Fingerprint, localSendPeerIcon(p), p.DisplayName(), "", t.Accent, isSelected) {
						a.selectLocalSendTarget(p.Info.Fingerprint)
					}
				}
			})
		})
	}
	renderWebGroup := func() {
		ui.Column(c.Key("target-group-web")).Grow(1).MinWidth(0).Gap(8).Children(func() {
			targetGroupHeader(c, t.TextMuted, a.tr("网页访问"))
			ui.Row(c).Gap(12).Wrap().AlignItems(ui.Start).Children(func() {
				for _, phone := range webPhones {
					p := phone
					isSelected := selectedWeb != nil && selectedWeb.ID == p.ID
					if airDropTargetTile(c, "web-"+p.ID, tabPhoneIcon, p.Address, "", t.Accent, isSelected) {
						a.selectWebTarget(p.ID)
					}
				}
			})
		})
	}

	ui.Column(c.Key("ls-targets")).AlignSelf(ui.Stretch).Gap(14).Children(func() {
		if hasPaired || hasLS {
			ui.Row(c).AlignSelf(ui.Stretch).Gap(16).AlignItems(ui.Start).Children(func() {
				if hasPaired {
					renderPairedGroup()
				}
				if hasPaired && hasLS {
					ui.Box(c).Width(1).AlignSelf(ui.Stretch).Background(t.Border).Shrink(0)
				}
				if hasLS {
					renderLocalSendGroup()
				} else if hasPaired && hasWeb {
					ui.Box(c).Width(1).AlignSelf(ui.Stretch).Background(t.Border).Shrink(0)
					renderWebGroup()
				}
			})
		}
		if hasWeb && (!hasPaired || hasLS) {
			if hasPaired || hasLS {
				cardDivider(c)
			}
			renderWebGroup()
		}
	})
}
