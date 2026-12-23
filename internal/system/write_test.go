package system

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A hard link keeps the old content only when the file is replaced, not written in place.
func TestSavesReplaceTheFile(t *testing.T) {
	for name, save := range map[string]func() error{
		"config.json":  func() error { return SaveConfig(DefaultConfig()) },
		"history.json": func() error { AddToHistory("https://x/new"); return nil },
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			dir := configDir()
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			file, old := filepath.Join(dir, name), filepath.Join(home, "old")
			if err := os.WriteFile(file, []byte("[]"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Link(file, old); err != nil {
				t.Skip(err)
			}
			if err := save(); err != nil {
				t.Fatal(err)
			}
			if data, _ := os.ReadFile(old); string(data) != "[]" {
				t.Errorf("written in place: %q", data)
			}
			if data, _ := os.ReadFile(file); len(data) < 10 {
				t.Errorf("not saved: %q", data)
			}
			if fi, _ := os.Stat(file); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
				t.Errorf("mode %v", fi.Mode())
			}
			if entries, _ := os.ReadDir(dir); len(entries) != 1 {
				t.Errorf("left behind: %v", entries)
			}
		})
	}
}

func TestSaveKeepsSymlinks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := os.MkdirAll(configDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	// The second save finds a link to a file that does not exist yet.
	for _, name := range []string{"dotfiles.json", "missing.json"} {
		real := filepath.Join(home, name)
		if name == "dotfiles.json" {
			if err := os.WriteFile(real, []byte("{}"), 0o640); err != nil {
				t.Fatal(err)
			}
		}
		_ = os.Remove(configPath())
		if err := os.Symlink(real, configPath()); err != nil {
			t.Skip(err)
		}
		if err := SaveConfig(DefaultConfig()); err != nil {
			t.Fatal(err)
		}
		if fi, err := os.Lstat(configPath()); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Errorf("%s: the link was replaced", name)
		}
		if data, _ := os.ReadFile(real); !strings.Contains(string(data), "outDir") {
			t.Errorf("%s: the target was not written: %q", name, data)
		}
	}
	if fi, _ := os.Stat(filepath.Join(home, "dotfiles.json")); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o640 {
		t.Errorf("mode %v", fi.Mode())
	}
}

func TestSaveRespectsReadOnlyFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := os.MkdirAll(configDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath(), []byte("{}"), 0o444); err != nil {
		t.Fatal(err)
	}
	if f, err := os.OpenFile(configPath(), os.O_WRONLY, 0); err == nil { // root
		f.Close()
		t.Skip("read-only files are writable here")
	}
	if err := SaveConfig(DefaultConfig()); err == nil {
		t.Error("a read-only config was replaced")
	}
}
