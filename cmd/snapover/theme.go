package main

import (
	"runtime"

	"github.com/2fa0/snapover/internal/settings"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func appView(view func(*ui.Context)) *ui.Content {
	return ui.View(func(c *ui.Context) {
		c.SetTheme(snapoverTheme(c.Theme()))
		view(c)
	})
}

func snapoverTheme(base *ui.Theme) *ui.Theme {
	t := *base
	if t.Dark {
		t.Background = ui.Hex("#121316")
		t.Surface = ui.Hex("#1a1c21")
		t.SurfaceHover = ui.Hex("#23262d")
		t.SurfacePressed = ui.Hex("#2c3039")
		t.Border = ui.Hex("#2d313a")
		t.Text = ui.Hex("#eceef2")
		t.TextMuted = ui.Hex("#9299a8")
		t.Accent = ui.Hex("#5b8def")
		t.AccentHover = ui.Hex("#749ff2")
		t.AccentPressed = ui.Hex("#467ae0")
		t.AccentText = ui.Hex("#ffffff")
		t.InactiveAccent = ui.Hex("#5a6273")
		t.Danger = ui.Hex("#f05e60")
		t.Warning = ui.Hex("#e89e3c")
		t.Success = ui.Hex("#34c072")
		t.Selection = ui.RGBA(91, 141, 239, 0.28)
		t.Focus = ui.RGBA(91, 141, 239, 0.45)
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
		t.Background = ui.Hex("#f7f8fa")
		t.Surface = ui.Hex("#ffffff")
		t.SurfaceHover = ui.Hex("#f0f2f5")
		t.SurfacePressed = ui.Hex("#e6e9ef")
		t.Border = ui.Hex("#e3e6ec")
		t.Text = ui.Hex("#15171c")
		t.TextMuted = ui.Hex("#667085")
		t.Accent = ui.Hex("#2f63e0")
		t.AccentHover = ui.Hex("#2554c9")
		t.AccentPressed = ui.Hex("#1d44a8")
		t.AccentText = ui.Hex("#ffffff")
		t.InactiveAccent = ui.Hex("#8c97ab")
		t.Danger = ui.Hex("#d9383a")
		t.Warning = ui.Hex("#c97a12")
		t.Success = ui.Hex("#189852")
		t.Selection = ui.RGBA(47, 99, 224, 0.16)
		t.Focus = ui.RGBA(47, 99, 224, 0.36)
		t.Scrollbar = ui.RGBA(21, 23, 28, 0.18)
		t.ScrollbarStyle = ui.ScrollbarStyle{
			TrackWidth: 8,
			ThumbWidth: 4,
			MinLength:  28,
			Thumb:      ui.RGBA(21, 23, 28, 0.18),
			Hover:      ui.RGBA(21, 23, 28, 0.34),
			Active:     ui.RGBA(21, 23, 28, 0.48),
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
	if a.cfg != nil {
		switch a.cfg.Values.Theme {
		case settings.ThemeLight:
			selected = 1
		case settings.ThemeDark:
			selected = 2
		}
	}
	settingRow(c, a.tr("界面主题"), "", func() {
		if capsuleSegmented(c, &selected, a.tr("界面主题"), a.tr("跟随系统"), a.tr("浅色"), a.tr("深色")).Changed() {
			a.saveThemeChoice(selected)
		}
	})
	if a.themeError != "" {
		ui.Text(c, a.tr(a.themeError)).FontSize(12).TextColor(c.Theme().Danger)
	}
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
