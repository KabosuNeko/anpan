package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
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
	trimmed := strings.TrimSpace(rawURL)
	m := pixeldrainListRegex.FindStringSubmatch(trimmed)
	if len(m) < 2 {
		return nil, fmt.Errorf("invalid pixeldrain list url")
	}
	id := m[1]

	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	client := &http.Client{Timeout: 10 * time.Second}
	apiURL := fmt.Sprintf("https://pixeldrain.com/api/list/%s", id)

	req, err := http.NewRequestWithContext(reqCtx, "GET", apiURL, nil)
	if err != nil {
		return nil, err
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("pixeldrain list request failed: HTTP %d", resp.StatusCode)
	}

	var listData struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		Files []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"files"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&listData); err != nil {
		return nil, err
	}

	if len(listData.Files) == 0 {
		return nil, fmt.Errorf("no files found in this pixeldrain list")
	}

	title := SanitizeFilename(listData.Title)
	if title == "" {
		title = fmt.Sprintf("pixeldrain_list_%s", id)
	}

	var files []ArchiveFile
	for _, f := range listData.Files {
		fn := SanitizeFilename(f.Name)
		if fn == "" {
			fn = fmt.Sprintf("file_%s", f.ID)
		}
		files = append(files, ArchiveFile{
			Name: fn,
			URL:  fmt.Sprintf("https://pixeldrain.com/api/file/%s?download", f.ID),
		})
	}

	return &ArchivePost{
		Title:      title,
		Service:    "pixeldrain",
		ID:         id,
		Files:      files,
		WebpageURL: rawURL,
	}, nil
}

// ErrMediafire marks a MediaFire link that gave no file. yt-dlp does not know the site, so there is nothing else to try.
var ErrMediafire = errors.New("could not get the file from mediafire")

func ProbeCloudHost(ctx context.Context, rawURL string) (*CloudDirectFile, error) {
	trimmed := strings.TrimSpace(rawURL)
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	client := &http.Client{Timeout: 8 * time.Second}

	if m := pixeldrainRegex.FindStringSubmatch(trimmed); len(m) > 1 {
		id := m[1]
		infoURL := fmt.Sprintf("https://pixeldrain.com/api/file/%s/info", id)
		req, _ := http.NewRequestWithContext(reqCtx, "GET", infoURL, nil)
		if req != nil {
			if resp, err := client.Do(req); err == nil {
				defer resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					var info struct {
						Name string `json:"name"`
					}
					if err := json.NewDecoder(resp.Body).Decode(&info); err == nil {
						filename := SanitizeFilename(info.Name)
						if filename == "" {
							filename = fmt.Sprintf("pixeldrain_%s", id)
						}
						return &CloudDirectFile{
							URL:      fmt.Sprintf("https://pixeldrain.com/api/file/%s?download", id),
							Filename: filename,
						}, nil
					}
				}
			}
		}
		return &CloudDirectFile{
			URL:      fmt.Sprintf("https://pixeldrain.com/api/file/%s?download", id),
			Filename: fmt.Sprintf("pixeldrain_%s", id),
		}, nil
	}

	if m := gdriveRegex.FindStringSubmatch(trimmed); len(m) > 1 {
		id := m[1]
		// Not drive.google.com/uc: its redirect drops confirm=t, and large files then yield a virus warning page.
		directURL := fmt.Sprintf("https://drive.usercontent.google.com/download?id=%s&export=download&confirm=t", id)

		req, _ := http.NewRequestWithContext(reqCtx, "HEAD", directURL, nil)
		if req != nil {
			if resp, err := client.Do(req); err == nil {
				defer resp.Body.Close()
				if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") && resp.Header.Get("Content-Disposition") == "" {
					return nil, fmt.Errorf("google drive did not serve the file (private, removed or over its quota)")
				}
				filename := ""
				if _, params, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition")); err == nil {
					filename = SanitizeFilename(params["filename"])
				}
				if filename == "" {
					filename = fmt.Sprintf("gdrive_%s", id)
				}
				return &CloudDirectFile{
					URL:      directURL,
					Filename: filename,
				}, nil
			}
		}
		return &CloudDirectFile{
			URL:      directURL,
			Filename: fmt.Sprintf("gdrive_%s", id),
		}, nil
	}

	if catboxRegex.MatchString(trimmed) {
		u, err := url.Parse(trimmed)
		filename := "catbox_file"
		if err == nil && u.Path != "" {
			parts := strings.Split(u.Path, "/")
			if len(parts) > 0 && parts[len(parts)-1] != "" {
				filename = SanitizeFilename(parts[len(parts)-1])
			}
		}
		return &CloudDirectFile{
			URL:      trimmed,
			Filename: filename,
		}, nil
	}

	if mediafireRegex.MatchString(trimmed) {
		req, err := http.NewRequestWithContext(reqCtx, "GET", trimmed, nil)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrMediafire, err)
		}
		req.Header.Set("User-Agent", browserUserAgent)
		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrMediafire, err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
		m := mediafireLinkRegex.FindStringSubmatch(string(data))
		if m == nil {
			return nil, fmt.Errorf("%w: no download link on the page (removed, private or asking for a captcha)", ErrMediafire)
		}
		directLink := m[1]
		filename := "mediafire_file"
		if u, err := url.Parse(directLink); err == nil {
			parts := strings.Split(u.Path, "/")
			if len(parts) > 0 && parts[len(parts)-1] != "" {
				filename = SanitizeFilename(parts[len(parts)-1])
			}
		}
		return &CloudDirectFile{
			URL:      directLink,
			Filename: filename,
		}, nil
	}

	return nil, fmt.Errorf("unsupported cloud host")
}
