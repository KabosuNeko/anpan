package engine

import (
	"cmp"
	"context"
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
	Name    string
	URL     string
	Mirrors []string
	Headers []string
	// Frames is set when the file is a zip of animation frames, to be turned into a video.
	Frames []AnimationFrame
}

type ArchivePost struct {
	Title      string
	Service    string
	Files      []ArchiveFile
	WebpageURL string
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

	isCoomer := strings.HasPrefix(parsed.Domain, "coomer")
	apiHost, accept := "https://kemono.cr", "text/css"
	if isCoomer {
		apiHost = "https://coomer.st"
	} else if strings.HasPrefix(parsed.Domain, "pawchive") {
		apiHost, accept = "https://pawchive.pw", "application/json"
	}

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	endpoint := fmt.Sprintf("%s/api/v1/%s/user/%s/post/%s", apiHost, parsed.Service, parsed.User, parsed.ID)
	resp, err := get(ctx, endpoint, http.Header{"User-Agent": {browserUserAgent}, "Accept": {accept}})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("archive api returned %s", resp.Status)
	}

	var rawData map[string]any
	if err := decodeJSON(resp.Body, &rawData); err != nil {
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

		name, _ := m["name"].(string)
		if name == "" && strings.Trim(filePath, "/") != "" {
			name = path.Base(filePath)
		}
		name = cmp.Or(SanitizeFilename(name), "file")
		hosts := []string{"https://file.pawchive.pw", "https://kemono.cr"}
		if isCoomer {
			hosts = []string{"https://coomer.st"}
		}
		var mirrors []string
		for _, host := range hosts {
			mirrors = append(mirrors, fmt.Sprintf("%s/data%s?f=%s", host, filePath, url.QueryEscape(name)))
		}
		files = append(files, ArchiveFile{Name: name, URL: mirrors[0], Mirrors: mirrors})
	}

	addFile(postObj["file"])
	if attachments, ok := postObj["attachments"].([]any); ok {
		for _, att := range attachments {
			addFile(att)
		}
	}

	title, _ := postObj["title"].(string)
	title = cmp.Or(strings.TrimSpace(title), fmt.Sprintf("%s post by %s", parsed.Service, parsed.User))
	return &ArchivePost{
		Title:      cmp.Or(SanitizeFilename(title), "Archive Post"),
		Service:    parsed.Service,
		Files:      files,
		WebpageURL: rawURL,
	}, nil
}
