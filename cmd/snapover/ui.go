package main

import (
	"embed"
	"net/url"
	"strings"
	"time"

	"github.com/2fa0/snapover/internal/clip"
	"github.com/2fa0/snapover/internal/history"
	"github.com/2fa0/snapover/internal/resources"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Heroicons (MIT), selected Lucide icons (ISC/MIT) and the Apple mark from
// Simple Icons (CC0); see icons/LICENSE*.
// Adapted Lobe MyGo component notices are also included in the application.
//
//go:embed icons/*.svg icons/LICENSE* licenses/*.txt
var interfaceIcons embed.FS

func interfaceIcon(name string) *ui.SVG {
	data, err := interfaceIcons.ReadFile("icons/" + name + ".svg")
	if err != nil {
		panic(err)
	}
	return ui.MustParseSVG(data)
}

var (
	settingsIcon = interfaceIcon("adjustments-horizontal")
	deviceIcon   = interfaceIcon("computer-desktop")
	appleIcon    = interfaceIcon("platform-apple")
	windowsIcon  = interfaceIcon("platform-windows")
	historyIcon  = interfaceIcon("clipboard-document-list")
	sendFileIcon = interfaceIcon("arrow-up-tray")
	textIcon     = interfaceIcon("document-text")
	fileIcon     = interfaceIcon("document")
	imageIcon    = interfaceIcon("photo")
	folderIcon   = interfaceIcon("folder")
	pinIcon      = interfaceIcon("bookmark")
	searchIcon   = interfaceIcon("magnifying-glass")
	removeIcon   = interfaceIcon("lobe-x")
	chevronIcon  = interfaceIcon("lobe-chevron-down")
	helpIcon     = interfaceIcon("question-mark-circle")

	// Outline icons for floating capsule menus so every tab shares one stroke weight.
	tabAllIcon     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.6" stroke="currentColor"><path stroke-linecap="round" stroke-linejoin="round" d="M3.75 6A2.25 2.25 0 0 1 6 3.75h2.25A2.25 2.25 0 0 1 10.5 6v2.25a2.25 2.25 0 0 1-2.25 2.25H6a2.25 2.25 0 0 1-2.25-2.25V6ZM3.75 15.75A2.25 2.25 0 0 1 6 13.5h2.25a2.25 2.25 0 0 1 2.25 2.25V18a2.25 2.25 0 0 1-2.25 2.25H6A2.25 2.25 0 0 1 3.75 18v-2.25ZM13.5 6a2.25 2.25 0 0 1 2.25-2.25H18A2.25 2.25 0 0 1 20.25 6v2.25A2.25 2.25 0 0 1 18 10.5h-2.25a2.25 2.25 0 0 1-2.25-2.25V6ZM13.5 15.75a2.25 2.25 0 0 1 2.25-2.25H18a2.25 2.25 0 0 1 2.25 2.25V18A2.25 2.25 0 0 1 18 20.25h-2.25A2.25 2.25 0 0 1 13.5 18v-2.25Z"/></svg>`))
	tabImageIcon   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.6" stroke="currentColor"><path stroke-linecap="round" stroke-linejoin="round" d="m2.25 15.75 5.159-5.159a2.25 2.25 0 0 1 3.182 0l5.159 5.159m-1.5-1.5 1.409-1.409a2.25 2.25 0 0 1 3.182 0l2.909 2.909m-18 3.75h16.5a1.5 1.5 0 0 0 1.5-1.5V6a1.5 1.5 0 0 0-1.5-1.5H3.75A1.5 1.5 0 0 0 2.25 6v12a1.5 1.5 0 0 0 1.5 1.5Zm10.5-11.25h.008v.008h-.008V8.25Zm.375 0a.375.375 0 1 1-.75 0 .375.375 0 0 1 .75 0Z"/></svg>`))
	tabFileIcon    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.6" stroke="currentColor"><path stroke-linecap="round" stroke-linejoin="round" d="M19.5 14.25v-2.625a3.375 3.375 0 0 0-3.375-3.375h-1.5A1.125 1.125 0 0 1 13.5 7.125v-1.5a3.375 3.375 0 0 0-3.375-3.375H8.25m2.25 0H5.625c-.621 0-1.125.504-1.125 1.125v17.25c0 .621.504 1.125 1.125 1.125h12.75c.621 0 1.125-.504 1.125-1.125V11.25a9 9 0 0 0-9-9Z"/></svg>`))
	tabSyncIcon    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.6" stroke="currentColor"><path stroke-linecap="round" stroke-linejoin="round" d="M16.023 9.348h4.992v-.001M2.985 19.644v-4.992m0 0h4.992m-4.993 0 3.181 3.183a8.25 8.25 0 0 0 13.803-3.7M4.031 9.865a8.25 8.25 0 0 1 13.803-3.7l3.181 3.182m0-4.991v4.99"/></svg>`))
	tabStorageIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.6" stroke="currentColor"><path stroke-linecap="round" stroke-linejoin="round" d="M20.25 6.375c0 2.278-3.694 4.125-8.25 4.125S3.75 8.653 3.75 6.375m16.5 0c0-2.278-3.694-4.125-8.25-4.125S3.75 4.097 3.75 6.375m16.5 0v11.25c0 2.278-3.694 4.125-8.25 4.125s-8.25-1.847-8.25-4.125V6.375m16.5 5.625c0 2.278-3.694 4.125-8.25 4.125s-8.25-1.847-8.25-4.125"/></svg>`))
	tabPhoneIcon   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.6" stroke="currentColor"><path stroke-linecap="round" stroke-linejoin="round" d="M10.5 1.5H8.25A2.25 2.25 0 0 0 6 3.75v16.5a2.25 2.25 0 0 0 2.25 2.25h7.5A2.25 2.25 0 0 0 18 20.25V3.75a2.25 2.25 0 0 0-2.25-2.25H13.5m-3 0V3h3V1.5m-3 0h3m-3 18.75h3"/></svg>`))
	tabCopyIcon    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.6" stroke="currentColor"><path stroke-linecap="round" stroke-linejoin="round" d="M15.75 17.25v3.375c0 .621-.504 1.125-1.125 1.125h-9.75a1.125 1.125 0 0 1-1.125-1.125V7.875c0-.621.504-1.125 1.125-1.125H6.75a9.06 9.06 0 0 1 1.5.124m7.5 10.376h3.375c.621 0 1.125-.504 1.125-1.125V11.25c0-4.46-3.243-8.161-7.5-8.876a9.06 9.06 0 0 0-1.5-.124H9.375c-.621 0-1.125.504-1.125 1.125v3.5m7.5 10.375H9.375a1.125 1.125 0 0 1-1.125-1.125v-9.25m12 6.625v-1.875a3.375 3.375 0 0 0-3.375-3.375h-1.5a1.125 1.125 0 0 1-1.125-1.125v-1.5a3.375 3.375 0 0 0-3.375-3.375H9.75"/></svg>`))
	tabTrashIcon   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.6" stroke="currentColor"><path stroke-linecap="round" stroke-linejoin="round" d="m14.74 9-.346 9m-4.788 0L9.26 9m9.968-3.21c.342.052.682.107 1.022.166m-1.022-.165L18.16 19.673a2.25 2.25 0 0 1-2.244 2.077H8.084a2.25 2.25 0 0 1-2.244-2.077L4.772 5.79m14.456 0a48.108 48.108 0 0 0-3.478-.397m-12 .562c.34-.059.68-.114 1.022-.165m0 0a48.11 48.11 0 0 1 3.478-.397m7.5 0v-.916c0-1.18-.91-2.164-2.09-2.201a51.964 51.964 0 0 0-3.32 0c-1.18.037-2.09 1.022-2.09 2.201v.916m7.5 0a48.667 48.667 0 0 0-7.5 0"/></svg>`))
	tabNoteIcon    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.6" stroke="currentColor"><path stroke-linecap="round" stroke-linejoin="round" d="m16.862 4.487 1.687-1.688a1.875 1.875 0 1 1 2.652 2.652L10.582 16.07a4.5 4.5 0 0 1-1.897 1.13L6 18l.8-2.685a4.5 4.5 0 0 1 1.13-1.897l8.932-8.931Zm0 0L19.5 7.125"/></svg>`))
	tabPlusIcon    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.8" stroke="currentColor"><path stroke-linecap="round" stroke-linejoin="round" d="M12 4.5v15m7.5-7.5h-15"/></svg>`))
	tabLinkIcon    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.6" stroke="currentColor"><path stroke-linecap="round" stroke-linejoin="round" d="M13.19 8.688a4.5 4.5 0 0 1 1.242 7.244l-4.5 4.5a4.5 4.5 0 0 1-6.364-6.364l1.757-1.757m13.35-.622 1.757-1.757a4.5 4.5 0 0 0-6.364-6.364l-4.5 4.5a4.5 4.5 0 0 0 1.242 7.244"/></svg>`))
)

func capsuleShadow(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(0, 0, 0, 0.42)
	}
	return ui.RGBA(15, 23, 42, 0.08)
}

