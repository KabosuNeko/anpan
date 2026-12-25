package engine

import (
	"net/http"
	"net/http/httptest"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestUniqueNames(t *testing.T) {
	var items []BatchItem
	for _, n := range []string{"image.png", "Image.png", "image (2).png", "image.png", "", "", "b.zip"} {
		items = append(items, BatchItem{Filename: n})
	}
	want := []string{"image.png", "Image (3).png", "image (2).png", "image (4).png", "", "", "b.zip"}
	if got := uniqueNames(items); !slices.Equal(got, want) {
		t.Errorf("uniqueNames = %q, want %q", got, want)
	}
}

func TestDirectArgsShareConnections(t *testing.T) {
	for _, c := range []struct {
		connections, files int
		perFile, parallel  string
	}{{16, 1, "16", "1"}, {16, 2, "8", "2"}, {16, 100, "1", "16"}, {4, 3, "1", "3"}} {
		args := directArgs("/tmp", c.connections, c.files)
		if x, j := args[slices.Index(args, "-x")+1], args[slices.Index(args, "-j")+1]; x != c.perFile || j != c.parallel {
			t.Errorf("%d connections, %d files: -x %s -j %s, want -x %s -j %s", c.connections, c.files, x, j, c.perFile, c.parallel)
		}
	}
}

func TestBatchProgress(t *testing.T) {
	b := batchProgress{total: 4}
	feed := func(out string) (last *BakeProgress) {
		for _, l := range strings.Split(out, "\n") {
			if p := b.line(strings.TrimSpace(l)); p != nil {
				last = p
			}
		}
		return last
	}
	p := feed(`
 *** Download Progress Summary as of Tue Dec 22 19:28:04 2026 ***
===============================================================================
[#f6b55d 2.0MiB/4.0MiB(50%) CN:1 DL:2.0MiB ETA:1s]
FILE: d/a.bin
-------------------------------------------------------------------------------
[#bbd952 1.0MiB/4.0MiB(25%) CN:1 DL:1.0MiB ETA:3s]
FILE: d/b.bin
-------------------------------------------------------------------------------

[DL:3.0MiB][#f6b55d 2.0MiB/4.0MiB(50%)][#bbd952 1.0MiB/4.0MiB(25%)]`)
	if p == nil || p.FilesDone != 0 || p.FilesTotal != 4 || p.Fraction != 0.75/4 || p.Speed != 3<<20 {
		t.Fatalf("running files: %+v", p)
	}
	p = feed("\n12/22 19:28:05 [NOTICE] Download complete: d/tiny.bin\n")
	if p == nil || p.FilesDone != 1 || p.Fraction != 0.25 {
		t.Fatalf("one finished file: %+v", p)
	}
	b.fraction = 0.6
	if p = feed("12/22 19:28:05 [NOTICE] Download complete: d/a.bin"); p.FilesDone != 2 || p.Fraction != 0.6 {
		t.Errorf("the bar must not step back: %+v", p)
	}
}

func TestDirectDownloadRetriesBusyServer(t *testing.T) {
	aria2c, err := exec.LookPath("aria2c")
	if err != nil {
		t.Skip("aria2c not installed")
	}
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests++; requests <= 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	if _, err := BakeDirectDownload(t.Context(), DirectDownloadOptions{Aria2cBin: aria2c, URL: srv.URL + "/f", OutputDir: t.TempDir(), Filename: "f"}, BakeHandlers{}); err != nil {
		t.Errorf("two 503 answers must not fail the download: %v", err)
	}
}

func TestBatchRefusesNamesOutsideTheFolder(t *testing.T) {
	for _, name := range []string{"tiktok_a_x/../../../evil.jpg", "../evil.jpg", "/tmp/evil.jpg"} {
		dir := t.TempDir()
		items := []BatchItem{{URL: "https://example.com/a", Filename: name}}
		_, err := BakeBatchDownload(t.Context(), BatchDownloadOptions{Aria2cBin: "aria2c-must-not-run", Items: items, OutputDir: dir}, BakeHandlers{})
		if err == nil || !strings.Contains(err.Error(), "unsafe file name") {
			t.Errorf("%q was given to aria2c: %v", name, err)
		}
	}
}
