package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestIsWatchCandidate(t *testing.T) {
	cases := []struct {
		filename string
		expected bool
	}{
		{"movie.torrent", true},
		{"release.magnet", true},
		{"links.txt", true},
		{"url.link", true},
		{"ignore.mp4", false},
		{"readme.md", false},
	}

	for _, tc := range cases {
		if got := IsWatchCandidate(tc.filename); got != tc.expected {
			t.Errorf("IsWatchCandidate(%q) = %v, expected %v", tc.filename, got, tc.expected)
		}
	}
}

func TestExtractTargetsFromWatchFile(t *testing.T) {
	dir := t.TempDir()

	torrent := filepath.Join(dir, "sample.torrent")
	if got, err := extractTargetsFromWatchFile(torrent); err != nil || !slices.Equal(got, []string{torrent}) {
		t.Errorf("torrent file: got %v, %v", got, err)
	}

	list := filepath.Join(dir, "queue.txt")
	body := "\ufeffhttps://a.com/1\r\n# comment\n\nmagnet:?xt=urn:btih:12345\n--conf-path=/tmp/x\nbuy milk\nhttps://b.com/2"
	if err := os.WriteFile(list, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	want := []string{"https://a.com/1", "magnet:?xt=urn:btih:12345", "https://b.com/2"}
	if got, err := extractTargetsFromWatchFile(list); err != nil || !slices.Equal(got, want) {
		t.Errorf("link file: got %v, %v; want %v", got, err, want)
	}
}

func TestWatcherLeavesOtherTextFilesAlone(t *testing.T) {
	dir := t.TempDir()
	note := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(note, []byte("buy milk\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := WatcherConfig{WatchDir: dir, OnError: func(_ string, err error) { t.Errorf("unexpected error: %v", err) }}
	processWatchFile(context.Background(), cfg, dir, dir, "notes.txt", note)
	if _, err := os.Stat(note); err != nil {
		t.Errorf("the note was moved: %v", err)
	}
}

func TestScanWaitsUntilFileStopsChanging(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.link")
	errs := make(chan error, 9)
	cfg := WatcherConfig{WatchDir: dir, OnError: func(_ string, err error) { errs <- err }}
	var inFlight sync.Map
	var wg sync.WaitGroup
	seen := map[string]watchedFile{}
	missing := filepath.Join(dir, "no-such-dir") // so the bad file cannot be moved away
	scan := func() int {
		if err := scanWatchDir(context.Background(), cfg, missing, missing, &inFlight, &wg, make(chan struct{}, 1), seen); err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		return len(errs)
	}
	for i, step := range []struct {
		body string
		want int
	}{{"x", 0}, {"xy", 0}, {"", 1}, {"", 1}, {"xyz", 1}, {"", 2}} {
		if step.body != "" {
			if err := os.WriteFile(file, []byte(step.body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if got := scan(); got != step.want {
			t.Errorf("scan %d: file handled %d times, want %d", i+1, got, step.want)
		}
	}
}

func TestWatcherDownloadsEveryLink(t *testing.T) {
	var got []string
	download := func(_ context.Context, target, _ string) error {
		if strings.HasSuffix(target, "/missing") {
			return errors.New("404")
		}
		got = append(got, target)
		return nil
	}
	dir := t.TempDir()
	list := filepath.Join(dir, "links.txt")
	if err := os.WriteFile(list, []byte("# mine\n"+"https://x"+"/a\n"+"https://x"+"/missing\n"+"https://x"+"/b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	failedDir := t.TempDir()
	processWatchFile(context.Background(), WatcherConfig{WatchDir: dir, Download: download}, dir, failedDir, "links.txt", list)

	if !slices.Equal(got, []string{"https://x/a", "https://x/b"}) {
		t.Errorf("downloaded %v, want a and b", got)
	}
	left, _ := filepath.Glob(filepath.Join(failedDir, "*_links.txt"))
	if len(left) != 1 {
		t.Fatalf("want one failed file, got %v", left)
	}
	if body, _ := os.ReadFile(left[0]); string(body) != "# mine\n"+"https://x"+"/missing\n" {
		t.Errorf("failed file = %q, want only the finished links removed", body)
	}
}

func TestProcessWatchFileQuarantinesBadFile(t *testing.T) {
	dir := t.TempDir()
	processedDir := filepath.Join(dir, ".processed")
	failedDir := filepath.Join(dir, ".failed")
	if err := os.MkdirAll(processedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(failedDir, 0o755); err != nil {
		t.Fatal(err)
	}

	badFile := filepath.Join(dir, "broken.link")
	if err := os.WriteFile(badFile, []byte("# only comments\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var reported error
	cfg := WatcherConfig{WatchDir: dir, OnError: func(_ string, err error) { reported = err }}
	processWatchFile(context.Background(), cfg, processedDir, failedDir, "broken.link", badFile)

	if reported == nil {
		t.Fatal("expected an error callback for a file with no target")
	}
	entries, err := os.ReadDir(failedDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected one quarantined file, got %d (err %v)", len(entries), err)
	}
}

// watchFiles runs the watcher on n dropped files and returns the most jobs seen at once and how many finished.
func watchFiles(tb testing.TB, n int32) (int32, int32) {
	dir := tb.TempDir()
	for i := range n {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d.link", i)), []byte("https://x/a"), 0o644); err != nil {
			tb.Fatal(err)
		}
	}
	var running, peak, done atomic.Int32
	ctx, cancel := context.WithTimeout(tb.Context(), 20*time.Second)
	defer cancel()
	_ = StartWatcher(ctx, WatcherConfig{
		WatchDir:      dir,
		CheckInterval: 10 * time.Millisecond,
		Download: func(context.Context, string, string) error {
			r := running.Add(1)
			defer running.Add(-1)
			for p := peak.Load(); r > p && !peak.CompareAndSwap(p, r); p = peak.Load() {
			}
			time.Sleep(20 * time.Millisecond)
			return nil
		},
		OnDownloadDone: func(string, string) {
			if done.Add(1) == n {
				cancel()
			}
		},
	})
	return peak.Load(), done.Load()
}

func TestWatcherLimitsParallelJobs(t *testing.T) {
	if peak, done := watchFiles(t, 12); peak != maxWatchJobs || done != 12 {
		t.Errorf("%d jobs at once and %d finished, want %d and 12", peak, done, maxWatchJobs)
	}
}

// BenchmarkWatcherManyFiles reports how many of 30 dropped files are handled at once.
func BenchmarkWatcherManyFiles(b *testing.B) {
	var peak int32
	for b.Loop() {
		p, _ := watchFiles(b, 30)
		peak = max(peak, p)
	}
	b.ReportMetric(float64(peak), "peak-jobs")
}

func TestWatcherDownloadsLinksAddedMeanwhile(t *testing.T) {
	dir := t.TempDir()
	list := filepath.Join(dir, "links.txt")
	write := func(body string) {
		if err := os.WriteFile(list, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("https://x/a\n")
	var got []string
	download := func(_ context.Context, target, _ string) error {
		if len(got) == 0 {
			write("https://x/a\nhttps://x/b\n")
		}
		got = append(got, target)
		return nil
	}
	processWatchFile(context.Background(), WatcherConfig{WatchDir: dir, Download: download}, dir, dir, "links.txt", list)
	if !slices.Equal(got, []string{"https://x/a", "https://x/b"}) {
		t.Errorf("downloaded %v, want also the link added during the first download", got)
	}
}
