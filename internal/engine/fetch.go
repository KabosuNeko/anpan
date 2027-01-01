package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strings"
)

// The limits are far above any real response, and keep a broken site from filling the memory.
// A search reads many pages at once; the file list of a large archive.org item is one long JSON.
const maxPageSize = 8 << 20

var maxJSONSize int64 = 64 << 20

func decodeJSON(body io.Reader, v any) error {
	return json.NewDecoder(io.LimitReader(body, maxJSONSize)).Decode(v)
}

// get sends a GET request; ctx sets the timeout and the caller closes the answer.
func get(ctx context.Context, endpoint string, header http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return nil, err
	}
	maps.Copy(req.Header, header)
	return http.DefaultClient.Do(req)
}

// getOK is get that takes any answer but 200 for an error, which starts with failure.
func getOK(ctx context.Context, endpoint string, header http.Header, failure string) (*http.Response, error) {
	resp, err := get(ctx, endpoint, header)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s: HTTP %d", failure, resp.StatusCode)
	}
	return resp, nil
}

// getJSON decodes the answer of getOK into v.
func getJSON(ctx context.Context, endpoint string, header http.Header, failure string, v any) error {
	resp, err := getOK(ctx, endpoint, header, failure)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return decodeJSON(resp.Body, v)
}

// agentHeader is the header for sites that want to know the program. Not a variable: cmd sets UserAgent later.
func agentHeader() http.Header {
	return http.Header{"User-Agent": {UserAgent}}
}

// nameFromURL returns the last part of the path of rawURL as a file name.
func nameFromURL(rawURL, fallback string) string {
	if u, err := url.Parse(rawURL); err == nil {
		if last := u.Path[strings.LastIndex(u.Path, "/")+1:]; last != "" {
			return SanitizeFilename(last)
		}
	}
	return fallback
}