type capsuleTab struct {
	icon  *ui.SVG
	label string
}

// capsuleTabs renders a floating pill-shaped segmented menu with icon + label
// segments, built on SegmentedBase so keyboard navigation and screen-reader
// radio-group semantics match native segmented controls.
func capsuleTabs(c *ui.Context, selected *int, groupLabel string, items []capsuleTab) ui.Element {
	t := c.Theme()
	parts := ui.SegmentedBase(c, selected, len(items))
	parts.Track.Label(groupLabel).Row().AlignItems(ui.Center).
		Padding(4).Gap(2).Radius(999).Shrink(0).
		Background(t.Surface).Border(1, t.Border.Alpha(0.85)).
		Shadow(0, 2, 10, -2, capsuleShadow(t)).
		Children(func() {
			for i, item := range items {
				seg := parts.Segment(i).Label(item.label).
					Row().AlignItems(ui.Center).Gap(6).
					Padding(6, 13).Radius(999).Shrink(0).
					Cursor(ui.CursorPointer).Transition(navMotion)
				iconColor := t.TextMuted
				textColor := t.TextMuted
				weight := 400
				if *selected == i {
					seg.Background(rowSelectionBackground(t)).
						InsetShadow(0, 0, 0, 1, t.Accent.Alpha(0.14))
					iconColor = t.Accent
					textColor = t.Text
					weight = 500
				} else if seg.Hovered() {
					seg.Background(t.SurfaceHover)
					iconColor = t.Text
					textColor = t.Text
				}
				seg.Children(func() {
					if item.icon != nil {
						ui.Icon(c, item.icon).FontSize(15).TextColor(iconColor).Shrink(0)
					}
					ui.Text(c, item.label).FontSize(13).FontWeight(weight).TextColor(textColor).SingleLine()
				})
			}
		})
	return parts.Track
}

