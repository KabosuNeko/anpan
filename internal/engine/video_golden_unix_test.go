//go:build !windows

package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestVideoArgsGolden records the exact command line of yt-dlp for every setting.
func TestVideoArgsGolden(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", "") // no mutagen
	bin := filepath.Join(t.TempDir(), "yt-dlp")
	const url = "-https://x/v"
	video := Portion{Label: "1080p", YtdlpArgs: []string{"-f", "b"}}
	opus := Portion{Label: "audio only · Opus", YtdlpArgs: []string{"-x", "--embed-thumbnail", "--embed-metadata"}}
	var out strings.Builder
	for _, tc := range []struct {
		name string
		opts BakeVideoOptions
	}{
		{"plain", BakeVideoOptions{YtdlpBin: bin, URL: url, Portion: video}},
		{"cached", BakeVideoOptions{YtdlpBin: bin, URL: url, Portion: video, CachedJSONPath: "/c.json"}},
		{"playlist ignores the cache", BakeVideoOptions{YtdlpBin: bin, URL: url, Portion: video, CachedJSONPath: "/c.json", IsPlaylist: true, TimeRange: "1-2"}},
		{"time range", BakeVideoOptions{YtdlpBin: bin, URL: url, Portion: video, TimeRange: "1:02-*3:04"}},
		{"opus without mutagen", BakeVideoOptions{YtdlpBin: bin, URL: url, Portion: opus}},
		{"opus with mutagen", BakeVideoOptions{YtdlpBin: bin + "_linux", URL: url, Portion: opus}},
		{"vorbis without mutagen", BakeVideoOptions{YtdlpBin: bin, URL: url, Portion: Portion{Label: "Vorbis", YtdlpArgs: opus.YtdlpArgs}}},
		{"mp3 without mutagen", BakeVideoOptions{YtdlpBin: bin, URL: url, Portion: Portion{Label: "mp3", YtdlpArgs: opus.YtdlpArgs}}},
		{"everything", BakeVideoOptions{YtdlpBin: bin, URL: url, Portion: video, CachedJSONPath: "/c.json", TimeRange: "1-2", FfmpegLocation: "/ff",
			Aria2cArgs: []string{"--downloader", "aria2c"}, CookiesBrowser: "firefox", SponsorBlock: "remove", Subtitles: "embed", WriteThumbnail: true, SpeedLimit: "1M"}},
		{"other choices", BakeVideoOptions{YtdlpBin: bin, URL: url, Portion: video, CookiesBrowser: "none", SponsorBlock: "mark", Subtitles: "write", SubLangs: "fr", SpeedLimit: "off"}},
		{"off", BakeVideoOptions{YtdlpBin: bin, URL: url, Portion: video, SponsorBlock: "off", Subtitles: "off", SpeedLimit: "0"}},
	} {
		tc.opts.OutputDir = filepath.Join(t.TempDir(), "out")
		fmt.Fprintf(&out, "== %s\n%s\n", tc.name, strings.ReplaceAll(strings.Join(ranWith(t, tc.opts), "\n"), tc.opts.OutputDir, "OUT"))
	}
	if opus.YtdlpArgs[1] != "--embed-thumbnail" {
		t.Error("the arguments of the caller were changed")
	}
	checkGolden(t, "video_args.txt", out.String())
}

func ranWith(t *testing.T, opts BakeVideoOptions) []string {
	t.Helper()
	list := filepath.Join(t.TempDir(), "args")
	if err := os.WriteFile(opts.YtdlpBin, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+list+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := BakeVideo(t.Context(), opts, BakeHandlers{}); err != nil {
		t.Fatal(err)
	}
	args, err := os.ReadFile(list)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(args), "\n"), "\n")
}

