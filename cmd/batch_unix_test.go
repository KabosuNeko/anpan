//go:build !windows

package cmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/KabosuNeko/anpan/internal/tui"
)

// The batch runs the real app without a terminal; the test answers every question with enter.
func TestBatchExitCodeAndSummary(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", home+":"+os.Getenv("PATH"))
	write := func(path, content string) {
		path = filepath.Join(home, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(".config/anpan/config.json", `{"preferQuality":"1080p","askSaveDir":false,"notifications":false,"lyrics":"off"}`)
	write(".config/anpan/update-cache.json", fmt.Sprintf(`{"lastChecked":%d,"latestVersion":"0.0.1"}`, time.Now().UnixMilli())) // no update check
	write("aria2c", `#!/bin/sh
case "$*" in
*--version*) ;;
*bad.zip*) exit 9 ;;
*slow.zip*) exec sleep 20 ;;
esac
`)
	write(".anpan/bin/yt-dlp", `#!/bin/sh
case "$*" in
*--version*) echo 1 ;;
*-J*) echo '{"_type":"playlist","title":"List","entries":[{"id":"a"},{"id":"b"}]}' ;;
*) echo "$HOME/1.mp4"; echo "ERROR: [youtube] b: Private video" >&2; exit 1 ;;
esac
`)

	const ok, bad, slow, partial = "https://x.test/ok.zip", "https://x.test/bad.zip", "https://x.test/slow.zip", "https://www.youtube.com/playlist?list=PLx"

	old := runModel
	defer func() { runModel = old }()
	started := 0
	var links []string
	runModel = func(m tui.Model) (tea.Model, error) {
		link := links[started]
		started++
		p := tea.NewProgram(m, tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithWindowSize(80, 40))
		m.SetProgram(p)
		done := make(chan struct{})
		defer close(done)
		go func() {
			for i := 0; ; i++ {
				select {
				case <-done:
					return
				case <-time.After(30 * time.Millisecond):
				}
				p.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
				if i > 20 && link == slow {
					p.Send(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
				}
			}
		}()
		return p.Run()
	}

	for _, tc := range []struct {
		links   []string
		started int
		failed  bool
		output  string
	}{
		{[]string{ok, ok}, 2, false, "(2 items, 0 failed)"},
		{[]string{bad, ok, ok}, 3, true, "(3 items, 1 failed)"},
		{[]string{ok, partial, ok}, 3, true, "(3 items, 0 failed, 1 incomplete)"},
		{[]string{partial, bad, ok}, 3, true, "(3 items, 1 failed, 1 incomplete)"},
		{[]string{bad, slow, ok}, 2, true, "batch stopped (1 of 3 items not run)"},
	} {
		started, links = 0, tc.links
		var err error
		out := captureStdout(t, func() { err = rootCmd.RunE(rootCmd, tc.links) })
		if started != tc.started || (err != nil) != tc.failed || !strings.Contains(out, tc.output) {
			t.Errorf("%v: ran %d, err %v, output:\n%s", tc.links, started, err, out)
		}
	}
}
