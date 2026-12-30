package engine

import (
	"bufio"
	"bytes"
	"context"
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
	clean := strings.TrimSpace(v)
	if clean == "" || clean == "NA" || clean == "None" {
		return nil
	}
	if f, err := strconv.ParseFloat(clean, 64); err == nil {
		return &f
	}
	return nil
}

var (
	playlistItemRegex       = regexp.MustCompile(`^\[download\] Downloading item (\d+) of (\d+)`)
	formatCountRegex        = regexp.MustCompile(`Downloading 1 format\(s\):\s*(.+)`)
	mergerTargetRegex       = regexp.MustCompile(`^\[Merger\] Merging formats into "(.+)"$`)
	extractAudioTargetRegex = regexp.MustCompile(`^\[ExtractAudio\] Destination: (.+)$`)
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

func BakeVideo(ctx context.Context, opts BakeVideoOptions, handlers BakeHandlers) (string, error) {
	// File systems allow 255 bytes per name; 180 leaves room for the ID and suffixes like .f137.mp4.part.aria2.
	var outputTemplate string
	if opts.IsPlaylist {
		outputTemplate = filepath.Join(opts.OutputDir, "%(playlist_title,playlist).180B", "%(playlist_index)02d - %(title).180B.%(ext)s")
	} else {
		trimSuffix := ""
		if opts.TimeRange != "" {
			cleanRange := strings.ReplaceAll(strings.ReplaceAll(opts.TimeRange, ":", "."), "*", ".")
			trimSuffix = fmt.Sprintf(" [%s]", cleanRange)
		}
		outputTemplate = filepath.Join(opts.OutputDir, fmt.Sprintf("%%(title).180B [%%(id)s]%s.%%(ext)s", trimSuffix))
	}

	portionArgs := opts.Portion.YtdlpArgs
	isOpusOrOgg := strings.Contains(strings.ToLower(opts.Portion.Label), "opus") || strings.Contains(strings.ToLower(opts.Portion.Label), "vorbis")
	if isOpusOrOgg && !HasMutagen(opts.YtdlpBin) {
		portionArgs = slices.DeleteFunc(slices.Clone(portionArgs), func(a string) bool {
			return a == "--embed-thumbnail"
		})
	}

	useCache := opts.CachedJSONPath != "" && !opts.IsPlaylist
	var args []string
	if useCache {
		args = append(args, "--load-info-json", opts.CachedJSONPath)
	}
	args = append(args, portionArgs...)

	if opts.IsPlaylist {
		args = append(args,
			"--yes-playlist",
			"--ignore-errors",
			"--replace-in-metadata", "playlist_title", "(?i)^(?:album|ep|single)\\s*[-:–—]\\s*", "",
			"--replace-in-metadata", "playlist", "(?i)^(?:album|ep|single)\\s*[-:–—]\\s*", "",
		)
	} else {
		args = append(args, "--no-playlist")
	}

	if slices.Contains(portionArgs, "--embed-thumbnail") {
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
		"-o", outputTemplate,
	)

	if opts.TimeRange != "" {
		args = append(args, "--download-sections", "*"+opts.TimeRange)
	}
	if opts.FfmpegLocation != "" {
		args = append(args, "--ffmpeg-location", opts.FfmpegLocation)
	}
	if len(opts.Aria2cArgs) > 0 {
		args = append(args, opts.Aria2cArgs...)
	}
	args = append(args, cookieArgs(opts.CookiesBrowser)...)
	if opts.SponsorBlock == "remove" {
		args = append(args, "--sponsorblock-remove", "all")
	} else if opts.SponsorBlock == "mark" {
		args = append(args, "--sponsorblock-mark", "all")
	}
	subLangs := "vi,en"
	if opts.SubLangs != "" {
		subLangs = opts.SubLangs
	}
	if opts.Subtitles == "embed" {
		args = append(args, "--embed-subs", "--sub-langs", subLangs)
	} else if opts.Subtitles == "write" {
		args = append(args, "--write-subs", "--sub-langs", subLangs)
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

	if err := os.MkdirAll(opts.OutputDir, 0o755); err != nil {
		return "", err
	}

	cmd := exec.CommandContext(ctx, opts.YtdlpBin, args...)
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

	var finalFilepath string
	var destinations []string
	part := 0
	totalParts := 1
	lastDownloaded := float64(0)
	var playlistItem, playlistTotal int

	eachLine(stdout, func(line string) {
		if line == "" {
			return
		}

		if m := playlistItemRegex.FindStringSubmatch(line); m != nil {
			destinations = nil // cancelling must only delete the item in progress
			playlistItem, _ = strconv.Atoi(m[1])
			playlistTotal, _ = strconv.Atoi(m[2])
		}

		if strings.HasPrefix(line, progressTag) {
			body := strings.TrimPrefix(line, progressTag)
			parts := strings.Split(body, "|")
			if len(parts) >= 5 {
				dlVal := parseProgressFloat(parts[0])
				downloaded := float64(0)
				if dlVal != nil {
					downloaded = *dlVal
				}
				if downloaded < lastDownloaded {
					part++
				}
				lastDownloaded = downloaded

				total := parseProgressFloat(parts[1])
				if total == nil {
					total = parseProgressFloat(parts[2])
				}
				speed := float64(0)
				if s := parseProgressFloat(parts[3]); s != nil {
					speed = *s
				}
				eta := float64(0)
				if e := parseProgressFloat(parts[4]); e != nil {
					eta = *e
				}

				if handlers.OnProgress != nil {
					handlers.OnProgress(BakeProgress{
						DownloadedBytes: downloaded,
						TotalBytes:      total,
						Speed:           speed,
						ETA:             eta,
						Part:            part,
						TotalParts:      totalParts,
						PlaylistItem:    playlistItem,
						PlaylistTotal:   playlistTotal,
					})
				}
			}
		} else if aria := ParseAriaProgressLine(line); aria != nil {
			if aria.DownloadedBytes < lastDownloaded && aria.DownloadedBytes > 0 {
				part++
			}
			lastDownloaded = aria.DownloadedBytes

			etaVal := float64(0)
			if aria.ETA != nil {
				etaVal = *aria.ETA
			}
			if handlers.OnProgress != nil {
				handlers.OnProgress(BakeProgress{
					DownloadedBytes: aria.DownloadedBytes,
					TotalBytes:      aria.TotalBytes,
					Speed:           aria.Speed,
					ETA:             etaVal,
					Part:            part,
					TotalParts:      totalParts,
					PlaylistItem:    playlistItem,
					PlaylistTotal:   playlistTotal,
					Connections:     aria.Connections,
					Seeders:         aria.Seeders,
				})
			}
		}

		if m := formatCountRegex.FindStringSubmatch(line); m != nil {
			totalParts = len(strings.Split(m[1], "+"))
		} else if strings.Contains(line, "[Merger]") || strings.Contains(line, "[ExtractAudio]") {
			if m := mergerTargetRegex.FindStringSubmatch(line); m != nil {
				destinations = append(destinations, m[1])
			} else if m := extractAudioTargetRegex.FindStringSubmatch(line); m != nil {
				destinations = append(destinations, m[1])
			}
			if handlers.OnProcessing != nil {
				handlers.OnProcessing()
			}
		} else if strings.HasPrefix(line, "[download] Destination: ") {
			dest := strings.TrimPrefix(line, "[download] Destination: ")
			destinations = append(destinations, dest)
		} else if filepath.IsAbs(line) {
			finalFilepath = line
			destinations = nil
		}
	})

	err = cmd.Wait()
	if ctx.Err() != nil {
		for _, d := range destinations {
			_ = os.Remove(d)
			_ = os.Remove(d + ".part")
			_ = os.Remove(d + ".part.aria2")
			_ = os.Remove(d + ".ytdl")
		}
		return "", fmt.Errorf("download cancelled")
	}

	if err != nil {
		// yt-dlp exits 1 when any item failed, even if the rest were saved.
		failed := strings.Count("\n"+stderrBuf.String(), "\nERROR:")
		if opts.IsPlaylist && finalFilepath != "" && failed > 0 && cmd.ProcessState.ExitCode() == 1 {
			return filepath.Dir(finalFilepath), &PartialPlaylistError{Failed: failed, Reason: CleanErrorOutput(stderrBuf.String())}
		}
		clean := CleanErrorOutput(stderrBuf.String())
		if clean != "" {
			return "", fmt.Errorf("%s", clean)
		}
		return "", fmt.Errorf("download failed: %w", err)
	}

	if finalFilepath != "" {
		if opts.IsPlaylist {
			return filepath.Dir(finalFilepath), nil
		}
		return finalFilepath, nil
	}

	return opts.OutputDir, nil
}
