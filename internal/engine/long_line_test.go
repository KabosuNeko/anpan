//go:build !windows

package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A line over 64 KB must neither hang the child on a full pipe nor hide the lines after it.
func TestLongOutputLineDoesNotHang(t *testing.T) {
	dir := t.TempDir()
	saved := filepath.Join(dir, "a.bin")
	fake := func(last string) string {
		bin := filepath.Join(t.TempDir(), "fake")
		script := "#!/bin/sh\nhead -c 70000 /dev/zero | tr '\\0' x\necho\nyes 'some output' | head -c 204800\necho\necho '" + last + "'\n"
		if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		return bin
	}
	for name, run := range map[string]func(context.Context) (string, error){
		"aria2c": func(ctx context.Context) (string, error) {
			opts := DirectDownloadOptions{Aria2cBin: fake("12/23 [NOTICE] Download complete: " + saved), URL: "https://x/a.bin", OutputDir: dir}
			return BakeDirectDownload(ctx, opts, BakeHandlers{})
		},
		"yt-dlp": func(ctx context.Context) (string, error) {
			return BakeVideo(ctx, BakeVideoOptions{YtdlpBin: fake(saved), URL: "https://x/v", OutputDir: dir}, BakeHandlers{})
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if path, err := run(ctx); err != nil || path != saved {
				t.Errorf("path %q, err %v; want %q", path, err, saved)
			}
		})
	}
}

func TestEachLineCutsLongLines(t *testing.T) {
	var got []string
	eachLine(strings.NewReader(" a \r\n\n"+strings.Repeat("x", 3*maxLineLen)+"\nb"), func(l string) { got = append(got, l) })
	if len(got) != 4 || got[0] != "a" || got[1] != "" || len(got[2]) != maxLineLen || got[3] != "b" {
		t.Errorf("got %d lines: %.40q", len(got), got)
	}
}
