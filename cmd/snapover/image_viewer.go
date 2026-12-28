package main

// Adapted from Lobe MyGo's ImageViewer (MIT, Copyright 2026 LobeHub). See
// licenses/lobe-mygo.txt for the source and the license. The window, the
// decode and the memory bound are Snapover's: one viewer at a time, one
// bounded bitmap, released when the window closes.

import (
	"context"
	"fmt"
	"image"
	"math"

	"github.com/2fa0/snapover/internal/clip"
	"github.com/2fa0/snapover/internal/history"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	// viewerMaxPixels bounds what the viewer keeps decoded. A 5K screenshot
	// decodes whole, over it the picture is scaled down: the window shows a
	// small share of it anyway, and four bytes a pixel of an original is
	// what a utility of this size cannot hold while it sits open.
	viewerMaxPixels = 10_000_000
	// viewerMargin is the room the picture keeps from the window's edges when
	// it is fitted; viewerBottomInset reserves room for the floating toolbar.
	viewerMargin      = 24
	viewerBottomInset = 64
	// viewerMaxZoom is how far it enlarges beyond fitting, and viewerStep what
	// a click of the buttons or a turn of the wheel does.
	viewerMaxZoom = 8
	viewerStep    = 1.5
	// viewerWheelZoom is how fast a pinch zooms, and viewerWheelStep what one
	// notch of a mouse wheel does: a trackpad pans, and its pinches zoom.
	viewerWheelZoom = 0.0025
	viewerWheelStep = 1.15
)

var viewerOpenIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor"><path stroke-linecap="round" stroke-linejoin="round" d="M13.5 6H5.25A2.25 2.25 0 0 0 3 8.25v10.5A2.25 2.25 0 0 0 5.25 21h10.5A2.25 2.25 0 0 0 18 18.75V10.5m-10.5 6L21 3m0 0h-5.25M21 3v5.25"/></svg>`))

type imageViewerState struct {
	app    *app
	id     string
	win    *mygo.Window
	ctx    context.Context
	cancel context.CancelFunc

	bmp     *ui.Bitmap
	width   int
	height  int
	err     string
	note    string
	opening bool

	// scale is how much larger than fitted the picture shows; panX and panY
	// move it from the middle of the window.
	scale      float32
	panX, panY float32
	dpi        float32
	dpiKnown   bool
	dragging   bool
	dragX      float32
	dragY      float32
	dragPanX   float32
	dragPanY   float32

	// viewX, viewY, viewW and viewH are the room the picture has, as of the last frame.
	viewX, viewY, viewW, viewH float32
	barW, barH                 float32
	// request names the decode that is running, so that a closed window never
	// paints a late one; openRequest does the same for handing the original to
	// the system viewer.
	request     *struct{ id string }
	openRequest *struct{}
	closed      bool
}

func newImageViewer(a *app, id string) *imageViewerState {
	parent := a.root
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	return &imageViewerState{app: a, id: id, ctx: ctx, cancel: cancel, scale: 1, dpi: 1}
}

// openImageViewer shows an image at the size the user asks for, in a window
// of its own, and hands the system viewer the original on request.
func (a *app) openImageViewer(entry history.Entry) {
	// Whatever hover preview led here has served its purpose: the window
	// shows the picture now.
	a.closePickPreview()
	a.closeImageViewer()
	v := newImageViewer(a, entry.ID)
	var win *mygo.Window
	win = mygo.NewWindow(a.placeOnWorkingDisplay(mygo.WindowOptions{
		Title:             a.tr("图片预览"),
		Width:             900,
		Height:            680,
		MinWidth:          360,
		MinHeight:         240,
		TitleBarStyle:     mygo.TitleBarHidden,
		HideWindowButtons: true,
		Hidden:            true,
		UseContentSize:    true,
		Content:           appView(func(c *ui.Context) { v.view(c) }),
	}))
	// An empty menu overrides the application menu; nil inherits it on Windows.
	win.SetMenu(mygo.NewMenu(nil))
	v.win = win
	a.imageViewer = v
	win.OnClosed(func() {
		v.release()
		if a.imageViewer == v {
			a.imageViewer = nil
		}
	})
	win.Show()
	win.Focus()
	a.loadViewerImage(v)
}

