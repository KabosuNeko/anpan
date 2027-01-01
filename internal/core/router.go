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
		return dn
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

// InspectTarget finds out what the user typed: a file, a search or a link. It asks a server only
// when the text alone does not tell.
func InspectTarget(ctx context.Context, rawInput string) (*TargetInspection, error) {
	input := strings.TrimSpace(rawInput)
	if t, err := inspectText(input); t != nil || err != nil {
		return t, err
	}
	parsed := ParseURLInput(input)
	return inspectURL(ctx, StripYouTubeMix(parsed.CleanURL), parsed.TimeRange)
}

// cutCommand returns what follows the command word that input starts with, if any.
func cutCommand(input string, commands ...string) (string, bool) {
	for _, c := range commands {
		if len(input) >= len(c) && strings.EqualFold(input[:len(c)], c) {
			return input[len(c):], true
		}
	}
	return "", false
}

// inspectText recognizes what needs no server: an info hash, a command, a local file, a magnet, a
// .torrent and words to search for. It returns nil for any other input.
func inspectText(input string) (*TargetInspection, error) {
	if engine.IsInfoHash(input) {
		return &TargetInspection{
			Type:   TargetTorrent,
			Target: engine.BuildMagnet(input, "", nil),
			Name:   "Torrent (" + input[:10] + ")",
		}, nil
	}

	if seedPath, ok := cutCommand(input, "seed ", "/seed "); ok {
		seedPath = CleanLocalPath(seedPath)
		fi, err := os.Stat(seedPath)
		if err != nil {
			return nil, fmt.Errorf("seed path not found: %w", err)
		}
		return seedTarget(seedPath, fi), nil
	}

	query, isSearch := strings.CutPrefix(input, "?")
	if q, ok := cutCommand(query, "/search ", "search ", "s "); ok {
		query, isSearch = q, true
	}
	if query = strings.TrimSpace(query); isSearch && query != "" {
		return searchTarget(query), nil
	}

	localPath := CleanLocalPath(input)
	if fi, err := os.Stat(localPath); err == nil {
		if !strings.HasSuffix(strings.ToLower(localPath), ".torrent") {
			return seedTarget(localPath, fi), nil
		}
		absPath, _ := filepath.Abs(localPath)
		return &TargetInspection{Type: TargetTorrent, Target: absPath, Name: trimTorrentExt(fi.Name())}, nil
	}

	if _, ok := cutCommand(input, "magnet:?"); ok {
		return &TargetInspection{Type: TargetTorrent, Target: engine.EnrichMagnetWithTrackers(input), Name: ParseMagnetName(input)}, nil
	}
	if strings.Contains(input, " ") && !strings.Contains(input, "://") {
		return searchTarget(input), nil
	}
	if namesTorrent(input) {
		link, _, _ := strings.Cut(input, "?")
		return &TargetInspection{Type: TargetTorrent, Target: input, Name: trimTorrentExt(path.Base(link))}, nil
	}
	return nil, nil
}

// namesTorrent reports whether a link or path ends in .torrent, or has it right before a query.
func namesTorrent(input string) bool {
	lower := strings.ToLower(input)
	return strings.HasSuffix(lower, ".torrent") || strings.Contains(lower, ".torrent?")
}

func trimTorrentExt(name string) string {
	if ext := path.Ext(name); strings.EqualFold(ext, ".torrent") {
		return strings.TrimSuffix(name, ext)
	}
	return name
}

func seedTarget(path string, fi os.FileInfo) *TargetInspection {
	return &TargetInspection{Type: TargetSeed, Target: path, Name: fi.Name(), Filename: fi.Name()}
}

func searchTarget(query string) *TargetInspection {
	return &TargetInspection{Type: TargetSearch, SearchQuery: query, Name: query}
}

func inspectURL(ctx context.Context, cleanURL, timeRange string) (*TargetInspection, error) {
	for _, ap := range archiveProbes {
		if !ap.match(cleanURL) {
			continue
		}
		post, err := ap.probe(ctx, cleanURL)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", ap.loadErr, err)
		}
		if post == nil || len(post.Files) == 0 {
			return nil, errors.New(ap.empty)
		}
		return &TargetInspection{Type: TargetArchive, ArchivePost: post}, nil
	}

	isCloud := engine.IsCloudHostURL(cleanURL)
	if isCloud {
		file, err := engine.ProbeCloudHost(ctx, cleanURL)
		if err == nil {
			return &TargetInspection{Type: TargetDirect, URL: file.URL, Filename: file.Filename}, nil
		}
		if errors.Is(err, engine.ErrMediafire) || errors.Is(err, engine.ErrDriveMissing) {
			return nil, err
		}
	}

	video := &TargetInspection{Type: TargetVideo, CleanURL: cleanURL, TimeRange: timeRange}
	u, err := url.Parse(cleanURL)
	if err != nil || timeRange != "" || u.Hostname() == "" {
		return video, nil
	}
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(u.Path), "."))
	// Cloud hosts show a page at such links, so those only count when probed above.
	if directExtensions[ext] && !isCloud {
		return &TargetInspection{Type: TargetDirect, URL: cleanURL, Filename: extractFilenameFromURL(cleanURL)}, nil
	}
	isImage := imageExtensions[ext]
	if IsKnownSite(cleanURL) && !isImage {
		return video, nil
	}
	if filename := askForFile(ctx, cleanURL, isImage); filename != "" {
		return &TargetInspection{Type: TargetDirect, URL: cleanURL, Filename: filename}, nil
	}
	return video, nil
}

// askForFile asks the server whether cleanURL is a file and returns its name, or "" for a page.
func askForFile(ctx context.Context, cleanURL string, isImage bool) string {
	timeout := 1500 * time.Millisecond
	if isImage { // yt-dlp is no help with images, so wait for slow hosts
		timeout = 6 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "HEAD", cleanURL, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", engine.UserAgent) // image hosts refuse the Go default
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ""
	}

	disposition := resp.Header.Get("Content-Disposition")
	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	isPage := strings.Contains(contentType, "text/html") || strings.Contains(contentType, "application/xhtml+xml")
	if isPage && !strings.Contains(disposition, "attachment") {
		return ""
	}
	if _, params, err := mime.ParseMediaType(disposition); err == nil {
		if name := engine.SanitizeFilename(params["filename"]); name != "" {
			return name
		}
	}
	size, _ := strconv.ParseInt(resp.Header.Get("Content-Length"), 10, 64)
	if size > 1_000_000 || (isImage && strings.HasPrefix(contentType, "image/")) {
		return extractFilenameFromURL(resp.Request.URL.String()) // the end of any redirects
	}
	return ""
}
