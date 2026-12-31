package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/2fa0/snapover/internal/atomicfile"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	maxTransferLogEntries = 200
	transferLogRetention  = 30 * 24 * time.Hour
	transferLogDisplayCap = 50
)

type transferRecord struct {
	ID        string `json:"id"`
	At        int64  `json:"at"`
	Direction string `json:"direction"` // send, receive
	Channel   string `json:"channel"`   // snapover, localsend, web
	PeerID    string `json:"peer_id,omitempty"`
	PeerName  string `json:"peer_name,omitempty"`
	Name      string `json:"name"`
	IsFolder  bool   `json:"is_folder,omitempty"`
	Count     int    `json:"count,omitempty"`
	Size      int64  `json:"size,omitempty"`
	Status    string `json:"status"` // complete, offered, partial, error, cancelled, unknown
	Message   string `json:"message,omitempty"`
	Path      string `json:"path,omitempty"`
}

// transferLog persists lightweight transfer metadata without clipboard bodies
// or file contents. Entries expire after 30 days and are capped at 200 records.
type transferLog struct {
	mu         sync.Mutex
	saveCond   *sync.Cond
	path       string
	entries    []transferRecord // immutable snapshot; replaced on every write
	seq        uint64
	saveGen    uint64
	flushedGen uint64
	writing    bool
	cleared    bool
	onError    func(error)
	now        func() time.Time
}

func newTransferLog(dataDir string) *transferLog {
	path := ""
	if dataDir != "" {
		path = filepath.Join(dataDir, "transfers.json")
	}
	l := &transferLog{path: path, now: time.Now}
	l.saveCond = sync.NewCond(&l.mu)
	_ = l.load()
	return l
}

func (l *transferLog) clock() time.Time {
	if l.now != nil {
		return l.now()
	}
	return time.Now()
}

func (l *transferLog) load() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.path == "" {
		return nil
	}
	buf, err := os.ReadFile(l.path)
	if errors.Is(err, os.ErrNotExist) || (err == nil && len(buf) == 0) {
		l.entries = nil
		return nil
	}
	if err != nil {
		return err
	}
	var entries []transferRecord
	if err := json.Unmarshal(buf, &entries); err != nil {
		return err
	}
	pruned := pruneTransferRecords(entries, l.clock())
	l.entries = pruned
	changed := len(pruned) != len(entries)
	for i := range pruned {
		if pruned[i].Channel == "web" && pruned[i].PeerID != "" {
			pruned[i].PeerID = ""
			changed = true
		}
	}
	if changed {
		l.cleared = false
		l.scheduleWriteLocked()
	}
	return nil
}

func pruneTransferRecords(entries []transferRecord, now time.Time) []transferRecord {
	cutoff := now.Add(-transferLogRetention).UnixMilli()
	out := make([]transferRecord, 0, min(len(entries), maxTransferLogEntries))
	for _, e := range entries {
		if e.At < cutoff {
			continue
		}
		out = append(out, e)
		if len(out) >= maxTransferLogEntries {
			break
		}
	}
	return out
}

func (l *transferLog) scheduleWriteLocked() {
	if l.path == "" {
		return
	}
	l.saveGen++
	if l.writing {
		return
	}
	l.writing = true
	go l.writeLoop()
}

func (l *transferLog) writeLoop() {
	for {
		l.mu.Lock()
		if l.flushedGen >= l.saveGen {
			l.writing = false
			l.saveCond.Broadcast()
			l.mu.Unlock()
			return
		}
		gen := l.saveGen
		entries := l.entries
		cleared := l.cleared
		path := l.path
		onErr := l.onError
		l.mu.Unlock()

		var err error
		if cleared && len(entries) == 0 {
			err = os.Remove(path)
			if errors.Is(err, os.ErrNotExist) {
				err = nil
			}
		} else {
			err = writeTransferLogFile(path, entries)
		}
		if err != nil && onErr != nil {
			onErr(err)
		}

		l.mu.Lock()
		l.flushedGen = gen
		l.saveCond.Broadcast()
		l.mu.Unlock()
	}
}

func writeTransferLogFile(path string, entries []transferRecord) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data := entries
	if data == nil {
		data = []transferRecord{}
	}
	buf, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	buf = append(buf, '\n')
	return atomicfile.Write(path, buf, 0o600)
}

func (l *transferLog) flush() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for l.flushedGen < l.saveGen {
		l.saveCond.Wait()
	}
}

func (l *transferLog) append(r transferRecord) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock()
	if r.Channel == "web" {
		// The web peer handle doubles as a session cookie.
		r.PeerID = ""
	}
	if r.At <= 0 {
		r.At = now.UnixMilli()
	}
	if r.ID == "" {
		l.seq++
		r.ID = fmt.Sprintf("%d-%d", r.At, l.seq)
	}
	next := make([]transferRecord, 0, min(len(l.entries)+1, maxTransferLogEntries))
	next = append(next, r)
	next = append(next, l.entries...)
	l.entries = pruneTransferRecords(next, now)
	l.cleared = false
	l.scheduleWriteLocked()
	return nil
}