func (a *app) closeImageViewer() {
	v := a.imageViewer
	if v == nil {
		return
	}
	a.imageViewer = nil
	v.release()
	if v.win != nil {
		v.win.Close()
	}
}

// release drops the pixels and turns away anything still on its way: a closed
// viewer holds no image and launches nothing.
func (v *imageViewerState) release() {
	if v.cancel != nil {
		v.cancel()
	}
	hadBitmap := v.bmp != nil
	v.bmp = nil
	v.request = nil
	v.closed, v.openRequest = true, nil
	if hadBitmap {
		clip.ReclaimIdleMemory()
	}
}

func (a *app) loadViewerImage(v *imageViewerState) {
	if v.closed || v.bmp != nil || v.request != nil {
		return
	}
	if a.viewerWork == nil {
		a.viewerWork = make(chan struct{}, 1)
	}
	request := &struct{ id string }{v.id}
	v.request = request
	store, work, ctx := a.historyStore(), a.viewerWork, v.ctx
	go func() {
		// A canceled decode may still be returning from disk or PNG decoding.
		// A replacement waits for it instead of starting another full decode.
		select {
		case work <- struct{}{}:
		case <-ctx.Done():
			return
		}
		defer func() { <-work }()
		if ctx.Err() != nil {
			return
		}
		img, err := store.Image(v.id)
		if ctx.Err() != nil {
			return
		}
		var bmp *ui.Bitmap
		message := ""
		if err == nil {
			img = boundedViewerImage(img)
			bmp = ui.NewBitmap(imageForDisplay(img))
		} else {
			message = "图片读取失败，请重新复制后再试"
		}
		mygo.RunOnMain(func() {
			v.finishImageLoad(request, bmp, message)
		})
	}()
}

func (v *imageViewerState) finishImageLoad(request *struct{ id string }, bmp *ui.Bitmap, message string) {
	if v.closed || v.ctx.Err() != nil || v.request != request {
		return
	}
	v.request = nil
	v.bmp, v.err = bmp, message
	if bmp != nil {
		v.width, v.height = bmp.Size()
		v.clampPan()
	}
	if v.win != nil {
		v.win.Invalidate()
	}
}

// boundedViewerImage scales a picture down to viewerMaxPixels. The decode of
// the original is what the clipboard already allows itself; what it keeps is
// this bound.
func boundedViewerImage(img image.Image) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 1 || h < 1 || w*h <= viewerMaxPixels {
		return img
	}
	by := math.Sqrt(float64(w) * float64(h) / viewerMaxPixels)
	tw, th := max(1, int(float64(w)/by)), max(1, int(float64(h)/by))
	return clip.ScaleApproxBiLinear(img, tw, th)
}

// natural is the picture's size in DIPs at one image pixel to one device
// pixel, which is what "actual size" shows.
func (v *imageViewerState) natural() (w, h float32) {
	if v.width <= 0 || v.height <= 0 {
		return 0, 0
	}
	dpi := v.dpi
	if dpi <= 0 {
		dpi = 1
	}
	return float32(v.width) / dpi, float32(v.height) / dpi
}

func (v *imageViewerState) bottomReserve() float32 {
	if v.barH > 0 {
		return max(viewerBottomInset, v.barH+28)
	}
	return viewerBottomInset
}

// fitScale is how much the picture shrinks to fit the window, and 1 for one
// that fits as it is: a small picture is not blown up to fill the window.
func (v *imageViewerState) fitScale() float32 {
	nw, nh := v.natural()
	if nw <= 0 || nh <= 0 || v.viewW <= 0 || v.viewH <= 0 {
		return 1
	}
	availW := max(v.viewW-2*viewerMargin, 1)
	availH := max(v.viewH-viewerMargin-v.bottomReserve(), 1)
	return min(max(availW/nw, 1e-4), max(availH/nh, 1e-4), 1)
}

