package engine

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/KabosuNeko/anpan/internal/units"
)

func FindAria2c() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "aria2c", "--version")
	if err := cmd.Run(); err == nil {
		return "aria2c", nil
	}
	return "", fmt.Errorf("aria2c not found; install it with: %s", aria2InstallHint())
}

func aria2InstallHint() string {
	switch runtime.GOOS {
	case "darwin":
		return "brew install aria2"
	case "windows":
		return "winget install aria2.aria2 (then open a new terminal)"
	default:
		return "sudo pacman -S aria2 | sudo apt install aria2 | sudo dnf install aria2"
	}
}

// maxAriaConnections is the highest -x value aria2c accepts.
const maxAriaConnections = 16

func BuildAria2cArgs(aria2cPath string, connections int) []string {
	if aria2cPath == "" {
		return nil
	}
	c := min(max(connections, 1), maxAriaConnections)
	return []string{
		"--downloader", "aria2c",
		// Off a terminal aria2c reports progress once a minute unless asked.
		"--downloader-args", fmt.Sprintf("aria2c:-x %d -s %d -k 1M -j %d --summary-interval=1", c, c, c),
	}
}

type AriaProgress struct {
	DownloadedBytes float64
	TotalBytes      *float64
	Speed           float64
	ETA             *float64
	Connections     int
	Seeders         *int
	Seeding         bool
}

func ParseAriaEta(etaStr string) *float64 {
	d, err := time.ParseDuration(etaStr)
	if err != nil || d <= 0 {
		return nil
	}
	seconds := d.Seconds()
	return &seconds
}

var (
	ariaHeaderRegex = regexp.MustCompile(`^\[#[0-9a-fA-F]+\s+([0-9.]+[A-Za-z]*)/([0-9.]+[A-Za-z]*)(?:\((\d+)%\))?`)
	ariaCNRegex     = regexp.MustCompile(`\bCN:(\d+)`)
	ariaSDRegex     = regexp.MustCompile(`\bSD:(\d+)`)
	ariaDLRegex     = regexp.MustCompile(`\bDL:([0-9.]+[A-Za-z]*)`)
	ariaULRegex     = regexp.MustCompile(`\bUL:([0-9.]+[A-Za-z]*)(?:\(([0-9.]+[A-Za-z]*)\))?`)
	ariaSeedRegex   = regexp.MustCompile(`^\[#[0-9a-fA-F]+\s+SEED\(`)
	ariaETARegex    = regexp.MustCompile(`\bETA:([0-9a-zA-Z]+)`)
)

func ParseAriaProgressLine(line string) *AriaProgress {
	// While seeding aria2c prints "[#gid SEED(ratio) CN:n SD:n UL:speed(total)]"; DownloadedBytes then holds the uploaded total.
	seeding := ariaSeedRegex.MatchString(line)
	headerMatch := ariaHeaderRegex.FindStringSubmatch(line)
	if headerMatch == nil && !seeding {
		return nil
	}

	var downloadedBytes float64
	var totalBytes *float64
	if headerMatch != nil {
		downloadedBytes = float64(units.ParseBytes(headerMatch[1]))
		if totalBytesVal := float64(units.ParseBytes(headerMatch[2])); totalBytesVal > 0 {
			totalBytes = &totalBytesVal
		}
	}

	connections := 1
	if cnMatch := ariaCNRegex.FindStringSubmatch(line); cnMatch != nil {
		if c, err := strconv.Atoi(cnMatch[1]); err == nil {
			connections = c
		}
	}

	var seeders *int
	if sdMatch := ariaSDRegex.FindStringSubmatch(line); sdMatch != nil {
		if s, err := strconv.Atoi(sdMatch[1]); err == nil {
			seeders = &s
		}
	}

	speed := float64(0)
	if dlMatch := ariaDLRegex.FindStringSubmatch(line); dlMatch != nil {
		speed = float64(units.ParseBytes(dlMatch[1]))
	}
	if ulMatch := ariaULRegex.FindStringSubmatch(line); ulMatch != nil {
		ulSpeed := float64(units.ParseBytes(ulMatch[1]))
		if ulSpeed > 0 && speed == 0 {
			speed = ulSpeed
		}
		if seeding {
			downloadedBytes = float64(units.ParseBytes(ulMatch[2]))
		}
	}

	var eta *float64
	if etaMatch := ariaETARegex.FindStringSubmatch(line); etaMatch != nil {
		eta = ParseAriaEta(etaMatch[1])
	} else if speed > 0 && totalBytes != nil && *totalBytes > downloadedBytes {
		calcEta := math.Round((*totalBytes - downloadedBytes) / speed)
		eta = &calcEta
	}

	return &AriaProgress{
		DownloadedBytes: downloadedBytes,
		TotalBytes:      totalBytes,
		Connections:     connections,
		Seeders:         seeders,
		Speed:           speed,
		ETA:             eta,
		Seeding:         seeding,
	}
}

