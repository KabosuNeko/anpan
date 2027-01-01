package tui

import (
	"fmt"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/anpan/internal/core"
	"github.com/KabosuNeko/anpan/internal/units"
)

// resultKey handles the keys after a download has finished or failed.
func (m *Model) resultKey(key string) (_ tea.Cmd, handled bool) {
	switch {
	case key == "ctrl+s" && m.stage == StageBaked:
		m.openSettings()
	case key == "enter" && m.stage == StageBaked:
		m.stage = StageInput
		m.urlInput.Reset()                        // else the cursor stays where the last link had it
		m.urlInput.SetValue(m.queueInput.Value()) // typed when the last download ended
		m.queueInput.Reset()
		m.urlInput.Focus()
	case key == "enter":
		m.stage = StageInput
		if m.urlInput.Value() == "" && m.target != nil && m.target.Type == core.TargetTorrent {
			m.urlInput.SetValue(m.target.Target) // it came from the search
		}
		m.urlInput.Focus()
	default:
		return nil, false
	}
	return nil, true
}

func (m Model) bakedView(width int) string {
	status := "downloaded"
	if m.FailedItems > 0 {
		status += fmt.Sprintf(" · %d failed", m.FailedItems)
	}
	home, _ := os.UserHomeDir()
	lines := []string{styleRegular.Render(status), styleDim.Render(units.ShortenPath(m.FinalPath, home, width))}
	failures := m.Failures()
	for _, f := range failures[max(len(failures)-5, 0):] {
		lines = append(lines, styleError.Render(units.Truncate("✗ "+f, 2*width)))
	}
	return centered(width, strings.Join(append(lines, "", styleRegular.Render("↵ download another")), "\n"))
}

func (m Model) errorView(width int) string {
	lines := []string{styleError.Render("download failed")}
	for _, l := range units.WrapText(m.errText, width) {
		lines = append(lines, styleDim.Render(l))
	}
	return centered(width, strings.Join(append(lines, "", styleRegular.Render("↵ retry")), "\n"))
}
