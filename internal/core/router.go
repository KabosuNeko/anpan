package core

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/KabosuNeko/anpan/internal/engine"
	"github.com/KabosuNeko/anpan/internal/units"
)

type TargetType string

const (
	TargetTorrent TargetType = "torrent"
	TargetDirect  TargetType = "direct"
	TargetArchive TargetType = "archive"
	TargetVideo   TargetType = "video"
	TargetSeed    TargetType = "seed"
	TargetSearch  TargetType = "search"
)

type TargetInspection struct {
	Type TargetType

	// For torrent
	Target      string
	Name        string
	SelectFiles []int // indexes of the wanted files; empty means all

	// For search
	SearchQuery string

	// For direct
	URL      string
	Filename string

	// For archive
	ArchivePost *engine.ArchivePost

	// For video
	CleanURL  string
	TimeRange string
}

var directExtensions = map[string]bool{
	"iso": true, "img": true, "zip": true, "tar": true, "gz": true,
	"bz2": true, "xz": true, "7z": true, "rar": true, "tgz": true,
	"bin": true, "pkg": true, "deb": true, "rpm": true, "appimage": true,
	"exe": true, "dmg": true, "pdf": true, "epub": true, "apk": true,
	"jar": true,
}

// imageExtensions are direct only when the server confirms an image: wikis use
// such names for pages too.
var imageExtensions = map[string]bool{
	"png": true, "jpg": true, "jpeg": true, "gif": true, "webp": true,
}

var archiveProbes = []struct {
	match   func(string) bool
	probe   func(context.Context, string) (*engine.ArchivePost, error)
	loadErr string
	empty   string
}{
	{engine.IsArchivePostURL, engine.ProbeArchivePost, "archive post could not be loaded", "no downloadable files or attachments found in this post"},
	{engine.IsPixivURL, engine.ProbePixivPost, "pixiv artwork could not be loaded", "no images found for this pixiv artwork"},
	{engine.IsBooruURL, engine.ProbeBooruPost, "booru post could not be loaded", "no image found for this booru post"},
	{engine.IsPixeldrainListURL, engine.ProbePixeldrainList, "pixeldrain list could not be loaded", "no files found in this pixeldrain list"},
	{engine.IsImgurURL, engine.ProbeImgurAlbum, "imgur album could not be loaded", "no images found in this imgur album"},
	{engine.IsArchiveOrgURL, engine.ProbeArchiveOrg, "archive.org item could not be loaded", "no files found in this archive.org item"},
}

func ParseMagnetName(magnetURI string) string {
	u, err := url.Parse(magnetURI)
	if err != nil {
		return "BitTorrent Transfer"
	}
	dn := u.Query().Get("dn")
	if dn != "" {
		return strings.ReplaceAll(dn, "+", " ")
	}
	xt := u.Query().Get("xt")
	if xt != "" {
		parts := strings.Split(xt, ":")
		hash := parts[len(parts)-1]
		if len(hash) > 10 {
			hash = hash[:10]
		}
		return "Torrent (" + hash + ")"
	}
	return "BitTorrent Transfer"
}

func extractFilenameFromURL(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "download"
	}
	base := path.Base(u.Path)
	if base == "/" || base == "." {
		return "download"
	}
	if clean := engine.SanitizeFilename(base); clean != "" {
		return clean
	}
	return "download"
}

// CleanLocalPath cleans dragged paths, unescapes spaces, strips quotes, and expands ~.
func CleanLocalPath(raw string) string {
	s := strings.TrimSpace(raw)
	if (strings.HasPrefix(s, "'") && strings.HasSuffix(s, "'")) ||
		(strings.HasPrefix(s, "\"") && strings.HasSuffix(s, "\"")) ||
		(strings.HasPrefix(s, "`") && strings.HasSuffix(s, "`")) {
		if len(s) >= 2 {
			s = s[1 : len(s)-1]
		}
	}
	s = strings.TrimPrefix(s, "file://")
	s = strings.ReplaceAll(s, `\ `, " ")
	if strings.HasPrefix(s, "~") {
		return units.ResolveUserPath(s)
	}
	return s
}

