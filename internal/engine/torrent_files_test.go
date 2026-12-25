package engine

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestListTorrentFiles(t *testing.T) {
	aria2c, err := exec.LookPath("aria2c")
	if err != nil {
		t.Skip("aria2c not installed")
	}
	root := filepath.Join(t.TempDir(), "a,b dir")
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, size := range map[string]int{"x (1) y.txt": 1234567, "sub/z.bin": 2} {
		if err := os.WriteFile(filepath.Join(root, name), make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	torrent := filepath.Join(filepath.Dir(root), "-t.torrent")
	if _, err := CreateTorrent(t.Context(), root, torrent, nil); err != nil {
		t.Fatal(err)
	}
	got, err := ListTorrentFiles(t.Context(), aria2c, torrent)
	if err != nil {
		t.Fatal(err)
	}
	want := []TorrentFile{{1, "a,b dir/sub/z.bin", 2}, {2, "a,b dir/x (1) y.txt", 1234567}}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