// autoSaveArg bounds what a killed aria2c loses (Windows, a crash); on a cancel it saves by itself.
const autoSaveArg = "--auto-save-interval=5"

type DirectDownloadOptions struct {
	Aria2cBin   string
	URL         string
	OutputDir   string
	Filename    string
	Connections int
	SpeedLimit  string
}

// directArgs builds the shared aria2c argument list for downloading files over HTTP.
// connections is the total, shared by the files that run at the same time.
func directArgs(outputDir string, connections, files int, extra ...string) []string {
	c := connections
	if c < 1 {
		c = 16
	}
	c = min(c, maxAriaConnections)
	parallel := min(max(files, 1), c)
	perFile := strconv.Itoa(c / parallel)
	args := append([]string{"-d", outputDir}, extra...)
	return append(args,
		"-x", perFile,
		"-s", perFile,
		"-k", "1M",
		"-j", strconv.Itoa(parallel),
		"--connect-timeout=6",
		"--timeout=10",
		"--max-tries=5",
		"--retry-wait=1",
		autoSaveArg,
		"--summary-interval=1",
		"--seed-time=0", // the link may turn out to serve a .torrent
	)
}

func BakeDirectDownload(ctx context.Context, opts DirectDownloadOptions, handlers BakeHandlers) (string, error) {
	args := directArgs(opts.OutputDir, opts.Connections, 1)
	if limitSet(opts.SpeedLimit) {
		args = append(args, fmt.Sprintf("--max-overall-download-limit=%s", opts.SpeedLimit))
	}
	if opts.Filename != "" {
		args = append(args, "-o", opts.Filename)
	}
	args = append(args, "--", opts.URL)

	saved, err := runAria2Process(ctx, opts.Aria2cBin, args, opts.OutputDir, opts.Filename, 1, handlers)
	if err == nil && !wantsHTML(opts, saved) && removeWebPage(opts.OutputDir, saved) {
		return "", errors.New("the server sent a web page instead of the file: the link may have expired or need a login")
	}
	return saved, err
}

// wantsHTML reports whether the link names a file that may hold a web page. The name the server gave
// counts only when the link has no extension of its own.
func wantsHTML(opts DirectDownloadOptions, saved string) bool {
	name := opts.Filename
	if u, err := url.Parse(opts.URL); err == nil && name == "" {
		name = path.Base(u.Path)
	}
	if path.Ext(name) == "" {
		name = saved
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".html", ".htm", ".xhtml", ".xht", ".shtml",
		// Sources that may be a full page. Not .php: such links mostly run the script.
		".txt", ".md", ".tmpl", ".tpl", ".ejs", ".erb", ".hbs", ".j2", ".jinja", ".jinja2", ".njk", ".twig", ".mustache", ".liquid", ".vue", ".svelte", ".astro":
		return true
	}
	return false
}

// removeWebPage deletes the file if it is a web page and reports whether it was.
// It looks at the content, as servers get the Content-Type wrong. Only the start
// of a full page counts: other text formats may hold single tags. os.Root keeps
// it inside dir, whatever name the server gave.
func removeWebPage(dir, saved string) bool {
	name, err := filepath.Rel(dir, saved)
	if err != nil {
		return false
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return false
	}
	defer root.Close()
	f, err := root.Open(name)
	if err != nil {
		return false
	}
	head, err := io.ReadAll(io.LimitReader(f, 4096))
	f.Close()
	if err != nil || !htmlStartRegex.Match(head) {
		return false
	}
	_ = root.Remove(name)
	return true
}

