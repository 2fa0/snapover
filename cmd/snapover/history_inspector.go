package main

import (
	"fmt"
	"time"

	"github.com/2fa0/snapover/internal/clip"
	"github.com/2fa0/snapover/internal/history"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// historyListRow is one virtual row in the main window's grouped history list:
// entryIdx < 0 marks a sticky section header whose title lives in header.
type historyListRow struct {
	header   string
	entryIdx int
}

const (
	historyDualMinWidth = 620
	historyInspectorW   = 296
	historyInspectorWW  = 340
)

func buildHistoryRows(entries []history.Entry, showPinnedHeader bool, now time.Time) []historyListRow {
	if len(entries) == 0 {
		return nil
	}
	localNow := now.In(time.Local)
	today := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, time.Local)
	yesterday := today.AddDate(0, 0, -1)

	rows := make([]historyListRow, 0, len(entries)+4)
	lastGroup := ""
	for i, entry := range entries {
		group := historyTimeGroup(entry, showPinnedHeader, today, yesterday)
		if group != "" && group != lastGroup {
			rows = append(rows, historyListRow{header: group, entryIdx: -1})
			lastGroup = group
		}
		rows = append(rows, historyListRow{entryIdx: i})
	}
	return rows
}

func historyTimeGroup(entry history.Entry, showPinnedHeader bool, today, yesterday time.Time) string {
	if entry.Pinned {
		if showPinnedHeader {
			return "置顶"
		}
		return ""
	}
	at := entry.At.In(time.Local)
	day := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, time.Local)
	switch {
	case !day.Before(today):
		return "今天"
	case !day.Before(yesterday):
		return "昨天"
	default:
		return "更早"
	}
}

func historyRowForEntry(rows []historyListRow, entryIdx int) int {
	if entryIdx < 0 {
		return -1
	}
	for i, row := range rows {
		if row.entryIdx == entryIdx {
			return i
		}
	}
	return -1
}

// syncHistoryListSelection bridges a.histSel (index into shown) with
// a.histListRawSel (index into grouped rows containing sticky headers).
func (a *app) syncHistoryListSelection(rows []historyListRow) {
	if a.histSel != a.histLastSel {
		a.histListRawSel = historyRowForEntry(rows, a.histSel)
		a.histLastSel = a.histSel
		return
	}
	raw := a.histListRawSel
	if a.histSel >= 0 && raw >= 0 && raw < len(rows) && rows[raw].entryIdx == a.histSel {
		return
	}
	if a.histSel >= 0 {
		a.histListRawSel = historyRowForEntry(rows, a.histSel)
		if a.histListRawSel < 0 {
			a.histSel = -1
			a.histLastSel = -1
		}
		return
	}
	a.histListRawSel = -1
	a.histSel = -1
	a.histLastSel = -1
}

func (a *app) applyHistoryRawSelection(rows []historyListRow) {
	raw := a.histListRawSel
	if raw < 0 || raw >= len(rows) || rows[raw].entryIdx < 0 {
		a.histSel = -1
		a.histLastSel = -1
		return
	}
	a.histSel = rows[raw].entryIdx
	a.histLastSel = a.histSel
}

type inspectorPreview struct {
	id      string
	loading bool
	request *struct{ id string }
	bmp     *ui.Bitmap
	text    *editor.State
	more    bool
	files   history.FilePreview
	err     error
}

func (a *app) clearInspectorPreview() {
	a.inspector = inspectorPreview{}
}

func (a *app) ensureInspectorPreview(entry history.Entry) {
	if a.inspector.id == entry.ID {
		return
	}
	store := a.historyStore()
	if store == nil {
		return
	}
	req := &struct{ id string }{entry.ID}
	a.inspector = inspectorPreview{
		id:      entry.ID,
		loading: true,
		request: req,
	}
	isText := entry.Kind == string(clip.KindText)
	isFiles := entry.Kind == string(clip.KindFiles)
	id := entry.ID
	go func() {
		var bmp *ui.Bitmap
		var text string
		var files history.FilePreview
		var more bool
		var err error
		switch {
		case isFiles:
			files, err = store.FilePreview(id)
		case isText:
			text, more, err = store.TextPreview(id)
		default:
			bmp, err = previewBitmap(store, id)
		}
		mygo.RunOnMain(func() {
			if a.quitting || a.win == nil || a.page != pageHistory || a.inspector.request != req {
				return
			}
			a.inspector.loading = false
			a.inspector.err = err
			a.inspector.more = more
			a.inspector.files = files
			a.inspector.bmp = bmp
			if isText && err == nil {
				a.inspector.text = newPickTextEditor(text, a.tr("文本预览"), pickTextLanguage(text))
			}
			a.win.Invalidate()
		})
	}()
}

func (a *app) historyInspectorWidth(innerW float32) float32 {
	if innerW >= 840 {
		return historyInspectorWW
	}
	return historyInspectorW
}

