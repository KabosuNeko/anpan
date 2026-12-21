package engine

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// WatcherConfig specifies configuration for the directory watcher.
type WatcherConfig struct {
	WatchDir       string
	OutDir         string
	CheckInterval  time.Duration
	Aria2cLimit    string
	Connections    int
	OnDownloadDone func(file string, target string)
	OnError        func(file string, err error)
}

// StartWatcher periodically scans the watch directory for .torrent, .magnet, or link files and triggers downloads.
func StartWatcher(ctx context.Context, cfg WatcherConfig) error {
	if cfg.WatchDir == "" {
		return fmt.Errorf("watch directory must not be empty")
	}
	if cfg.CheckInterval <= 0 {
		cfg.CheckInterval = 3 * time.Second
	}

	if err := os.MkdirAll(cfg.WatchDir, 0755); err != nil {
		return fmt.Errorf("create watch directory: %w", err)
	}

	processedDir := filepath.Join(cfg.WatchDir, ".processed")
	if err := os.MkdirAll(processedDir, 0755); err != nil {
		return fmt.Errorf("create processed directory: %w", err)
	}
	failedDir := filepath.Join(cfg.WatchDir, ".failed")
	if err := os.MkdirAll(failedDir, 0755); err != nil {
		return fmt.Errorf("create failed directory: %w", err)
	}

	ticker := time.NewTicker(cfg.CheckInterval)
	defer ticker.Stop()

	var wg sync.WaitGroup
	var inFlight sync.Map
	seen := map[string]watchedFile{}
	scan := func() {
		scanWatchDir(ctx, cfg, processedDir, failedDir, &inFlight, &wg, seen)
	}

	scan()

	for {
		select {
		case <-ctx.Done():
			wg.Wait()
			return ctx.Err()
		case <-ticker.C:
			scan()
		}
	}
}

// watchedFile is a file as the last scan saw it. A file is picked up once it
// is unchanged between two scans, so one still being copied is not, and it is
// not picked up again until it changes.
type watchedFile struct {
	size    int64
	modTime time.Time
	started bool
}

func scanWatchDir(ctx context.Context, cfg WatcherConfig, processedDir, failedDir string, inFlight *sync.Map, wg *sync.WaitGroup, seen map[string]watchedFile) error {
	entries, err := os.ReadDir(cfg.WatchDir)
	if err != nil {
		return err
	}

	present := make(map[string]bool, len(entries))
	defer func() {
		maps.DeleteFunc(seen, func(name string, _ watchedFile) bool { return !present[name] })
	}()

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") || !IsWatchCandidate(name) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		present[name] = true
		last, known := seen[name]
		if !known || last.size != info.Size() || !last.modTime.Equal(info.ModTime()) {
			seen[name] = watchedFile{size: info.Size(), modTime: info.ModTime()}
			continue
		}
		if last.started {
			continue
		}
		if _, loaded := inFlight.LoadOrStore(name, true); loaded {
			continue
		}
		last.started = true
		seen[name] = last

		filePath := filepath.Join(cfg.WatchDir, name)
		wg.Add(1)
		go func(name, filePath string) {
			defer wg.Done()
			defer inFlight.Delete(name)
			processWatchFile(ctx, cfg, processedDir, failedDir, name, filePath)
		}(name, filePath)
	}
	return nil
}

