package main

import (
	"runtime"
	"sync"

	"github.com/2fa0/snapover/internal/settings"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type themePalette struct {
	ID             string
	Name           string
	Background     ui.Color
	Surface        ui.Color
	SurfaceHover   ui.Color
	SurfacePressed ui.Color
	Border         ui.Color
	Text           ui.Color
	TextMuted      ui.Color
	Accent         ui.Color
	AccentHover    ui.Color
	AccentPressed  ui.Color
	AccentText     ui.Color
	InactiveAccent ui.Color
	Danger         ui.Color
	Warning        ui.Color
	Success        ui.Color
}

var lightThemePalettes = []themePalette{
	{
		ID:             settings.LightThemeDefault,
		Name:           "经典蓝",
		Background:     ui.Hex("#f7f8fa"),
		Surface:        ui.Hex("#ffffff"),
		SurfaceHover:   ui.Hex("#f0f2f5"),
		SurfacePressed: ui.Hex("#e6e9ef"),
		Border:         ui.Hex("#e3e6ec"),
		Text:           ui.Hex("#15171c"),
		TextMuted:      ui.Hex("#667085"),
		Accent:         ui.Hex("#2f63e0"),
		AccentHover:    ui.Hex("#2554c9"),
		AccentPressed:  ui.Hex("#1d44a8"),
		AccentText:     ui.Hex("#ffffff"),
		InactiveAccent: ui.Hex("#8c97ab"),
		Danger:         ui.Hex("#d9383a"),
		Warning:        ui.Hex("#c97a12"),
		Success:        ui.Hex("#189852"),
	},
	{
		ID:             settings.LightThemePaper,
		Name:           "暖纸",
		Background:     ui.Hex("#f5f1e8"),
		Surface:        ui.Hex("#fdfbf6"),
		SurfaceHover:   ui.Hex("#eee8dc"),
		SurfacePressed: ui.Hex("#e5ddce"),
		Border:         ui.Hex("#e0d8c8"),
		Text:           ui.Hex("#26211b"),
		TextMuted:      ui.Hex("#73685a"),
		Accent:         ui.Hex("#b55024"),
		AccentHover:    ui.Hex("#9f451e"),
		AccentPressed:  ui.Hex("#893a19"),
		AccentText:     ui.Hex("#ffffff"),
		InactiveAccent: ui.Hex("#9b8f7e"),
		Danger:         ui.Hex("#c93a32"),
		Warning:        ui.Hex("#b87314"),
		Success:        ui.Hex("#2b8052"),
	},
	{
		ID:             settings.LightThemeSage,
		Name:           "鼠尾草",
		Background:     ui.Hex("#f1f5f2"),
		Surface:        ui.Hex("#fafdfb"),
		SurfaceHover:   ui.Hex("#e7eee9"),
		SurfacePressed: ui.Hex("#dce5df"),
		Border:         ui.Hex("#d5e0d8"),
		Text:           ui.Hex("#1a241e"),
		TextMuted:      ui.Hex("#5d6e63"),
		Accent:         ui.Hex("#2a7550"),
		AccentHover:    ui.Hex("#226242"),
		AccentPressed:  ui.Hex("#1b5036"),
		AccentText:     ui.Hex("#ffffff"),
		InactiveAccent: ui.Hex("#83948a"),
		Danger:         ui.Hex("#c93b3e"),
		Warning:        ui.Hex("#bd7814"),
		Success:        ui.Hex("#1e8f57"),
	},
	{
		ID:             settings.LightThemeLavender,
		Name:           "暮紫",
		Background:     ui.Hex("#f4f2f8"),
		Surface:        ui.Hex("#fcfbff"),
		SurfaceHover:   ui.Hex("#eae6f2"),
		SurfacePressed: ui.Hex("#e0dae9"),
		Border:         ui.Hex("#dcd6e8"),
		Text:           ui.Hex("#1f1a29"),
		TextMuted:      ui.Hex("#6b627d"),
		Accent:         ui.Hex("#6746ba"),
		AccentHover:    ui.Hex("#5739a3"),
		AccentPressed:  ui.Hex("#492e8c"),
		AccentText:     ui.Hex("#ffffff"),
		InactiveAccent: ui.Hex("#9188a3"),
		Danger:         ui.Hex("#d1384f"),
		Warning:        ui.Hex("#c27714"),
		Success:        ui.Hex("#1e8f5c"),
	},
	{
		ID:             settings.LightThemeRose,
		Name:           "蔷薇",
		Background:     ui.Hex("#f7f2f3"),
		Surface:        ui.Hex("#fffcfd"),
		SurfaceHover:   ui.Hex("#efe7e9"),
		SurfacePressed: ui.Hex("#e6dbe0"),
		Border:         ui.Hex("#e3d6da"),
		Text:           ui.Hex("#261a1d"),
		TextMuted:      ui.Hex("#786168"),
		Accent:         ui.Hex("#b8375b"),
		AccentHover:    ui.Hex("#a02e4e"),
		AccentPressed:  ui.Hex("#8a2642"),
		AccentText:     ui.Hex("#ffffff"),
		InactiveAccent: ui.Hex("#9c858c"),
		Danger:         ui.Hex("#cf323a"),
		Warning:        ui.Hex("#c27615"),
		Success:        ui.Hex("#1f8e56"),
	},
}

var darkThemePalettes = []themePalette{
	{
		ID:             settings.DarkThemeDefault,
		Name:           "经典灰",
		Background:     ui.Hex("#121316"),
		Surface:        ui.Hex("#1a1c21"),
		SurfaceHover:   ui.Hex("#23262d"),
		SurfacePressed: ui.Hex("#2c3039"),
		Border:         ui.Hex("#2d313a"),
		Text:           ui.Hex("#eceef2"),
		TextMuted:      ui.Hex("#9299a8"),
		Accent:         ui.Hex("#5b8def"),
		AccentHover:    ui.Hex("#749ff2"),
		AccentPressed:  ui.Hex("#467ae0"),
		AccentText:     ui.Hex("#ffffff"),
		InactiveAccent: ui.Hex("#5a6273"),
		Danger:         ui.Hex("#f05e60"),
		Warning:        ui.Hex("#e89e3c"),
		Success:        ui.Hex("#34c072"),
	},
	{
		ID:             settings.DarkThemeNord,
		Name:           "北极夜",
		Background:     ui.Hex("#1e2430"),
		Surface:        ui.Hex("#262d3b"),
		SurfaceHover:   ui.Hex("#2f3747"),
		SurfacePressed: ui.Hex("#384254"),
		Border:         ui.Hex("#364052"),
		Text:           ui.Hex("#e5e9f0"),
		TextMuted:      ui.Hex("#98a4b8"),
		Accent:         ui.Hex("#62a8c8"),
		AccentHover:    ui.Hex("#78b8d5"),
		AccentPressed:  ui.Hex("#4f95b5"),
		AccentText:     ui.Hex("#0e1720"),
		InactiveAccent: ui.Hex("#58657a"),
		Danger:         ui.Hex("#e06c75"),
		Warning:        ui.Hex("#e5b869"),
		Success:        ui.Hex("#6bbf8e"),
	},
	{
		ID:             settings.DarkThemeCatppuccin,
		Name:           "暮光",
		Background:     ui.Hex("#181825"),
		Surface:        ui.Hex("#222234"),
		SurfaceHover:   ui.Hex("#2c2c42"),
		SurfacePressed: ui.Hex("#363650"),
		Border:         ui.Hex("#35354f"),
		Text:           ui.Hex("#eaebf6"),
		TextMuted:      ui.Hex("#9b9cb8"),
		Accent:         ui.Hex("#a38df5"),
		AccentHover:    ui.Hex("#b5a3f7"),
		AccentPressed:  ui.Hex("#8e75ea"),
		AccentText:     ui.Hex("#161426"),
		InactiveAccent: ui.Hex("#626280"),
		Danger:         ui.Hex("#f37b8e"),
		Warning:        ui.Hex("#f0bd75"),
		Success:        ui.Hex("#63d19a"),
	},
	{
		ID:             settings.DarkThemeForest,
		Name:           "松影",
		Background:     ui.Hex("#121916"),
		Surface:        ui.Hex("#1a241f"),
		SurfaceHover:   ui.Hex("#222f29"),
		SurfacePressed: ui.Hex("#2a3a33"),
		Border:         ui.Hex("#2b3a33"),
		Text:           ui.Hex("#e6efe9"),
		TextMuted:      ui.Hex("#8da397"),
		Accent:         ui.Hex("#49b885"),
		AccentHover:    ui.Hex("#61c597"),
		AccentPressed:  ui.Hex("#399f70"),
		AccentText:     ui.Hex("#0c1c15"),
		InactiveAccent: ui.Hex("#50665b"),
		Danger:         ui.Hex("#eb6767"),
		Warning:        ui.Hex("#e3a84a"),
		Success:        ui.Hex("#4ec98c"),
	},
	{
		ID:             settings.DarkThemeAmber,
		Name:           "暖炭",
		Background:     ui.Hex("#171412"),
		Surface:        ui.Hex("#221d19"),
		SurfaceHover:   ui.Hex("#2c2620"),
		SurfacePressed: ui.Hex("#373028"),
		Border:         ui.Hex("#393129"),
		Text:           ui.Hex("#f2ece4"),
		TextMuted:      ui.Hex("#a6988a"),
		Accent:         ui.Hex("#e59d45"),
		AccentHover:    ui.Hex("#ecae62"),
		AccentPressed:  ui.Hex("#cf8a34"),
		AccentText:     ui.Hex("#1c1206"),
		InactiveAccent: ui.Hex("#6b5e52"),
		Danger:         ui.Hex("#ee6a5e"),
		Warning:        ui.Hex("#ebb352"),
		Success:        ui.Hex("#5cc281"),
	},
}

var (
	themePaletteMu sync.RWMutex
	activeLightID  = settings.LightThemeDefault
	activeDarkID   = settings.DarkThemeDefault
)

func lookupPalette(palettes []themePalette, id string) themePalette {
	for _, p := range palettes {
		if p.ID == id {
			return p
		}
	}
	return palettes[0]
}

func currentThemePalettes() (lightID, darkID string) {
	themePaletteMu.RLock()
	defer themePaletteMu.RUnlock()
	return activeLightID, activeDarkID
}

func configureThemePalettes(lightID, darkID string) {
	themePaletteMu.Lock()
	activeLightID = lookupPalette(lightThemePalettes, lightID).ID
	activeDarkID = lookupPalette(darkThemePalettes, darkID).ID
	themePaletteMu.Unlock()
}

func appView(view func(*ui.Context)) *ui.Content {
	return ui.View(func(c *ui.Context) {
		c.SetTheme(snapoverTheme(c.Theme()))
		view(c)
	})
}

func snapoverTheme(base *ui.Theme) *ui.Theme {
	t := *base
	lightID, darkID := currentThemePalettes()
	var p themePalette
	if t.Dark {
		p = lookupPalette(darkThemePalettes, darkID)
	} else {
		p = lookupPalette(lightThemePalettes, lightID)
	}
	t.Background = p.Background
	t.Surface = p.Surface
	t.SurfaceHover = p.SurfaceHover
	t.SurfacePressed = p.SurfacePressed
	t.Border = p.Border
	t.Text = p.Text
	t.TextMuted = p.TextMuted
	t.Accent = p.Accent
	t.AccentHover = p.AccentHover
	t.AccentPressed = p.AccentPressed
	t.AccentText = p.AccentText
	t.InactiveAccent = p.InactiveAccent
	t.Danger = p.Danger
	t.Warning = p.Warning
	t.Success = p.Success
	if t.Dark {
		t.Selection = p.Accent.Alpha(0.28)
		t.Focus = p.Accent.Alpha(0.45)
		t.Scrollbar = ui.RGBA(255, 255, 255, 0.18)
		t.ScrollbarStyle = ui.ScrollbarStyle{
			TrackWidth: 8,
			ThumbWidth: 4,
			MinLength:  28,
			Thumb:      ui.RGBA(255, 255, 255, 0.18),
			Hover:      ui.RGBA(255, 255, 255, 0.34),
			Active:     ui.RGBA(255, 255, 255, 0.50),
		}
	} else {
		t.Selection = p.Accent.Alpha(0.16)
		t.Focus = p.Accent.Alpha(0.36)
		t.Scrollbar = p.Text.Alpha(0.18)
		t.ScrollbarStyle = ui.ScrollbarStyle{
			TrackWidth: 8,
			ThumbWidth: 4,
			MinLength:  28,
			Thumb:      p.Text.Alpha(0.18),
			Hover:      p.Text.Alpha(0.34),
			Active:     p.Text.Alpha(0.48),
		}
	}
	t.Radius = 8
	t.FocusRingWidth = 2
	t.FocusRingOffset = 0
	if runtime.GOOS == "windows" {
		// Keep Chinese glyphs in one UI family instead of locale-dependent fallback.
		t.Font = "Microsoft YaHei UI, Microsoft YaHei, Segoe UI, sans-serif"
	}
	return &t
}

func configureTheme(theme string) {
	source := mygo.ThemeSystem
	switch theme {
	case settings.ThemeLight:
		source = mygo.ThemeLight
	case settings.ThemeDark:
		source = mygo.ThemeDark
	}
	mygo.Theme.SetSource(source)
}

func (a *app) themeSettings(c *ui.Context) {
	selected := 0
	lightID := settings.LightThemeDefault
	darkID := settings.DarkThemeDefault
	if a.cfg != nil {
		switch a.cfg.Values.Theme {
		case settings.ThemeLight:
			selected = 1
		case settings.ThemeDark:
			selected = 2
		}
		lightID = a.cfg.Values.LightTheme
		darkID = a.cfg.Values.DarkTheme
	}
	settingRow(c, a.tr("界面主题"), "", func() {
		if capsuleSegmented(c, &selected, a.tr("界面主题"), a.tr("跟随系统"), a.tr("浅色"), a.tr("深色")).Changed() {
			a.saveThemeChoice(selected)
		}
	})
	cardDivider(c)
	a.themePaletteRow(c, "浅色配色", lightThemePalettes, lightID, false)
	cardDivider(c)
	a.themePaletteRow(c, "深色配色", darkThemePalettes, darkID, true)
	if a.themeError != "" {
		ui.Text(c, a.tr(a.themeError)).FontSize(12).TextColor(c.Theme().Danger)
	}
}

func (a *app) themePaletteRow(c *ui.Context, label string, palettes []themePalette, currentID string, dark bool) {
	t := c.Theme()
	selected := 0
	for i, p := range palettes {
		if p.ID == currentID {
			selected = i
			break
		}
	}
	settingRow(c, a.tr(label), "", func() {
		parts := ui.SegmentedBase(c, &selected, len(palettes))
		parts.Track.Label(a.tr(label)).Gap(4).Padding(3).Radius(999).Border(1, t.Border.Alpha(0.8)).
			Background(t.Background).Children(func() {
			for i, p := range palettes {
				name := a.tr(p.Name)
				cell := parts.Segment(i).Label(name).Tooltip(name).Size(28, 28).Radius(999).Transition(navMotion)
				if selected == i {
					cell.Background(t.Surface).Border(1.5, p.Accent).Shadow(0, 1, 4, -1, capsuleShadow(t))
				} else if cell.Hovered() {
					cell.Background(t.SurfaceHover)
				}
				cell.Children(func() {
					ui.Box(c).Size(18, 18).Radius(999).Background(p.Background).Border(1, p.Border).
						Justify(ui.Center).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Size(8, 8).Radius(999).Background(p.Accent)
					})
				})
			}
		})
		if parts.Track.Changed() {
			a.saveThemePaletteChoice(dark, palettes[selected].ID)
		}
	})
}