// capsuleSegmented is the compact form-row sibling of capsuleTabs: a recessed
// pill track holding a raised active pill for inline choices in settings cards.
func capsuleSegmented(c *ui.Context, selected *int, groupLabel string, labels ...string) ui.Element {
	t := c.Theme()
	trackBg := t.Background
	activeShadow := ui.RGBA(15, 23, 42, 0.08)
	if t.Dark {
		trackBg = ui.RGBA(0, 0, 0, 0.28)
		activeShadow = ui.RGBA(0, 0, 0, 0.45)
	}
	parts := ui.SegmentedBase(c, selected, len(labels))
	parts.Track.Label(groupLabel).Row().AlignItems(ui.Center).
		Padding(3).Gap(2).Radius(999).Shrink(0).
		Background(trackBg).Border(1, t.Border.Alpha(0.8)).
		Children(func() {
			for i, label := range labels {
				seg := parts.Segment(i).Label(label).
					Row().AlignItems(ui.Center).Justify(ui.Center).
					Padding(4, 11).Radius(999).Shrink(0).
					Cursor(ui.CursorPointer).Transition(navMotion)
				textColor := t.TextMuted
				weight := 400
				if *selected == i {
					seg.Background(t.Surface).
						InsetShadow(0, 0, 0, 1, t.Border.Alpha(0.65)).
						Shadow(0, 1, 4, -1, activeShadow)
					textColor = t.Text
					weight = 500
				} else if seg.Hovered() {
					seg.Background(t.SurfaceHover.Alpha(0.65))
					textColor = t.Text
				}
				seg.Children(func() {
					ui.Text(c, label).FontSize(12).FontWeight(weight).TextColor(textColor).SingleLine()
				})
			}
		})
	return parts.Track
}

// capsuleToolbar styles a group of secondary actions as one floating pill.
func capsuleToolbar(c *ui.Context, label string, fn func()) ui.Element {
	t := c.Theme()
	return ui.Toolbar(c, fn).Label(label).
		Padding(3).Gap(2).Radius(999).Shrink(0).
		Background(t.Surface).Border(1, t.Border.Alpha(0.85)).
		Shadow(0, 2, 10, -2, capsuleShadow(t))
}

