package system

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestChecksumForAsset(t *testing.T) {
	sums := []byte("abc123  other.tar.gz\n" +
		"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef  anpan-linux-amd64.tar.gz\n")
	got, err := checksumForAsset(sums, "anpan-linux-amd64.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	if got != "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" {
		t.Fatalf("unexpected checksum %q", got)
	}
	if _, err := checksumForAsset(sums, "missing.tar.gz"); err == nil {
		t.Fatal("expected an error for a missing asset")
	}
}

func TestVerifySHA256(t *testing.T) {
	file := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(file, []byte("good"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%x  good\n%x  bad\n", sha256.Sum256([]byte("good")), sha256.Sum256([]byte("other")))
	}))
	defer srv.Close()
	if err := VerifySHA256(t.Context(), file, srv.URL, "good", "test"); err != nil {
		t.Errorf("matching file refused: %v", err)
	}
	for _, asset := range []string{"bad", "unlisted"} {
		if err := VerifySHA256(t.Context(), file, srv.URL, asset, "test"); err == nil {
			t.Errorf("%s: accepted", asset)
		}
	}
}
