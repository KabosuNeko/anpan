package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"charm.land/bubbles/v2/textinput"
	"github.com/KabosuNeko/anpan/internal/system"
)

func settingByKey(t *testing.T, key string) SettingItem {
	t.Helper()
	for _, cat := range SettingCategories {
		for _, item := range cat.Items {
			if item.Key == key {
				return item
			}
		}
	}
	t.Fatalf("no setting %q", key)
	return SettingItem{}
}

func TestCycleConfig(t *testing.T) {
	cfg := system.DefaultConfig()

	// Toggle Aria2c
	settingByKey(t, "aria2c").Cycle(&cfg, 1)
	if cfg.Aria2c {
		t.Errorf("expected Aria2c to be toggled to false")
	}

	// Connections cycle
	cfg.Connections = 16
	settingByKey(t, "connections").Cycle(&cfg, 1)
	if cfg.Connections != 4 {
		t.Errorf("expected Connections to wrap to 4, got %d", cfg.Connections)
	}

	// Quality cycle
	cfg.PreferQuality = "ask"
	settingByKey(t, "preferQuality").Cycle(&cfg, 1)
	if cfg.PreferQuality != "best" {
		t.Errorf("expected PreferQuality to be best, got %s", cfg.PreferQuality)
	}
	// Video codec cycle
	cfg.VideoCodec = "auto"
	settingByKey(t, "videoCodec").Cycle(&cfg, 1)
	if cfg.VideoCodec != "av1" {
		t.Errorf("expected VideoCodec to be av1, got %s", cfg.VideoCodec)
	}

	// Notifications cycle
	cfg.Notifications = true
	settingByKey(t, "notifications").Cycle(&cfg, 1)
	if cfg.Notifications {
		t.Errorf("expected Notifications to be toggled to false")
	}

	// Speed limit cycle
	cfg.SpeedLimit = "unlimited"
	settingByKey(t, "speedLimit").Cycle(&cfg, 1)
	if cfg.SpeedLimit != "1M" {
		t.Errorf("expected SpeedLimit to be 1M, got %s", cfg.SpeedLimit)
	}

	// Lyrics cycle
	cfg.Lyrics = "synced"
	settingByKey(t, "lyrics").Cycle(&cfg, 1)
	if cfg.Lyrics != "off" {
		t.Errorf("expected Lyrics to be off, got %s", cfg.Lyrics)
	}

	// Torrent seed ratio cycle
	cfg.TorrentSeedRatio = "off"
	settingByKey(t, "torrentSeedRatio").Cycle(&cfg, 1)
	if cfg.TorrentSeedRatio != "1.0" {
		t.Errorf("expected TorrentSeedRatio to be 1.0, got %s", cfg.TorrentSeedRatio)
	}

	// Color theme cycle
	cfg.ColorTheme = "bakery"
	settingByKey(t, "colorTheme").Cycle(&cfg, 1)
	if cfg.ColorTheme != "terminal" {
		t.Errorf("expected ColorTheme to be terminal, got %s", cfg.ColorTheme)
	}
	settingByKey(t, "colorTheme").Cycle(&cfg, 1)
	if cfg.ColorTheme != "bakery" {
		t.Errorf("expected ColorTheme to be bakery, got %s", cfg.ColorTheme)
	}

	// Default search sort cycle
	cfg.DefaultSearchSort = "seeds"
	settingByKey(t, "defaultSearchSort").Cycle(&cfg, 1)
	if cfg.DefaultSearchSort != "size" {
		t.Errorf("expected DefaultSearchSort to be size, got %s", cfg.DefaultSearchSort)
	}

	// Default search category cycle
	cfg.DefaultSearchCat = "all"
	settingByKey(t, "defaultSearchCat").Cycle(&cfg, 1)
	if cfg.DefaultSearchCat != "anime" {
		t.Errorf("expected DefaultSearchCat to be anime, got %s", cfg.DefaultSearchCat)
	}

	// AutoPaste toggle
	cfg.AutoPaste = false
	settingByKey(t, "autoPaste").Cycle(&cfg, 1)
	if !cfg.AutoPaste {
		t.Errorf("expected AutoPaste to be true")
	}
}

func TestCycleSaveDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(home)
	t.Setenv("PWD", home+"/") // Getwd returns it as it is
	at := func(name string) string { return filepath.Join(home, name) }
	for _, tc := range []struct {
		from string
		dir  int
		want string
	}{
		{at("Downloads"), 1, at("Videos")},
		{at("Downloads") + "/", 1, at("Videos")},
		{at("Downloads"), -1, home},
		{home, 1, at("Downloads")},
		{"/elsewhere", 1, at("Videos")},
	} {
		cfg := system.AnpanConfig{OutDir: tc.from}
		if settingByKey(t, "outDir").Cycle(&cfg, tc.dir); cfg.OutDir != tc.want {
			t.Errorf("%s, step %d: got %s, want %s", tc.from, tc.dir, cfg.OutDir, tc.want)
		}
	}
}