func capsuleActionButton(c *ui.Context, key any, icon *ui.SVG, label string, disabled, danger bool) ui.Element {
	t := c.Theme()
	padH := float32(12)
	if label == "" {
		padH = 9
	}
	b := ui.ButtonBase(c.Key(key)).Label(label).Disabled(disabled).
		Row().AlignItems(ui.Center).Justify(ui.Center).Gap(6).
		Padding(6, padH).Radius(999).Shrink(0).
		Cursor(ui.CursorPointer).Transition(navMotion)
	fg := t.Text
	if danger {
		fg = t.Danger
	}
	if !disabled && b.Hovered() {
		if danger {
			b.Background(t.Danger.Alpha(0.10))
		} else {
			b.Background(t.SurfaceHover)
		}
	}
	b.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).FontSize(14).TextColor(fg).Shrink(0)
		}
		if label != "" {
			ui.Text(c, label).FontSize(13).FontWeight(500).TextColor(fg).SingleLine()
		}
	})
	return b
}

func capsulePrimaryButton(c *ui.Context, icon *ui.SVG, label string, disabled bool) ui.Element {
	t := c.Theme()
	bg := t.Accent
	b := ui.ButtonBase(c.Key("primary-"+label)).Label(label).Disabled(disabled).
		Row().AlignItems(ui.Center).Justify(ui.Center).Gap(6).
		Padding(7, 16).Radius(999).Shrink(0).
		Cursor(ui.CursorPointer).Transition(navMotion)
	if !disabled {
		if b.Pressed() {
			bg = t.AccentPressed
		} else if b.Hovered() {
			bg = t.AccentHover
		}
		b.Shadow(0, 2, 8, -2, t.Accent.Alpha(0.45))
	}
	b.Background(bg).TextColor(t.AccentText)
	b.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).FontSize(15).TextColor(t.AccentText).Shrink(0)
		}
		ui.Text(c, label).FontSize(13).FontWeight(500).TextColor(t.AccentText).SingleLine()
	})
	return press(b)
}

func capsulePillButton(c *ui.Context, label string, danger, disabled bool) ui.Element {
	return capsulePillIconButton(c, nil, label, danger, disabled)
}

func capsulePillIconButton(c *ui.Context, icon *ui.SVG, label string, danger, disabled bool) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key("pill-"+label)).Label(label).Disabled(disabled).
		Row().AlignItems(ui.Center).Justify(ui.Center).Gap(6).
		Padding(6, 14).Radius(999).Shrink(0).
		Background(t.Surface).Border(1, t.Border.Alpha(0.85)).
		Shadow(0, 1, 6, -2, capsuleShadow(t)).
		Cursor(ui.CursorPointer).Transition(navMotion)
	fg := t.Text
	if danger {
		fg = t.Danger
		b.Border(1, t.Danger.Alpha(0.35))
	}
	if !disabled && b.Hovered() {
		if danger {
			b.Background(t.Danger.Alpha(0.08))
		} else {
			b.Background(t.SurfaceHover)
		}
	}
	b.Children(func() {
		if icon != nil {
			iconColor := t.TextMuted
			if danger {
				iconColor = fg
			}
			ui.Icon(c, icon).FontSize(14).TextColor(iconColor).Shrink(0)
		}
		ui.Text(c, label).FontSize(13).FontWeight(500).TextColor(fg).SingleLine()
	})
	return press(b)
}

var (
	pageAnimation = ui.Animation{Spring: ui.SpringOptions{Duration: 180 * time.Millisecond}}
	pageMotion    = ui.ElementTransition{Animation: &pageAnimation, Enter: &ui.Motion{Y: 4}}
	navMotion     = ui.ElementTransition{Duration: 120 * time.Millisecond, Colors: true}
)

func appVersionLabel() string {
	if version := mygo.App.Version(); version != "" {
		return version
	}
	return "开发版"
}

func settingsGroup(c *ui.Context, title string, contents func()) ui.Element {
	t := c.Theme()
	return ui.Column(c.Key(title)).AlignSelf(ui.Stretch).Radius(12).Border(1, t.Border).Background(t.Surface).Children(func() {
		ui.Text(c, title).FontSize(16).FontWeight(600).Padding(12, 16)
		cardDivider(c)
		ui.Column(c).Padding(12, 16).Gap(12).Grow(1).MinWidth(0).Children(contents)
	})
}

