//go:build !windows

package system

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// A second group stands in for a second user, which only root could set.
func TestSaveKeepsTheOwner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	groups, _ := os.Getgroups()
	for _, gid := range groups {
		if gid == os.Getegid() || os.Chown(path, -1, gid) != nil {
			continue
		}
		if err := writeFile(path, []byte("new")); err != nil {
			t.Fatal(err)
		}
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := int(fi.Sys().(*syscall.Stat_t).Gid); got != gid {
			t.Errorf("group %d, want %d", got, gid)
		}
		return
	}
	t.Skip("no second group")
}

func TestSaveDoesNotFollowAPlantedLink(t *testing.T) {
	dir := t.TempDir()
	path, victim := filepath.Join(dir, "config.json"), filepath.Join(dir, "victim")
	if err := os.WriteFile(victim, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, tempName(path)); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(path, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(victim); string(data) != "mine" {
		t.Errorf("the link was followed: %q", data)
	}
	if data, _ := os.ReadFile(path); string(data) != "new" {
		t.Errorf("not saved: %q", data)
	}
}
