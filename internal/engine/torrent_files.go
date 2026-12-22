package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// TorrentFile is one file of a torrent; Index is what aria2c calls it, starting at 1.
type TorrentFile struct {
	Index int
	Path  string
	Size  float64
}

var (
	torrentFileRegex = regexp.MustCompile(`^\s*(\d+)\|(?:\./)?(.+)$`)
	torrentSizeRegex = regexp.MustCompile(`^\s+\|.*\(([\d,]+)\)$`)
)

// ListTorrentFiles returns the files of a magnet, a .torrent link or a local .torrent.
// For the first two it fetches only the description of the torrent, not its content.
func ListTorrentFiles(ctx context.Context, aria2cBin, target string) ([]TorrentFile, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()

	path := target
	magnet := strings.HasPrefix(strings.ToLower(target), "magnet:?")
	if magnet || strings.Contains(target, "://") {
		dir, err := os.MkdirTemp("", "anpan-torrent-*")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(dir)
		args := []string{"-d", dir, "--follow-torrent=false", "-o", "t.torrent", "--", target}
		if magnet {
			args = []string{
				"-d", dir, "--bt-metadata-only=true", "--bt-save-metadata=true",
				fmt.Sprintf("--bt-stop-timeout=%d", btStopTimeout),
				"--dht-entry-point=dht.transmissionbt.com:6881",
				"--", EnrichMagnetWithTrackers(target),
			}
		}
		if _, err := runAria2Process(ctx, aria2cBin, args, dir, "", 1, BakeHandlers{}); err != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return nil, errors.New("no peer sent the file list in time")
			}
			return nil, err
		}
		found, _ := filepath.Glob(filepath.Join(dir, "*.torrent"))
		if len(found) == 0 {
			return nil, errors.New("aria2c did not save the torrent")
		}
		path = found[0]
	}

	out, err := exec.CommandContext(ctx, aria2cBin, "--show-files", "--", path).Output()
	if err != nil {
		return nil, fmt.Errorf("could not read the torrent: %w", err)
	}
	files := parseTorrentFiles(string(out))
	if len(files) == 0 {
		return nil, errors.New("no files found in this torrent")
	}
	return files, nil
}

func parseTorrentFiles(out string) []TorrentFile {
	_, table, _ := strings.Cut(out, "\nidx|")
	var files []TorrentFile
	for _, line := range strings.Split(table, "\n") {
		if m := torrentFileRegex.FindStringSubmatch(line); m != nil {
			index, _ := strconv.Atoi(m[1])
			files = append(files, TorrentFile{Index: index, Path: m[2]})
		} else if m := torrentSizeRegex.FindStringSubmatch(line); m != nil && len(files) > 0 {
			files[len(files)-1].Size, _ = strconv.ParseFloat(strings.ReplaceAll(m[1], ",", ""), 64)
		}
	}
	return files
}
