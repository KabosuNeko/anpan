//go:build !windows

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAriaTargetIsNeverAnOption(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "aria2c")
	argsFile := filepath.Join(dir, "args")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+argsFile+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	const target = "--input-file=/tmp/x.torrent"
	runs := map[string]func() (string, error){
		"direct": func() (string, error) {
			return BakeDirectDownload(t.Context(), DirectDownloadOptions{Aria2cBin: fake, URL: target, OutputDir: dir}, BakeHandlers{})
		},
		"torrent": func() (string, error) {
			return BakeTorrentDownload(t.Context(), TorrentDownloadOptions{Aria2cBin: fake, Target: target, OutputDir: dir}, BakeHandlers{})
		},
		"seed": func() (string, error) {
			return BakeTorrentSeed(t.Context(), TorrentSeedOptions{Aria2cBin: fake, TorrentPath: target, OutputDir: dir}, BakeHandlers{})
		},
	}
	for name, run := range runs {
		if _, err := run(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		args, err := os.ReadFile(argsFile)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(string(args), "\n--\n"+target+"\n") {
			t.Errorf("%s: target not passed after --: %q", name, args)
		}
	}
}
