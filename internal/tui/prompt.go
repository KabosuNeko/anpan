package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/anpan/internal/core"
	"github.com/KabosuNeko/anpan/internal/engine"
	"github.com/KabosuNeko/anpan/internal/units"
)

const torrentSub = "BitTorrent P2P transfer · aria2c"

func (m Model) directSub() string {
	return fmt.Sprintf("%d connections · direct file", m.config.Connections)
}

// promptChoices lists the answers of the open prompt.
func (m Model) promptChoices() []string {
	switch m.stage {
	case StageDirectPrompt:
		return []string{fmt.Sprintf("download file (%d connections)", m.config.Connections), "cancel"}
	case StageTorrentPrompt:
		return []string{"start BitTorrent download (P2P)", "choose files", "cancel"}
	default:
		return []string{fmt.Sprintf("download full playlist (%d tracks)", m.playlistMeta.TrackCount), "download single track only"}
	}
}

// promptKey handles the keys of the questions asked before a direct, torrent or playlist download.
func (m *Model) promptKey(key string) (_ tea.Cmd, handled bool) {
	switch key {
	case "esc":
		m.cleanupProbeCache()
		m.stage = StageInput
		return nil, true
	case "enter":
		return m.answerPrompt(), true
	}
	return nil, stepCursor(key, &m.promptChoice, len(m.promptChoices()))
}

func (m *Model) answerPrompt() tea.Cmd {
	first := m.promptChoice == 0
	switch {
	case m.stage == StagePlaylistPrompt && first:
		m.isPlaylistMode = true
		m.portions = engine.ExtractPlaylistPortions(core.PortionOptions(m.config))
		m.selectedPortion = 0
		m.stage = StageSelecting
	case m.stage == StagePlaylistPrompt:
		m.isPlaylistMode = false
		m.stage = StageProbing
		m.statusText = "probing single track…"
		return tea.Batch(m.spinner.Tick, m.startProbeVideo(m.target, false))
	case m.stage == StageDirectPrompt && first:
		return m.bakeOrAsk(m.target.Filename, m.directSub(), 1)
	case m.stage == StageTorrentPrompt && first:
		return m.bakeOrAsk(m.target.Name, torrentSub, 1)
	case m.stage == StageTorrentPrompt && m.promptChoice == 1:
		return m.listTorrentFiles()
	default:
		m.stage = StageInput
	}
	return nil
}

func (m Model) promptView(width int) string {
	var title, sub, card string
	switch m.stage {
	case StageDirectPrompt:
		title, sub, card = m.target.Filename, m.directSub(), "direct file download"
	case StageTorrentPrompt:
		title, sub, card = m.target.Name, torrentSub, "bittorrent transfer"
	case StagePlaylistPrompt:
		title, card = m.playlistMeta.Title, "playlist detected"
		sub = fmt.Sprintf("%s · %d tracks", m.playlistMeta.Uploader, m.playlistMeta.TrackCount)
	}
	info := styleRegular.Render(units.Truncate(title, width)) + "\n" + styleDim.Render(sub)
	if m.stage == StageTorrentPrompt {
		info += "\n\n" + styleDim.Render("⚠ P2P swarm exposes your public IP. Consider using a VPN.")
	}
	return centered(width, info) + "\n\n" + RenderBunCard(card, width, renderChoices(m.promptChoices(), m.promptChoice))
}
