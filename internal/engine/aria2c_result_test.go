//go:build !windows

package engine

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeAria2c returns a program that prints out as aria2c does and ends with exit.
func fakeAria2c(t *testing.T, out, exit string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "aria2c")
	if err := os.WriteFile(path, []byte("#!/bin/sh\ncat <<'END'\n"+out+"\nEND\nexit "+exit+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAriaReasonIsShown(t *testing.T) {
	bin := fakeAria2c(t, `12/23 20:31:52 [ERROR] CUID#7 - Download aborted. URI=http://x/f
Exception: [AbstractCommand.cc:351] errorCode=22 URI=http://x/f
  -> [HttpSkipResponseCommand.cc:239] errorCode=22 The response status is not successful. status=429
12/23 20:31:52 [NOTICE] Download GID#04e34d2195054452 not complete: `, "22")
	_, err := BakeDirectDownload(t.Context(), DirectDownloadOptions{Aria2cBin: bin, URL: "http://x/f", OutputDir: t.TempDir()}, BakeHandlers{})
	if want := "The response status is not successful. status=429"; err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
}

func TestBatchKeepsWhatWasDownloaded(t *testing.T) {
	dir := t.TempDir()
	items := []BatchItem{{URL: "http://x/a", Filename: "a"}, {URL: "http://x/b", Filename: "b"}}
	bin := fakeAria2c(t, "12/23 20:31:52 [NOTICE] Download complete: "+dir+"/a", "3")
	path, err := BakeBatchDownload(t.Context(), BatchDownloadOptions{Aria2cBin: bin, Items: items, OutputDir: dir}, BakeHandlers{})
	var partial *PartialPlaylistError
	if path != dir || !errors.As(err, &partial) || partial.Failed != 1 || !strings.Contains(err.Error(), "404") {
		t.Errorf("got %q, %v; want %q and one failed file with its reason", path, err, dir)
	}

	bin = fakeAria2c(t, "", "3")
	if _, err := BakeBatchDownload(t.Context(), BatchDownloadOptions{Aria2cBin: bin, Items: items, OutputDir: dir}, BakeHandlers{}); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("err = %v, want the reason when no file was saved", err)
	}
}
