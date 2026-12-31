package settings

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/2fa0/snapover/internal/atomicfile"
)

const DefaultMaxImageMB = 20

const DefaultMenuBarIcon = 2

const (
	DefaultMaxFileMB       = 20
	MaxFileMB        int64 = (1<<63 - 1) >> 20
)

const DefaultHistoryMB = 2048

const DefaultLocalSendPort = 53317

const MaxHistoryMB = 1 << 20

const (
	DefaultMaxTextMB = 1
	MaxTextMB        = 20
)

const (
	LangAuto = ""
	LangZH   = "zh"
	LangEN   = "en"
)

const (
	ThemeAuto  = ""
	ThemeLight = "light"
	ThemeDark  = "dark"
)

const (
	LightThemeDefault  = ""
	LightThemePaper    = "paper"
	LightThemeSage     = "sage"
	LightThemeLavender = "lavender"
	LightThemeRose     = "rose"
)

const (
	DarkThemeDefault    = ""
	DarkThemeNord       = "nord"
	DarkThemeCatppuccin = "catppuccin"
	DarkThemeForest     = "forest"
	DarkThemeAmber      = "amber"
)

// The quick history window keeps the flyout defaults until the user drags it
// to another size. The bounds keep it usable: it must still show a few rows,
// and it cannot grow beyond what the work area can hold.
const (
	DefaultPickerWidth  = 380
	DefaultPickerHeight = 440
	MinPickerWidth      = 280
	MaxPickerWidth      = 1200
	MinPickerHeight     = 200
	MaxPickerHeight     = 1000
)

const (
	DiscoveryVisibilityAll    = ""
	DiscoveryVisibilityPaired = "paired"
	DiscoveryVisibilityOff    = "off"
)

// Values is the small set of options the settings page can change.
// MenuBarIcon keeps its original key and icon IDs for both platforms.
type Values struct {
	PrivacyMode  bool         `json:"privacy_mode,omitempty"`
	ExcludedApps ExcludedApps `json:"excluded_apps,omitempty"`
	// ExcludedWhitelist treats ExcludedApps as the only apps to record and
	// sync, instead of the apps to leave alone.
	ExcludedWhitelist    bool   `json:"excluded_whitelist,omitempty"`
	Paused               bool   `json:"paused"`
	TextOnly             bool   `json:"text_only"`
	MaxImageMB           int    `json:"max_image_mb"`
	MaxTextMB            int    `json:"max_text_mb"`
	MaxFileMB            int64  `json:"max_file_mb"`
	OpenAtLogin          bool   `json:"open_at_login"`
	MenuBarIcon          int    `json:"menu_bar_icon,omitempty"`
	KeepAwake            bool   `json:"keep_awake,omitempty"`
	ReceiveDir           string `json:"receive_dir,omitempty"`
	DisableSendTo        bool   `json:"disable_send_to,omitempty"`
	LocalSendEnabled     bool   `json:"localsend_enabled,omitempty"`
	LocalSendAlias       string `json:"localsend_alias,omitempty"`
	LocalSendPort        int    `json:"localsend_port,omitempty"`
	LocalSendPIN         string `json:"localsend_pin,omitempty"`
	LocalSendRequirePIN  bool   `json:"localsend_require_pin,omitempty"`
	LocalSendDisableText bool   `json:"localsend_disable_text,omitempty"`
	WebAccessEnabled     bool   `json:"web_access_enabled,omitempty"`
	WebAccessSegment     string `json:"web_access_segment,omitempty"`
	PickerShortcut       string `json:"picker_shortcut,omitempty"`
	PickerWidth          int    `json:"picker_width,omitempty"`
	PickerHeight         int    `json:"picker_height,omitempty"`
	CopyShortcut         string `json:"copy_shortcut,omitempty"`
	ManualSync           bool   `json:"manual_sync,omitempty"`
	AllowTailscale       bool   `json:"allow_tailscale,omitempty"`
	// Standalone keeps the app off the network: no listener, discovery,
	// LocalSend or shell send entries. Pairing, history and identity are kept,
	// so turning it off restores sync without pairing again.
	Standalone   bool   `json:"standalone,omitempty"`
	HistoryMaxMB int    `json:"history_max_mb"`
	Language     string `json:"language,omitempty"`
	Theme        string `json:"theme,omitempty"`
	LightTheme   string `json:"light_theme,omitempty"`
	DarkTheme    string `json:"dark_theme,omitempty"`

	WindowsNetworkGuideDismissed bool `json:"windows_network_guide_dismissed,omitempty"`
	MacNetworkGuideDismissed     bool `json:"mac_network_guide_dismissed,omitempty"`

	// DiscoveryMode is empty when every physical segment is used, including
	// segments that appear later. "selected" limits discovery to DiscoveryNets.
	// DiscoverySeen records segments present at the last explicit edit, so a
	// newly attached segment stays unchecked and can be called out.
	DiscoveryMode       string   `json:"discovery_mode,omitempty"`
	DiscoveryNets       []string `json:"discovery_nets,omitempty"`
	DiscoverySeen       []string `json:"discovery_seen,omitempty"`
	DiscoveryVisibility string   `json:"discovery_visibility,omitempty"`
	HideBroadcastName   bool     `json:"hide_broadcast_name,omitempty"`
}

