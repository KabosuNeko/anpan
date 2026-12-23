package engine

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"

	"github.com/KabosuNeko/anpan/internal/units"
)

type RawStream struct {
	FormatID       string   `json:"format_id"`
	Ext            string   `json:"ext,omitempty"`
	Vcodec         string   `json:"vcodec,omitempty"`
	Acodec         string   `json:"acodec,omitempty"`
	Height         *int     `json:"height,omitempty"`
	Width          *int     `json:"width,omitempty"`
	FPS            *float64 `json:"fps,omitempty"`
	DynamicRange   string   `json:"dynamic_range,omitempty"`
	VBR            *float64 `json:"vbr,omitempty"`
	ABR            *float64 `json:"abr,omitempty"`
	TBR            *float64 `json:"tbr,omitempty"`
	Filesize       *float64 `json:"filesize,omitempty"`
	FilesizeApprox *float64 `json:"filesize_approx,omitempty"`
}

type VideoMeta struct {
	Title        string      `json:"title"`
	Uploader     string      `json:"uploader,omitempty"`
	Duration     *float64    `json:"duration,omitempty"`
	WebpageURL   string      `json:"webpage_url,omitempty"`
	ExtractorKey string      `json:"extractor_key,omitempty"`
	Formats      []RawStream `json:"formats,omitempty"`
	// Entries are the videos of a post that holds several; the post itself then has no formats.
	Entries []struct {
		Formats []RawStream `json:"formats"`
	} `json:"entries,omitempty"`
}

type PortionKind string

const (
	PortionKindVideo PortionKind = "video"
	PortionKindAudio PortionKind = "audio"
)

type Portion struct {
	Label     string      `json:"label"`
	Kind      PortionKind `json:"kind"`
	YtdlpArgs []string    `json:"ytdlpArgs"`
}

type ExtractPortionsOptions struct {
	EmbedMetadata  *bool
	VideoContainer string // "mp4" | "mkv" | "webm"
	VideoCodec     string // "auto" | "av1" | "vp9" | "avc"
	AudioFormat    string // "mp3" | "m4a" | "opus" | "flac" | "wav"
}

// JSRuntimeHint returns advice when meta comes from YouTube and Deno is missing:
// yt-dlp then finds fewer formats, and only says so in a warning.
// Deno is the one runtime yt-dlp uses without being told to.
func JSRuntimeHint(meta VideoMeta) string {
	if !strings.HasPrefix(meta.ExtractorKey, "Youtube") {
		return ""
	}
	if _, err := exec.LookPath("deno"); err == nil {
		return ""
	}
	return "some formats may be missing: install deno for full YouTube support"
}

type ProbeResult struct {
	Meta           VideoMeta
	CachedJSONPath string
}

func CleanErrorOutput(stderr string) string {
	scanner := bufio.NewScanner(strings.NewReader(stderr))
	var errorLines []string
	re := regexp.MustCompile(`^ERROR:\s*(?:\[[^\]]+\]\s*)?`)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "ERROR:") {
			errorLines = append(errorLines, re.ReplaceAllString(line, ""))
		}
	}
	if len(errorLines) > 0 {
		return errorLines[len(errorLines)-1]
	}
	return ""
}

func ProbeVideo(ctx context.Context, ytdlpBin, rawURL, cookiesBrowser string) (*ProbeResult, error) {
	args := append(cookieArgs(cookiesBrowser), "-J", "--no-playlist", "--no-warnings", "--", rawURL)
	cmd := exec.CommandContext(ctx, ytdlpBin, args...)
	out, err := cmd.Output()
	if err != nil {
		stderr := ""
		if exitErr, ok := err.(*exec.ExitError); ok {
			stderr = string(exitErr.Stderr)
		}
		clean := CleanErrorOutput(stderr)
		if clean != "" {
			return nil, fmt.Errorf("%s", clean)
		}
		return nil, fmt.Errorf("could not probe video: %w", err)
	}

	var meta VideoMeta
	if err := json.Unmarshal(out, &meta); err != nil {
		return nil, fmt.Errorf("could not parse media info from yt-dlp: %w", err)
	}

	tmpFile, err := os.CreateTemp("", "anpan-meta-*.json")
	if err != nil {
		return nil, err
	}
	_ = tmpFile.Close()
	if err := os.WriteFile(tmpFile.Name(), out, 0o644); err != nil {
		_ = os.Remove(tmpFile.Name())
		return nil, err
	}

	return &ProbeResult{
		Meta:           meta,
		CachedJSONPath: tmpFile.Name(),
	}, nil
}

