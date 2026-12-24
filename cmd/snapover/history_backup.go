// 置顶备份的界面层。入口暂时下线，重做计划不随仓库发布；重做后
// 在 historyPage 恢复对 backupSettings 的调用即可，历史层能力未改动。
package main

import (
	"context"
	"fmt"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *app) backupSettings(c *ui.Context) {
	settingDisclosure(c, a.tr("置顶备份"), &a.showBackup, func() { a.backupControls(c) })
}

func (a *app) backupControls(c *ui.Context) {
	ui.Text(c, a.tr("按最新到最旧的顺序导出全部置顶记录。")).FontSize(12)

	ui.Row(c).Gap(8).Children(func() {
		if ui.Button(c, a.tr("导出置顶")).Disabled(a.backupBusy || a.historyCleanupPending != nil).Clicked() {
			a.choosePinnedBackup(false)
		}
		if ui.Button(c, a.tr("导入置顶")).Disabled(a.backupBusy || a.historyCleanupPending != nil).Clicked() {
			a.choosePinnedBackup(true)
		}
	})
	ui.Text(c, a.tr("备份包含置顶文本、图片和备注，不含文件正文；备份未加密，请妥善保管。导入会追加记录，容量不足时按历史规则清理未置顶内容。")).FontSize(12).TextColor(c.Theme().TextMuted)
	if a.backupBusy {
		ui.Text(c, a.tr("正在处理置顶备份…")).FontSize(12)
	}
	if a.backupMessage != "" {
		ui.Text(c, a.backupMessage).FontSize(12)
	}
}

func (a *app) choosePinnedBackup(importing bool) {
	if a.backupBusy {
		return
	}
	parent, store := a.win, a.historyStore()
	if store == nil {
		return
	}
	a.backupBusy, a.backupMessage = true, ""
	ctx := a.root
	if ctx == nil {
		ctx = context.Background()
	}
	exportTitle, importTitle := a.tr("导出置顶"), a.tr("导入置顶")
	completed, failed := a.tr("置顶备份已完成：%d 条"), a.tr("置顶备份未完成，已处理 %d 条：%s")
	splitCompleted := a.tr("置顶备份已完成：%d 条，%d 个文件；导入时请选择所有分卷")
	go func() {
		var path string
		var paths []string
		var err error
		if importing {
			paths, err = mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: parent, Title: importTitle, Multiple: true})
			if len(paths) > 0 {
				path = paths[0]
			}
		} else {
			path, err = mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: parent, Title: exportTitle, DefaultPath: "Snapover-pins.zip"})
		}
		n, parts := 0, 1
		if err == nil && path != "" {
			if importing {
				for _, p := range paths {
					var count int
					count, err = store.ImportPinned(ctx, p)
					n += count
					if err != nil {
						break
					}
				}
			} else {
				n, parts, err = store.ExportPinnedParts(ctx, path)
			}
		}
		a.update(func() {
			a.backupBusy = false
			if err != nil {
				a.backupMessage = fmt.Sprintf(failed, n, err.Error())
			} else if path != "" && parts > 1 {
				a.backupMessage = fmt.Sprintf(splitCompleted, n, parts)
			} else if path != "" {
				a.backupMessage = fmt.Sprintf(completed, n)
			}
			if importing {
				a.refreshEntries()
			}
		})
	}()
}
