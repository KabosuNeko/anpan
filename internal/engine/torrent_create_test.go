package engine

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateTorrentSingleFile(t *testing.T) {
	tmpFile, err := os.CreateTemp("", "anpan-seed-test-*.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(tmpFile.Name())
	defer os.Remove(tmpFile.Name() + ".torrent")

	content := "This is anpan seed test content 12345"
	_, _ = tmpFile.WriteString(content)
	tmpFile.Close()

	created, err := CreateTorrent(t.Context(), tmpFile.Name(), "", nil)
	if err != nil {
		t.Fatalf("unexpected error creating torrent: %v", err)
	}

	if created.TotalBytes != int64(len(content)) {
		t.Errorf("expected size %d, got %d", len(content), created.TotalBytes)
	}
	if len(created.InfoHash) != 40 {
		t.Errorf("expected 40-char infohash, got %s", created.InfoHash)
	}
	if !strings.HasPrefix(created.Magnet, "magnet:?xt=urn:btih:"+created.InfoHash) {
		t.Errorf("expected valid magnet link, got %s", created.Magnet)
	}

	// Verify .torrent exists
	if _, err := os.Stat(created.TorrentPath); err != nil {
		t.Errorf("torrent file does not exist at %s", created.TorrentPath)
	}
}

func TestCreateTorrentDirectory(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "anpan-seed-dir-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)

	f1 := filepath.Join(tmpDir, "file1.txt")
	f2 := filepath.Join(tmpDir, "sub", "file2.txt")
	_ = os.MkdirAll(filepath.Dir(f2), 0755)
	_ = os.WriteFile(f1, []byte("file 1 content"), 0644)
	_ = os.WriteFile(f2, []byte("file 2 content"), 0644)

	outTorrent := filepath.Join(tmpDir, "custom.torrent")
	created, err := CreateTorrent(t.Context(), tmpDir, outTorrent, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	expectedSize := int64(len("file 1 content") + len("file 2 content"))
	if created.TotalBytes != expectedSize {
		t.Errorf("expected %d total bytes, got %d", expectedSize, created.TotalBytes)
	}
	if created.TorrentPath != outTorrent {
		t.Errorf("expected outTorrent %s, got %s", outTorrent, created.TorrentPath)
	}
}

func TestCreateTorrentSkipsHiddenFiles(t *testing.T) {
	srcDir := t.TempDir()
	visible := []byte("visible content")
	if err := os.WriteFile(filepath.Join(srcDir, "visible.txt"), visible, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, ".env"), []byte("SECRET=1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(srcDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, ".git", "config"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	created, err := CreateTorrent(t.Context(), srcDir, filepath.Join(t.TempDir(), "out.torrent"), nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if created.TotalBytes != int64(len(visible)) {
		t.Fatalf("hidden files leaked into torrent: expected %d bytes, got %d", len(visible), created.TotalBytes)
	}
}

func TestCreateTorrentSkipsSymlinks(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "data")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "a.bin"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(src, "a.bin"), filepath.Join(src, "link.bin")); err != nil {
		t.Skip("symlinks unsupported:", err)
	}

	created, err := CreateTorrent(t.Context(), src, filepath.Join(dir, "out.torrent"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if created.TotalBytes != 5 {
		t.Errorf("expected only the regular file (5 bytes), got %d", created.TotalBytes)
	}
}

func TestCreateTorrentKeepsForeignTorrentFile(t *testing.T) {
	src := filepath.Join(t.TempDir(), "disk.iso")
	foreign := []byte("d8:announce10:http://x/ae")
	for path, body := range map[string][]byte{src: []byte("data"), src + ".torrent": foreign} {
		if err := os.WriteFile(path, body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := src + " (2).torrent"
	for range 2 { // the second time it replaces our own file
		created, err := CreateTorrent(t.Context(), src, "", nil)
		if err != nil || created.TorrentPath != want {
			t.Fatalf("got %+v, %v; want %s", created, err, want)
		}
	}
	if got, _ := os.ReadFile(src + ".torrent"); !bytes.Equal(got, foreign) {
		t.Errorf("the torrent the user already had was overwritten: %q", got)
	}
}

func TestCreateTorrentSkipsTorrentFilesInAnyCase(t *testing.T) {
	src := filepath.Join(t.TempDir(), "src")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.bin", "b.torrent", "C.TORRENT"} {
		if err := os.WriteFile(filepath.Join(src, name), []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	created, err := CreateTorrent(t.Context(), src, filepath.Join(t.TempDir(), "out.torrent"), nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(created.TorrentPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("a.bin")) || bytes.Contains(data, []byte("b.torrent")) || bytes.Contains(data, []byte("C.TORRENT")) {
		t.Errorf("wrong files in the torrent: %q", data)
	}
}
