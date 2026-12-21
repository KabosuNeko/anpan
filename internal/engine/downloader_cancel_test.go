//go:build !windows

package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBakeVideoCancelInterruptsYtDlp(t *testing.T) {
	dir := t.TempDir()
	mark := filepath.Join(dir, "interrupted")
	fake := filepath.Join(dir, "yt-dlp")
	script := "#!/bin/sh\ntrap 'echo int > \"$ANPAN_TEST_MARK\"; exit 1' INT\nwhile :; do sleep 0.1; done\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANPAN_TEST_MARK", mark)

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel)
	_, err := BakeVideo(ctx, BakeVideoOptions{YtdlpBin: fake, URL: "https://example.com/v", OutputDir: dir}, BakeHandlers{})
	if err == nil {
		t.Fatal("expected cancellation error")
	}
	if _, statErr := os.Stat(mark); statErr != nil {
		t.Errorf("yt-dlp should receive SIGINT on cancel so it can stop its children")
	}
}

func bakeFakePlaylist(t *testing.T, ctx context.Context, dir, script string) (string, error) {
	t.Helper()
	fake := filepath.Join(t.TempDir(), "yt-dlp")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\ncd \"$ANPAN_TEST_DIR\"\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANPAN_TEST_DIR", dir)
	return BakeVideo(ctx, BakeVideoOptions{YtdlpBin: fake, URL: "https://example.com/l", OutputDir: dir, IsPlaylist: true}, BakeHandlers{})
}

func TestBakeVideoCancelKeepsFinishedPlaylistItems(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(500*time.Millisecond, cancel)
	_, err := bakeFakePlaylist(t, ctx, dir, `
echo "[download] Downloading item 1 of 2"
echo "[download] Destination: $PWD/1.mp4"
echo done > 1.mp4
echo "$PWD/1.mp4"
echo "[download] Downloading item 2 of 2"
echo "[download] Destination: $PWD/2.mp4"
echo partial > 2.mp4.part
exec sleep 5
`)
	if err == nil {
		t.Fatal("expected cancellation error")
	}
	if _, err := os.Stat(filepath.Join(dir, "1.mp4")); err != nil {
		t.Errorf("finished item must survive a cancel: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "2.mp4.part")); !os.IsNotExist(err) {
		t.Errorf("unfinished item should be cleaned up, stat err = %v", err)
	}
}

func TestBakeVideoPlaylistPartialFailure(t *testing.T) {
	dir := t.TempDir()
	path, err := bakeFakePlaylist(t, context.Background(), dir, `
echo "$PWD/1.mp4"
echo "ERROR: [youtube] abc: Private video" >&2
exit 1
`)
	var partial *PartialPlaylistError
	if !errors.As(err, &partial) || partial.Failed != 1 || path != dir {
		t.Errorf("path = %q, err = %v; want %q and 1 failed item", path, err, dir)
	}

	_, err = bakeFakePlaylist(t, context.Background(), dir, "echo 'ERROR: [youtube] abc: Private video' >&2\nexit 1\n")
	if err == nil || errors.As(err, &partial) {
		t.Errorf("a playlist with nothing saved must fail, got %v", err)
	}
}