// pickStream returns the stream yt-dlp will choose for a height: it lists formats
// from worst to best, and the selectors take the last one, of the preferred codec if there is one.
func pickStream(streams []RawStream, codec string) RawStream {
	best := streams[len(streams)-1]
	for _, s := range streams {
		if codecRegex[codec] != nil && codecRegex[codec].MatchString(s.Vcodec) {
			best = s
		}
	}
	return best
}

// codecRegex matches the same codecs as the format selectors in ExtractPortions.
var codecRegex = map[string]*regexp.Regexp{
	"av1": regexp.MustCompile(`^av01`),
	"vp9": regexp.MustCompile(`^vp0?9`),
	"avc": regexp.MustCompile(`^avc1`),
}

// estimateBytes converts a bitrate in kbps and a duration in seconds to an estimated byte count.
func estimateBytes(rateKbps float64, duration *float64) *float64 {
	if duration == nil {
		return nil
	}
	bytes := math.Round(((rateKbps * 1000) / 8) * (*duration))
	return &bytes
}

// extractPortionOptions applies defaults for the portion extraction options.
func extractPortionOptions(opts *ExtractPortionsOptions) (container, audioFmt, codec string, embedMetadata bool) {
	container, audioFmt, codec, embedMetadata = "mp4", "mp3", "auto", true
	if opts != nil {
		if opts.VideoContainer != "" {
			container = opts.VideoContainer
		}
		if opts.AudioFormat != "" {
			audioFmt = opts.AudioFormat
		}
		if opts.VideoCodec != "" {
			codec = opts.VideoCodec
		}
		if opts.EmbedMetadata != nil {
			embedMetadata = *opts.EmbedMetadata
		}
	}
	return
}

var audioOnlyExts = []string{"mp3", "m4a", "aac", "ogg", "oga", "opus", "flac", "wav", "weba", "mka", "wma"}

// hasVideo reports whether s carries video. yt-dlp leaves both codecs out for
// plain file links and some sites; such a stream is video unless its extension
// says audio.
func (s RawStream) hasVideo() bool {
	if s.Vcodec != "" {
		return s.Vcodec != "none"
	}
	return s.Height != nil || (s.Acodec == "" && !slices.Contains(audioOnlyExts, strings.ToLower(s.Ext)))
}

// mergeFormat is the --merge-output-format value for container. WebM cannot
// hold H.264 or AAC, so those go to MKV instead of failing after the download.
func mergeFormat(container string) string {
	if container == "webm" {
		return "webm/mkv"
	}
	return container
}