func InspectTarget(ctx context.Context, rawInput string) (*TargetInspection, error) {
	trimmed := strings.TrimSpace(rawInput)

	// Bare InfoHash check (check raw trimmed input before path resolution)
	if engine.IsInfoHash(trimmed) {
		mag := engine.BuildMagnet(trimmed, "", nil)
		name := trimmed
		if len(name) > 10 {
			name = name[:10]
		}
		return &TargetInspection{
			Type:   TargetTorrent,
			Target: mag,
			Name:   "Torrent (" + name + ")",
		}, nil
	}

	cleaned := CleanLocalPath(trimmed)

	// Explicit seed prefix
	if strings.HasPrefix(strings.ToLower(trimmed), "seed ") || strings.HasPrefix(strings.ToLower(trimmed), "/seed ") {
		seedPath := trimmed[5:]
		if strings.HasPrefix(strings.ToLower(trimmed), "/seed ") {
			seedPath = trimmed[6:]
		}
		cleanSeed := CleanLocalPath(seedPath)
		fi, err := os.Stat(cleanSeed)
		if err != nil {
			return nil, fmt.Errorf("seed path not found: %w", err)
		}
		return &TargetInspection{
			Type:     TargetSeed,
			Target:   cleanSeed,
			Name:     fi.Name(),
			Filename: fi.Name(),
		}, nil
	}

	// Search prefix: ?, /search, search, s
	if strings.HasPrefix(trimmed, "?") || strings.HasPrefix(strings.ToLower(trimmed), "/search ") || strings.HasPrefix(strings.ToLower(trimmed), "search ") || strings.HasPrefix(strings.ToLower(trimmed), "s ") {
		q := strings.TrimPrefix(trimmed, "?")
		if strings.HasPrefix(strings.ToLower(q), "/search ") {
			q = q[8:]
		} else if strings.HasPrefix(strings.ToLower(q), "search ") {
			q = q[7:]
		} else if strings.HasPrefix(strings.ToLower(q), "s ") {
			q = q[2:]
		}
		q = strings.TrimSpace(q)
		if q != "" {
			return &TargetInspection{
				Type:        TargetSearch,
				SearchQuery: q,
				Name:        q,
			}, nil
		}
	}

	// Local file or directory on disk (Seed candidate if not .torrent)
	if fi, err := os.Stat(cleaned); err == nil {
		if !strings.HasSuffix(strings.ToLower(cleaned), ".torrent") {
			return &TargetInspection{
				Type:     TargetSeed,
				Target:   cleaned,
				Name:     fi.Name(),
				Filename: fi.Name(),
			}, nil
		}
		// Local .torrent file
		absPath, _ := filepath.Abs(cleaned)
		name := strings.TrimSuffix(fi.Name(), ".torrent")
		return &TargetInspection{
			Type:   TargetTorrent,
			Target: absPath,
			Name:   name,
		}, nil
	}

	// Magnet URI check
	if strings.HasPrefix(strings.ToLower(trimmed), "magnet:?") {
		enriched := engine.EnrichMagnetWithTrackers(trimmed)
		return &TargetInspection{
			Type:   TargetTorrent,
			Target: enriched,
			Name:   ParseMagnetName(trimmed),
		}, nil
	}

	// Multi-word input that is not a URL -> TargetSearch
	if strings.Contains(trimmed, " ") && !strings.Contains(trimmed, "://") {
		return &TargetInspection{
			Type:        TargetSearch,
			SearchQuery: trimmed,
			Name:        trimmed,
		}, nil
	}

	if strings.HasSuffix(trimmed, ".torrent") || strings.Contains(trimmed, ".torrent?") {
		parts := strings.Split(trimmed, "?")
		name := strings.TrimSuffix(path.Base(parts[0]), ".torrent")
		return &TargetInspection{
			Type:   TargetTorrent,
			Target: trimmed,
			Name:   name,
		}, nil
	}

	parsedInput := ParseURLInput(trimmed)
	cleanURL := StripYouTubeMix(parsedInput.CleanURL)

	for _, ap := range archiveProbes {
		if !ap.match(cleanURL) {
			continue
		}
		archive, err := ap.probe(ctx, cleanURL)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", ap.loadErr, err)
		}
		if archive != nil && len(archive.Files) > 0 {
			return &TargetInspection{
				Type:        TargetArchive,
				ArchivePost: archive,
			}, nil
		}
		return nil, errors.New(ap.empty)
	}

	if engine.IsCloudHostURL(cleanURL) {
		cloudFile, err := engine.ProbeCloudHost(ctx, cleanURL)
		if err == nil && cloudFile != nil {
			return &TargetInspection{
				Type:     TargetDirect,
				URL:      cloudFile.URL,
				Filename: cloudFile.Filename,
			}, nil
		}
		if errors.Is(err, engine.ErrMediafire) {
			return nil, err
		}
	}

	u, err := url.Parse(cleanURL)
	if err != nil || parsedInput.TimeRange != "" || u.Hostname() == "" {
		return &TargetInspection{
			Type:      TargetVideo,
			CleanURL:  cleanURL,
			TimeRange: parsedInput.TimeRange,
		}, nil
	}

	ext := strings.ToLower(strings.TrimPrefix(path.Ext(u.Path), "."))
	// Cloud hosts show a page at such links, so those only count when probed above.
	if directExtensions[ext] && !engine.IsCloudHostURL(cleanURL) {
		return &TargetInspection{
			Type:     TargetDirect,
			URL:      cleanURL,
			Filename: extractFilenameFromURL(cleanURL),
		}, nil
	}

	isImage := imageExtensions[ext]
	if IsKnownSite(cleanURL) && !isImage {
		return &TargetInspection{Type: TargetVideo, CleanURL: cleanURL}, nil
	}

	timeout := 1500 * time.Millisecond
	if isImage { // yt-dlp is no help with images, so wait for slow hosts
		timeout = 6 * time.Second
	}
	headCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(headCtx, "HEAD", cleanURL, nil)
	if err == nil {
		req.Header.Set("User-Agent", engine.UserAgent) // image hosts refuse the Go default
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			defer resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				disposition := resp.Header.Get("Content-Disposition")
				contentType := strings.ToLower(resp.Header.Get("Content-Type"))
				lengthHeader := resp.Header.Get("Content-Length")
				var size *int64
				if lengthHeader != "" {
					if s, err := strconv.ParseInt(lengthHeader, 10, 64); err == nil {
						size = &s
					}
				}

				dispositionFilename := ""
				if disposition != "" {
					if _, params, err := mime.ParseMediaType(disposition); err == nil {
						dispositionFilename = engine.SanitizeFilename(params["filename"])
					}
				}

				isAttachment := strings.Contains(disposition, "attachment")
				isBinary := strings.Contains(contentType, "application/octet-stream") ||
					strings.Contains(contentType, "application/x-") ||
					strings.Contains(contentType, "application/zip") ||
					(!strings.Contains(contentType, "text/html") && !strings.Contains(contentType, "application/xhtml+xml"))

				if (isAttachment || isBinary) && (dispositionFilename != "" || (isImage && strings.HasPrefix(contentType, "image/")) || (size != nil && *size > 1_000_000)) {
					filename := dispositionFilename
					if filename == "" {
						filename = extractFilenameFromURL(resp.Request.URL.String()) // the end of any redirects
					}
					return &TargetInspection{
						Type:     TargetDirect,
						URL:      cleanURL,
						Filename: filename,
					}, nil
				}
			}
		}
	}

	return &TargetInspection{
		Type:      TargetVideo,
		CleanURL:  cleanURL,
		TimeRange: parsedInput.TimeRange,
	}, nil
}