func (a *app) saveThemeChoice(selected int) {
	if a.cfg == nil {
		return
	}
	want := settings.ThemeAuto
	switch selected {
	case 1:
		want = settings.ThemeLight
	case 2:
		want = settings.ThemeDark
	}
	prev := a.cfg.Values.Theme
	if prev == want {
		a.themeError = ""
		return
	}
	a.cfg.Values.Theme = want
	if err := a.cfg.Save(); err != nil {
		a.cfg.Values.Theme = prev
		a.themeError = "保存设置失败：" + err.Error()
		return
	}
	a.themeError = ""
	configureTheme(want)
}

func (a *app) saveThemePaletteChoice(dark bool, id string) {
	if a.cfg == nil {
		return
	}
	if dark {
		want := lookupPalette(darkThemePalettes, id).ID
		prev := a.cfg.Values.DarkTheme
		if prev == want {
			a.themeError = ""
			return
		}
		a.cfg.Values.DarkTheme = want
		if err := a.cfg.Save(); err != nil {
			a.cfg.Values.DarkTheme = prev
			a.themeError = "保存设置失败：" + err.Error()
			return
		}
	} else {
		want := lookupPalette(lightThemePalettes, id).ID
		prev := a.cfg.Values.LightTheme
		if prev == want {
			a.themeError = ""
			return
		}
		a.cfg.Values.LightTheme = want
		if err := a.cfg.Save(); err != nil {
			a.cfg.Values.LightTheme = prev
			a.themeError = "保存设置失败：" + err.Error()
			return
		}
	}
	a.themeError = ""
	configureThemePalettes(a.cfg.Values.LightTheme, a.cfg.Values.DarkTheme)
	a.invalidateAllWindows()
}

func (a *app) invalidateAllWindows() {
	if a.win != nil {
		a.win.Invalidate()
	}
	if a.picker != nil {
		a.picker.Invalidate()
	}
	if a.pasteNotice != nil {
		a.pasteNotice.Invalidate()
	}
	if a.pickPreview.win != nil {
		a.pickPreview.win.Invalidate()
	}
	if a.pickOriginal != nil {
		a.pickOriginal.Invalidate()
	}
	if a.imageViewer != nil && a.imageViewer.win != nil {
		a.imageViewer.win.Invalidate()
	}
	if a.transferWin != nil {
		a.transferWin.Invalidate()
	}
	if a.networkGuide != nil && a.networkGuide.win != nil {
		a.networkGuide.win.Invalidate()
	}
	if a.lsIncomingWin != nil {
		a.lsIncomingWin.Invalidate()
	}
	if a.webWin != nil {
		a.webWin.Invalidate()
	}
	if a.pickupWin != nil {
		a.pickupWin.Invalidate()
	}
}
