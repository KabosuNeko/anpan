package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/KabosuNeko/anpan/internal/system"
	"github.com/KabosuNeko/anpan/internal/units"
)

type config = system.AnpanConfig

// SettingItem is one row of the settings. The first choice stands for a value that is not in the list.
type SettingItem struct {
	Key     string // as in config.json
	Label   string
	Choices []string              // for a switch: the texts for on and off
	Field   func(cfg *config) any // a *bool, *int or *string
}

type SettingCategory struct {
	Title      string
	ShortTitle string
	Items      []SettingItem
}

var (
	onOff                    = []string{"on", "off"}
	defaultSearchSortChoices = []string{"seeds", "size", "size-asc", "peers", "name", "source"}
)

var SettingCategories = []SettingCategory{
	{"General", "General", []SettingItem{
		{"askSaveDir", "ask save location", []string{"always ask", "use default"}, func(c *config) any { return &c.AskSaveDir }},
		{"outDir", "default save dir", nil, func(c *config) any { return &c.OutDir }}, // see getDirPresets
		{"colorTheme", "color theme", []string{"bakery", "terminal"}, func(c *config) any { return &c.ColorTheme }},
		{"notifications", "desktop notifications", onOff, func(c *config) any { return &c.Notifications }},
		{"autoPaste", "auto-paste clipboard", onOff, func(c *config) any { return &c.AutoPaste }},
		{"speedLimit", "speed limit", []string{"unlimited", "1M", "5M", "10M", "20M", "50M"}, func(c *config) any { return &c.SpeedLimit }},
	}},
	{"Video (yt-dlp)", "Video", []SettingItem{
		{"videoContainer", "video format (container)", []string{"mp4", "mkv", "webm"}, func(c *config) any { return &c.VideoContainer }},
		{"videoCodec", "video codec preference", []string{"auto", "av1", "vp9", "avc"}, func(c *config) any { return &c.VideoCodec }},
		{"preferQuality", "auto-select quality", []string{"ask", "best", "1080p", "audio"}, func(c *config) any { return &c.PreferQuality }},
		{"subtitles", "subtitles", []string{"off", "embed", "write"}, func(c *config) any { return &c.Subtitles }},
		{"subLangs", "subtitle languages", []string{"vi,en", "all", "en"}, func(c *config) any { return &c.SubLangs }},
		{"sponsorBlock", "sponsorblock", []string{"off", "remove", "mark"}, func(c *config) any { return &c.SponsorBlock }},
		{"cookiesBrowser", "browser cookies", []string{"none", "chrome", "firefox", "brave", "edge", "safari"}, func(c *config) any { return &c.CookiesBrowser }},
	}},
	{"Audio & Music", "Audio", []SettingItem{
		{"audioFormat", "audio format", []string{"mp3", "m4a", "opus", "flac", "wav"}, func(c *config) any { return &c.AudioFormat }},
		{"embedMetadata", "embed audio tags & cover", onOff, func(c *config) any { return &c.EmbedMetadata }},
		{"lyrics", "download synced lyrics (.lrc)", []string{"synced", "off"}, func(c *config) any { return &c.Lyrics }},
		{"writeThumbnail", "write thumbnail image", onOff, func(c *config) any { return &c.WriteThumbnail }},
	}},
	{"Torrent & aria2c", "Torrent", []SettingItem{
		{"aria2c", "aria2c accelerator", onOff, func(c *config) any { return &c.Aria2c }},
		{"connections", "aria2c connections (-x -s)", []string{"16", "4", "8"}, func(c *config) any { return &c.Connections }},
		{"torrentSeedRatio", "torrent seed ratio", []string{"off", "1.0", "2.0", "unlimited"}, func(c *config) any { return &c.TorrentSeedRatio }},
		{"defaultSearchCat", "default search category", []string{"all", "anime", "movies", "tv", "games"}, func(c *config) any { return &c.DefaultSearchCat }},
		{"defaultSearchSort", "default search sort", defaultSearchSortChoices, func(c *config) any { return &c.DefaultSearchSort }},
	}},
}

func getDirPresets() []string {
	home, _ := os.UserHomeDir()
	cwd, _ := os.Getwd()
	return []string{
		filepath.Join(home, "Downloads"),
		filepath.Join(home, "Videos"),
		filepath.Join(home, "Desktop"),
		filepath.Clean(cwd),
	}
}

// Value is the text shown for the setting.
func (s SettingItem) Value(cfg config) string {
	switch v := s.Field(&cfg).(type) {
	case *bool:
		if *v {
			return s.Choices[0]
		}
		return s.Choices[1]
	case *int:
		return strconv.Itoa(*v)
	case *string:
		if s.Key == "outDir" {
			home, _ := os.UserHomeDir()
			return units.ShortenPath(*v, home, 22)
		}
		return *v
	}
	return ""
}

