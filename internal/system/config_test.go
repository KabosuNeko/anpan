package system

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()
	if !cfg.Aria2c {
		t.Errorf("expected Aria2c true by default")
	}
	if cfg.Connections != 16 {
		t.Errorf("expected Connections 16 by default, got %d", cfg.Connections)
	}
	if cfg.VideoContainer != "mp4" {
		t.Errorf("expected mp4 container by default, got %s", cfg.VideoContainer)
	}
	if cfg.VideoCodec != "auto" {
		t.Errorf("expected auto videoCodec by default, got %s", cfg.VideoCodec)
	}
	if cfg.AudioFormat != "mp3" {
		t.Errorf("expected mp3 audioFormat by default, got %s", cfg.AudioFormat)
	}
	if !cfg.Notifications {
		t.Errorf("expected Notifications true by default")
	}
	if cfg.SpeedLimit != "unlimited" {
		t.Errorf("expected SpeedLimit unlimited by default, got %s", cfg.SpeedLimit)
	}
	if cfg.Lyrics != "synced" {
		t.Errorf("expected Lyrics synced by default, got %s", cfg.Lyrics)
	}
	if cfg.TorrentSeedRatio != "off" {
		t.Errorf("expected TorrentSeedRatio off by default, got %s", cfg.TorrentSeedRatio)
	}
	if cfg.ColorTheme != "bakery" {
		t.Errorf("expected ColorTheme bakery by default, got %s", cfg.ColorTheme)
	}
	if cfg.DefaultSearchSort != "seeds" {
		t.Errorf("expected DefaultSearchSort seeds by default, got %s", cfg.DefaultSearchSort)
	}
	if cfg.DefaultSearchCat != "all" {
		t.Errorf("expected DefaultSearchCat all by default, got %s", cfg.DefaultSearchCat)
	}
	if cfg.AutoPaste {
		t.Errorf("expected AutoPaste false by default")
	}
}

func TestSaveAndLoadConfig(t *testing.T) {
	isolateTestHome(t)

	cfg := DefaultConfig()
	cfg.Connections = 8
	cfg.PreferQuality = "1080p"
	cfg.AudioFormat = "flac"
	cfg.ColorTheme = "terminal"
	cfg.TorrentSeedRatio = "1.0"
	cfg.AutoPaste = true

	if err := SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig failed: %v", err)
	}

	loaded := LoadConfig()
	if loaded.Connections != 8 {
		t.Errorf("expected 8 connections, got %d", loaded.Connections)
	}
	if loaded.PreferQuality != "1080p" {
		t.Errorf("expected preferQuality 1080p, got %s", loaded.PreferQuality)
	}
	if loaded.AudioFormat != "flac" {
		t.Errorf("expected audioFormat flac, got %s", loaded.AudioFormat)
	}
	if loaded.ColorTheme != "terminal" {
		t.Errorf("expected ColorTheme terminal, got %s", loaded.ColorTheme)
	}
	if loaded.TorrentSeedRatio != "1.0" {
		t.Errorf("expected TorrentSeedRatio 1.0, got %s", loaded.TorrentSeedRatio)
	}
	if !loaded.AutoPaste {
		t.Errorf("expected AutoPaste true, got false")
	}
}

func TestLoadConfigKeepsUnparseableFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	if err := os.MkdirAll(configDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	broken := []byte(`{"outDir": "/my/dir",}`)
	if err := os.WriteFile(configPath(), broken, 0o644); err != nil {
		t.Fatal(err)
	}

	_ = LoadConfig()
	if err := SaveConfig(DefaultConfig()); err != nil {
		t.Fatal(err)
	}

	kept, err := os.ReadFile(configPath() + ".bad")
	if err != nil || string(kept) != string(broken) {
		t.Errorf("broken config should be kept as .bad, got %q, err %v", kept, err)
	}
}

func TestLoadConfigReplacesUnsupportedConnections(t *testing.T) {
	isolateTestHome(t)

	cfg := DefaultConfig()
	cfg.Connections = 32 // offered by older versions, rejected by aria2c
	if err := SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if got := LoadConfig().Connections; got != 16 {
		t.Errorf("connections = %d, want 16", got)
	}
}

func TestLoadConfigExpandsHomeInOutDir(t *testing.T) {
	isolateTestHome(t)
	cfg := DefaultConfig()
	want := filepath.Join(filepath.Dir(cfg.OutDir), "Videos")
	cfg.OutDir = "~/Videos"
	if err := SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if got := LoadConfig().OutDir; got != want {
		t.Errorf("outDir = %q, want %q", got, want)
	}
}

func TestLoadConfigFillsEmptySettings(t *testing.T) {
	isolateTestHome(t)
	want := DefaultConfig()
	if err := SaveConfig(AnpanConfig{Aria2c: want.Aria2c, AskSaveDir: want.AskSaveDir, EmbedMetadata: want.EmbedMetadata, Notifications: want.Notifications}); err != nil {
		t.Fatal(err)
	}
	if got := LoadConfig(); got != want {
		t.Errorf("got %+v, want the defaults", got)
	}
}
