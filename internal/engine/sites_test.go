package engine

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// fakeWeb answers every request of the site probes, which use the default transport.
func fakeWeb(t *testing.T, contentType string, body func(url string) string) *[]string {
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	var urls []string
	http.DefaultTransport = fakeSite(func(r *http.Request) (*http.Response, error) {
		urls = append(urls, r.URL.String())
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {contentType}},
			Body:       io.NopCloser(strings.NewReader(body(r.URL.String()))),
		}, nil
	})
	return &urls
}

func TestUnknownCodecIsVideo(t *testing.T) {
	cases := []struct {
		name string
		s    RawStream
		want bool
	}{
		{"plain mp4 link", RawStream{Ext: "mp4"}, true},
		{"height only", RawStream{Ext: "mp4", Acodec: "aac", Height: intPtr(720)}, true},
		{"plain mp3 link", RawStream{Ext: "mp3"}, false},
		{"audio with unknown video", RawStream{Ext: "m4a", Acodec: "mp4a"}, false},
		{"storyboard", RawStream{Ext: "mhtml", Vcodec: "none", Height: intPtr(90)}, false},
	}
	for _, tc := range cases {
		if got := tc.s.hasVideo(); got != tc.want {
			t.Errorf("%s: hasVideo = %v, want %v", tc.name, got, tc.want)
		}
	}
	got := ExtractPortions(VideoMeta{Formats: []RawStream{{FormatID: "mp4", Ext: "mp4"}}}, nil)
	if got[0].Kind != PortionKindVideo {
		t.Errorf("a plain mp4 link offers only %q", got[0].Label)
	}
}

func TestNativeAudioFormatsAreKnownToYtdlp(t *testing.T) {
	meta := VideoMeta{Formats: []RawStream{
		{FormatID: "1", Ext: "ogg", Acodec: "vorbis", Vcodec: "none"},
		{FormatID: "2", Ext: "mp4", Acodec: "ec-3", Vcodec: "none"},
	}}
	known := []string{"opus", "flac", "m4a", "mp3", "vorbis", "wav"}
	for _, p := range ExtractPortions(meta, nil) {
		if i := slices.Index(p.YtdlpArgs, "--audio-format"); i >= 0 && !slices.Contains(known, p.YtdlpArgs[i+1]) {
			t.Errorf("%q uses --audio-format %s", p.Label, p.YtdlpArgs[i+1])
		}
	}
}

func TestImgurID(t *testing.T) {
	for url, want := range map[string]string{
		"https://imgur.com/a/7eeLGLM":                       "7eeLGLM",
		"https://imgur.com/a/funny-cats-7eeLGLM":            "7eeLGLM",
		"https://imgur.com/gallery/cute-cat-AbCdEfg#x":      "AbCdEfg",
		"https://imgur.com/t/funny/very-long-title-AbCdEfg": "AbCdEfg",
		"https://imgur.com/AbCdE.jpg":                       "AbCdE",
	} {
		if m := imgurRegex.FindStringSubmatch(url); len(m) < 2 || m[1] != want {
			t.Errorf("%s: got %v, want %s", url, m, want)
		}
	}
}

func TestDrivePageIsNotAFile(t *testing.T) {
	fakeWeb(t, "text/html; charset=utf-8", func(string) string { return "" })
	if f, err := ProbeCloudHost(context.Background(), "https://drive.google.com/file/d/abc/view"); err == nil {
		t.Errorf("a web page was taken for the file: %+v", f)
	}
}

func TestDriveMissingFileIsAnError(t *testing.T) {
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	for status, isError := range map[int]bool{404: true, 410: true, 200: false, 403: false, 405: false, 429: false, 500: false} {
		http.DefaultTransport = fakeSite(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: http.NoBody}, nil
		})
		f, err := ProbeCloudHost(t.Context(), "https://drive.google.com/file/d/abc/view")
		if isError && (err == nil || !strings.Contains(err.Error(), "google drive did not serve the file")) {
			t.Errorf("HTTP %d: got %+v, %v; want an error", status, f, err)
		}
		if !isError && (err != nil || f.Filename != "gdrive_abc") {
			t.Errorf("HTTP %d: got %+v, %v; want the file", status, f, err)
		}
	}
}

func TestPixivPageListFailureIsReported(t *testing.T) {
	fakeWeb(t, "application/json", func(url string) string {
		if strings.HasSuffix(url, "/pages") {
			return `{"error":true}`
		}
		return `{"body":{"title":"x","pageCount":5,"urls":{"original":"https://i.pximg.net/x_p0.png"}}}`
	})
	if p, err := ProbePixivPost(context.Background(), "https://www.pixiv.net/artworks/1"); err == nil {
		t.Errorf("only %d of 5 pages, but no error", len(p.Files))
	}
}

func TestLyricsMatchDuration(t *testing.T) {
	fakeWeb(t, "application/json", func(url string) string {
		if strings.Contains(url, "/api/get") {
			return "{}"
		}
		return `[{"trackName":"long","duration":214,"syncedLyrics":"a"},{"trackName":"right","duration":101,"syncedLyrics":"b"}]`
	})
	if r, err := FetchLyrics(context.Background(), "Hello", "X", 100); err != nil || r.TrackName != "right" {
		t.Errorf("got %+v, %v; want the track of the same length", r, err)
	}
	if r, err := FetchLyrics(context.Background(), "Hello", "X", 300); err == nil {
		t.Errorf("got %+v for a song of another length", r)
	}
}

func TestProbeUsesBrowserCookies(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script")
	}
	bin := filepath.Join(t.TempDir(), "yt-dlp")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho \"ERROR: $*\" >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for browser, want := range map[string]bool{"firefox": true, "none": false, "": false} {
		_, err := ProbeVideo(context.Background(), bin, "https://example.com", browser)
		if err == nil || strings.Contains(err.Error(), "--cookies-from-browser "+browser) != want {
			t.Errorf("browser %q: yt-dlp was called with %v", browser, err)
		}
	}
}

// cmd sets the version after the variables of this package have their values.
func TestProbesSendTheVersion(t *testing.T) {
	oldAgent, oldTransport := UserAgent, http.DefaultTransport
	t.Cleanup(func() { UserAgent, http.DefaultTransport = oldAgent, oldTransport })
	UserAgent = "anpan/1.2.3"
	asked := map[string]bool{}
	http.DefaultTransport = fakeSite(func(r *http.Request) (*http.Response, error) {
		asked[r.URL.Host] = true
		if got := r.Header.Get("User-Agent"); got != UserAgent {
			t.Errorf("%s: User-Agent %q, want %q", r.URL, got, UserAgent)
		}
		return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody}, nil
	})
	_, _ = ProbeArchiveOrg(t.Context(), "https://archive.org/details/x")
	_, _ = ProbeBooruPost(t.Context(), "https://yande.re/post/show/1")
	_, _ = ProbeImgurAlbum(t.Context(), "https://imgur.com/a/abcde")
	_, _ = ProbeImgurAlbum(t.Context(), "https://imgur.com/abcde")
	_, _ = FetchLyrics(t.Context(), "title", "artist", 0)
	if len(asked) != 4 {
		t.Errorf("asked %v, want all four sites", asked)
	}
}