// Cycle steps the setting to its next (dir 1) or previous (dir -1) choice.
func (s SettingItem) Cycle(cfg *config, dir int) {
	switch v := s.Field(cfg).(type) {
	case *bool:
		*v = !*v
	case *int:
		*v, _ = strconv.Atoi(cycleChoice(s.Choices, strconv.Itoa(*v), 0, dir))
	case *string:
		if s.Key == "outDir" {
			*v = cycleChoice(getDirPresets(), filepath.Clean(*v), 0, dir)
			return
		}
		*v = cycleChoice(s.Choices, *v, 0, dir)
	}
	if s.Key == "colorTheme" {
		ApplyTheme(cfg.ColorTheme)
	}
}

// cycleChoice returns the entry dir steps from cur in choices, wrapping at both ends.
// When cur is not present it falls back to choices[def].
func cycleChoice[T comparable](choices []T, cur T, def int, dir int) T {
	idx := slices.Index(choices, cur)
	if idx < 0 {
		idx = def
	}
	return choices[(idx+dir+len(choices))%len(choices)]
}

func (m *Model) openSettings() {
	m.stage = StageSettings
	m.openSettingsTab(0)
}

func (m *Model) openSettingsTab(tab int) {
	m.settingsTab = tab
	m.settingsIndex = 0
}

// settingsKey handles the keys of the settings.
func (m *Model) settingsKey(key string) (_ tea.Cmd, handled bool) {
	items, tabs := SettingCategories[m.settingsTab].Items, len(SettingCategories)
	if m.editingDir {
		switch key {
		case "enter":
			if val := strings.TrimSpace(m.settingsDir.Value()); val != "" {
				m.config.OutDir = units.ResolveUserPath(val)
				m.saveConfig()
			}
			m.editingDir = false
		case "esc":
			m.editingDir = false
		case "up", "ctrl+k", "down", "ctrl+j":
		default:
			return nil, false
		}
		return nil, true
	}

	switch key {
	case "esc":
		m.stage = StageInput
	case "tab", "]", ">", "n":
		m.openSettingsTab((m.settingsTab + 1) % tabs)
	case "shift+tab", "[", "<", "p":
		m.openSettingsTab((m.settingsTab - 1 + tabs) % tabs)
	case "1", "2", "3", "4":
		m.openSettingsTab(int(key[0] - '1'))
	case "left", "h":
		m.cycleSetting(-1)
	case "right", "l", "space":
		m.cycleSetting(1)
	case "enter":
		if items[m.settingsIndex].Key != "outDir" {
			m.cycleSetting(1)
			break
		}
		m.editingDir = true
		m.settingsDir.SetValue(m.config.OutDir)
		m.settingsDir.Focus()
	default:
		return nil, stepCursor(key, &m.settingsIndex, len(items))
	}
	return nil, true
}

// cycleSetting steps the selected setting to its next (dir 1) or previous (dir -1) value and saves it.
func (m *Model) cycleSetting(dir int) {
	SettingCategories[m.settingsTab].Items[m.settingsIndex].Cycle(&m.config, dir)
	m.saveConfig()
}

// saveConfig writes the settings; a failure is shown, since the change would be lost at the next start.
func (m *Model) saveConfig() {
	if err := system.SaveConfig(m.config); err != nil {
		m.fail("could not save settings: " + err.Error())
	}
}

func RenderSettingsView(width int, activeTab int, selectedIndex int, editingDir bool, dirInput textinput.Model, cfg config) string {
	rowWidth := max(width-4, 30)

	var tabs []string
	for i, cat := range SettingCategories {
		title := cat.ShortTitle
		if rowWidth >= 62 {
			title = cat.Title
		}
		if i == activeTab {
			tabs = append(tabs, styleTitle.Render("["+title+"]"))
		} else {
			tabs = append(tabs, styleDim.Render(" "+title+" "))
		}
	}
	lines := []string{strings.Join(tabs, " "), styleSubtle.Render(strings.Repeat("─", rowWidth))}

	for i, item := range SettingCategories[activeTab].Items {
		left, valueStyle := "  "+styleRegular.Render(item.Label), styleDim
		if i == selectedIndex {
			left, valueStyle = styleTitle.Render("> ")+styleRegular.Render(item.Label), styleRegular
		}
		right := valueStyle.Render("[ " + item.Value(cfg) + " ]")
		if i == selectedIndex && editingDir {
			right = styleDim.Render("[ ") + dirInput.View() + styleDim.Render(" ]")
		}
		gap := max(rowWidth-lipgloss.Width(left)-lipgloss.Width(right), 1)
		lines = append(lines, left+strings.Repeat(" ", gap)+right)
	}
	return RenderBunCard("settings", width, strings.Join(lines, "\n"))
}
