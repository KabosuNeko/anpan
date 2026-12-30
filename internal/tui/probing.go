package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/anpan/internal/core"
	"github.com/KabosuNeko/anpan/internal/engine"
	"github.com/KabosuNeko/anpan/internal/system"
)

// beginInspect starts work on what the user entered.
func (m *Model) beginInspect(val string) tea.Cmd {
	system.AddToHistory(val)
	m.history = inputHistory{items: system.LoadHistory()}
	m.stage = StageProbing
	m.statusText = "probing target…"
	return tea.Batch(m.spinner.Tick, m.startInspect(val))
}

func (m Model) startInspect(raw string) tea.Cmd {
	return m.asOp(func() tea.Msg {
		target, err := core.InspectTarget(m.ctx, raw)
		if err == nil && (target.Type == core.TargetTorrent || target.Type == core.TargetDirect || target.Type == core.TargetArchive) {
			// Fail before the destination prompt instead of after it.
			if _, ariaErr := engine.FindAria2c(); ariaErr != nil {
				return inspectMsg{err: ariaErr}
			}
		}
		return inspectMsg{target: target, err: err}
	})
}

// startProbeVideo probes target with yt-dlp; allowPlaylist=false skips the playlist check (single track chosen).
func (m Model) startProbeVideo(target *core.TargetInspection, allowPlaylist bool) tea.Cmd {
	return m.asOp(func() tea.Msg {
		if allowPlaylist && core.IsPlaylistURL(target.CleanURL) {
			ytdlp, err := engine.EnsureYtDlpBinary(m.ctx, m.sendStatus)
			if err != nil {
				return probeResultMsg{err: err}
			}
			m.sendStatus("extracting formats with yt-dlp…")
			plMeta, plErr := engine.ProbePlaylist(m.ctx, ytdlp, target.CleanURL, m.config.CookiesBrowser)
			if plErr == nil && plMeta != nil {
				return probePlaylistMsg{meta: plMeta}
			}
		}

		post, res, err := core.ProbeVideo(m.ctx, m.config, target.CleanURL, m.sendStatus)
		if err != nil {
			return probeResultMsg{err: err}
		}
		if post != nil {
			return inspectMsg{target: post}
		}
		portions := engine.ExtractPortions(res.Meta, core.PortionOptions(m.config))
		return probeResultMsg{probeResult: res, portions: portions}
	})
}

// probingKey handles the keys while a link is looked up or a torrent is made.
func (m *Model) probingKey(key string) (_ tea.Cmd, handled bool) {
	if key != "esc" {
		return nil, false
	}
	m.cancelOp()
	m.opSeq++
	m.stage = StageInput
	if m.ExitWhenDone {
		m.fail("cancelled")
	}
	return nil, true
}

// inspected opens the screen for the kind of target the user entered.
func (m *Model) inspected(target *core.TargetInspection) tea.Cmd {
	m.setTarget(target)
	m.promptChoice = 0
	switch target.Type {
	case core.TargetDirect:
		m.stage = StageDirectPrompt

	case core.TargetTorrent:
		m.stage = StageTorrentPrompt

	case core.TargetArchive:
		post := target.ArchivePost
		m.archivePost = post
		if post.WebpageURL != "" {
			system.AddToHistory(post.WebpageURL)
			m.history = inputHistory{items: system.LoadHistory()}
		}
		if len(post.Files) > 1 {
			var names []string
			for _, f := range post.Files {
				names = append(names, f.Name)
			}
			m.offerFiles(" · "+post.Title, names)
			return nil
		}
		m.selectedArchiveFiles = post.Files
		return m.bakeOrAsk(post.Title, "Archive file download", 1)

	case core.TargetVideo:
		m.statusText = "extracting formats with yt-dlp…"
		return m.startProbeVideo(target, true)

	case core.TargetSearch:
		m.stage = StageSearch
		m.browse.category = "all"
		m.browse.focus("content")
		m.browse.input.SetValue(target.SearchQuery)
		m.browse.cursor = 0
		return m.search(target.SearchQuery, 1)

	case core.TargetSeed:
		m.stage = StageSeedPrompt
		m.seedInput.SetValue(target.Target)
		m.seedInput.Focus()
	}
	return nil
}

// probed offers the formats of a video, or takes the one the settings name.
func (m *Model) probed(res *engine.ProbeResult, portions []engine.Portion) tea.Cmd {
	if m.probeResult != nil && m.probeResult.CachedJSONPath != res.CachedJSONPath {
		m.cleanupProbeCache()
	}
	m.probeResult = res
	m.probeHint = engine.JSRuntimeHint(res.Meta)
	m.portions = portions
	m.selectedPortion = 0

	preferred := slices.IndexFunc(portions, func(p engine.Portion) bool {
		switch m.config.PreferQuality {
		case "best":
			return true
		case "audio":
			return p.Kind == engine.PortionKindAudio
		case "1080p":
			return strings.HasPrefix(p.Label, "1080p")
		}
		return false
	})
	if preferred < 0 {
		m.stage = StageSelecting
		return nil
	}
	m.selectedPortion = preferred
	return m.bakeOrAsk(res.Meta.Title, portions[preferred].Label, 1)
}