// htmlStartRegex allows a byte order mark, an XML declaration and comments before the page.
var htmlStartRegex = regexp.MustCompile(`(?is)^(?:\x{FEFF})?(?:\s|<\?xml[^>]*\?>|<!--(?:[^-]|-[^-]|--[^->])*-->)*(?:<!doctype\s+html|<html|<head|<body)[\s>]`)

type TorrentDownloadOptions struct {
	Aria2cBin  string
	Target     string
	OutputDir  string
	SpeedLimit string
	SeedRatio  string
	// SelectFiles are the indexes of the files to download; empty means all.
	SelectFiles []int
}

// btStopTimeout is how many seconds a torrent may receive no data before aria2c gives up (exit code 7).
const btStopTimeout = 60

func BakeTorrentDownload(ctx context.Context, opts TorrentDownloadOptions, handlers BakeHandlers) (string, error) {
	// aria2c has no built-in DHT bootstrap node. Public trackers go only on magnets: added to a private .torrent they would leak it.
	args := []string{
		"-d", opts.OutputDir,
		"--summary-interval=1",
		autoSaveArg,
		fmt.Sprintf("--bt-stop-timeout=%d", btStopTimeout),
		"--dht-entry-point=dht.transmissionbt.com:6881",
	}
	if opts.SeedRatio == "" || opts.SeedRatio == "off" || opts.SeedRatio == "0.0" {
		args = append(args, "--seed-time=0")
	} else if opts.SeedRatio == "unlimited" {
		args = append(args, "--seed-ratio=0.0")
	} else {
		args = append(args, fmt.Sprintf("--seed-ratio=%s", opts.SeedRatio))
	}
	if limitSet(opts.SpeedLimit) {
		args = append(args, fmt.Sprintf("--max-overall-download-limit=%s", opts.SpeedLimit))
	}
	if len(opts.SelectFiles) > 0 {
		var indexes []string
		for _, i := range opts.SelectFiles {
			indexes = append(indexes, strconv.Itoa(i))
		}
		// Without --bt-remove-unselected-file: that would also delete files of an earlier download.
		args = append(args, "--select-file="+strings.Join(indexes, ","))
	}
	args = append(args, "--", EnrichMagnetWithTrackers(opts.Target))
	return runAria2Process(ctx, opts.Aria2cBin, args, opts.OutputDir, "", 1, handlers)
}

// limitSet reports whether a speed-limit setting actually limits anything.
func limitSet(v string) bool {
	return v != "" && v != "unlimited"
}

// TorrentSeedOptions specifies options for seeding a local torrent/file with aria2c.
type TorrentSeedOptions struct {
	Aria2cBin   string
	TorrentPath string
	OutputDir   string
	UploadLimit string
	// Trackers, when set, restricts announcing to these trackers: no public trackers, DHT, PEX or LPD.
	Trackers []string
}

// BakeTorrentSeed runs aria2c to seed a local torrent, publicly unless custom trackers are given.
func BakeTorrentSeed(ctx context.Context, opts TorrentSeedOptions, handlers BakeHandlers) (string, error) {
	public := len(opts.Trackers) == 0
	trackers := opts.Trackers
	if public {
		trackers = DefaultPublicTrackers
	}
	args := []string{
		"-d", opts.OutputDir,
		"--seed-ratio=0.0",
		"--bt-seed-unverified=true",
		"--summary-interval=1",
		fmt.Sprintf("--enable-dht=%t", public),
		fmt.Sprintf("--enable-peer-exchange=%t", public),
		fmt.Sprintf("--bt-enable-lpd=%t", public),
	}
	if limitSet(opts.UploadLimit) {
		args = append(args, fmt.Sprintf("--max-upload-limit=%s", opts.UploadLimit))
	}
	args = append(args, "--bt-tracker="+strings.Join(trackers, ","))
	args = append(args, "--", opts.TorrentPath)
	return runAria2Process(ctx, opts.Aria2cBin, args, opts.OutputDir, "", 1, handlers)
}

type BatchItem struct {
	URL      string
	Mirrors  []string
	Filename string
	Headers  []string
}

type BatchDownloadOptions struct {
	Aria2cBin   string
	Items       []BatchItem
	OutputDir   string
	Connections int
	SpeedLimit  string
}