func (a *app) historyInspectorPane(c *ui.Context, t *ui.Theme, width float32) bool {
	var textFocused bool
	card := ui.Column(c.Key("history-inspector")).Width(width).Shrink(0).FillHeight().
		Radius(12).Border(1, t.Border).Background(t.Surface).Clip()
	entry, hasSelected := a.selected()
	card.Children(func() {
		if !hasSelected {
			ui.Column(c).Grow(1).FillWidth().Padding(24).Center().Children(func() {
				emptyState(c, historyIcon, a.tr("选择一条记录预览"), "", nil)
			})
			cardDivider(c)
			ui.Column(c).Padding(12, 14).Gap(8).Shrink(0).AlignSelf(ui.Stretch).Children(func() {
				a.historyActionButtons(c, t, entry, false, true)
			})
			return
		}
		a.ensureInspectorPreview(entry)

		// Preview body.
		ui.Column(c).Grow(1).MinHeight(0).FillWidth().Padding(14).Gap(10).Children(func() {
			if entry.Kind == string(clip.KindText) {
				if swatch, ok := parseHistoryColor(entry.Text); ok {
					ui.Box(c).Height(56).Shrink(0).FillWidth().Radius(8).
						Background(swatch).Border(1, t.Border.Alpha(0.85))
				}
			}
			stage := ui.Column(c).Grow(1).MinHeight(0).FillWidth().Padding(10).Radius(8).
				Background(t.Background).Border(1, t.Border.Alpha(0.65)).Clip()
			stage.Children(func() {
				switch {
				case a.inspector.loading:
					ui.Column(c).Grow(1).FillWidth().Padding(8).Gap(10).Children(func() {
						if entry.Kind == string(clip.KindImage) {
							skeleton(c, 0, 140, 6).Grow(1)
						} else {
							skeletonRows(c, 5)
						}
					})
				case entry.Kind == string(clip.KindFiles):
					a.pickFilePreview(c, a.inspector.files, a.inspector.err)
				case entry.Kind == string(clip.KindText):
					preview := a.pickTextPreview(c, a.inspector.text, a.inspector.err)
					textFocused = preview.Valid() && preview.Focused()
				case a.inspector.bmp == nil || a.inspector.err != nil:
					ui.Column(c).Grow(1).FillWidth().Center().Padding(12).Children(func() {
						ui.Text(c, a.tr("图片预览加载失败，请重新悬停重试")).FontSize(12).TextColor(t.TextMuted).TextAlign(ui.Center)
					})
				default:
					ui.Image(c, a.inspector.bmp).Grow(1).Shrink(1).FillWidth().Fit(ui.Contain)
				}
			})

			if entry.Pinned && entry.Note != "" {
				prefix := "备注："
				if a.isEN() {
					prefix = "Note: "
				}
				ui.Text(c, prefix+entry.Note).FontSize(12).TextColor(t.TextMuted).MaxLines(2)
			}

			// Compact metadata + quick-view tools on separate lines so long
			// source labels never crowd the full-text button.
			ui.Column(c).Gap(4).AlignSelf(ui.Stretch).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).AlignSelf(ui.Stretch).Children(func() {
					ui.Text(c, a.inspectorMetaLine(entry)).FontSize(11).TextColor(t.TextMuted).
						FontFeatures("tnum").SingleLine().Grow(1).MinWidth(0)
					a.inspectorQuickTools(c, t, entry)
				})
				ui.Row(c).Gap(5).AlignItems(ui.Center).AlignSelf(ui.Stretch).Children(func() {
					if entry.Pinned {
						ui.Icon(c, pinIcon).FontSize(11).TextColor(t.TextMuted).Shrink(0)
					}
					ui.Text(c, a.tr(relTime(entry.At))).FontSize(11).TextColor(t.TextMuted).
						FontFeatures("tnum").SingleLine().Shrink(0)
					if entry.Dir == history.DirRemote || entry.SourceApp != "" || (entry.Kind == string(clip.KindText) && func() bool { _, ok := parseHistoryURLHost(entry.Text); return ok }()) {
						ui.Text(c, "·").FontSize(11).TextColor(t.TextMuted).Shrink(0)
						a.historySource(c, entry, t.TextMuted, 11)
					}
				})
			})
		})

		cardDivider(c)

		// Action footer kept right beneath the preview.
		ui.Column(c).Padding(12, 14).Gap(8).Shrink(0).AlignSelf(ui.Stretch).Children(func() {
			a.historyActionButtons(c, t, entry, true, true)
		})
	})
	return textFocused
}

func (a *app) inspectorMetaLine(entry history.Entry) string {
	switch entry.Kind {
	case string(clip.KindImage):
		return fmt.Sprintf("%d × %d · %s", entry.Width, entry.Height, formatSize(entry.Size))
	case string(clip.KindFiles):
		if entry.Folder || entry.FileCount > 1 {
			return fmt.Sprintf(a.tr("%d 项"), entry.FileCount) + " · " + formatSize(entry.Size)
		}
		return formatSize(entry.Size)
	default:
		meta := formatSize(entry.Size)
		if a.inspector.more {
			meta = a.tr(meta + " · 还有更多内容")
		}
		return meta
	}
}