// cardDivider separates the rows of a card. The card's own border already
// outlines the group, so the lines between rows sit most of the way toward the
// card's background and leave the labels the strongest thing in it.
func cardDivider(c *ui.Context) ui.Element {
	t := c.Theme()
	return ui.Box(c).Height(1).Shrink(0).AlignSelf(ui.Stretch).Background(t.Border.Mix(t.Surface, 0.7))
}

// pageScroll scrolls a page that is taller than the window. Only the window's
// side edges are left to the scroll, so the bar runs along the window's edge
// and covers no card; the page's own padding sits inside it.
func pageScroll(c *ui.Context, contents func()) ui.Element {
	return ui.Column(c).Grow(1).FillWidth().Padding(20, 0).Children(func() {
		ui.Scroll(c).Grow(1).ScrollbarInsets(0, 2, 0, 0).Children(func() {
			ui.Column(c).FillWidth().Gap(20).Padding(0, 28, 28, 28).Children(contents)
		})
	})
}

// Adapted from Lobe MyGo's Form.Field; persistence stays with each caller.
func settingRow(c *ui.Context, title, description string, controls func()) ui.Element {
	return settingRowHelp(c, title, description, "", controls)
}

// settingRowHelp is settingRow with a question mark after the title, which a
// pointer over it explains while the row itself keeps saying only its name.
func settingRowHelp(c *ui.Context, title, description, help string, controls func()) ui.Element {
	return ui.Row(c.Key(title)).Gap(12).AlignItems(ui.Center).AlignSelf(ui.Stretch).Children(func() {
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(6).Children(func() {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				ui.Text(c, title).FontSize(14).FontWeight(500)
				if help != "" {
					settingHelp(c, help)
				}
			})
			if description != "" {
				ui.Text(c, description).FontSize(12).LineHeight(1.44).TextColor(c.Theme().TextMuted)
			}
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(controls)
	})
}

// settingHelp is the question mark that explains a setting on hover: small and
// muted enough to stay quiet beside the title, with a pointer of its own.
func settingHelp(c *ui.Context, text string) ui.Element {
	t := c.Theme()
	mark := ui.Icon(c, helpIcon).FontSize(14).Padding(2).Shrink(0).
		Cursor(ui.CursorHelp).Tooltip(text).TextColor(t.TextMuted)
	if mark.Hovered() {
		mark.TextColor(t.Text)
	}
	return mark
}

func settingSwitch(c *ui.Context, value *bool, title, description string) bool {
	changed := false
	settingRow(c, title, description, func() {
		changed = ui.Switch(c, value).Label(switchLabel(title)).Changed()
	})
	return changed
}

// settingSwitchHelp is settingSwitch with a question mark that explains it, and
// the explanation also read out as the switch's description.
func settingSwitchHelp(c *ui.Context, value *bool, title, help string) bool {
	changed := false
	settingRowHelp(c, title, "", help, func() {
		changed = ui.Switch(c, value).Label(switchLabel(title)).Description(help).Changed()
	})
	return changed
}

// settingDisclosure is a settings section that opens and closes. Its header
// reads as the rows beside it rather than a level below them: the title at a
// setting's size, at the row's left edge, with the arrow at the far end.
func settingDisclosure(c *ui.Context, title string, open *bool, contents func()) ui.Element {
	return settingDisclosureSummary(c, title, "", open, contents)
}

// settingDisclosureSummary is settingDisclosure with an optional muted summary
// shown on the right when the section is collapsed.
func settingDisclosureSummary(c *ui.Context, title, summary string, open *bool, contents func()) ui.Element {
	t := c.Theme()
	return ui.Column(c.Key(title)).AlignSelf(ui.Stretch).Children(func() {
		p := ui.CollapsibleBase(c.Key("section"), open)
		tr := p.Trigger.AlignSelf(ui.Stretch).AlignItems(ui.Center).Gap(12).
			Padding(3, 0).Radius(t.Radius)
		if tr.Hovered() {
			tr.Background(t.SurfaceHover)
		}
		tr.Children(func() {
			ui.Text(c, title).FontSize(14).FontWeight(500).Grow(1).MinWidth(0).SingleLine()
			if summary != "" && open != nil && !*open {
				ui.Text(c, summary).FontSize(12).TextColor(t.TextMuted).SingleLine().FontFeatures("tnum").Shrink(0)
			}
			ui.Icon(c, chevronIcon).FontSize(16).TextColor(t.TextMuted).Shrink(0).
				Rotate(180 * p.Progress())
		})
		if panel := p.Panel(contents); panel.Valid() {
			panel.Padding(8, 0, 2, 0)
		}
	})
}