func BakeBatchDownload(ctx context.Context, opts BatchDownloadOptions, handlers BakeHandlers) (string, error) {
	tmpFile, err := os.CreateTemp("", "anpan-batch-*.txt")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmpFile.Name())

	var sb strings.Builder
	names := uniqueNames(opts.Items)
	for i, item := range opts.Items {
		// A line break in remote data would inject aria2c input-file options such as dir= or out=.
		fields := append([]string{item.URL, item.Filename}, item.Mirrors...)
		if strings.ContainsAny(strings.Join(append(fields, item.Headers...), ""), "\r\n") {
			return "", fmt.Errorf("refusing batch item with a line break: %q", item.URL)
		}
		// aria2c follows "../" in out=, so a name from a site could leave the download folder.
		if item.Filename != "" && !filepath.IsLocal(item.Filename) {
			return "", fmt.Errorf("refusing batch item with an unsafe file name: %q", item.Filename)
		}
		uris := item.URL
		if len(item.Mirrors) > 0 {
			uris = strings.Join(item.Mirrors, "\t")
		}
		sb.WriteString(fmt.Sprintf("%s\n", uris))
		if names[i] != "" {
			sb.WriteString(fmt.Sprintf("  out=%s\n", names[i]))
		}
		for _, h := range item.Headers {
			sb.WriteString(fmt.Sprintf("  header=%s\n", h))
		}
	}
	if _, err := tmpFile.WriteString(sb.String()); err != nil {
		return "", err
	}
	tmpFile.Close()

	args := directArgs(opts.OutputDir, opts.Connections, len(opts.Items), "-i", tmpFile.Name())
	if limitSet(opts.SpeedLimit) {
		args = append(args, fmt.Sprintf("--max-overall-download-limit=%s", opts.SpeedLimit))
	}

	path, err := runAria2Process(ctx, opts.Aria2cBin, args, opts.OutputDir, "", len(opts.Items), handlers)
	if err == nil && len(opts.Items) > 1 {
		return opts.OutputDir, nil
	}
	return path, err
}

// uniqueNames returns the file name of every item, numbering repeats: aria2c
// downloads in parallel and lets two files of one name overwrite each other.
// Case is ignored, as macOS and Windows do.
func uniqueNames(items []BatchItem) []string {
	taken := make(map[string]bool, len(items))
	for _, item := range items {
		taken[strings.ToLower(item.Filename)] = true
	}
	names := make([]string, len(items))
	used := make(map[string]bool, len(items))
	for i, item := range items {
		name := item.Filename
		ext := filepath.Ext(name)
		for n := 2; name != "" && used[strings.ToLower(name)]; n++ {
			next := fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(item.Filename, ext), n, ext)
			if !taken[strings.ToLower(next)] {
				name = next
			}
		}
		used[strings.ToLower(name)] = true
		names[i] = name
	}
	return names
}

// batchProgress merges the progress of the files of a batch into one value.
// aria2c reports in rounds: a summary header, one line per running file, a blank line.
type batchProgress struct {
	total, done int
	active      []*AriaProgress
	fraction    float64
}

// line takes one output line and returns the new overall progress, or nil when it did not change.
func (b *batchProgress) line(line string) *BakeProgress {
	switch {
	case strings.HasPrefix(line, "*** Download Progress Summary"):
		b.active = nil
		return nil
	case ariaNoticeFileRegex.MatchString(line):
		b.done++
		b.active = nil
	case line == "":
		if len(b.active) == 0 {
			return nil
		}
	default:
		if p := ParseAriaProgressLine(line); p != nil {
			b.active = append(b.active, p)
		}
		return nil
	}

	sum := float64(b.done)
	p := &BakeProgress{FilesDone: b.done, FilesTotal: b.total}
	for _, a := range b.active {
		if a.TotalBytes != nil {
			sum += min(a.DownloadedBytes / *a.TotalBytes, 1)
		}
		p.Speed += a.Speed
		p.Connections += a.Connections
	}
	b.active = nil
	// A finished file leaves the round, so without this the bar would step back.
	b.fraction = max(b.fraction, min(sum/float64(b.total), 1))
	p.Fraction = b.fraction
	return p
}

