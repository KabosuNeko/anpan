package tui

import (
	"fmt"
	"maps"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/KabosuNeko/anpan/internal/core"
	"github.com/KabosuNeko/anpan/internal/engine"
	"github.com/KabosuNeko/anpan/internal/units"
)

// pickable reports whether the open list holds files, of which several can be chosen.
func (m Model) pickable() bool {
	return m.target != nil && (m.target.Type == core.TargetArchive || len(m.torrentFiles) > 0)
}

// togglePick marks the row under the cursor and moves on; the first row, "all files", clears the marks.
func (m *Model) togglePick() {
	if m.selectedPortion == 0 {
		m.picked = nil
		return
	}
	picked := maps.Clone(m.picked)
	if picked == nil {
		picked = map[int]bool{}
	}
	if picked[m.selectedPortion] {
		delete(picked, m.selectedPortion)
	} else {
		picked[m.selectedPortion] = true
	}
	m.picked = picked
	m.selectedPortion = min(m.selectedPortion+1, len(m.portions)-1)
}

// listTorrentFiles fetches the file list of the target, to choose from.
func (m *Model) listTorrentFiles() tea.Cmd {
	m.stage = StageProbing
	m.statusText = "reading the file list…"
	target, ctx, background := m.target.Target, m.ctx, m.background
	return tea.Batch(m.spinner.Tick, m.asOp(func() tea.Msg {
		background.Add(1)
		defer background.Done()
		aria2c, err := engine.FindAria2c()
		if err != nil {
			return torrentFilesMsg{err: err}
		}
		files, err := engine.ListTorrentFiles(ctx, aria2c, target)
		return torrentFilesMsg{files: files, err: err}
	}))
}

func (m *Model) torrentFilesListed(files []engine.TorrentFile) {
	m.torrentFiles = files
	var names []string
	for _, f := range files {
		// The end of a path tells more than its start.
		name := []rune(strings.TrimPrefix(f.Path, m.target.Name+"/"))
		if len(name) > 44 {
			name = append([]rune("…"), name[len(name)-43:]...)
		}
		names = append(names, string(name)+" · "+units.FormatBytes(f.Size))
	}
	m.offerFiles("", names)
}

// offerFiles opens the list of files to choose from; its first row stands for all of them.
func (m *Model) offerFiles(note string, names []string) {
	m.portions = []engine.Portion{{Label: fmt.Sprintf("📦 all files (%d items)%s", len(names), note), Kind: engine.PortionKindVideo}}
	for _, name := range names {
		m.portions = append(m.portions, engine.Portion{Label: "📄 " + name, Kind: engine.PortionKindVideo})
	}
	m.selectedPortion = 0
	m.stage = StageSelecting
}

// chosenFiles returns the indexes of the marked files, or else of the one under the cursor; nil means all.
func (m Model) chosenFiles(files int) []int {
	var chosen []int
	for i := range files {
		if m.picked[i+1] || len(m.picked) == 0 && m.selectedPortion == i+1 {
			chosen = append(chosen, i)
		}
	}
	return chosen
}

// selectingKey handles the keys of the list of formats or files.
func (m *Model) selectingKey(key string) (_ tea.Cmd, handled bool) {
	switch key {
	case "esc":
		m.cleanupProbeCache()
		m.stage = StageInput
		return nil, true
	case "space":
		if m.pickable() {
			m.togglePick()
		}
		return nil, true
	case "enter":
		return m.bakeSelected(), true
	}
	return nil, pageCursor(key, &m.selectedPortion, len(m.portions))
}

func (m *Model) bakeSelected() tea.Cmd {
	if len(m.torrentFiles) > 0 {
		target := *m.target
		target.SelectFiles = nil
		for _, i := range m.chosenFiles(len(m.torrentFiles)) {
			target.SelectFiles = append(target.SelectFiles, m.torrentFiles[i].Index)
		}
		m.target = &target
		return m.bakeOrAsk(target.Name, torrentSub, 1)
	}
	if m.archivePost != nil {
		files := m.archivePost.Files
		if chosen := m.chosenFiles(len(files)); chosen != nil {
			files = nil
			for _, i := range chosen {
				files = append(files, m.archivePost.Files[i])
			}
		}
		m.selectedArchiveFiles = files
		return m.bakeOrAsk(m.archivePost.Title, fmt.Sprintf("Archive batch (%d items)", len(files)), len(files))
	}
	return m.bakeOrAsk(m.destTargetTitle, m.destTargetSub, 1)
}

// selectingView shows the list in the lines the header leaves free.
func (m Model) selectingView(width, freeLines int) string {
	title, sub := "Media", ""
	if m.probeResult != nil {
		title = m.probeResult.Meta.Title
		sub = m.probeResult.Meta.Uploader
		if m.probeResult.Meta.Duration != nil {
			sub += " · " + units.FormatDuration(*m.probeResult.Meta.Duration)
		}
	} else if m.archivePost != nil {
		title = m.archivePost.Title
		sub = fmt.Sprintf("%d files · %s", len(m.archivePost.Files), m.archivePost.Service)
	} else if len(m.torrentFiles) > 0 {
		title = m.target.Name
		sub = fmt.Sprintf("%d files · BitTorrent", len(m.torrentFiles))
	}
	info := centered(width, styleRegular.Render(units.Truncate(title, width))+"\n"+styleDim.Render(sub))
	if m.probeHint != "" {
		info += "\n" + centered(width, styleDim.Render(m.probeHint))
	}

	// 8 lines: the card border, the footer and the blank lines between the blocks.
	rows := max(freeLines-lipgloss.Height(info)-8, 3)
	first := max(min(m.selectedPortion-rows/2, len(m.portions)-rows), 0)
	var items []string
	for i := first; i < min(first+rows, len(m.portions)); i++ {
		label := m.portions[i].Label
		if m.picked[i] {
			label = "[x] " + label
		} else if m.pickable() && i > 0 {
			label = "[ ] " + label
		}
		items = append(items, units.Truncate(label, max(width, 30)-8))
	}

	card := "format"
	if m.pickable() {
		card = "files"
	}
	if len(m.portions) > rows {
		card += fmt.Sprintf(" · %d/%d", m.selectedPortion+1, len(m.portions))
	}
	if len(m.picked) > 0 {
		card += fmt.Sprintf(" · %d chosen", len(m.picked))
	}
	return info + "\n\n" + RenderBunCard(card, width, renderChoices(items, m.selectedPortion-first))
}