func ExtractPortions(meta VideoMeta, opts *ExtractPortionsOptions) []Portion {
	streams := meta.Formats
	var portions []Portion

	container, audioFmt, codec, embedMetadata := extractPortionOptions(opts)

	var audioStreams []RawStream
	for _, s := range streams {
		if s.Acodec != "" && s.Acodec != "none" && !s.hasVideo() {
			audioStreams = append(audioStreams, s)
		}
	}

	var bestAudio *RawStream
	if len(audioStreams) > 0 {
		bestAudio = &audioStreams[len(audioStreams)-1] // what the "ba" selector takes
	}

	var audioSize *float64
	if bestAudio != nil {
		if bestAudio.Filesize != nil {
			audioSize = bestAudio.Filesize
		} else if bestAudio.FilesizeApprox != nil {
			audioSize = bestAudio.FilesizeApprox
		} else if (bestAudio.ABR != nil || bestAudio.TBR != nil) && meta.Duration != nil {
			rate := float64(128)
			if bestAudio.ABR != nil {
				rate = *bestAudio.ABR
			} else if bestAudio.TBR != nil {
				rate = *bestAudio.TBR
			}
			audioSize = estimateBytes(rate, meta.Duration)
		}
	}

	hasVideo := false
	var videoStreams []RawStream
	heightMap := make(map[int]bool)
	for _, s := range streams {
		if s.hasVideo() {
			hasVideo = true
			if s.Height != nil && *s.Height > 0 {
				videoStreams = append(videoStreams, s)
				heightMap[*s.Height] = true
			}
		}
	}

	for _, e := range meta.Entries {
		hasVideo = hasVideo || slices.ContainsFunc(e.Formats, RawStream.hasVideo)
	}

	var heights = slices.SortedFunc(maps.Keys(heightMap), func(a, b int) int {
		return b - a
	})

	for _, height := range heights {
		var candidates []RawStream
		for _, s := range videoStreams {
			if s.Height != nil && *s.Height == height {
				candidates = append(candidates, s)
			}
		}
		if len(candidates) == 0 {
			continue
		}
		best := pickStream(candidates, codec)
		isMuxed := best.Acodec != "" && best.Acodec != "none"

		var videoBytes *float64
		if best.Filesize != nil {
			videoBytes = best.Filesize
		} else if best.FilesizeApprox != nil {
			videoBytes = best.FilesizeApprox
		} else if (best.TBR != nil || best.VBR != nil) && meta.Duration != nil {
			rate := float64(0)
			if best.TBR != nil {
				rate = *best.TBR
			} else {
				if best.VBR != nil {
					rate += *best.VBR
				}
				if best.ABR != nil {
					rate += *best.ABR
				}
			}
			videoBytes = estimateBytes(rate, meta.Duration)
		}

		estimatedSize := float64(0)
		if videoBytes != nil {
			estimatedSize = *videoBytes
			if !isMuxed && audioSize != nil {
				estimatedSize += *audioSize
			}
		}

		sizeTag := ""
		if estimatedSize > 0 {
			sizeTag = fmt.Sprintf(" · ~%s", units.FormatBytes(estimatedSize))
		}
		fpsTag := ""
		if best.FPS != nil && *best.FPS >= 50 {
			fpsTag = fmt.Sprintf("%.0f", math.Round(*best.FPS))
		}
		hdrTag := ""
		if strings.Contains(strings.ToLower(best.DynamicRange), "hdr") {
			hdrTag = " HDR"
		}

		var ytdlpSelector string
		switch codec {
		case "av1":
			ytdlpSelector = fmt.Sprintf("bv*[height=%d][vcodec^=av01]+ba/bv*[height=%d]+ba/b[height=%d]/bv*[height<=%d]+ba/b", height, height, height, height)
		case "vp9":
			ytdlpSelector = fmt.Sprintf("bv*[height=%d][vcodec~='^vp0?9']+ba/bv*[height=%d]+ba/b[height=%d]/bv*[height<=%d]+ba/b", height, height, height, height)
		case "avc":
			ytdlpSelector = fmt.Sprintf("bv*[height=%d][vcodec^=avc1]+ba/bv*[height=%d]+ba/b[height=%d]/bv*[height<=%d]+ba/b", height, height, height, height)
		default:
			ytdlpSelector = fmt.Sprintf("bv*[height=%d]+ba/b[height=%d]/bv*[height<=%d]+ba/b", height, height, height)
		}

		portions = append(portions, Portion{
			Kind:  PortionKindVideo,
			Label: fmt.Sprintf("%dp%s%s · %s%s", height, fpsTag, hdrTag, container, sizeTag),
			YtdlpArgs: []string{
				"-f",
				ytdlpSelector,
				"--merge-output-format",
				mergeFormat(container),
			},
		})
	}

	if hasVideo && len(portions) == 0 {
		portions = append(portions, Portion{
			Kind:      PortionKindVideo,
			Label:     fmt.Sprintf("best available · %s", container),
			YtdlpArgs: []string{"-f", "bv*+ba/b", "--merge-output-format", mergeFormat(container)},
		})
	}

	addedAudioFormats := make(map[string]bool)
	nativeAudioMap := make(map[string]RawStream)

	for _, s := range audioStreams {
		codec := strings.ToLower(s.Acodec)
		ext := strings.ToLower(s.Ext)
		key := ""
		if strings.Contains(codec, "flac") || ext == "flac" {
			key = "flac"
		} else if strings.Contains(codec, "opus") || ext == "webm" {
			key = "opus"
		} else if strings.Contains(codec, "mp4a") || strings.Contains(codec, "aac") || ext == "m4a" {
			key = "m4a"
		} else if strings.Contains(codec, "mp3") || ext == "mp3" {
			key = "mp3"
		} else if strings.Contains(codec, "vorbis") || ext == "ogg" {
			key = "vorbis"
		} else if ext == "wav" {
			key = "wav"
		}

		if key != "" {
			nativeAudioMap[key] = s // the last one is the best
		}
	}

	// Each key is also a yt-dlp --audio-format value.
	for _, key := range []string{"opus", "flac", "m4a", "mp3", "vorbis", "wav"} {
		stream, ok := nativeAudioMap[key]
		if !ok {
			continue
		}
		var bytes *float64
		if stream.Filesize != nil {
			bytes = stream.Filesize
		} else if stream.FilesizeApprox != nil {
			bytes = stream.FilesizeApprox
		} else if (stream.ABR != nil || stream.TBR != nil) && meta.Duration != nil {
			rate := float64(128)
			if stream.ABR != nil {
				rate = *stream.ABR
			} else if stream.TBR != nil {
				rate = *stream.TBR
			}
			bytes = estimateBytes(rate, meta.Duration)
		}

		sizeTag := ""
		if bytes != nil {
			sizeTag = fmt.Sprintf(" · ~%s", units.FormatBytes(*bytes))
		}
		abrTag := ""
		if stream.ABR != nil {
			abrTag = fmt.Sprintf(" · ~%.0fkbps", math.Round(*stream.ABR))
		}
		isLossless := key == "flac" || key == "wav"
		tagSuffix := " (original)"
		if isLossless {
			tagSuffix = " (lossless)"
		} else if key == "m4a" {
			tagSuffix = " (aac)"
		}

		ytdlpSelector := fmt.Sprintf("ba[ext=%s]/ba", stream.Ext)
		if key == "opus" {
			ytdlpSelector = "ba[acodec^=opus]/ba"
		} else if key == "m4a" {
			ytdlpSelector = "ba[ext=m4a]/ba"
		} else if stream.FormatID != "" {
			ytdlpSelector = fmt.Sprintf("%s/ba", stream.FormatID)
		}

		audioArgs := []string{"-f", ytdlpSelector, "-x", "--audio-format", key}
		if embedMetadata {
			if key != "wav" {
				audioArgs = append(audioArgs, "--embed-thumbnail")
			}
			audioArgs = append(audioArgs, "--add-metadata")
		}

		portions = append(portions, Portion{
			Kind:      PortionKindAudio,
			Label:     fmt.Sprintf("audio only · %s%s%s%s", key, tagSuffix, abrTag, sizeTag),
			YtdlpArgs: audioArgs,
		})
		addedAudioFormats[key] = true
	}

	if !addedAudioFormats[audioFmt] {
		audioArgs := []string{"-f", "ba/b", "-x", "--audio-format", audioFmt, "--audio-quality", "0"}
		if embedMetadata {
			if audioFmt != "wav" {
				audioArgs = append(audioArgs, "--embed-thumbnail")
			}
			audioArgs = append(audioArgs, "--add-metadata")
		}
		portions = append(portions, Portion{
			Kind:      PortionKindAudio,
			Label:     fmt.Sprintf("audio only · %s (converted)", audioFmt),
			YtdlpArgs: audioArgs,
		})
		addedAudioFormats[audioFmt] = true
	}

	if !addedAudioFormats["mp3"] {
		mp3Args := []string{"-f", "ba/b", "-x", "--audio-format", "mp3", "--audio-quality", "0"}
		if embedMetadata {
			mp3Args = append(mp3Args, "--embed-thumbnail", "--add-metadata")
		}
		portions = append(portions, Portion{
			Kind:      PortionKindAudio,
			Label:     "audio only · mp3 (converted)",
			YtdlpArgs: mp3Args,
		})
		addedAudioFormats["mp3"] = true
	}

	if len(portions) == 0 {
		portions = append(portions, Portion{
			Kind:      PortionKindVideo,
			Label:     fmt.Sprintf("best available · %s", container),
			YtdlpArgs: []string{"-f", "bv*+ba/b", "--merge-output-format", mergeFormat(container)},
		})
	}

	return portions
}

