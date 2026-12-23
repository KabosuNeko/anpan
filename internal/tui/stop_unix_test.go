//go:build !windows

package tui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/anpan/internal/core"
)

// A signal ends the program without a key press, and aria2c would run on alone.
func TestStopEndsDownloadAndSeeding(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("ANPAN_TEST_DIR", dir)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	script := `#!/bin/sh
[ "$1" = --version ] && exit
trap 'echo > "$ANPAN_TEST_DIR/stopped.$$"; exit 7' INT
echo > "$ANPAN_TEST_DIR/started.$$"
i=0; while [ $i -lt 100 ]; do i=$((i+1)); sleep 0.1; done
`
	if err := os.WriteFile(filepath.Join(dir, "aria2c"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	count := func(name string) int {
		found, _ := filepath.Glob(filepath.Join(dir, name))
		return len(found)
	}

	m := NewModel("test", "", "")
	m.setTarget(&core.TargetInspection{Type: core.TargetDirect, URL: "https://x/f"})
	bake, seed := m.bakeInto(dir, 1), m.startSeedingProcess("x.torrent", dir)
	go bake()
	go seed()
	for deadline := time.Now().Add(5 * time.Second); count("started.*") < 2; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("aria2c did not start")
		}
	}

	m.Stop()
	if got := count("stopped.*"); got != 2 {
		t.Errorf("%d of 2 aria2c were stopped and waited for", got)
	}
}

func TestStopWaitsForTheFileList(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("TMPDIR", dir)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	script := "#!/bin/sh\n[ \"$1\" = --version ] && exit\ntrap 'sleep 0.3; exit 7' INT\necho > \"$TMPDIR/started\"\ni=0; while [ $i -lt 100 ]; do i=$((i+1)); sleep 0.1; done\n"
	if err := os.WriteFile(filepath.Join(dir, "aria2c"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	m := NewModel("test", "", "")
	m.setTarget(&core.TargetInspection{Type: core.TargetTorrent, Target: "magnet:?xt=urn:btih:x"})
	for _, cmd := range m.listTorrentFiles()().(tea.BatchMsg) {
		go cmd()
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(dir, "started")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("aria2c did not start")
		}
	}
	m.Stop()
	if left, _ := filepath.Glob(filepath.Join(dir, "anpan-torrent-*")); len(left) > 0 {
		t.Errorf("Stop left %v", left)
	}
}
