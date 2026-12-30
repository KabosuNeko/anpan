package tui

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/anpan/internal/system"
)

// inputKey handles the keys of the link input.
func (m *Model) inputKey(key string) (_ tea.Cmd, handled bool) {
	switch key {
	case "enter":
		if val := strings.TrimSpace(m.urlInput.Value()); val != "" {
			return m.beginInspect(val), true
		}
	case "tab":
		if m.clipboardURL == "" {
			return nil, false
		}
		m.urlInput.SetValue(m.clipboardURL)
		m.history.endRecall()
	case "up", "ctrl+k":
		m.history.step(&m.urlInput, true)
	case "down", "ctrl+j":
		m.history.step(&m.urlInput, false)
	case "ctrl+s":
		m.openSettings()
	default:
		return nil, false
	}
	return nil, true
}

func (m Model) inputView(width int) string {
	m.urlInput.SetWidth(width - 12)
	return RenderTrayInput("url / magnet / file", width, m.urlInput.View(), "bake", strings.TrimSpace(m.urlInput.Value()) == "")
}

// inputHistory is what the up and down keys recall in a text input.
type inputHistory struct {
	items []string // newest first
	pos   int      // the shown item, counted from 1; 0 is what the user typed
	draft string
}

// step shows the next older entry, or with older false the next newer one.
func (h *inputHistory) step(input *textinput.Model, older bool) {
	if older && len(h.items) == 0 || !older && h.pos == 0 {
		return
	}
	if h.pos == 0 {
		h.draft = input.Value()
	}
	if older {
		h.pos = min(h.pos+1, len(h.items))
	} else {
		h.pos--
	}
	if h.pos == 0 {
		input.SetValue(h.draft)
	} else {
		input.SetValue(h.items[h.pos-1])
	}
	input.CursorEnd()
}

// endRecall makes the text now in the input the draft of the next step.
func (h *inputHistory) endRecall() {
	h.pos = 0
}

// submit ends the recall and adds text, unless it is empty or the newest entry.
func (h *inputHistory) submit(text string) {
	if text != "" && (len(h.items) == 0 || h.items[0] != text) {
		h.items = append([]string{text}, h.items...)
	}
	h.endRecall()
}

// reload reads the saved links again and keeps the position of a recall.
func (h *inputHistory) reload() {
	h.items = system.LoadHistory()
}