func (a *app) inspectorQuickTools(c *ui.Context, t *ui.Theme, entry history.Entry) {
	iconBtn := func(key string, icon *ui.SVG, tip string, disabled bool) bool {
		b := ui.ButtonBase(c.Key(key)).Label(tip).Tooltip(tip).
			Size(26, 26).Radius(999).Center().Disabled(disabled).TextColor(t.TextMuted)
		if disabled {
			b.TextColor(t.TextMuted.Alpha(0.55))
		} else {
			b.Cursor(ui.CursorPointer)
			if b.Pressed() {
				b.Background(t.SurfacePressed).TextColor(t.Text)
			} else if b.Hovered() {
				b.Background(t.SurfaceHover).TextColor(t.Text)
			}
		}
		b.Children(func() { ui.Icon(c, icon).FontSize(14) })
		return b.Clicked()
	}

	switch entry.Kind {
	case string(clip.KindText):
		if a.inspector.loading {
			return
		}
		if a.inspector.more {
			if capsulePillButton(c, a.tr("查看全文"), false, a.pickLoading).Clicked() && a.win != nil {
				a.loadHistoryText(entry.ID)
			}
			return
		}
		tip := a.tr("放大查看")
		if a.pickLoading {
			tip = a.tr("正在加载…")
		}
		if iconBtn("ins-zoom-text", previewZoomIcon, tip, a.pickLoading) && a.win != nil {
			a.loadHistoryText(entry.ID)
		}
	case string(clip.KindImage):
		ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
			if iconBtn("ins-save", previewSaveIcon, a.tr("另存为…"), false) {
				a.saveImageAs(entry, a.win)
			}
			if iconBtn("ins-zoom", previewZoomIcon, a.tr("放大查看"), false) {
				a.openImageViewer(entry)
			}
		})
	case string(clip.KindFiles):
		if len(entry.FilePaths) > 0 || len(entry.PinFiles) > 0 {
			if iconBtn("ins-reveal", folderIcon, a.tr(revealFileLabel()), false) {
				a.revealHistoryFile(entry)
			}
		}
	}
}

// historyActionButtons renders Copy + grouped Pin/Note/Delete controls for
// either the Inspector footer (compact icon capsule) or the single-column bottom bar.
func (a *app) historyActionButtons(c *ui.Context, t *ui.Theme, selectedEntry history.Entry, hasSelected, inInspector bool) {
	copyDisabled := !hasSelected || a.historyPaste != nil || a.pasteWorker != nil || a.historyCleanupPending != nil
	ui.Row(c).Gap(8).AlignItems(ui.Center).AlignSelf(ui.Stretch).Children(func() {
		if capsulePrimaryButton(c, tabCopyIcon, a.tr("复制"), copyDisabled).Clicked() {
			a.pasteHistory()
		}
		if inInspector {
			ui.Spacer(c)
		}
		capsuleToolbar(c, a.tr("记录操作"), func() {
			label := "置顶"
			if hasSelected && selectedEntry.Pinned {
				label = "取消置顶"
			}
			disabled := !hasSelected || a.historyCleanupPending != nil
			pinLabel := a.tr(label)
			noteLabel := "设置备注"
			if hasSelected && selectedEntry.Note != "" {
				noteLabel = "修改备注"
			}
			if inInspector {
				if press(capsuleActionButton(c, "pin", pinIcon, "", disabled, false).Label(a.tr(label + "当前记录")).Tooltip(pinLabel)).Clicked() {
					a.pinSelected()
				}
				if hasSelected && selectedEntry.Pinned {
					if press(capsuleActionButton(c, "note", tabNoteIcon, "", a.historyCleanupPending != nil, false).Label(a.tr("设置当前记录备注")).Tooltip(a.tr(noteLabel))).Clicked() {
						a.beginEditNote(selectedEntry, false)
					}
				}
				if press(capsuleActionButton(c, "delete", tabTrashIcon, "", disabled, !disabled).Label(a.tr("删除")).Tooltip(a.tr("删除"))).Clicked() {
					a.deleteSelected()
				}
				return
			}
			if press(capsuleActionButton(c, "pin", pinIcon, pinLabel, disabled, false).Label(a.tr(label + "当前记录"))).Clicked() {
				a.pinSelected()
			}
			if hasSelected && selectedEntry.Pinned {
				if press(capsuleActionButton(c, "note", tabNoteIcon, a.tr(noteLabel), a.historyCleanupPending != nil, false).Label(a.tr("设置当前记录备注"))).Clicked() {
					a.beginEditNote(selectedEntry, false)
				}
			}
			if press(capsuleActionButton(c, "delete", tabTrashIcon, a.tr("删除"), disabled, !disabled)).Clicked() {
				a.deleteSelected()
			}
		})
		if !inInspector {
			ui.Spacer(c)
			if a.flash != "" {
				ui.Text(c, a.tr(a.flash)).FontSize(12).TextColor(t.TextMuted).SingleLine()
			}
		}
	})
	if inInspector && a.flash != "" {
		ui.Text(c, a.tr(a.flash)).FontSize(11).TextColor(t.TextMuted).MaxLines(2)
	}
}