// settingCardDisclosure is settingDisclosure for a page whose sections are
// cards: the header row carries the card's own title, so the section reads as
// a peer of the cards above it instead of as a row inside one.
func settingCardDisclosure(c *ui.Context, title string, open *bool, contents func()) ui.Element {
	t := c.Theme()
	return ui.Column(c.Key(title)).AlignSelf(ui.Stretch).Radius(12).
		Border(1, t.Border).Background(t.Surface).Children(func() {
		p := ui.CollapsibleBase(c.Key("section"), open)
		// The header's own hover fills the card's top: its lower corners stay
		// square while the panel takes the card's bottom edge.
		corners := []float32{12}
		if open != nil && *open {
			corners = []float32{12, 12, 0, 0}
		}
		tr := p.Trigger.AlignSelf(ui.Stretch).AlignItems(ui.Center).Gap(12).
			Padding(16).Radius(corners...)
		if tr.Hovered() {
			tr.Background(t.SurfaceHover)
		}
		tr.Children(func() {
			ui.Text(c, title).FontSize(16).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
			ui.Icon(c, chevronIcon).FontSize(16).TextColor(t.TextMuted).Shrink(0).
				Rotate(180 * p.Progress())
		})
		if panel := p.Panel(contents); panel.Valid() {
			panel.Padding(2, 16, 16, 16)
		}
	})
}

// switchLabel names a switch for assistive technology: a title of ASCII, as
// app names usually are, takes the English word.
func switchLabel(title string) string {
	if title != "" && title[0] < 0x80 {
		return title + " switch"
	}
	return title + "开关"
}

// Adapted from Lobe MyGo's Empty, including its optional action area.
func emptyState(c *ui.Context, icon *ui.SVG, title, description string, action func()) {
	t := c.Theme()
	arrive(ui.Column(c).Gap(4).Padding(24, 8).AlignItems(ui.Center).FillWidth()).Children(func() {
		ui.Icon(c, icon).FontSize(32).TextColor(t.TextMuted)
		ui.Text(c, title).FontWeight(500).TextAlign(ui.Center).Margin(8, 0, 0, 0)
		if description != "" {
			ui.Text(c, description).FontSize(13).TextColor(t.TextMuted).TextAlign(ui.Center).MaxWidth(13 * 0.55 * 34)
		}
		if action != nil {
			ui.Row(c).Gap(8).Margin(8, 0, 0, 0).Children(action)
		}
	})
}

// mainTitleBarHeight is the strip at the top of the window that the window
// controls sit in and that drags the window (Linux and Windows; macOS places
// the controls by TrafficLightPosition and measures the strip itself).
const mainTitleBarHeight = 40

// sidebarLogoSize is the DIPs the bird in the sidebar header is drawn at: big
// enough for the eye and the beak of the artwork to read.
const sidebarLogoSize = 28

// The sidebar's rows carry three items, so they can afford the room the
// widget's default rows spend on sections and badges: taller than the text and
// apart from each other, which tells three choices from one block of text.
const (
	sidebarItemPadding = 8
	sidebarItemGap     = 2
)

// sidebarNavItem is one page of the main sidebar.
func sidebarNavItem(c *ui.Context, page string, icon *ui.SVG, label string, active bool) ui.Element {
	t := c.Theme()
	// When the sidebar has keyboard focus, MyGo colors the active item's icon
	// with AccentText (white) assuming a solid Accent fill. Keep AccentText as
	// Accent just for the item build so the icon stays legible on our soft tint.
	sbTheme := *t
	sbTheme.AccentText = t.Accent
	c.SetTheme(&sbTheme)
	item := ui.SidebarItem(c, page, icon, label).
		Padding(sidebarItemPadding, 10).
		Margin(0, 0, sidebarItemGap, 0).
		Gap(8).
		Transition(navMotion)
	c.SetTheme(t)
	if active {
		item.Background(rowSelectionBackground(t)).TextColor(t.Text).FontWeight(500)
	}
	return item
}