var albumPrefixRegex = regexp.MustCompile(`(?i)^(?:album|ep|single)\s*[-:–—]\s*`)

func CleanAlbumTitle(title string) string {
	if strings.TrimSpace(title) == "" {
		return "Playlist"
	}
	cleaned := albumPrefixRegex.ReplaceAllString(strings.TrimSpace(title), "")
	if strings.TrimSpace(cleaned) == "" {
		return title
	}
	return strings.TrimSpace(cleaned)
}

type PlaylistMeta struct {
	Title      string `json:"title"`
	Uploader   string `json:"uploader,omitempty"`
	TrackCount int    `json:"trackCount"`
	WebpageURL string `json:"webpage_url"`
}

func ProbePlaylist(ctx context.Context, ytdlpBin, rawURL, cookiesBrowser string) (*PlaylistMeta, error) {
	args := append(cookieArgs(cookiesBrowser), "--flat-playlist", "-J", "--no-warnings", "--", rawURL)
	cmd := exec.CommandContext(ctx, ytdlpBin, args...)
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}

	var data struct {
		Type          string `json:"_type"`
		Title         string `json:"title"`
		Uploader      string `json:"uploader"`
		PlaylistCount *int   `json:"playlist_count"`
		Entries       []any  `json:"entries"`
		WebpageURL    string `json:"webpage_url"`
	}

	if err := json.Unmarshal(out, &data); err != nil {
		return nil, err
	}

	if data.Type == "playlist" || len(data.Entries) > 0 {
		count := len(data.Entries)
		if data.PlaylistCount != nil {
			count = *data.PlaylistCount
		}
		webURL := data.WebpageURL
		if webURL == "" {
			webURL = rawURL
		}
		return &PlaylistMeta{
			Title:      CleanAlbumTitle(data.Title),
			Uploader:   data.Uploader,
			TrackCount: count,
			WebpageURL: webURL,
		}, nil
	}

	return nil, fmt.Errorf("not a playlist")
}