func TestFormatSettingVal(t *testing.T) {
	cfg := system.DefaultConfig()
	if val := settingByKey(t, "aria2c").Value(cfg); val != "on" {
		t.Errorf("expected 'on', got %s", val)
	}
	if val := settingByKey(t, "connections").Value(cfg); val != "16" {
		t.Errorf("expected '16', got %s", val)
	}
	if val := settingByKey(t, "notifications").Value(cfg); val != "on" {
		t.Errorf("expected 'on', got %s", val)
	}
	if val := settingByKey(t, "speedLimit").Value(cfg); val != "unlimited" {
		t.Errorf("expected 'unlimited', got %s", val)
	}
	if val := settingByKey(t, "lyrics").Value(cfg); val != "synced" {
		t.Errorf("expected 'synced', got %s", val)
	}
	if val := settingByKey(t, "videoCodec").Value(cfg); val != "auto" {
		t.Errorf("expected 'auto', got %s", val)
	}
	if val := settingByKey(t, "torrentSeedRatio").Value(cfg); val != "off" {
		t.Errorf("expected 'off', got %s", val)
	}
	if val := settingByKey(t, "colorTheme").Value(cfg); val != "bakery" {
		t.Errorf("expected 'bakery', got %s", val)
	}
	if val := settingByKey(t, "defaultSearchSort").Value(cfg); val != "seeds" {
		t.Errorf("expected 'seeds', got %s", val)
	}
	if val := settingByKey(t, "defaultSearchCat").Value(cfg); val != "all" {
		t.Errorf("expected 'all', got %s", val)
	}
	if val := settingByKey(t, "autoPaste").Value(cfg); val != "off" {
		t.Errorf("expected 'off', got %s", val)
	}
}

func TestSettingsCategories(t *testing.T) {
	if len(SettingCategories) != 4 {
		t.Fatalf("expected 4 setting categories, got %d", len(SettingCategories))
	}

	for _, cat := range SettingCategories {
		if len(cat.Items) == 0 {
			t.Errorf("category %s has no items", cat.Title)
		}
	}
}

func TestRenderSettingsViewTabbed(t *testing.T) {
	cfg := system.DefaultConfig()

	// Tab 0: General
	outGen := RenderSettingsView(66, 0, 0, false, textinput.Model{}, cfg)
	if !strings.Contains(outGen, "General") {
		t.Errorf("expected 'General' tab in output")
	}
	if !strings.Contains(outGen, "ask save location") {
		t.Errorf("expected 'ask save location' in General tab")
	}
	if strings.Contains(outGen, "video format (container)") {
		t.Errorf("did not expect video settings in General tab")
	}

	// Tab 1: Video
	outVid := RenderSettingsView(66, 1, 0, false, textinput.Model{}, cfg)
	if !strings.Contains(outVid, "Video") {
		t.Errorf("expected 'Video' tab in output")
	}
	if !strings.Contains(outVid, "video format (container)") {
		t.Errorf("expected video container setting in Video tab")
	}

	// Tab 2: Audio
	outAud := RenderSettingsView(66, 2, 0, false, textinput.Model{}, cfg)
	if !strings.Contains(outAud, "Audio") {
		t.Errorf("expected 'Audio' tab in output")
	}
	if !strings.Contains(outAud, "audio format") {
		t.Errorf("expected audio format setting in Audio tab")
	}

	// Tab 3: Torrent
	outTor := RenderSettingsView(66, 3, 0, false, textinput.Model{}, cfg)
	if !strings.Contains(outTor, "Torrent") {
		t.Errorf("expected 'Torrent' tab in output")
	}
	if !strings.Contains(outTor, "torrent seed ratio") {
		t.Errorf("expected torrent seed ratio in Torrent tab")
	}
}

func TestSettingSaveFailureIsShown(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	m := NewModel("0.0.0-test", "", "")
	// A file where the config folder belongs makes every save fail.
	if err := os.WriteFile(filepath.Join(home, ".config"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	m.stage = StageSettings
	m.cycleSetting(1)
	if m.stage != StageError || !strings.HasPrefix(m.errText, "could not save settings") {
		t.Errorf("stage = %v, errText = %q; want the save error shown", m.stage, m.errText)
	}
}
