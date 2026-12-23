//go:build !windows

package cmd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KabosuNeko/anpan/internal/system"
)

// A fake yt-dlp and aria2c record what they are asked for.
func TestWatchRoutesLinks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	bin := filepath.Join(home, ".anpan", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(home, "log")
	write := func(path, script string) {
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(bin, "yt-dlp"), `case "$*" in
*--version*) echo 1; exit ;;
*list=1*) echo "$HOME/1.mp4"; echo "ERROR: Unsupported URL: x" >&2; exit 1 ;;
*-J*/plain*) echo "ERROR: Unsupported URL: x" >&2; exit 1 ;;
*-J*) echo '{"title":"v","extractor_key":"X","formats":[{"format_id":"1","height":2160,"vcodec":"vp9","acodec":"none"},{"format_id":"2","height":720,"vcodec":"vp9","acodec":"none"}]}'; exit ;;
esac
echo "yt-dlp $*" >> `+log+"\n")
	write(filepath.Join(home, "aria2c"), "[ \"$1\" = --version ] || echo \"aria2c $*\" >> "+log+"\n")
	t.Setenv("PATH", home+":"+os.Getenv("PATH"))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
	}))
	defer srv.Close()
	config := system.DefaultConfig()
	config.PreferQuality = "1080p"
	for _, tc := range []struct{ link, tool, arg string }{
		{srv.URL + "/watch/1", "yt-dlp", "height=720"},
		{srv.URL + "/plain", "aria2c", "-- " + srv.URL + "/plain"},
		{"ftp://127.0.0.1/f", "aria2c", "-- ftp://127.0.0.1/f"},
		{"magnet:?xt=urn:btih:d540fc48eb12f2833163eed6421d449dd8f1ce1f", "aria2c", "-- magnet:?"},
	} {
		_ = os.Remove(log)
		if err := watchDownload(t.Context(), config, tc.link, home); err != nil {
			t.Errorf("%s: %v", tc.link, err)
			continue
		}
		got, _ := os.ReadFile(log)
		if !strings.HasPrefix(string(got), tc.tool+" ") || !strings.Contains(string(got), tc.arg) {
			t.Errorf("%s: ran %q, want %s with %q", tc.link, got, tc.tool, tc.arg)
		}
	}

	// A playlist that lost an item is not a page to save as a file.
	_ = os.Remove(log)
	err := watchDownload(t.Context(), config, srv.URL+"/playlist?list=1", home)
	if got, _ := os.ReadFile(log); err == nil || len(got) > 0 {
		t.Errorf("partly failed playlist: err %v, ran %q", err, got)
	}
}
