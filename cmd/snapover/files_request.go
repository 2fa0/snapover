package main

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"

	clipsync "github.com/2fa0/snapover/internal/sync"
)

type fileRequest struct {
	paths []string
	cold  bool
}

// SendTo appends selected paths to the shortcut's --send-file argument.
// Preserve them as separate arguments: quoting and spaces are already decoded.
func sendToPaths(args []string, workingDir string) ([]string, bool) {
	if len(args) == 0 {
		return nil, false
	}
	var paths []string
	switch {
	case args[0] == "--send-file" || args[0] == "-send-file":
		paths = append(paths, args[1:]...)
	case strings.HasPrefix(args[0], "--send-file="):
		paths = append([]string{strings.TrimPrefix(args[0], "--send-file=")}, args[1:]...)
	case strings.HasPrefix(args[0], "-send-file="):
		paths = append([]string{strings.TrimPrefix(args[0], "-send-file=")}, args[1:]...)
	default:
		return nil, false
	}
	for i, path := range paths {
		if path != "" && !filepath.IsAbs(path) {
			paths[i] = filepath.Join(workingDir, path)
		}
	}
	return paths, true
}

func (a *app) handleSecondInstance(args []string, workingDir string) {
	if paths, requested := sendToPaths(args, workingDir); requested {
		a.handleFileRequest(paths, false)
	} else if a.root != nil {
		a.reveal(a.page)
	}
}

func (a *app) canPrepareFileRequest() bool {
	if a.fileBusy || a.fileChoosing {
		a.fileCommandHint = "正在发送另一批文件，请完成后再发送"
		return false
	}
	return true
}

func (a *app) handleFileRequest(paths []string, cold bool) {
	if a.standalone {
		a.reportStatusError("单机模式已开启，未发送文件")
		if a.win != nil || a.tray != nil {
			a.reveal(pageHistory)
		}
		return
	}
	if a.root == nil {
		if a.pendingFileRequest == nil {
			a.pendingFileRequest = &fileRequest{paths: paths, cold: cold}
		}
		return
	}
	if a.win != nil && a.page == pageFiles {
		defer a.win.Invalidate()
	}
	if !a.canPrepareFileRequest() {
		a.openFiles()
		return
	}
	// Folder inspection can outlive the current connection. Pin the target
	// before leaving the UI thread, including for a running instance.
	link, _ := a.engine.Link()
	expectedID := link.ID
	if cold {
		expectedID = a.coldTargetID
	}
	a.selectFileAsync(paths, func() {
		if !a.fileSelected() {
			a.openFiles()
			return
		}
		a.sendFileRequest(cold, expectedID)
	})
}

func (a *app) sendFileRequest(cold bool, expectedID string) {
	if link, online := a.engine.Link(); online {
		if !canAutoSendFile(expectedID, link.ID) {
			a.fileCommandHint = "当前在线设备已改变，请确认设备后点击「发送」"
			a.openFiles()
			return
		}
		if a.fileHasFolders && !link.FolderTransfer {
			a.fileCommandHint = "对方暂不支持主动接收文件夹，请更新对方的 Snapover，或移除文件夹后发送"
			a.openFiles()
			return
		}
		a.sendSelectedFile(true, link)
		return
	}
	a.fileCommandHint = "没有在线设备。请先连接设备，再点击「发送」"
	if !cold {
		a.openFiles()
		return
	}
	// A cold launch may reconnect to the last paired device. Only that known
	// device can receive automatically; a different incoming peer needs a click.
	if expectedID == "" {
		a.openFiles()
		return
	}
	a.fileBusy, a.fileWaiting = true, true
	a.fileCommandHint = "正在连接最近的设备，连接成功后会自动发送…"
	selected := append([]string(nil), a.filePaths...)
	ctx := a.root
	if ctx == nil {
		ctx = context.Background()
	}
	go func() {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		err := waitSendPeer(ctx, expectedID, a.engine.Link)
		a.updateFiles(func() {
			a.fileBusy, a.fileWaiting = false, false
			if err != nil {
				a.fileCommandHint = err.Error()
				a.openFiles()
				return
			}
			link, online := a.engine.Link()
			if a.standalone || !online || link.ID != expectedID || !slices.Equal(a.filePaths, selected) {
				a.fileCommandHint = "连接或文件已改变，请确认后点击「发送」"
				a.openFiles()
				return
			}
			if a.fileHasFolders && !link.FolderTransfer {
				a.fileCommandHint = "对方暂不支持主动接收文件夹，请更新对方的 Snapover，或移除文件夹后发送"
				a.openFiles()
				return
			}
			a.sendSelectedFile(true, link)
		})
	}()
}

func canAutoSendFile(expectedID, onlineID string) bool {
	return expectedID != "" && onlineID == expectedID
}

func waitSendPeer(ctx context.Context, expectedID string, link func() (clipsync.Link, bool)) error {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return errors.New("暂时未能连接设备。请先连接设备，再点击「发送」")
		}
		if peer, online := link(); online {
			if peer.ID != expectedID {
				return errors.New("当前在线设备已改变，请确认设备后点击「发送」")
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.New("暂时未能连接设备。请先连接设备，再点击「发送」")
		case <-ticker.C:
		}
	}
}
