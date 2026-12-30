package engine

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"
)

var pixivRegex = regexp.MustCompile(`(?i)^(?:https?://)?(?:www\.)?pixiv\.(?:net|me)/(?:(?:en/)?artworks/|i/)(\d+)`)

func IsPixivURL(rawURL string) bool {
	return pixivRegex.MatchString(strings.TrimSpace(rawURL))
}

func ParsePixivID(rawURL string) string {
	m := pixivRegex.FindStringSubmatch(strings.TrimSpace(rawURL))
	if len(m) > 1 {
		return m[1]
	}
	return ""
}

// pixivAnimation is the illustType of an animation ("ugoira"); its picture URL is only the first frame.
const pixivAnimation = 2

var (
	pixivHeader = http.Header{"User-Agent": {browserUserAgent}, "Referer": {"https://www.pixiv.net/"}}
	// pixivFileHeaders is pixivHeader for aria2c.
	pixivFileHeaders = []string{"Referer: https://www.pixiv.net/", "User-Agent: " + browserUserAgent}
)

// pixivDetails reads more about a post. what names it in an error, also when pixiv answers with an error page.
func pixivDetails(ctx context.Context, id, kind, what string, v any) (status int, err error) {
	resp, err := get(ctx, fmt.Sprintf("https://www.pixiv.net/ajax/illust/%s/%s", id, kind), pixivHeader)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if err := decodeJSON(resp.Body, v); err != nil {
		return 0, fmt.Errorf("%s (HTTP %d): %w", what, resp.StatusCode, err)
	}
	return resp.StatusCode, nil
}

func probePixivAnimation(ctx context.Context, id, title string) ([]ArchiveFile, error) {
	var meta struct {
		Body struct {
			OriginalSrc string           `json:"originalSrc"`
			Frames      []AnimationFrame `json:"frames"`
		} `json:"body"`
	}
	status, err := pixivDetails(ctx, id, "ugoira_meta", "pixiv animation", &meta)
	if err != nil {
		return nil, err
	}
	if meta.Body.OriginalSrc == "" || len(meta.Body.Frames) == 0 {
		return nil, fmt.Errorf("pixiv animation has no frames: HTTP %d", status)
	}
	return []ArchiveFile{{
		Name:    title + "_ugoira.zip",
		URL:     meta.Body.OriginalSrc,
		Headers: pixivFileHeaders,
		Frames:  meta.Body.Frames,
	}}, nil
}

type pixivImage struct {
	Urls struct {
		Original string `json:"original"`
	} `json:"urls"`
}

func probePixivPages(ctx context.Context, id string) ([]pixivImage, error) {
	var pages struct {
		Error bool         `json:"error"`
		Body  []pixivImage `json:"body"`
	}
	status, err := pixivDetails(ctx, id, "pages", "pixiv page list", &pages)
	if err != nil {
		return nil, err
	}
	if pages.Error || len(pages.Body) == 0 {
		return nil, fmt.Errorf("pixiv page list failed: HTTP %d", status)
	}
	return pages.Body, nil
}

func ProbePixivPost(ctx context.Context, rawURL string) (*ArchivePost, error) {
	id := ParsePixivID(rawURL)
	if id == "" {
		return nil, fmt.Errorf("invalid pixiv url")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	var illust struct {
		Error   bool   `json:"error"`
		Message string `json:"message"`
		Body    struct {
			pixivImage
			Title     string `json:"title"`
			UserName  string `json:"userName"`
			PageCount int    `json:"pageCount"`
			Type      int    `json:"illustType"`
		} `json:"body"`
	}
	if err := getJSON(ctx, "https://www.pixiv.net/ajax/illust/"+id, pixivHeader, "pixiv illust request failed", &illust); err != nil {
		return nil, err
	}
	if illust.Error {
		return nil, fmt.Errorf("pixiv api error: %s", illust.Message)
	}

	title := cmp.Or(SanitizeFilename(illust.Body.Title), "pixiv_"+id)
	var files []ArchiveFile
	var err error
	if illust.Body.Type == pixivAnimation {
		if files, err = probePixivAnimation(ctx, id, title); err != nil {
			return nil, err
		}
	} else {
		images := []pixivImage{illust.Body.pixivImage}
		if illust.Body.PageCount > 1 {
			if images, err = probePixivPages(ctx, id); err != nil {
				return nil, err
			}
		}
		for i, image := range images {
			if original := image.Urls.Original; original != "" {
				files = append(files, ArchiveFile{
					Name:    fmt.Sprintf("%s_p%d%s", title, i, cmp.Or(path.Ext(original), ".jpg")),
					URL:     original,
					Headers: pixivFileHeaders,
				})
			}
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no original images found for pixiv illust %s", id)
	}
	return &ArchivePost{
		Title:      fmt.Sprintf("[%s] %s", cmp.Or(SanitizeFilename(illust.Body.UserName), "pixiv_artist"), title),
		Service:    "pixiv",
		Files:      files,
		WebpageURL: rawURL,
	}, nil
}