func processWatchFile(ctx context.Context, cfg WatcherConfig, processedDir, failedDir, name, filePath string) {
	reportError := func(err error) {
		if cfg.OnError != nil {
			cfg.OnError(name, fmt.Errorf("%w (moved to %s)", err, failedDir))
		}
	}
	quarantine := func() {
		dest := filepath.Join(failedDir, fmt.Sprintf("%d_%s", time.Now().UnixNano(), name))
		_ = os.Rename(filePath, dest)
	}

	targets, err := extractTargetsFromWatchFile(filePath)
	if err == nil && len(targets) == 0 {
		if strings.HasSuffix(strings.ToLower(name), ".txt") {
			return // some other text file, not ours to move
		}
		err = fmt.Errorf("no valid URL or magnet found in file")
	}
	if err != nil {
		reportError(fmt.Errorf("extract target: %w", err))
		quarantine()
		return
	}

	dest := cfg.OutDir
	if dest == "" {
		dest = cfg.WatchDir
	}

	ariaBin, err := FindAria2c()
	if err != nil {
		reportError(fmt.Errorf("aria2c missing: %w", err))
		quarantine()
		return
	}

	var done []string
	for _, target := range targets {
		err := downloadWatchTarget(ctx, cfg, ariaBin, dest, target)
		if err == nil {
			done = append(done, target)
			continue
		}
		if ctx.Err() != nil {
			dropWatchLinks(filePath, done) // the next run continues with the rest
			return
		}
		if len(targets) > 1 {
			err = fmt.Errorf("%s: %w", target, err)
		}
		reportError(err)
	}
	if len(done) < len(targets) {
		dropWatchLinks(filePath, done)
		quarantine()
		return
	}

	destProcessed := filepath.Join(processedDir, fmt.Sprintf("%d_%s", time.Now().UnixNano(), name))
	_ = os.Rename(filePath, destProcessed)

	if cfg.OnDownloadDone != nil {
		cfg.OnDownloadDone(name, strings.Join(targets, "\n"))
	}
}

func downloadWatchTarget(ctx context.Context, cfg WatcherConfig, ariaBin, dest, target string) error {
	lower := strings.ToLower(target)
	if strings.HasPrefix(lower, "magnet:") || strings.HasSuffix(lower, ".torrent") {
		_, err := BakeTorrentDownload(ctx, TorrentDownloadOptions{
			Aria2cBin:  ariaBin,
			Target:     target,
			OutputDir:  dest,
			SpeedLimit: cfg.Aria2cLimit,
		}, BakeHandlers{})
		return err
	}
	conns := cfg.Connections
	if conns <= 0 {
		conns = 8
	}
	_, err := BakeDirectDownload(ctx, DirectDownloadOptions{
		Aria2cBin:   ariaBin,
		URL:         target,
		OutputDir:   dest,
		Connections: conns,
		SpeedLimit:  cfg.Aria2cLimit,
	}, BakeHandlers{})
	return err
}

// dropWatchLinks removes the finished links from a link file, so handling the
// file again does not download them twice.
func dropWatchLinks(filePath string, done []string) {
	content, err := os.ReadFile(filePath)
	if err != nil || len(done) == 0 {
		return
	}
	lines := strings.Split(strings.TrimPrefix(string(content), "\ufeff"), "\n")
	lines = slices.DeleteFunc(lines, func(l string) bool { return slices.Contains(done, strings.TrimSpace(l)) })

	// Through a temp file: on a full disk the original must survive.
	tmp := filepath.Join(filepath.Dir(filePath), "."+filepath.Base(filePath)+".tmp")
	if os.WriteFile(tmp, []byte(strings.Join(lines, "\n")), 0o644) != nil || os.Rename(tmp, filePath) != nil {
		_ = os.Remove(tmp)
	}
}

// IsWatchCandidate checks if a file extension is supported for auto-downloading.
func IsWatchCandidate(filename string) bool {
	lower := strings.ToLower(filename)
	return strings.HasSuffix(lower, ".torrent") ||
		strings.HasSuffix(lower, ".magnet") ||
		strings.HasSuffix(lower, ".txt") ||
		strings.HasSuffix(lower, ".link")
}

// extractTargetsFromWatchFile returns every link in a dropped file, one per
// line. Other lines are skipped, so none can reach aria2c as an option.
func extractTargetsFromWatchFile(path string) ([]string, error) {
	if strings.HasSuffix(strings.ToLower(path), ".torrent") {
		return []string{path}, nil
	}

	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var targets []string
	for _, line := range strings.Split(strings.TrimPrefix(string(content), "\ufeff"), "\n") {
		line = strings.TrimSpace(line)
		lower := strings.ToLower(line)
		for _, scheme := range []string{"magnet:?", "http://", "https://", "ftp://"} {
			if strings.HasPrefix(lower, scheme) {
				targets = append(targets, line)
				break
			}
		}
	}
	return targets, nil
}