// shown is the picture's size in the window, and the share of its pixels it
// shows, which "actual size" brings to 1.
func (v *imageViewerState) shown() (w, h, share float32) {
	nw, nh := v.natural()
	fit := v.fitScale()
	w, h = nw*fit*v.scale, nh*fit*v.scale
	return w, h, fit * v.scale
}

func (v *imageViewerState) clampPan() {
	w, h, _ := v.shown()
	maxX := max(0, (w-v.viewW)/2)
	v.panX = min(max(v.panX, -maxX), maxX)
	reserve := v.bottomReserve()
	safeH := max(v.viewH-reserve, 1)
	if h > safeH {
		minY := v.viewH/2 - reserve - h/2
		maxY := (h - v.viewH) / 2
		v.panY = min(max(v.panY, minY), maxY)
		return
	}
	// Keep fitted or slightly zoomed images above the floating bottom bar
	// without shifting smaller pictures that already sit clear of it.
	v.panY = max(-(v.viewH-h)/2, min(0, v.viewH/2-reserve-h/2))
}

func (v *imageViewerState) maxScale() float32 {
	fit := v.fitScale()
	if fit <= 0 {
		return viewerMaxZoom
	}
	return max(viewerMaxZoom, 1/fit)
}

// zoomTo enlarges around the point at x, y, which keeps what is under the
// pointer where it is, as a pinch does.
func (v *imageViewerState) zoomTo(scale, x, y float32) {
	scale = min(max(scale, 1), v.maxScale())
	if scale == v.scale {
		return
	}
	oldW, oldH, _ := v.shown()
	cx, cy := v.viewW/2+v.panX, v.viewH/2+v.panY
	kx, ky := (x-cx)/max(oldW, 1), (y-cy)/max(oldH, 1)
	v.scale = scale
	newW, newH, _ := v.shown()
	v.panX = x - v.viewW/2 - kx*newW
	v.panY = y - v.viewH/2 - ky*newH
	v.clampPan()
}

func (v *imageViewerState) zoomBy(factor float32) {
	v.zoomTo(v.scale*factor, v.viewW/2+v.panX, v.viewH/2+v.panY)
}

func (v *imageViewerState) fit() {
	v.scale, v.panX, v.panY = 1, 0, 0
	v.clampPan()
}

func (v *imageViewerState) actual() {
	fit := v.fitScale()
	if fit <= 0 {
		return
	}
	v.zoomTo(1/fit, v.viewW/2+v.panX, v.viewH/2+v.panY)
}

// toggleFit switches between the fitted picture and its own pixels, as a
// double click does in a viewer.
func (v *imageViewerState) toggleFit() {
	if v.scale > 1.001 {
		v.fit()
		return
	}
	v.actual()
}

func (v *imageViewerState) input(c *ui.Context, ev ui.InputEvent) bool {
	if v.bmp == nil {
		return false
	}
	switch ev.Kind {
	case ui.InputZoom:
		v.zoomTo(v.scale*ev.Scale, ev.X, ev.Y)
		c.Invalidate()
		return true
	case ui.InputScroll:
		if ev.Mods&(ui.Ctrl|ui.Cmd) != 0 || !ev.Precise {
			// A wheel turns in notches, which come as lines rather than
			// pixels: one notch is one step, and a pinch a share of its own.
			factor := float32(math.Exp(-float64(ev.DY) * viewerWheelZoom))
			if !ev.Precise {
				switch {
				case ev.DY > 0:
					factor = 1 / viewerWheelStep
				case ev.DY < 0:
					factor = viewerWheelStep
				}
			}
			v.zoomTo(v.scale*factor, ev.X, ev.Y)
		} else {
			// A trackpad pans, as it does in a picture: the view follows the
			// fingers.
			v.panX -= ev.DX
			v.panY -= ev.DY
			v.clampPan()
		}
		c.Invalidate()
		return true
	case ui.InputPointerDown:
		if ev.Button != 0 {
			return false
		}
		if ev.Clicks >= 2 {
			v.toggleFit()
			c.Invalidate()
			return true
		}
		w, h, _ := v.shown()
		if w <= v.viewW && h <= v.viewH {
			// Nothing to drag while the whole picture shows.
			return false
		}
		v.dragging = true
		v.dragX, v.dragY = ev.X, ev.Y
		v.dragPanX, v.dragPanY = v.panX, v.panY
		c.Invalidate()
		return true
	case ui.InputPointerMove:
		if !v.dragging {
			return false
		}
		v.panX = v.dragPanX + ev.X - v.dragX
		v.panY = v.dragPanY + ev.Y - v.dragY
		v.clampPan()
		c.Invalidate()
		return true
	case ui.InputPointerUp:
		if !v.dragging {
			return false
		}
		v.dragging = false
		c.Invalidate()
		return true
	}
	return false
}

