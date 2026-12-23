package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUpdateHintIsAskedForOnce(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, ".config", "anpan")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	cache := fmt.Sprintf(`{"lastChecked":%d,"latestVersion":"1.1.1"}`, time.Now().UnixMilli())
	if err := os.WriteFile(filepath.Join(dir, "update-cache.json"), []byte(cache), 0o644); err != nil {
		t.Fatal(err)
	}

	asked := 0
	hint := func() string { asked++; return "use pacman/AUR helper" }
	m := NewModel("1.1.0", "", "")
	m.UpdateHint = hint
	m = send(m, m.checkUpdate())
	for range 3 {
		if out := m.View().Content; !strings.Contains(out, "use pacman/AUR helper") || strings.Contains(out, "anpan update") {
			t.Errorf("wrong hint:\n%s", out)
		}
	}
	if asked != 1 {
		t.Errorf("asked %d times", asked)
	}

	m = NewModel("1.1.0", "", "")
	if out := send(m, m.checkUpdate()).View().Content; !strings.Contains(out, "run: anpan update") {
		t.Errorf("no default hint:\n%s", out)
	}

	m = NewModel("v1.1.1-3-gd94385f", "", "")
	m.UpdateHint = hint
	if msg := m.checkUpdate(); msg != nil || asked != 1 {
		t.Errorf("a build after the release got %v, asked %d times", msg, asked)
	}
}
