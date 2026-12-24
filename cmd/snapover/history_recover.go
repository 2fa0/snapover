package main

import (
	"path/filepath"

	"github.com/2fa0/snapover/internal/history"
	"github.com/egoist/mygo/ui"
)

func (a *app) historyStore() *history.Store {
	a.histMu.RLock()
	store := a.hist
	a.histMu.RUnlock()
	return store
}

func (a *app) setHistoryStore(store *history.Store) {
	a.histMu.Lock()
	a.hist = store
	a.histMu.Unlock()
}

func (a *app) historyUnavailable(c *ui.Context) bool {
	store := a.historyStore()
	if store == nil || store.Disabled() == nil {
		return false
	}
	t := c.Theme()
	ui.Text(c, a.tr("历史不可用，连接、发送和设置仍可使用。")).FontSize(12).TextColor(t.TextMuted)
	ui.Text(c, a.tr(store.Disabled().Error())).FontSize(12).TextColor(t.Danger)
	ui.Text(c, a.tr("损坏文件会原样保留，确认后才移到一旁并重建。")).FontSize(12).TextColor(t.TextMuted)
	if ui.Button(c, a.tr("移到一旁并重建")).Disabled(a.historyRecovering || a.historyCleanupPending != nil).Clicked() {
		a.recoverHistory()
	}
	if a.historyCapacityError != "" {
		ui.Text(c, a.tr(a.historyCapacityError)).FontSize(12).TextColor(t.Danger)
	}
	return true
}

func (a *app) recoverHistory() {
	store := a.historyStore()
	if store == nil || store.Disabled() == nil || a.historyCleanupPending != nil || a.historyRecovering {
		return
	}
	dir := store.Dir()
	var maxMB int
	if a.cfg != nil {
		maxMB = a.cfg.Values.HistoryMaxMB
	}
	if a.root == nil {
		a.finishRecoverHistory(dir, maxMB)
		return
	}
	a.historyRecovering = true
	go func() {
		quarantined, next, capErr, err := runRecoverHistory(dir, maxMB)
		a.update(func() {
			a.historyRecovering = false
			a.applyRecoveredHistory(quarantined, next, capErr, err)
			if a.win != nil {
				a.win.Invalidate()
			}
		})
	}()
}

func (a *app) finishRecoverHistory(dir string, maxMB int) {
	quarantined, next, capErr, err := runRecoverHistory(dir, maxMB)
	a.applyRecoveredHistory(quarantined, next, capErr, err)
}

func runRecoverHistory(dir string, maxMB int) (quarantined string, next *history.Store, capErr error, err error) {
	quarantined, err = history.Quarantine(dir)
	if err != nil {
		return "", nil, nil, err
	}
	next, err = history.Open(dir)
	if err != nil {
		return quarantined, history.Unavailable(dir, err), nil, err
	}
	if maxMB > 0 {
		capErr = next.SetCapacity(int64(maxMB) << 20)
	}
	return quarantined, next, capErr, nil
}

func (a *app) applyRecoveredHistory(quarantined string, next *history.Store, capErr, err error) {
	if err != nil {
		if quarantined == "" {
			a.historyCapacityError = "无法移开损坏历史：" + err.Error()
			return
		}
		a.setHistoryStore(next)
		a.historyCapacityError = "重建历史失败：" + err.Error()
		return
	}
	a.setHistoryStore(next)
	a.refreshEntries()
	if capErr != nil {
		a.historyCapacityError = "历史上限未能应用：" + capErr.Error()
	} else {
		a.historyCapacityError = ""
	}
	a.status = "已将损坏历史移到 " + filepath.Base(quarantined)
}