func sidebarStatusDot(c *ui.Context, color ui.Color, pending bool) {
	dot := ui.Box(c).Size(6, 6).Radius(3).Background(color).Shrink(0).IgnoreInput(true)
	if pending {
		pulse := dot.Loop("sidebar-pulse", 1200*time.Millisecond, ui.EaseOut)
		dot.Children(func() {
			ui.Box(c).Absolute().Left(-1).Top(-1).Size(8, 8).Radius(4).Border(1, color).
				Scale(1+1.4*pulse, 1+1.4*pulse).Opacity(1 - pulse)
		})
	}
}

// sidebarFooterItem keeps secondary navigation like Settings pinned at the
// bottom of the sidebar with the same visual language as primary nav items.
func sidebarFooterItem(c *ui.Context, id string, icon *ui.SVG, label string, active bool) bool {
	t := c.Theme()
	item := ui.ButtonBase(c.Key("nav-"+id)).Label(label).AlignSelf(ui.Stretch).
		Row().AlignItems(ui.Center).Gap(8).
		Padding(sidebarItemPadding, 10).Radius(t.Radius).Shrink(0).
		Cursor(ui.CursorPointer).Transition(navMotion)
	weight := 400
	if active {
		item.Background(rowSelectionBackground(t)).TextColor(t.Text)
		weight = 500
	} else if item.Hovered() {
		item.Background(t.SurfaceHover)
	}
	item.Children(func() {
		ui.Icon(c, icon).FontSize(16).TextColor(t.Accent).Shrink(0)
		ui.Text(c, label).TextColor(t.Text).FontWeight(weight).SingleLine().Grow(1).MinWidth(0)
	})
	return item.Clicked()
}

func rowSelectionBackground(t *ui.Theme) ui.Color {
	if t.Dark {
		return t.Accent.Alpha(0.22)
	}
	return t.Accent.Alpha(0.13)
}

func styleHistoryList(s *ui.ListState, t *ui.Theme) {
	s.KeepAccent = true
	s.SelectionColor = rowSelectionBackground(t)
	s.SelectionTextColor = t.Text
}

// sidebarLogo is the bird in the sidebar header, a picture of the bird the app
// icon carries, decoded once and kept for the life of the window.
func (a *app) sidebarLogo() *ui.Bitmap {
	if a.logo == nil {
		bmp, err := ui.DecodeBitmap(resources.LogoPNG)
		if err != nil {
			return nil
		}
		a.logo = bmp
	}
	return a.logo
}

func (a *app) historyThumb(c *ui.Context, entry history.Entry, t *ui.Theme, selected bool, size float32) {
	if entry.Kind == string(clip.KindImage) {
		if bmp := a.thumb(entry.ID); bmp != nil {
			ui.Image(c, bmp).Size(size, size).Fit(ui.Contain).Radius(6)
			return
		}
		// An image whose preview is still being decoded holds its square
		// with the placeholder rather than jump to a picture later.
		if a.thumbLoading(entry.ID) {
			skeleton(c, size, size, 6)
			return
		}
	}
	// Filled shapes mark the items that name something on disk (files,
	// folders, images), while text keeps the outline page with its lines: the
	// fill is what tells them apart at 20 DIPs, where the line detail is lost.
	if entry.Kind == string(clip.KindText) {
		if swatch, ok := parseHistoryColor(entry.Text); ok {
			ui.Box(c).Size(size, size).Radius(6).Background(swatch).
				Border(1, t.Border.Alpha(0.85)).Shrink(0)
			return
		}
	}
	icon, fg, bg, border := historyThumbStyle(entry, t, selected)
	ui.Column(c).Size(size, size).Radius(6).Background(bg).
		Border(1, border).AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
		ui.Icon(c, icon).FontSize(size * 0.5).TextColor(fg)
	})
}