func ExtractPlaylistPortions(opts *ExtractPortionsOptions) []Portion {
	container, audioFmt, codec, embedMetadata := extractPortionOptions(opts)

	audioArgs := []string{"-f", "ba/b", "-x", "--audio-format", audioFmt, "--audio-quality", "0"}
	if embedMetadata {
		audioArgs = append(audioArgs, "--embed-thumbnail", "--add-metadata")
	}

	portions := []Portion{
		{
			Kind:      PortionKindAudio,
			Label:     fmt.Sprintf("all tracks · %s (audio only)", audioFmt),
			YtdlpArgs: audioArgs,
		},
	}

	if audioFmt != "opus" {
		opusArgs := []string{"-f", "ba[acodec^=opus]/ba", "-x", "--audio-format", "opus"}
		if embedMetadata {
			opusArgs = append(opusArgs, "--embed-thumbnail", "--add-metadata")
		}
		portions = append(portions, Portion{
			Kind:      PortionKindAudio,
			Label:     "all tracks · opus (original audio)",
			YtdlpArgs: opusArgs,
		})
	}

	if audioFmt != "mp3" {
		mp3Args := []string{"-f", "ba/b", "-x", "--audio-format", "mp3", "--audio-quality", "0"}
		if embedMetadata {
			mp3Args = append(mp3Args, "--embed-thumbnail", "--add-metadata")
		}
		portions = append(portions, Portion{
			Kind:      PortionKindAudio,
			Label:     "all tracks · mp3 (audio only)",
			YtdlpArgs: mp3Args,
		})
	}

	var videoSelector string
	switch codec {
	case "av1":
		videoSelector = "bv*[vcodec^=av01]+ba/bv*+ba/b"
	case "vp9":
		videoSelector = "bv*[vcodec~='^vp0?9']+ba/bv*+ba/b"
	case "avc":
		videoSelector = "bv*[vcodec^=avc1]+ba/bv*+ba/b"
	default:
		videoSelector = "bv*+ba/b"
	}

	portions = append(portions, Portion{
		Kind:      PortionKindVideo,
		Label:     fmt.Sprintf("all videos · %s (best quality)", container),
		YtdlpArgs: []string{"-f", videoSelector, "--merge-output-format", mergeFormat(container)},
	})

	return portions
}
