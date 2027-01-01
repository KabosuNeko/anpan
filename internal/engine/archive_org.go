package engine

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var archiveOrgRegex = regexp.MustCompile(`(?i)^(?:https?://)?(?:www\.)?archive\.org/details/([a-zA-Z0-9_\-\.]+)`)

func IsArchiveOrgURL(rawURL string) bool {
	return archiveOrgRegex.MatchString(strings.TrimSpace(rawURL))
}

func ProbeArchiveOrg(ctx context.Context, rawURL string) (*ArchivePost, error) {
	m := archiveOrgRegex.FindStringSubmatch(strings.TrimSpace(rawURL))
	if m == nil {
		return nil, fmt.Errorf("invalid archive.org details url")
	}
	itemID := m[1]
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	var res struct {
		Metadata struct {
			Title string `json:"title"`
		} `json:"metadata"`
		Files []struct {
			Name   string `json:"name"`
			Format string `json:"format"`
		} `json:"files"`
	}
	if err := getJSON(ctx, "https://archive.org/metadata/"+itemID, agentHeader(), "archive.org metadata request failed", &res); err != nil {
		return nil, err
	}
	if len(res.Files) == 0 {
		return nil, fmt.Errorf("no files found in this archive.org item")
	}

	var files, internal []ArchiveFile
	for _, f := range res.Files {
		path := strings.TrimPrefix(f.Name, "/")
		name := SanitizeFilename(path)
		if name == "" {
			continue
		}
		file := ArchiveFile{Name: name, URL: fmt.Sprintf("https://archive.org/download/%s/%s", itemID, url.PathEscape(path))}
		if f.Format == "Metadata" || f.Format == "Item Tile" || strings.HasSuffix(f.Name, "_meta.xml") || strings.HasSuffix(f.Name, "_files.xml") {
			internal = append(internal, file)
		} else {
			files = append(files, file)
		}
	}
	if len(files) == 0 {
		files = internal
	}
	return &ArchivePost{
		Title:      cmp.Or(SanitizeFilename(res.Metadata.Title), itemID),
		Service:    "archive.org",
		Files:      files,
		WebpageURL: rawURL,
	}, nil
}