func historyThumbStyle(entry history.Entry, t *ui.Theme, selected bool) (icon *ui.SVG, fg, bg, border ui.Color) {
	icon = historyKindIcon(entry)
	var hue ui.Color
	tinted := true
	switch {
	case entry.Kind == string(clip.KindImage):
		if t.Dark {
			hue = ui.Hex("#a78bfa")
		} else {
			hue = ui.Hex("#6d28d9")
		}
	case entry.Kind == string(clip.KindFiles) && entry.Folder:
		hue = t.Accent
	case entry.Kind == string(clip.KindFiles):
		if t.Dark {
			hue = ui.Hex("#fbbf24")
		} else {
			hue = ui.Hex("#b45309")
		}
	case entry.Kind == string(clip.KindText):
		if _, ok := parseHistoryURLHost(entry.Text); ok {
			icon = tabLinkIcon
			if t.Dark {
				hue = ui.Hex("#38bdf8")
			} else {
				hue = ui.Hex("#0369a1")
			}
		} else {
			tinted = false
		}
	default:
		tinted = false
	}
	if !tinted {
		border = t.Border.Alpha(0.7)
		if selected {
			border = t.Border.Mix(t.Accent, 0.35)
		}
		return icon, rowMetaColor(t, selected), rowThumbPlaceholder(t, selected), border
	}
	if t.Dark {
		bg = hue.Alpha(0.16)
		border = hue.Alpha(0.28)
	} else {
		bg = hue.Alpha(0.09)
		border = hue.Alpha(0.20)
	}
	if selected {
		border = hue.Alpha(0.40)
	}
	return icon, hue, bg, border
}

// parseHistoryColor recognizes standalone hex color strings (#RGB, #RRGGBB, #RRGGBBAA).
func parseHistoryColor(raw string) (ui.Color, bool) {
	s := strings.TrimSpace(raw)
	if len(s) == 0 || s[0] != '#' {
		return ui.Transparent, false
	}
	hex := s[1:]
	if len(hex) != 3 && len(hex) != 6 && len(hex) != 8 {
		return ui.Transparent, false
	}
	for i := range len(hex) {
		ch := hex[i]
		isHex := (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')
		if !isHex {
			return ui.Transparent, false
		}
	}
	return ui.Hex(s), true
}

// parseHistoryURLHost extracts the hostname from a single-line http(s) URL.
func parseHistoryURLHost(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.ContainsAny(s, " \t\r\n") {
		return "", false
	}
	if !strings.HasPrefix(s, "https://") && !strings.HasPrefix(s, "http://") {
		return "", false
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", false
	}
	host := u.Hostname()
	if host == "" {
		return "", false
	}
	return host, true
}

func historyKindIcon(entry history.Entry) *ui.SVG {
	switch {
	case entry.Kind == string(clip.KindImage):
		return imageIcon
	case entry.Kind == string(clip.KindFiles) && entry.Folder:
		return folderIcon
	case entry.Kind == string(clip.KindFiles):
		return fileIcon
	default:
		return textIcon
	}
}

// Most rows are local copies, so the row says nothing about them: only a
// synced row is marked, and the source application is named when there is one.
func (a *app) historySource(c *ui.Context, e history.Entry, color ui.Color, fontSize float32) {
	remote := e.Dir == history.DirRemote
	host := ""
	if e.Kind == string(clip.KindText) {
		if h, ok := parseHistoryURLHost(e.Text); ok {
			host = h
		}
	}
	if !remote && e.SourceApp == "" && host == "" {
		return
	}
	ui.Row(c).Grow(1).MinWidth(0).Gap(5).AlignItems(ui.Center).Children(func() {
		if host != "" {
			accent := ui.Hex("#0369a1")
			if c.Theme().Dark {
				accent = ui.Hex("#38bdf8")
			}
			ui.Text(c, host).FontSize(fontSize).TextColor(accent).SingleLine().Shrink(0).Tooltip(host)
			if remote || e.SourceApp != "" {
				ui.Text(c, "·").FontSize(fontSize).TextColor(color).Shrink(0)
			}
		}
		if remote {
			ui.Text(c, a.tr("同步")).FontSize(fontSize).TextColor(color).SingleLine().Shrink(0)
			peer := a.displayName(e.Peer, a.tr("对端"))
			ui.Text(c, peer).FontSize(fontSize).TextColor(color).SingleLine().MinWidth(fontSize * 2).Tooltip(peer)
			if e.SourceApp != "" {
				ui.Text(c, "·").FontSize(fontSize).TextColor(color).Shrink(0)
			}
		}
		if e.SourceApp != "" {
			ui.Text(c, e.SourceApp).FontSize(fontSize).TextColor(color).SingleLine().MinWidth(fontSize * 2).Tooltip(e.SourceApp)
		}
	})
}