func (v *imageViewerState) view(c *ui.Context) {
	t := c.Theme()
	if c.Shortcut(0, ui.KeyEscape) {
		if v.win != nil {
			v.win.Close()
		}
		return
	}
	if c.Shortcut(0, ui.KeyMinus) {
		v.zoomBy(1 / viewerStep)
		c.Invalidate()
	}
	if c.Shortcut(0, ui.KeyEqual) {
		v.zoomBy(viewerStep)
		c.Invalidate()
	}
	ui.Box(c).Fill().Children(func() {
		viewport := ui.Box(c.Key("viewport")).Fill().Clip().Background(t.Background)
		if box := viewport.Bounds(); box.W > 0 && box.H > 0 {
			if v.viewX != box.X || v.viewY != box.Y || v.viewW != box.W || v.viewH != box.H {
				v.viewX, v.viewY, v.viewW, v.viewH = box.X, box.Y, box.W, box.H
				// A resized window keeps the picture inside it.
				v.clampPan()
			}
		} else {
			c.Invalidate()
		}
		// The painter knows how many device pixels a DIP is, which is what
		// makes "actual size" the picture's own pixels rather than a guess.
		viewport.Draw(func(p *ui.Painter, r ui.Rect) {
			if scale := p.Scale(); scale > 0 && (!v.dpiKnown || scale != v.dpi) {
				v.dpi, v.dpiKnown = scale, true
			}
		})
		grabbing := v.dragging
		if w, h, _ := v.shown(); w > v.viewW || h > v.viewH {
			if grabbing {
				viewport.Cursor(ui.CursorGrabbing)
			} else {
				viewport.Cursor(ui.CursorGrab)
			}
		}
		viewport.HandleInput(func(ev ui.InputEvent) bool { return v.input(c, ev) })
		viewport.Children(func() {
			switch {
			case v.err != "":
				ui.Column(c).Fill().Center().Children(func() {
					ui.Text(c, v.app.tr(v.err)).TextColor(t.TextMuted)
				})
			case v.bmp == nil:
				ui.Column(c).Fill().Center().Children(func() {
					ui.Text(c, v.app.tr("正在加载图片…")).TextColor(t.TextMuted)
				})
			default:
				// Placed rather than centered: past fitting, the picture is
				// larger than the room it has, and where it sits is the pan.
				w, h, _ := v.shown()
				ui.Image(c, v.bmp).Absolute().
					Left((v.viewW-w)/2 + v.panX).Top((v.viewH-h)/2 + v.panY).
					Width(w).Height(h).IgnoreInput(true)
			}
		})
		dragW := min(float32(96), max(v.viewW-96, 48))
		dragHandle := ui.Row(c.Key("drag-bar")).Absolute().Top(0).Left((v.viewW - dragW) / 2).
			Width(dragW).Height(18).Center().DragWindow()
		dragHandle.Children(func() {
			ui.Box(c).Size(36, 4).Radius(2).Background(t.TextMuted.Alpha(0.28))
		})
		v.closeButton(c)
		v.toolbar(c)
	})
}