var (
	// aria2c prints the cause of an error as the last of several "[file:line] errorCode=n text" lines.
	ariaErrorLineRegex    = regexp.MustCompile(`\berrorCode=\d+ (.+)$`)
	ariaNoticeFileRegex   = regexp.MustCompile(`\[NOTICE\] Download complete:\s*(.+)$`)
	ariaTableSuccessRegex = regexp.MustCompile(`^[0-9a-fA-F]+\|OK\s*\|\s*[^|]+\|(.+)$`)
)

func runAria2Process(
	ctx context.Context,
	aria2cBin string,
	args []string,
	outputDir string,
	fallbackFilename string,
	files int,
	handlers BakeHandlers,
) (string, error) {
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return "", err
	}

	// The finished-file notices are matched as text, so no color codes in them.
	cmd := exec.CommandContext(ctx, aria2cBin, append([]string{"--enable-color=false"}, args...)...)
	interruptOnCancel(cmd) // killed, aria2c would not save how far it got
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		return "", err
	}

	var resolvedFile string
	if fallbackFilename != "" {
		resolvedFile = filepath.Join(outputDir, fallbackFilename)
	}
	var lastAriaError string

	batch := batchProgress{total: files}
	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if files > 1 {
			if p := batch.line(line); p != nil && handlers.OnProgress != nil {
				handlers.OnProgress(*p)
			}
		}
		if line == "" {
			continue
		}

		if errMatch := ariaErrorLineRegex.FindStringSubmatch(line); errMatch != nil {
			lastAriaError = errMatch[1]
		}

		if aria := ParseAriaProgressLine(line); aria != nil && files <= 1 {
			etaVal := float64(0)
			if aria.ETA != nil {
				etaVal = *aria.ETA
			}
			onProgress := handlers.OnProgress
			if aria.Seeding {
				onProgress = handlers.OnSeedProgress
			}
			if onProgress != nil {
				onProgress(BakeProgress{
					DownloadedBytes: aria.DownloadedBytes,
					TotalBytes:      aria.TotalBytes,
					Speed:           aria.Speed,
					ETA:             etaVal,
					TotalParts:      1,
					Connections:     aria.Connections,
					Seeders:         aria.Seeders,
				})
			}
		}

		if m := ariaNoticeFileRegex.FindStringSubmatch(line); m != nil {
			resolvedFile = strings.TrimSpace(m[1])
		}
		if m := ariaTableSuccessRegex.FindStringSubmatch(line); m != nil {
			resolvedFile = strings.TrimSpace(m[1])
		}
	}

	err = cmd.Wait()
	for _, line := range strings.Split(stderrBuf.String(), "\n") {
		if m := ariaErrorLineRegex.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			lastAriaError = m[1]
		}
	}
	if ctx.Err() != nil {
		return "", fmt.Errorf("download cancelled")
	}

	if err == nil {
		if resolvedFile != "" {
			return resolvedFile, nil
		}
		return outputDir, nil
	}

	exitCode := 1
	if exitErr, ok := err.(*exec.ExitError); ok {
		exitCode = exitErr.ExitCode()
	}
	reason := formatAriaError(exitCode, lastAriaError)
	if files > 1 && batch.done > 0 && batch.done < files {
		return outputDir, &PartialPlaylistError{Failed: files - batch.done, Reason: reason}
	}
	return "", fmt.Errorf("%s", reason)
}

func formatAriaError(code int, rawErr string) string {
	switch code {
	case 2:
		return "Connection timed out."
	case 3:
		return "File not found on remote server (HTTP 404)."
	case 7:
		return fmt.Sprintf("Download stalled: no data for %ds (no seeders/peers reachable). Try another torrent or source.", btStopTimeout)
	case 9:
		return "Not enough disk space available."
	case 19:
		return "DNS error: failed to resolve server hostname."
	case 29:
		return "The server is overloaded or down for maintenance (HTTP 503). Try again later."
	case 24:
		return "HTTP authorization failed (HTTP 403 Forbidden)."
	}
	if strings.TrimSpace(rawErr) != "" {
		return strings.TrimSpace(rawErr)
	}
	return fmt.Sprintf("aria2c exited with code %d.", code)
}
