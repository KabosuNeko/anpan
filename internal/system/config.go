package system

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/KabosuNeko/anpan/internal/units"
)

type AnpanConfig struct {
	Aria2c            bool   `json:"aria2c"`
	Connections       int    `json:"connections"`
	AskSaveDir        bool   `json:"askSaveDir"`
	OutDir            string `json:"outDir"`
	PreferQuality     string `json:"preferQuality"`  // "ask" | "best" | "1080p" | "audio"
	VideoContainer    string `json:"videoContainer"` // "mp4" | "mkv" | "webm"
	VideoCodec        string `json:"videoCodec"`     // "auto" | "av1" | "vp9" | "avc"
	AudioFormat       string `json:"audioFormat"`    // "mp3" | "m4a" | "opus" | "flac" | "wav"
	CookiesBrowser    string `json:"cookiesBrowser"` // "none" | "chrome" | "firefox" | "brave" | "edge" | "safari"
	Subtitles         string `json:"subtitles"`      // "off" | "embed" | "write"
	SubLangs          string `json:"subLangs"`       // "vi,en" | "all" | "en"
	SponsorBlock      string `json:"sponsorBlock"`   // "off" | "remove" | "mark"
	EmbedMetadata     bool   `json:"embedMetadata"`
	WriteThumbnail    bool   `json:"writeThumbnail"`
	Notifications     bool   `json:"notifications"`
	SpeedLimit        string `json:"speedLimit"`        // "unlimited" | "1M" | "5M" | "10M" | "20M" | "50M"
	Lyrics            string `json:"lyrics"`            // "synced" | "off"
	TorrentSeedRatio  string `json:"torrentSeedRatio"`  // "off" | "1.0" | "2.0" | "unlimited"
	ColorTheme        string `json:"colorTheme"`        // "bakery" | "terminal"
	DefaultSearchSort string `json:"defaultSearchSort"` // "seeds" | "size" | "size-asc" | "peers" | "name" | "source"
	DefaultSearchCat  string `json:"defaultSearchCat"`  // "all" | "anime" | "movies" | "tv" | "games"
	AutoPaste         bool   `json:"autoPaste"`
}

func DefaultConfig() AnpanConfig {
	home, _ := os.UserHomeDir()
	return AnpanConfig{
		Aria2c:            true,
		Connections:       16,
		AskSaveDir:        true,
		OutDir:            filepath.Join(home, "Downloads"),
		PreferQuality:     "ask",
		VideoContainer:    "mp4",
		VideoCodec:        "auto",
		AudioFormat:       "mp3",
		CookiesBrowser:    "none",
		Subtitles:         "off",
		SubLangs:          "vi,en",
		SponsorBlock:      "off",
		EmbedMetadata:     true,
		WriteThumbnail:    false,
		Notifications:     true,
		SpeedLimit:        "unlimited",
		Lyrics:            "synced",
		TorrentSeedRatio:  "off",
		ColorTheme:        "bakery",
		DefaultSearchSort: "seeds",
		DefaultSearchCat:  "all",
		AutoPaste:         false,
	}
}

func configDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "anpan")
}

func configPath() string {
	return filepath.Join(configDir(), "config.json")
}

func LoadConfig() AnpanConfig {
	cfg := DefaultConfig()
	data, err := os.ReadFile(configPath())
	if err != nil {
		return cfg
	}
	loaded := cfg
	if err := json.Unmarshal(data, &loaded); err == nil {
		if loaded.Connections != 4 && loaded.Connections != 8 && loaded.Connections != 16 {
			loaded.Connections = cfg.Connections
		}
		loaded.OutDir = cmp.Or(loaded.OutDir, cfg.OutDir)
		if strings.HasPrefix(loaded.OutDir, "~") { // written by hand, as the docs show it
			loaded.OutDir = units.ResolveUserPath(loaded.OutDir)
		}
		loaded.PreferQuality = cmp.Or(loaded.PreferQuality, cfg.PreferQuality)
		loaded.VideoContainer = cmp.Or(loaded.VideoContainer, cfg.VideoContainer)
		loaded.VideoCodec = cmp.Or(loaded.VideoCodec, cfg.VideoCodec)
		loaded.AudioFormat = cmp.Or(loaded.AudioFormat, cfg.AudioFormat)
		loaded.CookiesBrowser = cmp.Or(loaded.CookiesBrowser, cfg.CookiesBrowser)
		loaded.Subtitles = cmp.Or(loaded.Subtitles, cfg.Subtitles)
		loaded.SubLangs = cmp.Or(loaded.SubLangs, cfg.SubLangs)
		loaded.SponsorBlock = cmp.Or(loaded.SponsorBlock, cfg.SponsorBlock)
		loaded.SpeedLimit = cmp.Or(loaded.SpeedLimit, cfg.SpeedLimit)
		loaded.Lyrics = cmp.Or(loaded.Lyrics, cfg.Lyrics)
		loaded.TorrentSeedRatio = cmp.Or(loaded.TorrentSeedRatio, cfg.TorrentSeedRatio)
		loaded.ColorTheme = cmp.Or(loaded.ColorTheme, cfg.ColorTheme)
		loaded.DefaultSearchSort = cmp.Or(loaded.DefaultSearchSort, cfg.DefaultSearchSort)
		loaded.DefaultSearchCat = cmp.Or(loaded.DefaultSearchCat, cfg.DefaultSearchCat)
		return loaded
	}
	// Keep the unreadable file so the next SaveConfig does not overwrite the user's settings.
	_ = os.Rename(configPath(), configPath()+".bad")
	return cfg
}

func SaveConfig(cfg AnpanConfig) error {
	p := configPath()
	if err := os.MkdirAll(configDir(), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(p, append(data, '\n'))
}