// File is settings.json in the data directory.
type File struct {
	Path   string
	Values Values
}

func Load(dataDir string) (*File, error) {
	f := &File{
		Path:   filepath.Join(dataDir, "settings.json"),
		Values: Values{MaxImageMB: DefaultMaxImageMB, MaxTextMB: DefaultMaxTextMB, MaxFileMB: DefaultMaxFileMB, HistoryMaxMB: DefaultHistoryMB, MenuBarIcon: DefaultMenuBarIcon, LocalSendPort: DefaultLocalSendPort},
	}
	buf, err := os.ReadFile(f.Path)
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return nil, err
	}
	if len(buf) == 0 {
		return f, nil
	}
	if err := json.Unmarshal(buf, &f.Values); err != nil {
		return nil, err
	}
	f.Values.MaxImageMB = clampMB(f.Values.MaxImageMB)
	f.Values.MaxTextMB = clampTextMB(f.Values.MaxTextMB)
	f.Values.MaxFileMB = clampFileMB(f.Values.MaxFileMB)
	f.Values.MenuBarIcon = clampMenuBarIcon(f.Values.MenuBarIcon)
	f.Values.Language = normalizeLanguage(f.Values.Language)
	f.Values.Theme = normalizeTheme(f.Values.Theme)
	f.Values.LightTheme = normalizeLightTheme(f.Values.LightTheme)
	f.Values.DarkTheme = normalizeDarkTheme(f.Values.DarkTheme)
	f.Values.WebAccessSegment = strings.TrimSpace(f.Values.WebAccessSegment)
	f.Values.PickerWidth, f.Values.PickerHeight = clampPickerSize(f.Values.PickerWidth, f.Values.PickerHeight)
	f.Values.ExcludedApps = f.Values.ExcludedApps.Clean()
	f.Values.LocalSendPort = clampLocalSendPort(f.Values.LocalSendPort)
	f.Values.DiscoveryVisibility = normalizeDiscoveryVisibility(f.Values.DiscoveryVisibility)
	if f.Values.HistoryMaxMB <= 0 {
		f.Values.HistoryMaxMB = DefaultHistoryMB
	}
	if f.Values.HistoryMaxMB > MaxHistoryMB {
		f.Values.HistoryMaxMB = MaxHistoryMB
	}
	return f, nil
}