func (v *imageViewerState) closeButton(c *ui.Context) {
	t := c.Theme()
	b := ui.ButtonBase(c.Key("close")).Label(v.app.tr("关闭")).Tooltip(v.app.tr("关闭")).
		Absolute().Top(12).Right(12).Size(28, 28).Radius(14).Center().
		Background(t.Surface.Alpha(0.9)).Border(1, t.Border).
		Shadow(0, 2, 8, 0, ui.RGBA(0, 0, 0, 0.12)).
		Cursor(ui.CursorPointer)
	fg := t.TextMuted
	if b.Pressed() {
		b.Background(t.SurfacePressed)
		fg = t.Text
	} else if b.Hovered() {
		b.Background(t.SurfaceHover)
		fg = t.Text
	}
	if b.Clicked() && v.win != nil {
		v.win.Close()
	}
	b.Children(func() {
		ui.Icon(c, toastCloseIcon).FontSize(14).TextColor(fg)
	})
}

func (v *imageViewerState) toolbar(c *ui.Context) {
	t := c.Theme()
	_, _, share := v.shown()
	// Before the first paint the screen's scale is unknown, and a share of
	// the picture's pixels would be a guess: show nothing rather than a
	// number that changes a frame later.
	percent := ""
	if v.bmp != nil && v.dpiKnown {
		percent = fmt.Sprintf("%d%%", max(int(math.Round(float64(share)*100)), 1))
	}
	zoomOutDisabled := v.bmp == nil || v.scale <= 1
	zoomInDisabled := v.bmp == nil || v.scale >= v.maxScale()
	fitActive := v.bmp != nil && v.scale <= 1.001
	actualActive := v.bmp != nil && math.Abs(float64(share)-1) < 0.005

	iconButton := func(key, glyph, label string, disabled bool, onClick func()) {
		b := ui.ButtonBase(c.Key(key)).Label(label).Tooltip(label).
			Size(26, 26).Radius(6).Center().
			Disabled(disabled).FontSize(13).TextColor(t.Text)
		if disabled {
			b.TextColor(t.TextMuted.Alpha(0.55))
		} else {
			b.Cursor(ui.CursorPointer)
			if b.Pressed() {
				b.Background(t.SurfacePressed)
			} else if b.Hovered() {
				b.Background(t.SurfaceHover)
			}
		}
		if b.Clicked() {
			onClick()
		}
		b.Children(func() { ui.Text(c, glyph).SingleLine() })
	}

	modeButton := func(key, label string, active bool, onClick func()) {
		disabled := v.bmp == nil
		b := ui.ButtonBase(c.Key(key)).Label(label).
			Height(26).Padding(0, 10).Radius(6).Center().
			Disabled(disabled).FontSize(12).TextColor(t.Text)
		if disabled {
			b.TextColor(t.TextMuted.Alpha(0.55))
		} else {
			b.Cursor(ui.CursorPointer)
			switch {
			case active && t.Dark:
				b.Background(t.SurfacePressed)
			case active:
				b.Background(t.Background).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.1))
			case b.Pressed():
				b.Background(t.SurfacePressed)
			case b.Hovered():
				b.Background(t.SurfaceHover)
			default:
				b.TextColor(t.TextMuted)
			}
		}
		if b.Clicked() {
			onClick()
		}
		b.Children(func() { ui.Text(c, label).SingleLine() })
	}

	divider := func() {
		ui.Box(c).Size(1, 14).Margin(0, 4).Background(t.Border).Shrink(0)
	}

	barLeft := max((v.viewW-v.barW)/2, 8)
	if v.barW <= 0 {
		barLeft = max((v.viewW-320)/2, 8)
	}
	bar := ui.Column(c).Absolute().Bottom(16).Left(barLeft).AlignItems(ui.Center).Gap(8)
	if box := bar.Bounds(); box.H > 0 && math.Abs(float64(box.H-v.barH)) > 0.5 {
		v.barH = box.H
		v.clampPan()
		c.Invalidate()
	}
	bar.Children(func() {
		if v.note != "" {
			ui.Row(c).Padding(4, 12).Radius(999).
				Background(t.Surface.Alpha(0.95)).Border(1, t.Danger.Alpha(0.45)).
				Shadow(0, 2, 8, 0, ui.RGBA(0, 0, 0, 0.1)).Children(func() {
				ui.Text(c, v.app.tr(v.note)).FontSize(12).TextColor(t.Danger).SingleLine().Tooltip(v.app.tr(v.note))
			})
		}
		pill := ui.Row(c).AlignItems(ui.Center).Padding(4, 6).Gap(2).Radius(10).
			Background(t.Surface.Alpha(0.94)).Border(1, t.Border).
			Shadow(0, 4, 16, 0, ui.RGBA(0, 0, 0, 0.14))
		if box := pill.Bounds(); box.W > 0 && math.Abs(float64(box.W-v.barW)) > 0.5 {
			v.barW = box.W
			c.Invalidate()
		}
		pill.Children(func() {
			iconButton("zoom-out", "−", v.app.tr("缩小"), zoomOutDisabled, func() {
				v.zoomBy(1 / viewerStep)
				c.Invalidate()
			})
			ui.Text(c, percent).FontSize(12).FontFeatures("tnum").TextColor(t.TextMuted).
				MinWidth(40).TextAlign(ui.Center).SingleLine()
			iconButton("zoom-in", "+", v.app.tr("放大"), zoomInDisabled, func() {
				v.zoomBy(viewerStep)
				c.Invalidate()
			})
			divider()
			modeButton("fit", v.app.tr("适应窗口"), fitActive, func() {
				v.fit()
				c.Invalidate()
			})
			modeButton("actual", v.app.tr("实际大小"), actualActive, func() {
				v.actual()
				c.Invalidate()
			})
			divider()
			openDisabled := v.bmp == nil || v.opening
			compactOpen := v.viewW > 0 && v.viewW < 480
			openBtn := ui.ButtonBase(c.Key("open-system")).
				Label(v.app.tr("用系统应用打开原图")).
				Height(26).Radius(6).Center().
				Disabled(openDisabled).FontSize(12).TextColor(t.Text)
			if compactOpen {
				openBtn.Width(26).Tooltip(v.app.tr("用系统应用打开原图"))
			} else {
				openBtn.Padding(0, 10)
			}
			if openDisabled {
				openBtn.TextColor(t.TextMuted.Alpha(0.55))
			} else {
				openBtn.Cursor(ui.CursorPointer)
				if openBtn.Pressed() {
					openBtn.Background(t.SurfacePressed)
				} else if openBtn.Hovered() {
					openBtn.Background(t.SurfaceHover)
				}
			}
			if openBtn.Clicked() {
				v.openInSystem()
			}
			openBtn.Children(func() {
				if compactOpen {
					ui.Icon(c, viewerOpenIcon).FontSize(14)
				} else {
					ui.Text(c, v.app.tr("用系统应用打开")).SingleLine()
				}
			})
		})
	})
}

