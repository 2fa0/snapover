package main

import (
	"time"

	"github.com/2fa0/snapover/internal/history"
	"github.com/egoist/mygo"
)

const imageOpenTimeout = 10 * time.Second

// openSystemImage hands one staged PNG to the system viewer.
// Tests replace it so opening an image does not launch Preview.
var openSystemImage = openSystemImageWithOS

// previewFlyoutSize is the hover card in DIPs. A short work area shrinks the
// card; the picture then fits that card instead of scrolling.
func previewFlyoutSize(contentW, contentH, workW, workH int) (int, int) {
	w := max(260, contentW+24)
	h := contentH + 64
	if workW > 32 {
		w = min(w, workW-16)
	}
	if workH > 32 {
		h = min(h, workH-16)
	}
	return max(160, w), max(80, h)
}

func defaultImageSaveName(entry history.Entry) string {
	ts := entry.At
	if ts.IsZero() {
		ts = time.Now()
	}
	return "Snapover-" + ts.Local().Format("20060102-150405") + ".png"
}

func (a *app) saveImageAs(entry history.Entry, dialogParent *mygo.Window) {
	store := a.historyStore()
	title := a.tr("图片另存为")
	filterName := a.tr("PNG 图片")
	defaultName := defaultImageSaveName(entry)
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      dialogParent,
			Title:       title,
			DefaultPath: defaultName,
			Filters:     []mygo.FileFilter{{Name: filterName, Extensions: []string{"png"}}},
		})
		if err == nil && path == "" {
			return
		}
		if err == nil {
			err = store.SaveImage(entry.ID, path)
		}
		a.update(func() {
			if err != nil {
				a.flash = "保存图片失败，请重试"
				return
			}
			a.flash = "已保存图片"
		})
	}()
}
