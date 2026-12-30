package engine

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const progressTag = "ANPAN|"
const progressTemplate = progressTag + "%(progress.downloaded_bytes)s|%(progress.total_bytes)s|%(progress.total_bytes_estimate)s|%(progress.speed)s|%(progress.eta)s"

type BakeVideoOptions struct {
	YtdlpBin       string
	FfmpegLocation string
	Aria2cArgs     []string
	URL            string
	CachedJSONPath string
	Portion        Portion
	OutputDir      string
	TimeRange      string
	IsPlaylist     bool
	CookiesBrowser string
	Subtitles      string // "off" | "embed" | "write"
	SubLangs       string
	SponsorBlock   string // "off" | "remove" | "mark"
	WriteThumbnail bool
	SpeedLimit     string
}

func parseProgressFloat(v string) *float64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil { // yt-dlp prints NA for what it does not know
		return nil
	}
	return &f
}

func valueOrZero(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

var (
	playlistItemRegex = regexp.MustCompile(`^\[download\] Downloading item (\d+) of (\d+)`)
	formatCountRegex  = regexp.MustCompile(`Downloading 1 format\(s\):\s*(.+)`)
	mergedFileRegex   = regexp.MustCompile(`^(?:\[Merger\] Merging formats into "(.+)"|\[ExtractAudio\] Destination: (.+))$`)
)

// PartialPlaylistError reports a playlist or a batch of files that finished with some items missing.
// It is returned together with the output path.
type PartialPlaylistError struct {
	Failed int
	Reason string // of the last failure
}

func (e *PartialPlaylistError) Error() string {
	if e.Reason == "" {
		return fmt.Sprintf("%d items failed", e.Failed)
	}
	return fmt.Sprintf("%d items failed: %s", e.Failed, e.Reason)
}

// cookieArgs makes yt-dlp use the login of the configured browser, if any.
func cookieArgs(browser string) []string {
	if browser == "" || browser == "none" {
		return nil
	}
	return []string{"--cookies-from-browser", browser}
}

// interruptOnCancel lets cmd clean up when its context is cancelled; WaitDelay kills it if it hangs.
func interruptOnCancel(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		if err := cmd.Process.Signal(os.Interrupt); err != nil {
			return cmd.Process.Kill() // Windows has no SIGINT for child processes.
		}
		return nil
	}
	cmd.WaitDelay = 5 * time.Second
}

const maxLineLen = 64 << 10

// eachLine calls f with every trimmed line of r. It cuts lines at maxLineLen and reads on: a child
// process whose output nobody reads would wait forever.
func eachLine(r io.Reader, f func(line string)) {
	br := bufio.NewReaderSize(r, maxLineLen)
	for {
		line, more, err := br.ReadLine()
		if err != nil {
			return
		}
		f(strings.TrimSpace(string(line)))
		for more && err == nil {
			_, more, err = br.ReadLine()
		}
	}
}

// videoArgs returns the command line of yt-dlp for a download.
func videoArgs(opts BakeVideoOptions) []string {
	var args []string
	useCache := opts.CachedJSONPath != "" && !opts.IsPlaylist
	if useCache {
		args = append(args, "--load-info-json", opts.CachedJSONPath)
	}
	args = append(args, opts.Portion.YtdlpArgs...)

	// File systems allow 255 bytes per name; 180 leaves room for the ID and suffixes like .f137.mp4.part.aria2.
	var name string
	if opts.IsPlaylist {
		name = filepath.Join("%(playlist_title,playlist).180B", "%(playlist_index)02d - %(title).180B.%(ext)s")
		const releaseType = `(?i)^(?:album|ep|single)\s*[-:–—]\s*`
		args = append(args,
			"--yes-playlist",
			"--ignore-errors",
			"--replace-in-metadata", "playlist_title", releaseType, "",
			"--replace-in-metadata", "playlist", releaseType, "",
		)
	} else {
		name = "%(title).180B [%(id)s]"
		if opts.TimeRange != "" {
			name += " [" + strings.NewReplacer(":", ".", "*", ".").Replace(opts.TimeRange) + "]"
		}
		name += ".%(ext)s"
		args = append(args, "--no-playlist")
	}

	if slices.Contains(opts.Portion.YtdlpArgs, "--embed-thumbnail") {
		args = append(args, "--convert-thumbnails", "jpg")
	}
	args = append(args,
		"--no-warnings",
		"--newline",
		"--no-quiet",
		"--progress",
		"--progress-template", "download:"+progressTemplate,
		"--print", "after_move:filepath",
		"--no-simulate",
		"-o", filepath.Join(opts.OutputDir, name),
	)
	if opts.TimeRange != "" {
		args = append(args, "--download-sections", "*"+opts.TimeRange)
	}
	if opts.FfmpegLocation != "" {
		args = append(args, "--ffmpeg-location", opts.FfmpegLocation)
	}
	args = append(args, opts.Aria2cArgs...)
	args = append(args, cookieArgs(opts.CookiesBrowser)...)
	switch opts.SponsorBlock {
	case "remove", "mark":
		args = append(args, "--sponsorblock-"+opts.SponsorBlock, "all")
	}
	switch opts.Subtitles {
	case "embed", "write":
		args = append(args, "--"+opts.Subtitles+"-subs", "--sub-langs", cmp.Or(opts.SubLangs, "vi,en"))
	}
	if opts.WriteThumbnail {
		args = append(args, "--write-thumbnail")
	}
	if limitSet(opts.SpeedLimit) {
		args = append(args, "--limit-rate", opts.SpeedLimit)
	}
	if !useCache {
		args = append(args, "--", opts.URL)
	}
	return args
}

