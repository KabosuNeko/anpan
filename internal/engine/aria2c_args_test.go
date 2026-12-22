//go:build !windows

package engine

import (
	"context"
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

func TestSpeedLimitIsOverall(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "aria2c")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+dir+"/args'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	opts := BatchDownloadOptions{Aria2cBin: fake, Items: []BatchItem{{URL: "https://x/a"}, {URL: "https://x/b"}}, OutputDir: dir, SpeedLimit: "1M"}
	if _, err := BakeBatchDownload(t.Context(), opts, BakeHandlers{}); err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	if !strings.Contains(string(args), "\n--max-overall-download-limit=1M\n") {
		t.Errorf("the limit must cover all files together, got %q", args)
	}
}

func TestCancelInterruptsAria2c(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "aria2c")
	script := "#!/bin/sh\ntrap 'echo > \"" + dir + "/saved\"; exit 7' INT\necho '[#2089b0 1MiB/10MiB(10%) CN:1 DL:1MiB]'\nwhile :; do sleep 0.1; done\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if _, err := BakeDirectDownload(ctx, DirectDownloadOptions{Aria2cBin: fake, URL: "https://x/a", OutputDir: dir}, cancelOnProgress(cancel)); err == nil {
		t.Fatal("expected cancellation error")
	}
	if _, err := os.Stat(filepath.Join(dir, "saved")); err != nil {
		t.Error("aria2c must get SIGINT on cancel, or it does not save how far it got")
	}
}

func TestSelectedTorrentFilesReachAria2c(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "aria2c")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+dir+"/args'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, files := range [][]int{nil, {2, 5}} {
		if _, err := BakeTorrentDownload(t.Context(), TorrentDownloadOptions{Aria2cBin: fake, Target: "/t.torrent", OutputDir: dir, SelectFiles: files}, BakeHandlers{}); err != nil {
			t.Fatal(err)
		}
		args, _ := os.ReadFile(filepath.Join(dir, "args"))
		if got := strings.Contains(string(args), "\n--select-file=2,5\n"); got != (files != nil) || (files == nil && strings.Contains(string(args), "--select-file")) {
			t.Errorf("files %v: args %q", files, args)
		}
	}
}
