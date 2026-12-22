package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

type ArchiveFile struct {
	Name    string   `json:"name"`
	URL     string   `json:"url"`
	Mirrors []string `json:"mirrors,omitempty"`
	Headers []string `json:"headers,omitempty"`
	// Frames is set when the file is a zip of animation frames, to be turned into a video.
	Frames []AnimationFrame `json:"frames,omitempty"`
}

type ArchivePost struct {
	Title      string        `json:"title"`
	Service    string        `json:"service"`
	User       string        `json:"user"`
	ID         string        `json:"id"`
	Files      []ArchiveFile `json:"files"`
	WebpageURL string        `json:"webpage_url"`
}

// BakeArchive downloads files of a post and turns zipped animations into videos.
func BakeArchive(ctx context.Context, files []ArchiveFile, opts BatchDownloadOptions, handlers BakeHandlers) (string, error) {
	opts.Items = nil
	for _, f := range files {
		opts.Items = append(opts.Items, BatchItem{URL: f.URL, Mirrors: f.Mirrors, Filename: f.Name, Headers: f.Headers})
	}
	path, err := BakeBatchDownload(ctx, opts, handlers)
	if err != nil || len(files) != 1 || len(files[0].Frames) == 0 { // an animation is always the only file of its post
		return path, err
	}
	if handlers.OnProcessing != nil {
		handlers.OnProcessing()
	}
	video, err := renderAnimation(ctx, path, files[0].Frames)
	if ctx.Err() != nil {
		return "", fmt.Errorf("download cancelled")
	}
	if err != nil {
		return path, nil // without ffmpeg the zip with all frames is still the full work
	}
	_ = os.Remove(path)
	return video, nil
}

var archivePostRegex = regexp.MustCompile(`(?i)^(?:https?://)?(?:www\.)?(kemono\.(?:cr|su|party)|coomer\.(?:su|party|st)|pawchive\.(?:st|pw))/(?:api/v1/)?([^/?#]+)/user/([^/?#]+)/post/([^/?#]+)`)

func IsArchivePostURL(rawURL string) bool {
	return archivePostRegex.MatchString(strings.TrimSpace(rawURL))
}

type ParsedArchiveURL struct {
	Domain  string
	Service string
	User    string
	ID      string
}

func ParseArchiveURL(rawURL string) *ParsedArchiveURL {
	match := archivePostRegex.FindStringSubmatch(strings.TrimSpace(rawURL))
	if match == nil {
		return nil
	}
	return &ParsedArchiveURL{
		Domain:  strings.ToLower(match[1]),
		Service: match[2],
		User:    match[3],
		ID:      match[4],
	}
}

var invalidCharRegex = regexp.MustCompile(`[\x00-\x1f\x7f/\\?%*:|"<>]+`)

// maxNameBytes keeps names, with a suffix such as .aria2, under the 255 bytes file systems allow.
const maxNameBytes = 200

// SanitizeFilename strips path separators and control characters so name is safe as a single file name,
// and shortens a too long one, keeping its extension.
func SanitizeFilename(name string) string {
	clean := strings.TrimSpace(invalidCharRegex.ReplaceAllString(name, "_"))
	if clean == "." || clean == ".." {
		return ""
	}
	if len(clean) <= maxNameBytes {
		return clean
	}
	ext := filepath.Ext(clean)
	if len(ext) > 10 { // a dot in a sentence, not an extension
		ext = ""
	}
	cut := maxNameBytes - len(ext)
	for !utf8.RuneStart(clean[cut]) {
		cut--
	}
	return strings.TrimSpace(clean[:cut]) + ext
}

func ProbeArchivePost(ctx context.Context, rawURL string) (*ArchivePost, error) {
	parsed := ParseArchiveURL(rawURL)
	if parsed == nil {
		return nil, fmt.Errorf("not a valid archive post url")
	}

	isPawchive := strings.HasPrefix(parsed.Domain, "pawchive")
	isCoomer := strings.HasPrefix(parsed.Domain, "coomer")

	apiHost := "https://kemono.cr"
	if isPawchive {
		apiHost = "https://pawchive.pw"
	} else if isCoomer {
		apiHost = "https://coomer.st"
	}

	endpoint := fmt.Sprintf("%s/api/v1/%s/user/%s/post/%s", apiHost, parsed.Service, parsed.User, parsed.ID)

	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, "GET", endpoint, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("User-Agent", browserUserAgent)
	if isPawchive {
		req.Header.Set("Accept", "application/json")
	} else {
		req.Header.Set("Accept", "text/css")
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("archive api returned %s", resp.Status)
	}

	var rawData map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&rawData); err != nil {
		return nil, err
	}

	postObj := rawData
	if p, ok := rawData["post"].(map[string]any); ok {
		postObj = p
	}

	var files []ArchiveFile
	seenPaths := make(map[string]bool)

	addFile := func(fileData any) {
		m, ok := fileData.(map[string]any)
		if !ok {
			return
		}
		filePath, _ := m["path"].(string)
		if filePath == "" || seenPaths[filePath] {
			return
		}
		seenPaths[filePath] = true

		fileName, _ := m["name"].(string)
		if fileName == "" {
			fileName = path.Base(filePath)
			if fileName == "" || fileName == "." || fileName == "/" {
				fileName = "file"
			}
		}
		cleanName := SanitizeFilename(fileName)
		if cleanName == "" {
			cleanName = "file"
		}
		encodedName := url.QueryEscape(cleanName)

		var mirrors []string
		if isCoomer {
			mirrors = append(mirrors, fmt.Sprintf("https://coomer.st/data%s?f=%s", filePath, encodedName))
		} else {
			mirrors = append(mirrors, fmt.Sprintf("https://file.pawchive.pw/data%s?f=%s", filePath, encodedName))
			mirrors = append(mirrors, fmt.Sprintf("https://kemono.cr/data%s?f=%s", filePath, encodedName))
		}

		files = append(files, ArchiveFile{
			Name:    cleanName,
			URL:     mirrors[0],
			Mirrors: mirrors,
		})
	}

	if postFile, ok := postObj["file"]; ok {
		addFile(postFile)
	}
	if attachments, ok := postObj["attachments"].([]any); ok {
		for _, att := range attachments {
			addFile(att)
		}
	}

	rawTitle, _ := postObj["title"].(string)
	if strings.TrimSpace(rawTitle) == "" {
		rawTitle = fmt.Sprintf("%s post by %s", parsed.Service, parsed.User)
	}
	cleanTitle := SanitizeFilename(strings.TrimSpace(rawTitle))
	if cleanTitle == "" {
		cleanTitle = "Archive Post"
	}

	return &ArchivePost{
		Title:      cleanTitle,
		Service:    parsed.Service,
		User:       parsed.User,
		ID:         parsed.ID,
		Files:      files,
		WebpageURL: rawURL,
	}, nil
}