// videoOutput follows what yt-dlp prints during a download.
type videoOutput struct {
	handlers     BakeHandlers
	progress     BakeProgress // of the last report; holds the part and the playlist item for the next one
	saved        string       // the last finished file
	destinations []string     // files of the item in progress
}

func (o *videoOutput) line(line string) {
	if m := playlistItemRegex.FindStringSubmatch(line); m != nil {
		o.destinations = nil // cancelling must only delete the item in progress
		o.progress.PlaylistItem, _ = strconv.Atoi(m[1])
		o.progress.PlaylistTotal, _ = strconv.Atoi(m[2])
	}

	if values, ok := strings.CutPrefix(line, progressTag); ok {
		if v := strings.Split(values, "|"); len(v) >= 5 {
			total := parseProgressFloat(v[1])
			if total == nil {
				total = parseProgressFloat(v[2])
			}
			p := BakeProgress{
				DownloadedBytes: valueOrZero(parseProgressFloat(v[0])),
				TotalBytes:      total,
				Speed:           valueOrZero(parseProgressFloat(v[3])),
				ETA:             valueOrZero(parseProgressFloat(v[4])),
			}
			o.report(p, p.DownloadedBytes < o.progress.DownloadedBytes)
		}
	} else if aria := ParseAriaProgressLine(line); aria != nil {
		p := aria.bakeProgress()
		o.report(p, p.DownloadedBytes > 0 && p.DownloadedBytes < o.progress.DownloadedBytes)
	}

	if m := formatCountRegex.FindStringSubmatch(line); m != nil {
		o.progress.TotalParts = len(strings.Split(m[1], "+"))
	} else if strings.Contains(line, "[Merger]") || strings.Contains(line, "[ExtractAudio]") {
		if m := mergedFileRegex.FindStringSubmatch(line); m != nil {
			o.destinations = append(o.destinations, m[1]+m[2])
		}
		if o.handlers.OnProcessing != nil {
			o.handlers.OnProcessing()
		}
	} else if dest, ok := strings.CutPrefix(line, "[download] Destination: "); ok {
		o.destinations = append(o.destinations, dest)
	} else if filepath.IsAbs(line) {
		o.saved = line
		o.destinations = nil
	}
}

func (o *videoOutput) report(p BakeProgress, newPart bool) {
	p.Part, p.TotalParts = o.progress.Part, o.progress.TotalParts
	p.PlaylistItem, p.PlaylistTotal = o.progress.PlaylistItem, o.progress.PlaylistTotal
	if newPart {
		p.Part++
	}
	o.progress = p
	if o.handlers.OnProgress != nil {
		o.handlers.OnProgress(p)
	}
}

func BakeVideo(ctx context.Context, opts BakeVideoOptions, handlers BakeHandlers) (string, error) {
	label := strings.ToLower(opts.Portion.Label)
	if (strings.Contains(label, "opus") || strings.Contains(label, "vorbis")) && !HasMutagen(opts.YtdlpBin) {
		opts.Portion.YtdlpArgs = slices.DeleteFunc(slices.Clone(opts.Portion.YtdlpArgs), func(a string) bool {
			return a == "--embed-thumbnail"
		})
	}
	if err := os.MkdirAll(opts.OutputDir, 0o755); err != nil {
		return "", err
	}

	cmd := exec.CommandContext(ctx, opts.YtdlpBin, videoArgs(opts)...)
	interruptOnCancel(cmd) // yt-dlp then stops its aria2c/ffmpeg children
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf
	if err := cmd.Start(); err != nil {
		return "", err
	}
	out := videoOutput{handlers: handlers, progress: BakeProgress{TotalParts: 1}}
	eachLine(stdout, out.line)
	err = cmd.Wait()

	if ctx.Err() != nil {
		for _, d := range out.destinations {
			for _, suffix := range []string{"", ".part", ".part.aria2", ".ytdl"} {
				_ = os.Remove(d + suffix)
			}
		}
		return "", fmt.Errorf("download cancelled")
	}

	path := out.saved
	if path == "" {
		path = opts.OutputDir
	} else if opts.IsPlaylist {
		path = filepath.Dir(path)
	}
	if err == nil {
		return path, nil
	}
	reason := CleanErrorOutput(stderrBuf.String())
	// yt-dlp exits 1 when any item failed, even if the rest were saved.
	failed := strings.Count("\n"+stderrBuf.String(), "\nERROR:")
	if opts.IsPlaylist && out.saved != "" && failed > 0 && cmd.ProcessState.ExitCode() == 1 {
		return path, &PartialPlaylistError{Failed: failed, Reason: reason}
	}
	if reason != "" {
		return "", errors.New(reason)
	}
	return "", fmt.Errorf("download failed: %w", err)
}
