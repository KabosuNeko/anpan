//go:build !windows

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDirectDownloadRefusesAWebPage(t *testing.T) {
	const page = "<!DOCTYPE html>\n<html><title>Sign in</title></html>"
	for _, tc := range []struct {
		name, link, filename, saved, content string
		refused                              bool
	}{
		{"login page", "https://x/a.zip", "a.zip", "a.zip", page, true},
		{"after a comment and BOM", "https://x/a.pdf", "a.pdf", "a.pdf", "\ufeff<?xml version=\"1.0\"?>\n<!-- hi -->\n <HTML lang=en>", true},
		{"page named by the server", "https://x/a.zip", "", "login.html", page, true},
		{"page behind a link without extension", "https://x/download?id=1", "", "download", page, true},
		{"real page", "https://x/docs/a.html?v=1", "", "a.html", page, false},
		{"real page with a chosen name", "https://x/get/5", "Notes.HTM", "Notes.HTM", page, false},
		{"page sent as an attachment", "https://x/get/5", "", "report.html", page, false},
		{"template", "https://x/raw/layout.ejs", "", "layout.ejs", page, false},
		{"zip", "https://x/a.zip", "a.zip", "a.zip", "PK\x03\x04<html>", false},
		{"text with tags", "https://x/README.md", "", "README.md", "<h1>Hi</h1>", false},
		{"svg", "https://x/a.svg", "", "a.svg", "<?xml version=\"1.0\"?><!-- x --><svg/>", false},
		{"page inside a drawing", "https://x/a.svg", "", "a.svg", "<!-- x --><svg><!-- y --><body>", false},
		{"open comment", "https://x/a.xml", "", "a.xml", "<!-- <html>", false},
		{"empty", "https://x/a.bin", "a.bin", "a.bin", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			saved := filepath.Join(dir, tc.saved)
			if err := os.WriteFile(filepath.Join(dir, "body"), []byte(tc.content), 0o644); err != nil {
				t.Fatal(err)
			}
			fake := filepath.Join(dir, "aria2c")
			script := "#!/bin/sh\nmv '" + dir + "/body' '" + saved + "'\necho '12/23 [NOTICE] Download complete: " + saved + "'\n"
			if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			path, err := BakeDirectDownload(t.Context(), DirectDownloadOptions{Aria2cBin: fake, URL: tc.link, Filename: tc.filename, OutputDir: dir}, BakeHandlers{})
			_, statErr := os.Stat(saved)
			if tc.refused {
				if err == nil || !strings.Contains(err.Error(), "web page") || path != "" || statErr == nil {
					t.Errorf("path %q, err %v, still saved: %t", path, err, statErr == nil)
				}
			} else if err != nil || path != saved || statErr != nil {
				t.Errorf("path %q, err %v, %v", path, err, statErr)
			}
		})
	}
}

// The check may only open and delete files inside the download folder.
func TestWebPageCheckStaysInTheDownloadFolder(t *testing.T) {
	const page = "<!DOCTYPE html><html></html>"
	outside := filepath.Join(t.TempDir(), "mine.zip")
	if err := os.WriteFile(outside, []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	link := filepath.Join(dir, "link.zip")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	for _, reported := range []string{outside, dir + "/../" + filepath.Base(filepath.Dir(outside)) + "/mine.zip", link} {
		bin := fakeAria2c(t, "12/23 [NOTICE] Download complete: "+reported, "0")
		_, err := BakeDirectDownload(t.Context(), DirectDownloadOptions{Aria2cBin: bin, URL: "https://x/a.zip", OutputDir: dir}, BakeHandlers{})
		if _, statErr := os.Lstat(reported); err != nil || statErr != nil {
			t.Errorf("%s: err %v, %v", reported, err, statErr)
		}
	}
}