// openInSystem hands the staged original to the system viewer, which can
// annotate it and zoom further than this window does. A viewer that closed on
// the way launches nothing.
func (v *imageViewerState) openInSystem() {
	if v.opening || v.closed {
		return
	}
	request := &struct{}{}
	v.openRequest, v.opening, v.note = request, true, ""
	go func() {
		err := v.stageAndOpenSystem()
		mygo.RunOnMain(func() { v.finishSystemOpen(request, err) })
	}()
}

// finishSystemOpen ends one launch. A result for one the window has moved on
// from changes nothing, and a closed window is not repainted.
func (v *imageViewerState) finishSystemOpen(request *struct{}, err error) {
	if v.openRequest != request {
		return
	}
	v.openRequest, v.opening = nil, false
	if v.closed {
		return
	}
	if err != nil {
		v.note = "用系统应用打开失败，请重试"
	}
	if v.win != nil {
		v.win.Invalidate()
	}
}

// stageAndOpenSystem copies the original out of the history and hands it to
// the system viewer, which has imageOpenTimeout to take it. Both steps read
// the disk and leave the process, so they run off the UI thread.
func (v *imageViewerState) stageAndOpenSystem() error {
	ctx, cancel := context.WithTimeout(v.ctx, imageOpenTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
	path, err := v.app.historyStore().StageImage(v.id)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return openSystemImage(ctx, path)
}
