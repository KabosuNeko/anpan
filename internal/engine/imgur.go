package engine

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Current links put a title before the ID: imgur.com/a/some-title-7eeLGLM.
var imgurRegex = regexp.MustCompile(`(?i)^(?:https?://)?(?:www\.)?imgur\.com/(?:a/|gallery/|t/[^/]+/)?(?:[^/?#]*-)?([a-zA-Z0-9]{5,8})(?:[/?#.]|$)`)

func IsImgurURL(rawURL string) bool {
	return imgurRegex.MatchString(strings.TrimSpace(rawURL))
}

// isImgurAlbumURL distinguishes /a/, /gallery/ and /t/ pages from single-image URLs.
func isImgurAlbumURL(rawURL string) bool {
	lower := strings.ToLower(rawURL)
	return strings.Contains(lower, "/a/") || strings.Contains(lower, "/gallery/") || strings.Contains(lower, "/t/")
}

func imgurHeader() http.Header {
	return http.Header{"Authorization": {"Client-ID 546c25a59c58ad7"}, "User-Agent": {UserAgent}}
}

func imgurExt(link string) string {
	if u, err := url.Parse(link); err == nil {
		return cmp.Or(filepath.Ext(u.Path), ".jpg")
	}
	return ".jpg"
}

func probeImgurImage(ctx context.Context, id, rawURL string) (*ArchivePost, error) {
	var res struct {
		Success bool `json:"success"`
		Data    struct {
			Link  string `json:"link"`
			Title string `json:"title"`
		} `json:"data"`
	}
	if err := getJSON(ctx, "https://api.imgur.com/3/image/"+id, imgurHeader(), "imgur api error", &res); err != nil {
		return nil, err
	}
	if !res.Success || res.Data.Link == "" {
		return nil, fmt.Errorf("no image found for imgur post")
	}
	title := SanitizeFilename(res.Data.Title)
	return &ArchivePost{
		Title:      cmp.Or(title, "imgur_"+id),
		Service:    "imgur",
		Files:      []ArchiveFile{{Name: cmp.Or(title, id) + imgurExt(res.Data.Link), URL: res.Data.Link}},
		WebpageURL: rawURL,
	}, nil
}

func ProbeImgurAlbum(ctx context.Context, rawURL string) (*ArchivePost, error) {
	trimmed := strings.TrimSpace(rawURL)
	m := imgurRegex.FindStringSubmatch(trimmed)
	if m == nil {
		return nil, fmt.Errorf("invalid imgur url")
	}
	id := m[1]
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if !isImgurAlbumURL(trimmed) {
		return probeImgurImage(ctx, id, rawURL)
	}

	var res struct {
		Success bool `json:"success"`
		Data    struct {
			Title  string `json:"title"`
			Images []struct {
				ID    string `json:"id"`
				Link  string `json:"link"`
				Title string `json:"title"`
			} `json:"images"`
		} `json:"data"`
	}
	if err := getJSON(ctx, "https://api.imgur.com/3/album/"+id, imgurHeader(), "imgur api error", &res); err != nil {
		return nil, err
	}
	if !res.Success || len(res.Data.Images) == 0 {
		return nil, fmt.Errorf("no images found in imgur album")
	}
	var files []ArchiveFile
	for i, img := range res.Data.Images {
		files = append(files, ArchiveFile{
			Name: fmt.Sprintf("%02d_%s%s", i+1, cmp.Or(SanitizeFilename(img.Title), img.ID), imgurExt(img.Link)),
			URL:  img.Link,
		})
	}
	return &ArchivePost{
		Title:      cmp.Or(SanitizeFilename(res.Data.Title), "imgur_"+id),
		Service:    "imgur",
		Files:      files,
		WebpageURL: rawURL,
	}, nil
}
