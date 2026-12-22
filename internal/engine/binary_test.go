package engine

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestProgressReaderReportsBytes(t *testing.T) {
	var msgs []string
	pr := &progressReader{
		r:        strings.NewReader(strings.Repeat("x", 4096)),
		total:    4096,
		onStatus: func(m string) { msgs = append(msgs, m) },
	}
	n, err := io.Copy(io.Discard, pr)
	if err != nil || n != 4096 {
		t.Fatalf("copy = %d, %v", n, err)
	}
	if len(msgs) == 0 || !strings.Contains(msgs[0], "downloading yt-dlp") || !strings.Contains(msgs[0], "/") {
		t.Errorf("expected a progress message with total, got %v", msgs)
	}
}

func TestYtDlpIsInstalledOnlyWithMatchingChecksum(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PATH", home) // no system yt-dlp to fall back to
	listed := "tampered"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/SHA2-256SUMS") {
			fmt.Fprintf(w, "%x  %s\n", sha256.Sum256([]byte(listed)), ytDlpAssetName())
			return
		}
		_, _ = w.Write([]byte("yt-dlp"))
	}))
	defer srv.Close()
	old := releaseBase
	releaseBase = srv.URL
	defer func() { releaseBase = old }()

	if _, err := ensureYtDlpBinary(t.Context(), nil); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Errorf("err = %v, want a checksum mismatch", err)
	}
	if left, _ := os.ReadDir(AnpanBinDir()); len(left) != 0 {
		t.Errorf("a refused binary must not stay on disk: %v", left)
	}

	listed = "yt-dlp"
	if path, err := ensureYtDlpBinary(t.Context(), nil); err != nil || path != localYtDlp() {
		t.Errorf("got %q, %v; want the verified binary", path, err)
	}
}