func (f *File) Save() error {
	if f.Values.HistoryMaxMB <= 0 {
		f.Values.HistoryMaxMB = DefaultHistoryMB
	}
	if f.Values.HistoryMaxMB > MaxHistoryMB {
		f.Values.HistoryMaxMB = MaxHistoryMB
	}
	f.Values.MaxImageMB = clampMB(f.Values.MaxImageMB)
	f.Values.MaxTextMB = clampTextMB(f.Values.MaxTextMB)
	f.Values.MaxFileMB = clampFileMB(f.Values.MaxFileMB)
	f.Values.MenuBarIcon = clampMenuBarIcon(f.Values.MenuBarIcon)
	f.Values.Language = normalizeLanguage(f.Values.Language)
	f.Values.Theme = normalizeTheme(f.Values.Theme)
	f.Values.LightTheme = normalizeLightTheme(f.Values.LightTheme)
	f.Values.DarkTheme = normalizeDarkTheme(f.Values.DarkTheme)
	f.Values.WebAccessSegment = strings.TrimSpace(f.Values.WebAccessSegment)
	f.Values.PickerWidth, f.Values.PickerHeight = clampPickerSize(f.Values.PickerWidth, f.Values.PickerHeight)
	f.Values.ExcludedApps = f.Values.ExcludedApps.Clean()
	f.Values.LocalSendPort = clampLocalSendPort(f.Values.LocalSendPort)
	f.Values.DiscoveryVisibility = normalizeDiscoveryVisibility(f.Values.DiscoveryVisibility)
	buf, err := json.MarshalIndent(f.Values, "", "  ")
	if err != nil {
		return err
	}
	buf = append(buf, '\n')
	if err := os.MkdirAll(filepath.Dir(f.Path), 0o700); err != nil {
		return err
	}
	return atomicfile.Write(f.Path, buf, 0o600)
}

func clampFileMB(n int64) int64 {
	if n < 1 {
		return DefaultMaxFileMB
	}
	return min(n, MaxFileMB)
}

func clampMenuBarIcon(n int) int {
	if n < 1 || n > 3 {
		return DefaultMenuBarIcon
	}
	return n
}

func normalizeLanguage(lang string) string {
	switch lang {
	case LangZH, LangEN:
		return lang
	default:
		return LangAuto
	}
}

func normalizeTheme(theme string) string {
	switch theme {
	case ThemeLight, ThemeDark:
		return theme
	default:
		return ThemeAuto
	}
}

func normalizeLightTheme(name string) string {
	switch name {
	case LightThemePaper, LightThemeSage, LightThemeLavender, LightThemeRose:
		return name
	default:
		return LightThemeDefault
	}
}

func normalizeDarkTheme(name string) string {
	switch name {
	case DarkThemeNord, DarkThemeCatppuccin, DarkThemeForest, DarkThemeAmber:
		return name
	default:
		return DarkThemeDefault
	}
}

func clampTextMB(n int) int {
	if n < 1 {
		return DefaultMaxTextMB
	}
	return min(n, MaxTextMB)
}

// PickerSize returns the stored quick history size, clamped to the supported
// range so a hand-edited settings file cannot open an unusable window.
func (f *File) PickerSize() (int, int) {
	return clampPickerSize(f.Values.PickerWidth, f.Values.PickerHeight)
}

func clampPickerSize(width, height int) (int, int) {
	if width < MinPickerWidth {
		width = DefaultPickerWidth
	}
	if width > MaxPickerWidth {
		width = MaxPickerWidth
	}
	if height < MinPickerHeight {
		height = DefaultPickerHeight
	}
	if height > MaxPickerHeight {
		height = MaxPickerHeight
	}
	return width, height
}

func clampMB(n int) int {
	if n < 1 {
		return DefaultMaxImageMB
	}
	if n > DefaultMaxImageMB {
		return DefaultMaxImageMB
	}
	return n
}

func clampLocalSendPort(port int) int {
	if port < 1024 || port > 65535 {
		return DefaultLocalSendPort
	}
	return port
}

func normalizeDiscoveryVisibility(v string) string {
	switch v {
	case DiscoveryVisibilityPaired, DiscoveryVisibilityOff:
		return v
	default:
		return DiscoveryVisibilityAll
	}
}
