package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/KabosuNeko/anpan/internal/engine"
	"github.com/KabosuNeko/anpan/internal/system"
	"github.com/KabosuNeko/anpan/internal/units"
)

// Download fetches everything t names into outDir without asking: all files of
// a post, and videos in the quality set in cfg. A link to a video inside a
// playlist gets that video, a link to a playlist gets all of it.
func Download(ctx context.Context, cfg system.AnpanConfig, t *TargetInspection, outDir string, handlers engine.BakeHandlers) (string, error) {
	switch t.Type {
	case TargetVideo:
		return downloadVideo(ctx, cfg, t, outDir, handlers)
	case TargetDirect, TargetTorrent, TargetArchive:
	default:
		return "", fmt.Errorf("not a download link: %s", t.Name)
	}

	aria2c, err := engine.FindAria2c()
	if err != nil {
		return "", err
	}
	switch t.Type {
	case TargetDirect:
		return engine.BakeDirectDownload(ctx, engine.DirectDownloadOptions{
			Aria2cBin:   aria2c,
			URL:         t.URL,
			Filename:    t.Filename,
			OutputDir:   outDir,
			Connections: cfg.Connections,
			SpeedLimit:  cfg.SpeedLimit,
		}, handlers)
	case TargetTorrent:
		return engine.BakeTorrentDownload(ctx, engine.TorrentDownloadOptions{
			Aria2cBin:   aria2c,
			Target:      t.Target,
			OutputDir:   outDir,
			SpeedLimit:  cfg.SpeedLimit,
			SeedRatio:   cfg.TorrentSeedRatio,
			SelectFiles: t.SelectFiles,
		}, handlers)
	}
	if len(t.ArchivePost.Files) > 1 {
		outDir = filepath.Join(outDir, units.Truncate(t.ArchivePost.Title, 60))
	}
	return engine.BakeArchive(ctx, t.ArchivePost.Files, engine.BatchDownloadOptions{
		Aria2cBin:   aria2c,
		OutputDir:   outDir,
		Connections: cfg.Connections,
		SpeedLimit:  cfg.SpeedLimit,
	}, handlers)
}

func downloadVideo(ctx context.Context, cfg system.AnpanConfig, t *TargetInspection, outDir string, handlers engine.BakeHandlers) (string, error) {
	playlist := IsPlaylistURL(t.CleanURL) && !HasVideoID(t.CleanURL)
	var portions []engine.Portion
	cached := ""
	if playlist {
		portions = engine.ExtractPlaylistPortions(PortionOptions(cfg))
	} else {
		post, res, err := ProbeVideo(ctx, cfg, t.CleanURL, nil)
		if err != nil {
			return "", err
		}
		if post != nil {
			return Download(ctx, cfg, post, outDir, handlers)
		}
		cached = res.CachedJSONPath
		defer os.Remove(cached)
		portions = engine.ExtractPortions(res.Meta, PortionOptions(cfg))
	}
	if len(portions) == 0 {
		return "", errors.New("no formats found")
	}
	ytdlp, err := engine.EnsureYtDlpBinary(ctx, nil)
	if err != nil {
		return "", err
	}
	opts := VideoOptions(cfg, ytdlp)
	opts.URL = t.CleanURL
	opts.TimeRange = t.TimeRange
	opts.CachedJSONPath = cached
	opts.Portion = pickPortion(portions, cfg.PreferQuality)
	opts.OutputDir = outDir
	opts.IsPlaylist = playlist
	return engine.BakeVideo(ctx, opts, handlers)
}

// pickPortion applies the preferQuality setting; "ask" has nobody to ask here and means the best.
func pickPortion(portions []engine.Portion, prefer string) engine.Portion {
	kind := engine.PortionKindVideo
	if prefer == "audio" {
		kind = engine.PortionKindAudio
	}
	var found []engine.Portion // best first
	for _, p := range portions {
		if p.Kind != kind {
			continue
		}
		found = append(found, p)
		height := 0
		if _, err := fmt.Sscanf(p.Label, "%dp", &height); prefer == "1080p" && err == nil && height <= 1080 {
			return p
		}
	}
	if len(found) == 0 {
		return portions[0]
	}
	return found[0]
}

// ProbeVideo asks yt-dlp about a link. Photo posts, which yt-dlp cannot
// download, come back as an archive target instead of a result.
func ProbeVideo(ctx context.Context, cfg system.AnpanConfig, url string, onStatus func(string)) (*TargetInspection, *engine.ProbeResult, error) {
	if engine.IsInstagramPostURL(url) {
		if post, err := engine.ProbeInstagramPost(ctx, url); err == nil && post != nil && len(post.Files) > 0 {
			return &TargetInspection{Type: TargetArchive, ArchivePost: post}, nil, nil
		}
	}
	ytdlp, err := engine.EnsureYtDlpBinary(ctx, onStatus)
	if err != nil {
		return nil, nil, err
	}
	if onStatus != nil {
		onStatus("extracting formats with yt-dlp…")
	}
	res, err := engine.ProbeVideo(ctx, ytdlp, url, cfg.CookiesBrowser)
	if err != nil && IsTikTokURL(url) {
		if post, photoErr := engine.ProbeTikTokPhotos(ctx, ytdlp, url, cfg.CookiesBrowser); photoErr == nil && post != nil && len(post.Files) > 0 {
			return &TargetInspection{Type: TargetArchive, ArchivePost: post}, nil, nil
		}
	}
	return nil, res, err
}

// PortionOptions returns the format settings of cfg.
func PortionOptions(cfg system.AnpanConfig) *engine.ExtractPortionsOptions {
	return &engine.ExtractPortionsOptions{
		VideoContainer: cfg.VideoContainer,
		VideoCodec:     cfg.VideoCodec,
		AudioFormat:    cfg.AudioFormat,
		EmbedMetadata:  &cfg.EmbedMetadata,
	}
}

// VideoOptions returns the download settings of cfg; the caller adds what to download and where.
func VideoOptions(cfg system.AnpanConfig, ytdlp string) engine.BakeVideoOptions {
	opts := engine.BakeVideoOptions{
		YtdlpBin:       ytdlp,
		FfmpegLocation: engine.FindFfmpeg(),
		CookiesBrowser: cfg.CookiesBrowser,
		Subtitles:      cfg.Subtitles,
		SubLangs:       cfg.SubLangs,
		SponsorBlock:   cfg.SponsorBlock,
		WriteThumbnail: cfg.WriteThumbnail,
		SpeedLimit:     cfg.SpeedLimit,
	}
	if cfg.Aria2c {
		if ariaBin, err := engine.FindAria2c(); err == nil {
			opts.Aria2cArgs = engine.BuildAria2cArgs(ariaBin, cfg.Connections)
		}
	}
	return opts
}
