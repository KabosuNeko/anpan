package engine

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
)

// booruSites maps the page of a post to the API that names its image; %s is the ID.
var booruSites = []struct {
	service string
	page    *regexp.Regexp
	api     string
}{
	{"yandere", regexp.MustCompile(`(?i)^(?:https?://)?(?:www\.)?yande\.re/post/show/(\d+)`), "https://yande.re/post.json?tags=id:%s"},
	// konachan.net has the same posts and API as konachan.com, which blocks API clients.
	{"konachan", regexp.MustCompile(`(?i)^(?:https?://)?(?:www\.)?konachan\.(?:com|net)/post/show/(\d+)`), "https://konachan.net/post.json?tags=id:%s"},
	{"safebooru", regexp.MustCompile(`(?i)^(?:https?://)?(?:www\.)?safebooru\.org/(?:index\.php\?page=post&s=view&id=|posts/)(\d+)`), "https://safebooru.org/index.php?page=dapi&s=post&q=index&json=1&id=%s"},
	{"gelbooru", regexp.MustCompile(`(?i)^(?:https?://)?(?:www\.)?gelbooru\.com/(?:index\.php\?page=post&s=view&id=|posts/)(\d+)`), "https://gelbooru.com/index.php?page=dapi&s=post&q=index&json=1&id=%s"},
}

func IsBooruURL(rawURL string) bool {
	for _, site := range booruSites {
		if site.page.MatchString(strings.TrimSpace(rawURL)) {
			return true
		}
	}
	return false
}

func ProbeBooruPost(ctx context.Context, rawURL string) (*ArchivePost, error) {
	trimmed := strings.TrimSpace(rawURL)
	var service, postID, apiURL string
	for _, site := range booruSites {
		if m := site.page.FindStringSubmatch(trimmed); m != nil {
			service, postID = site.service, m[1]
			apiURL = fmt.Sprintf(site.api, postID)
			break
		}
	}
	if service == "" {
		return nil, fmt.Errorf("unsupported booru url")
	}

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	resp, err := getOK(ctx, apiURL, agentHeader(), service+" api error")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var fileURL string
	var author string

	if service == "gelbooru" {
		var gData struct {
			Post []struct {
				FileURL string `json:"file_url"`
				Owner   string `json:"owner"`
			} `json:"post"`
		}
		if err := decodeJSON(resp.Body, &gData); err == nil && len(gData.Post) > 0 {
			fileURL = gData.Post[0].FileURL
			author = gData.Post[0].Owner
		}
	} else {
		var posts []map[string]any
		if err := decodeJSON(resp.Body, &posts); err == nil && len(posts) > 0 {
			p := posts[0]
			if u, ok := p["file_url"].(string); ok {
				fileURL = u
			}
			if a, ok := p["author"].(string); ok {
				author = a
			}
		}
	}

	if fileURL == "" {
		return nil, fmt.Errorf("could not find high-res image url for post %s", postID)
	}

	if strings.HasPrefix(fileURL, "//") {
		fileURL = "https:" + fileURL
	} else if strings.HasPrefix(fileURL, "/") {
		u, _ := url.Parse(trimmed)
		fileURL = fmt.Sprintf("https://%s%s", u.Host, fileURL)
	}

	ext, _, _ := strings.Cut(cmp.Or(path.Ext(fileURL), ".jpg"), "?")
	name := service + "_" + postID
	title := name
	if author != "" {
		title = fmt.Sprintf("[%s] %s", SanitizeFilename(author), name)
	}
	return &ArchivePost{
		Title:      title,
		Service:    service,
		Files:      []ArchiveFile{{Name: name + ext, URL: fileURL}},
		WebpageURL: rawURL,
	}, nil
}
