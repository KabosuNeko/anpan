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
*late.zip*) touch "$HOME/late"; sleep 1; exit 9 ;;
*slow.zip*) touch "$HOME/slow"; exec sleep 20 ;;
esac
`)
	write(".anpan/bin/yt-dlp", `#!/bin/sh
case "$*" in
*--version*) echo 1 ;;
*-J*) echo '{"_type":"playlist","title":"List","entries":[{"id":"a"},{"id":"b"}]}' ;;
*) echo "$HOME/1.mp4"; echo "ERROR: [youtube] b: Private video" >&2; exit 1 ;;
esac
`)

	// late fails after a second, so a link can join its queue.
	const ok, bad, late, slow, partial = "https://x.test/ok.zip", "https://x.test/bad.zip", "https://x.test/late.zip", "https://x.test/slow.zip", "https://www.youtube.com/playlist?list=PLx"

	old := runModel
	defer func() { runModel = old }()
	started := 0
	endedOn := 0
	interrupt := false // end with SIGINT instead of the key
	running := func(name string) bool {
		_, err := os.Stat(filepath.Join(home, name))
		return err == nil
	}
	runModel = func(m tui.Model) (tea.Model, error) {
		started++
		p := tea.NewProgram(m, tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithWindowSize(80, 40))
		m.SetProgram(p)
		done, gone := make(chan struct{}), make(chan struct{})
		defer func() { close(done); <-gone }()
		go func() {
			defer close(gone)
			for queued := false; ; {
				select {
				case <-done:
					return
				case <-time.After(30 * time.Millisecond):
				}
				if running("slow") {
					if interrupt {
						p.Send(tea.InterruptMsg{})
					} else {
						p.Send(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
					}
				}
				if running("late") && !queued {
					queued = true
					p.Send(tea.PasteMsg{Content: slow})
				}
				p.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
			}
		}()
		final, err := p.Run()
		if started == endedOn { // the key came just as this item ended
			ended := final.(tui.Model)
			ended.Cancelled = true
			final = ended
		}
		return final, err
	}

	for _, tc := range []struct {
		links     []string
		interrupt bool
		endedOn   int
		started   int
		code      int
		output    string
	}{
		{[]string{ok, ok}, false, 0, 2, 0, "(2 items, 0 failed)"},
		{[]string{bad, ok, ok}, false, 0, 3, 1, "(3 items, 1 failed)"},
		{[]string{ok, partial, ok}, false, 0, 3, 1, "(3 items, 0 failed, 1 incomplete)"},
		{[]string{partial, bad, ok}, false, 0, 3, 1, "(3 items, 1 failed, 1 incomplete)"},
		{[]string{ok, slow, ok}, false, 0, 2, 130, "batch stopped (1 of 3 items not run)"},
		{[]string{bad, slow, ok}, false, 0, 2, 130, "batch stopped (1 of 3 items not run, 1 failed)"},
		{[]string{ok, slow}, false, 0, 2, 130, "batch stopped (0 of 2 items not run)"},
		{[]string{bad, slow, ok}, true, 0, 2, 130, "batch stopped (1 of 3 items not run, 1 failed)"},
		{[]string{partial, late, ok}, false, 0, 2, 130, "batch stopped (1 of 3 items not run, 1 failed, 1 incomplete)"},
		{[]string{ok, ok}, false, 1, 1, 130, "batch stopped (1 of 2 items not run)"},
		{[]string{ok, ok}, false, 2, 2, 0, "(2 items, 0 failed)"},
		{[]string{bad, ok}, false, 2, 2, 1, "(2 items, 1 failed)"},
	} {
		started, interrupt, endedOn = 0, tc.interrupt, tc.endedOn
		_ = os.Remove(filepath.Join(home, "late"))
		_ = os.Remove(filepath.Join(home, "slow"))
		var err error
		out := captureStdout(t, func() { err = rootCmd.RunE(rootCmd, tc.links) })
		if started != tc.started || exitCode(err) != tc.code || !strings.Contains(out, tc.output) {
			t.Errorf("%v: ran %d, err %v, output:\n%s", tc.links, started, err, out)
		}
	}
}