// TestVideoProgressGolden records what is made of the output of yt-dlp and its aria2c.
func TestVideoProgressGolden(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "yt-dlp")
	var out strings.Builder
	for _, tc := range []struct {
		name, output, exit string
		playlist           bool
	}{
		{"parts of yt-dlp", `[info] x: Downloading 1 format(s): 137+140
[download] Destination: /d/a.f137.mp4
ANPAN|10|100|NA|5|18
ANPAN|100|100|NA|5|0
ANPAN|0|NA|50.5|None|NA
ANPAN|x|NA|NA||
ANPAN|1|2|3
[Merger] Merging formats into "/d/a.mp4"
/d/a.mp4`, "0", false},
		{"parts of aria2c", `[info] x: Downloading 1 format(s): 137+140
[#abc123 1.0MiB/4.0MiB(25%) CN:4 DL:1.0MiB ETA:3s]
[#abc123 4.0MiB/4.0MiB(100%) CN:1 DL:1.0MiB]
[#abc124 0B/0B CN:1 DL:0B]
[#abc124 512KiB/1.0MiB(50%) CN:2 SD:3 DL:1.0MiB ETA:1m2s]
[#abc124 256KiB/1.0MiB(25%) CN:2 DL:1.0MiB ETA:1m2s]
[ExtractAudio] Destination: /d/a.mp3`, "0", false},
		{"playlist", `[download] Downloading item 1 of 3
ANPAN|10|100|NA|5|18
/d/List/01.mp4
[download] Downloading item 2 of 3
[#abc123 1.0MiB/4.0MiB(25%) CN:4 DL:1.0MiB ETA:3s]
ANPAN|10|100|NA|5|18
/d/List/02.mp4`, "0", true},
		{"no path", "relative.mp4", "0", false},
		{"failed", "ANPAN|1|2|3|4|5", "2", false},
	} {
		script := "#!/bin/sh\ncat <<'END'\n" + tc.output + "\nEND\nexit " + tc.exit + "\n"
		if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&out, "== %s\n", tc.name)
		path, err := BakeVideo(t.Context(), BakeVideoOptions{YtdlpBin: bin, URL: "u", OutputDir: dir, IsPlaylist: tc.playlist}, BakeHandlers{
			OnProcessing: func() { fmt.Fprintln(&out, "processing") },
			OnProgress: func(p BakeProgress) {
				total, seeders := "unknown", "unknown"
				if p.TotalBytes != nil {
					total = fmt.Sprint(*p.TotalBytes)
				}
				if p.Seeders != nil {
					seeders = fmt.Sprint(*p.Seeders)
				}
				p.TotalBytes, p.Seeders = nil, nil
				fmt.Fprintf(&out, "%+v total %s seeders %s\n", p, total, seeders)
			},
		})
		fmt.Fprintf(&out, "-> %q, %v\n", strings.ReplaceAll(path, dir, "OUT"), err)
	}
	checkGolden(t, "video_progress.txt", out.String())
}

// aria2c may print a line with 0B before the first bytes of a part arrive.
func TestAriaPartsAreCountedOnce(t *testing.T) {
	line := func(done string) string { return "[#abc123 " + done + "/4.0MiB CN:1 DL:1.0MiB]" }
	for _, tc := range []struct {
		name string
		done []string
		want []int
	}{
		{"0B between the parts", []string{"1.0MiB", "3.9MiB", "0B", "1.0MiB", "2.0MiB"}, []int{0, 0, 1, 1, 1}},
		{"several 0B lines", []string{"3.9MiB", "0B", "0B", "0B", "1.0MiB", "2.0MiB"}, []int{0, 1, 1, 1, 1, 1}},
		{"second part starts above the first", []string{"1.0MiB", "0B", "2.0MiB", "3.0MiB"}, []int{0, 1, 1, 1}},
		{"0B at the start", []string{"0B", "0B", "1.0MiB", "2.0MiB"}, []int{0, 0, 0, 0}},
		{"no 0B", []string{"1.0MiB", "3.9MiB", "1.0MiB", "2.0MiB"}, []int{0, 0, 1, 1}},
	} {
		var got []int
		o := videoOutput{handlers: BakeHandlers{OnProgress: func(p BakeProgress) { got = append(got, p.Part) }}}
		for _, done := range tc.done {
			o.line(line(done))
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: parts %v, want %v", tc.name, got, tc.want)
		}
	}
}