// list returns the current immutable snapshot slice without copying.
// Callers must treat the returned slice as read-only.
func (l *transferLog) list() []transferRecord {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock()
	cutoff := now.Add(-transferLogRetention).UnixMilli()
	for _, entry := range l.entries {
		if entry.At < cutoff {
			l.entries = pruneTransferRecords(l.entries, now)
			l.scheduleWriteLocked()
			break
		}
	}
	return l.entries
}

func (l *transferLog) clear() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = nil
	l.cleared = true
	l.scheduleWriteLocked()
	return nil
}

func (a *app) transferLogStore() *transferLog {
	a.transferLogOnce.Do(func() {
		dir := ""
		if a.cfg != nil && a.cfg.Path != "" {
			dir = filepath.Dir(a.cfg.Path)
		}
		l := newTransferLog(dir)
		l.mu.Lock()
		l.onError = func(err error) {
			if a.engine != nil && a.engine.Log != nil {
				a.engine.Log.Debug("写入收发记录失败", "err", err)
			}
		}
		l.mu.Unlock()
		a.transferLog = l
	})
	return a.transferLog
}

func (a *app) recordTransfer(r transferRecord) {
	_ = a.transferLogStore().append(r)
}

func (a *app) transferLogCard(c *ui.Context) {
	t := c.Theme()
	settingCardDisclosure(c, a.tr("收发记录"), &a.showTransferLog, func() {
		entries := a.transferLogStore().list()
		if len(entries) == 0 {
			a.confirmClearTransferLog = false
			ui.Text(c, a.tr("暂无收发记录")).FontSize(13).TextColor(t.TextMuted)
			return
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).AlignSelf(ui.Stretch).Children(func() {
			ui.Spacer(c)
			label := a.tr("清空记录")
			if a.confirmClearTransferLog {
				label = a.tr("确认清空")
			}
			if capsulePillButton(c, label, true, false).
				Tooltip(a.tr("保留最近 200 条、30 天内的元数据，不含文件内容")).Clicked() {
				if !a.confirmClearTransferLog {
					a.confirmClearTransferLog = true
				} else {
					a.confirmClearTransferLog = false
					_ = a.transferLogStore().clear()
				}
			}
			if a.confirmClearTransferLog && capsulePillButton(c, a.tr("取消"), false, false).Clicked() {
				a.confirmClearTransferLog = false
			}
		})
		limit := min(transferLogDisplayCap, len(entries))
		for i, rec := range entries[:limit] {
			if i > 0 {
				cardDivider(c)
			}
			a.transferLogRow(c, rec)
		}
	})
	if !a.showTransferLog {
		a.confirmClearTransferLog = false
	}
}

func (a *app) transferLogRow(c *ui.Context, rec transferRecord) {
	t := c.Theme()
	dirLabel := a.trf("发送", "Sent")
	if rec.Direction == "receive" {
		dirLabel = a.trf("接收", "Received")
	}
	icon := fileIcon
	if rec.IsFolder {
		icon = folderIcon
	}
	statusText, statusColor := "成功", t.Success
	switch rec.Status {
	case "partial":
		statusText, statusColor = a.trf("部分接收", "Partially accepted"), t.Warning
	case "offered":
		statusText, statusColor = "已推送到手机网页，等待下载", t.TextMuted
	case "error":
		statusText, statusColor = "失败", t.Danger
	case "cancelled":
		statusText, statusColor = "已取消", t.TextMuted
	case "unknown":
		statusText, statusColor = "结果未知", t.Warning
	}
	meta := dirLabel
	switch rec.Channel {
	case "localsend":
		meta += " · LocalSend"
	case "web":
		meta += " · " + a.tr("网页访问")
	}
	if rec.PeerName != "" {
		meta += " · " + rec.PeerName
	} else if rec.PeerID != "" {
		meta += " · " + displayName("", rec.PeerID)
	}
	if rec.Size > 0 {
		meta += " · " + formatBytes(rec.Size)
	}
	if rec.At > 0 {
		meta += " · " + time.UnixMilli(rec.At).Format("01-02 15:04")
	}
	title := rec.Name
	if title == "" {
		title = a.tr("文件")
	}
	if rec.Count > 1 {
		title = a.trf("%s（%d 项）", "%s (%d items)", title, rec.Count)
	}
	ui.Row(c.Key("tlog-" + rec.ID)).Gap(10).AlignItems(ui.Center).AlignSelf(ui.Stretch).Children(func() {
		ui.Icon(c, icon).FontSize(16).TextColor(t.TextMuted).Shrink(0)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(13).FontWeight(500).SingleLine().Tooltip(title)
			ui.Text(c, meta).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
		})
		lbl := statusLabel(c, a.tr(statusText), statusColor, false)
		if rec.Message != "" {
			lbl.Tooltip(a.tr(rec.Message))
		}
		if rec.Direction == "receive" && rec.Status == "complete" && rec.Path != "" {
			path := rec.Path
			if capsulePillButton(c, a.tr("定位"), false, false).Clicked() {
				go mygo.Shell.ShowItemInFolder(path)
			}
		}
	})
}
