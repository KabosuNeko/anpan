//go:build !windows

package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBakeVideoCancelInterruptsYtDlp(t *testing.T) {
	dir := t.TempDir()
	mark := filepath.Join(dir, "interrupted")
	fake := filepath.Join(dir, "yt-dlp")
	script := "#!/bin/sh\ntrap 'echo int > \"$ANPAN_TEST_MARK\"; exit 1' INT\necho 'ANPAN|1|2|2|1|1'\nwhile :; do sleep 0.1; done\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANPAN_TEST_MARK", mark)

	// The progress line comes once the trap is set, so the cancel cannot beat it.
	ctx, cancel := context.WithCancel(context.Background())
	_, err := BakeVideo(ctx, BakeVideoOptions{YtdlpBin: fake, URL: "https://example.com/v", OutputDir: dir}, cancelOnProgress(cancel))
	if err == nil {
		t.Fatal("expected cancellation error")
	}
	if _, statErr := os.Stat(mark); statErr != nil {
		t.Errorf("yt-dlp should receive SIGINT on cancel so it can stop its children")
	}
}

func cancelOnProgress(cancel context.CancelFunc) BakeHandlers {
	return BakeHandlers{OnProgress: func(BakeProgress) { cancel() }}
}

func bakeFakePlaylist(t *testing.T, ctx context.Context, dir, script string, handlers BakeHandlers) (string, error) {
	t.Helper()
	fake := filepath.Join(t.TempDir(), "yt-dlp")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\ncd \"$ANPAN_TEST_DIR\"\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANPAN_TEST_DIR", dir)
	return BakeVideo(ctx, BakeVideoOptions{YtdlpBin: fake, URL: "https://example.com/l", OutputDir: dir, IsPlaylist: true}, handlers)
}

func TestBakeVideoCancelKeepsFinishedPlaylistItems(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	_, err := bakeFakePlaylist(t, ctx, dir, `
echo "[download] Downloading item 1 of 2"
echo "[download] Destination: $PWD/1.mp4"
echo done > 1.mp4
echo "$PWD/1.mp4"
echo "[download] Downloading item 2 of 2"
echo "[download] Destination: $PWD/2.mp4"
echo partial > 2.mp4.part
echo control > 2.mp4.part.aria2
echo 'ANPAN|1|2|2|1|1'
exec sleep 5
`, cancelOnProgress(cancel))
	if err == nil {
		t.Fatal("expected cancellation error")
	}
	if _, err := os.Stat(filepath.Join(dir, "1.mp4")); err != nil {
		t.Errorf("finished item must survive a cancel: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "2.mp4*")); len(left) > 0 {
		t.Errorf("unfinished item should be cleaned up, left %v", left)
	}
}

func TestBakeVideoPlaylistPartialFailure(t *testing.T) {
	dir := t.TempDir()
	path, err := bakeFakePlaylist(t, context.Background(), dir, `
echo "$PWD/1.mp4"
echo "ERROR: [youtube] abc: Private video" >&2
exit 1
`, BakeHandlers{})
	var partial *PartialPlaylistError
	if !errors.As(err, &partial) || partial.Failed != 1 || !strings.Contains(err.Error(), "Private video") || path != dir {
		t.Errorf("path = %q, err = %v; want %q and 1 failed item", path, err, dir)
	}

	_, err = bakeFakePlaylist(t, context.Background(), dir, "echo 'ERROR: [youtube] abc: Private video' >&2\nexit 1\n", BakeHandlers{})
	if err == nil || errors.As(err, &partial) {
		t.Errorf("a playlist with nothing saved must fail, got %v", err)
	}
}

func TestBakeVideoLimitsNameLength(t *testing.T) {
	dir := t.TempDir()
	for _, playlist := range []bool{false, true} {
		fake := filepath.Join(t.TempDir(), "yt-dlp")
		if err := os.WriteFile(fake, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+dir+"/args'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := BakeVideo(t.Context(), BakeVideoOptions{YtdlpBin: fake, URL: "https://x/v", OutputDir: dir, IsPlaylist: playlist}, BakeHandlers{}); err != nil {
			t.Fatal(err)
		}
		args, _ := os.ReadFile(filepath.Join(dir, "args"))
		if !strings.Contains(string(args), "%(title).180B") || strings.Contains(string(args), "%(title)s") {
			t.Errorf("playlist=%t: a long title would exceed the file name limit: %q", playlist, args)
		}
	}
}

func TestProbeCancelInterruptsYtDlp(t *testing.T) {
	probes := map[string]func(context.Context, string) error{
		"video": func(ctx context.Context, bin string) error {
			_, err := ProbeVideo(ctx, bin, "https://x/v", "")
			return err
		},
		"playlist": func(ctx context.Context, bin string) error {
			_, err := ProbePlaylist(ctx, bin, "https://x/l", "")
			return err
		},
		"tiktok": func(ctx context.Context, bin string) error {
			_, err := ProbeTikTokPhotos(ctx, bin, "https://x/t", "")
			return err
		},
	}
	for name, probe := range probes {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			fake, ready, mark := filepath.Join(dir, "yt-dlp"), filepath.Join(dir, "ready"), filepath.Join(dir, "interrupted")
			script := "#!/bin/sh\ntrap 'echo > \"" + mark + "\"; exit 1' INT\necho > \"" + ready + "\"\nwhile :; do sleep 0.1; done\n"
			if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			go func() {
				for ctx.Err() == nil {
					if _, err := os.Stat(ready); err == nil {
						cancel()
					}
					time.Sleep(10 * time.Millisecond)
				}
			}()
			if probe(ctx, fake) == nil {
				t.Fatal("expected an error")
			}
			if _, err := os.Stat(mark); err != nil {
				t.Error("yt-dlp was killed: its own child processes run on")
			}
		})
	}
}
