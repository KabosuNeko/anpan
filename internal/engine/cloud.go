package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var (
	gdriveRegex         = regexp.MustCompile(`(?i)^(?:https?://)?(?:www\.)?drive\.google\.com/(?:file/d/|open\?id=|uc\?(?:[^&]+&)*id=)([a-zA-Z0-9_-]+)`)
	pixeldrainRegex     = regexp.MustCompile(`(?i)^(?:https?://)?(?:www\.)?pixeldrain\.com/u/([a-zA-Z0-9_-]+)`)
	pixeldrainListRegex = regexp.MustCompile(`(?i)^(?:https?://)?(?:www\.)?pixeldrain\.com/l/([a-zA-Z0-9_-]+)`)
	catboxRegex         = regexp.MustCompile(`(?i)^(?:https?://)?(?:files|litter)\.catbox\.moe/`)
	mediafireRegex      = regexp.MustCompile(`(?i)^(?:https?://)?(?:www\.)?mediafire\.com/file/([a-zA-Z0-9]+)`)
	mediafireLinkRegex  = regexp.MustCompile(`(?i)href="(https?://download\d+\.mediafire\.com/[^"]+)"`)
)

type CloudDirectFile struct {
	URL      string
	Filename string
}

func IsPixeldrainListURL(rawURL string) bool {
	return pixeldrainListRegex.MatchString(strings.TrimSpace(rawURL))
}

func IsCloudHostURL(rawURL string) bool {
	t := strings.TrimSpace(rawURL)
	return gdriveRegex.MatchString(t) || pixeldrainRegex.MatchString(t) || catboxRegex.MatchString(t) || mediafireRegex.MatchString(t)
}

func ProbePixeldrainList(ctx context.Context, rawURL string) (*ArchivePost, error) {
	m := pixeldrainListRegex.FindStringSubmatch(strings.TrimSpace(rawURL))
	if m == nil {
		return nil, fmt.Errorf("invalid pixeldrain list url")
	}
	id := m[1]
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	var listData struct {
		Title string `json:"title"`
		Files []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"files"`
	}
	if err := getJSON(ctx, "https://pixeldrain.com/api/list/"+id, nil, "pixeldrain list request failed", &listData); err != nil {
		return nil, err
	}
	if len(listData.Files) == 0 {
		return nil, fmt.Errorf("no files found in this pixeldrain list")
	}

	var files []ArchiveFile
	for _, f := range listData.Files {
		files = append(files, ArchiveFile{
			Name: cmp.Or(SanitizeFilename(f.Name), "file_"+f.ID),
			URL:  pixeldrainFileURL(f.ID),
		})
	}
	return &ArchivePost{
		Title:      cmp.Or(SanitizeFilename(listData.Title), "pixeldrain_list_"+id),
		Service:    "pixeldrain",
		Files:      files,
		WebpageURL: rawURL,
	}, nil
}

func pixeldrainFileURL(id string) string {
	return fmt.Sprintf("https://pixeldrain.com/api/file/%s?download", id)
}

// ErrMediafire marks a MediaFire link that gave no file. yt-dlp does not know the site, so there is nothing else to try.
var ErrMediafire = errors.New("could not get the file from mediafire")

// ErrDriveMissing marks a Google Drive file that does not exist. yt-dlp cannot find it either, and its error is harder to read.
var ErrDriveMissing = errors.New("google drive did not serve the file (private, removed or over its quota)")

func ProbeCloudHost(ctx context.Context, rawURL string) (*CloudDirectFile, error) {
	trimmed := strings.TrimSpace(rawURL)
	if !strings.Contains(trimmed, "://") {
		trimmed = "https://" + trimmed
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	if m := pixeldrainRegex.FindStringSubmatch(trimmed); m != nil {
		var info struct {
			Name string `json:"name"`
		}
		// Without its name the file can still be downloaded.
		_ = getJSON(ctx, fmt.Sprintf("https://pixeldrain.com/api/file/%s/info", m[1]), nil, "pixeldrain", &info)
		return &CloudDirectFile{URL: pixeldrainFileURL(m[1]), Filename: cmp.Or(SanitizeFilename(info.Name), "pixeldrain_"+m[1])}, nil
	}
	if m := gdriveRegex.FindStringSubmatch(trimmed); m != nil {
		return probeGoogleDrive(ctx, m[1])
	}
	if catboxRegex.MatchString(trimmed) {
		return &CloudDirectFile{URL: trimmed, Filename: nameFromURL(trimmed, "catbox_file")}, nil
	}
	if mediafireRegex.MatchString(trimmed) {
		return probeMediafire(ctx, trimmed)
	}
	return nil, fmt.Errorf("unsupported cloud host")
}

func probeGoogleDrive(ctx context.Context, id string) (*CloudDirectFile, error) {
	// Not drive.google.com/uc: its redirect drops confirm=t, and large files then yield a virus warning page.
	file := &CloudDirectFile{
		URL:      fmt.Sprintf("https://drive.usercontent.google.com/download?id=%s&export=download&confirm=t", id),
		Filename: "gdrive_" + id,
	}
	req, err := http.NewRequestWithContext(ctx, "HEAD", file.URL, nil)
	if err != nil {
		return file, nil
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return file, nil
	}
	defer resp.Body.Close()
	// Other error codes may be about HEAD only; the download can still work.
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		return nil, ErrDriveMissing
	}
	disposition := resp.Header.Get("Content-Disposition")
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") && disposition == "" {
		return nil, fmt.Errorf("google drive did not serve the file (private, removed or over its quota)")
	}
	if _, params, err := mime.ParseMediaType(disposition); err == nil {
		file.Filename = cmp.Or(SanitizeFilename(params["filename"]), file.Filename)
	}
	return file, nil
}

func probeMediafire(ctx context.Context, pageURL string) (*CloudDirectFile, error) {
	resp, err := get(ctx, pageURL, http.Header{"User-Agent": {browserUserAgent}})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrMediafire, err)
	}
	defer resp.Body.Close()
	page, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	m := mediafireLinkRegex.FindSubmatch(page)
	if m == nil {
		return nil, fmt.Errorf("%w: no download link on the page (removed, private or asking for a captcha)", ErrMediafire)
	}
	link := string(m[1])
	return &CloudDirectFile{URL: link, Filename: nameFromURL(link, "mediafire_file")}, nil
}
