//go:build !windows

package core

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/KabosuNeko/anpan/internal/engine"
	"github.com/KabosuNeko/anpan/internal/system"
)

type fakeSite func(*http.Request) (*http.Response, error)

func (f fakeSite) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// fakePrograms puts an aria2c, a yt-dlp and an ffmpeg in a new home, which is the whole PATH too.
// The first two write their arguments to home/calls; aria2c adds the list of files it was given.
func fakePrograms(t *testing.T) (home string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", home)
	t.Setenv("TMPDIR", filepath.Join(home, "tmp"))
	for name, script := range map[string]string{
		"tmp/.keep": "",
		"ffmpeg":    "",
		"aria2c": `[ "$1" = --version ] && exit
{ echo "== aria2c"; printf '%s\n' "$@"; } >> "$HOME/calls"
while [ $# -gt 0 ]; do [ "$1" = -i ] && /bin/cat "$2" >> "$HOME/calls"; shift; done
exit 0
`,
		".anpan/bin/yt-dlp": `[ "$1" = --version ] && exit
{ echo "== yt-dlp"; printf '%s\n' "$@"; } >> "$HOME/calls"
case "$*" in
*broken*) echo "ERROR: [site] broken: Video unavailable" >&2; exit 1 ;;
*tiktok*) echo "ERROR: Unsupported URL" >&2; exit 1 ;;
*-J*) echo '{"id":"v","title":"V","formats":[{"format_id":"1","height":2160,"vcodec":"av01","acodec":"none","ext":"mp4"},{"format_id":"2","height":720,"vcodec":"avc1","acodec":"mp4a","ext":"mp4"}]}' ;;
*) echo "$HOME/saved.mp4" ;;
esac
`,
	} {
		path := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

var tempName = regexp.MustCompile(`(anpan-[a-z]+-)\d+`)

func TestDownload(t *testing.T) {
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = fakeSite(func(r *http.Request) (*http.Response, error) {
		page := ""
		if strings.Contains(r.URL.Path, "/p/photo") {
			page = `"init",[],[{"contextJSON":"{\"gql_data\":{\"shortcode_media\":{\"display_url\":\"https://ig/1.jpg\"}}}"}]],`
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(page)), Request: r}, nil
	})

	cfg := system.DefaultConfig()
	cfg.Connections = 4
	cfg.SpeedLimit = "1M"
	cfg.TorrentSeedRatio = "1.0"
	cfg.Aria2c = false
	cfg.PreferQuality = "1080p"
	file := func(name string) engine.ArchiveFile { return engine.ArchiveFile{Name: name, URL: "https://x/" + name} }
	hash := strings.Repeat("a", 40)

	for _, tc := range []struct {
		name   string
		target TargetInspection
		path   string   // relative to home
		calls  []string // parts of what the programs were asked, in order
		absent string
		err    string
	}{
		{name: "direct", target: TargetInspection{Type: TargetDirect, URL: "https://x/a", Filename: "a.zip"}, path: "out/a.zip",
			calls: []string{"== aria2c\n", "-d\nHOME/out\n", "--max-overall-download-limit=1M\n-o\na.zip\n--\nhttps://x/a\n"}},
		{name: "torrent", target: TargetInspection{Type: TargetTorrent, Target: "magnet:?xt=urn:btih:" + hash, SelectFiles: []int{1, 3}}, path: "out",
			calls: []string{"-d\nHOME/out\n", "--seed-ratio=1.0\n--max-overall-download-limit=1M\n--select-file=1,3\n--\nmagnet:?", "xt=urn%3Abtih%3A" + hash}},
		{name: "one file of a post", target: TargetInspection{Type: TargetArchive, ArchivePost: &engine.ArchivePost{Title: "Post", Files: []engine.ArchiveFile{file("a.jpg")}}}, path: "out",
			calls: []string{"-d\nHOME/out\n", "https://x/a.jpg\n", "out=a.jpg\n"}, absent: "Post"},
		{name: "files of a post", target: TargetInspection{Type: TargetArchive, ArchivePost: &engine.ArchivePost{Title: strings.Repeat("T", 70), Files: []engine.ArchiveFile{file("a.jpg"), file("b.jpg")}}}, path: "out/" + strings.Repeat("T", 59) + "…",
			calls: []string{"-d\nHOME/out/" + strings.Repeat("T", 59) + "…\n", "https://x/a.jpg\n", "out=a.jpg\n", "https://x/b.jpg\n", "out=b.jpg\n"}},
		{name: "video", target: TargetInspection{Type: TargetVideo, CleanURL: "https://x/v", TimeRange: "1-2"}, path: "saved.mp4",
			calls: []string{"== yt-dlp\n-J\n--no-playlist\n--no-warnings\n--\nhttps://x/v\n", "== yt-dlp\n--load-info-json\nHOME/tmp/anpan-meta-N.json\n", "720", "--download-sections\n*1-2\n--ffmpeg-location\nHOME\n", "--limit-rate\n1M\n"}},
		{name: "playlist", target: TargetInspection{Type: TargetVideo, CleanURL: "https://www.youtube.com/playlist?list=PL1"}, path: ".",
			calls: []string{"== yt-dlp\n", "--yes-playlist\n", "HOME/out/%(playlist_title", "--\nhttps://www.youtube.com/playlist?list=PL1\n"}, absent: "-J"},
		{name: "video of a playlist", target: TargetInspection{Type: TargetVideo, CleanURL: "https://www.youtube.com/watch?v=a&list=PL1"}, path: "saved.mp4",
			calls: []string{"-J\n", "--load-info-json\n", "--no-playlist\n"}, absent: "--yes-playlist"},
		{name: "instagram photo", target: TargetInspection{Type: TargetVideo, CleanURL: "https://www.instagram.com/p/photo/"}, path: "out",
			calls: []string{"== aria2c\n", "https://ig/1.jpg\n", "out=instagram_photo.jpg\n"}, absent: "yt-dlp"},
		{name: "instagram video", target: TargetInspection{Type: TargetVideo, CleanURL: "https://www.instagram.com/p/video/"}, path: "saved.mp4",
			calls: []string{"== yt-dlp\n-J\n", "== yt-dlp\n--load-info-json\n"}, absent: "aria2c"},
		{name: "no video", target: TargetInspection{Type: TargetVideo, CleanURL: "https://x/broken"}, err: "Video unavailable", calls: []string{"-J\n"}, absent: "--load-info-json"},
		{name: "no tiktok", target: TargetInspection{Type: TargetVideo, CleanURL: "https://www.tiktok.com/@a/video/1"}, err: "Unsupported URL", absent: "--load-info-json"},
		{name: "search", target: TargetInspection{Type: TargetSearch, Name: "linux iso"}, err: "not a download link: linux iso"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := fakePrograms(t)
			path, err := Download(t.Context(), cfg, &tc.target, filepath.Join(home, "out"), engine.BakeHandlers{})
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Errorf("error %v, want %q", err, tc.err)
				}
			} else if want := filepath.Join(home, tc.path); err != nil || path != want {
				t.Errorf("got %q, %v; want %q", path, err, want)
			}

			data, _ := os.ReadFile(filepath.Join(home, "calls"))
			calls := tempName.ReplaceAllString(strings.ReplaceAll(string(data), home, "HOME"), "${1}N")
			rest := calls
			for _, part := range tc.calls {
				_, after, found := strings.Cut(rest, part)
				if !found {
					t.Fatalf("%q is missing or out of order in:\n%s", part, calls)
				}
				rest = after
			}
			if tc.absent != "" && strings.Contains(calls, tc.absent) {
				t.Errorf("%q should not be in:\n%s", tc.absent, calls)
			}
			if left, _ := filepath.Glob(filepath.Join(home, "tmp", "anpan-*")); len(left) > 0 {
				t.Errorf("temporary files left: %v", left)
			}
		})
	}

	t.Run("no aria2c", func(t *testing.T) {
		if err := os.Remove(filepath.Join(fakePrograms(t), "aria2c")); err != nil {
			t.Fatal(err)
		}
		_, err := Download(t.Context(), cfg, &TargetInspection{Type: TargetDirect, URL: "https://x/a"}, t.TempDir(), engine.BakeHandlers{})
		if err == nil || !strings.Contains(err.Error(), "aria2c not found") {
			t.Errorf("error %v", err)
		}
	})
}

func TestVideoOptionsUseTheSettings(t *testing.T) {
	home := fakePrograms(t)
	cfg := system.DefaultConfig()
	cfg.CookiesBrowser, cfg.Subtitles, cfg.SubLangs, cfg.SponsorBlock, cfg.SpeedLimit = "firefox", "embed", "fr", "mark", "2M"
	cfg.WriteThumbnail, cfg.Aria2c, cfg.Connections = true, true, 8
	opts := VideoOptions(cfg, "yt")
	if opts.YtdlpBin != "yt" || opts.FfmpegLocation != home || opts.CookiesBrowser != "firefox" || opts.Subtitles != "embed" ||
		opts.SubLangs != "fr" || opts.SponsorBlock != "mark" || opts.SpeedLimit != "2M" || !opts.WriteThumbnail ||
		!slices.Equal(opts.Aria2cArgs, engine.BuildAria2cArgs("aria2c", 8)) {
		t.Errorf("got %+v", opts)
	}
	cfg.Aria2c = false
	if opts := VideoOptions(cfg, "yt"); opts.Aria2cArgs != nil {
		t.Errorf("aria2c is off, got %v", opts.Aria2cArgs)
	}
}
