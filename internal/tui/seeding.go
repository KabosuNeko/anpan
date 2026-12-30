package tui

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/anpan/internal/core"
	"github.com/KabosuNeko/anpan/internal/engine"
	"github.com/KabosuNeko/anpan/internal/system"
	"github.com/KabosuNeko/anpan/internal/units"
)

// seeding is the state of the torrent made from the user's own files.
type seeding struct {
	active   bool
	name     string
	magnet   string
	copyNote string
	progress engine.BakeProgress
	cancel   context.CancelFunc
}

func (m Model) startSeed(targetPath string) tea.Cmd {
	return m.asOp(func() tea.Msg {
		m.background.Add(1)
		defer m.background.Done()
		res, err := engine.CreateTorrent(m.ctx, targetPath, "", nil)
		if err != nil {
			return seedCreatedMsg{err: err}
		}
		name := filepath.Base(targetPath)
		return seedCreatedMsg{
			torrentPath: res.TorrentPath,
			magnet:      res.Magnet,
			name:        name,
		}
	})
}

func (m *Model) startSeedingProcess(torrentPath, dataDir string) tea.Cmd {
	if m.seeding.cancel != nil {
		m.seeding.cancel()
	}
	seedCtx, cancel := context.WithCancel(context.Background())
	m.seeding.cancel = cancel
	m.seeding.progress = engine.BakeProgress{}

	return func() tea.Msg {
		m.background.Add(1)
		defer m.background.Done()
		aria2c, err := engine.FindAria2c()
		if err != nil {
			return seedFailedMsg{err: err}
		}
		handlers := engine.BakeHandlers{
			OnSeedProgress: func(p engine.BakeProgress) {
				m.bridge.Send(seedProgressMsg(p))
			},
		}
		_, err = engine.BakeTorrentSeed(seedCtx, engine.TorrentSeedOptions{
			Aria2cBin:   aria2c,
			TorrentPath: torrentPath,
			OutputDir:   dataDir,
			UploadLimit: m.config.SpeedLimit,
		}, handlers)
		if err != nil && seedCtx.Err() == nil {
			return seedFailedMsg{err: err}
		}
		return nil
	}
}

// seedCreated starts seeding a new torrent.
func (m *Model) seedCreated(msg seedCreatedMsg) tea.Cmd {
	m.seeding.copyNote = copyMagnet(msg.magnet)
	if _, err := engine.FindAria2c(); err != nil {
		m.fail(fmt.Sprintf("torrent created at %s (%s), but aria2c was not found; install aria2c to seed", msg.torrentPath, m.seeding.copyNote))
		return nil
	}
	m.seeding.active = true
	m.seeding.name = msg.name
	m.seeding.magnet = msg.magnet
	m.stage = StageSeeding
	m.notify("✓ Seeding started: " + msg.name)
	return m.startSeedingProcess(msg.torrentPath, filepath.Dir(msg.torrentPath))
}

func (m *Model) openSeedPrompt() {
	m.stage = StageSeedPrompt
	m.seedInput.Reset()
	m.seedInput.Focus()
}

// seedPromptKey handles the keys of the input for the path to seed.
func (m *Model) seedPromptKey(key string) (_ tea.Cmd, handled bool) {
	switch key {
	case "esc":
		m.stage = StageInput
	case "enter":
		val := strings.TrimSpace(m.seedInput.Value())
		if val == "" {
			return nil, true
		}
		clean := core.CleanLocalPath(val)
		if _, err := os.Stat(clean); err != nil {
			m.fail("Seed target not found: " + clean)
			return nil, true
		}
		m.stage = StageProbing
		m.statusText = "creating .torrent and seeding…"
		return tea.Batch(m.spinner.Tick, m.startSeed(clean)), true
	default:
		return nil, false
	}
	return nil, true
}

// seedingKey handles the keys while a torrent is seeded.
func (m *Model) seedingKey(key string) (_ tea.Cmd, handled bool) {
	switch key {
	case "esc":
		if m.seeding.cancel != nil {
			m.seeding.cancel()
		}
		m.seeding.active = false
		m.stage = StageInput
	case "y", "Y":
		if m.seeding.magnet != "" {
			m.seeding.copyNote = copyMagnet(m.seeding.magnet)
		}
	default:
		return nil, false
	}
	return nil, true
}

func (m Model) seedPromptView(width int) string {
	m.seedInput.SetWidth(width - 8)
	info := styleDim.Render("Enter local file or folder path. A .torrent and magnet link will be generated.")
	return centered(width, info) + "\n\n" + RenderTrayInput("seed file or directory", width, m.seedInput.View(), "seed", strings.TrimSpace(m.seedInput.Value()) == "")
}

func (m Model) seedingView(width int) string {
	return centered(width, strings.Join([]string{
		styleRegular.Render(units.Truncate(cmp.Or(m.seeding.name, "Seeding Active"), width)),
		styleSuccess.Render(seedStats(m.seeding.progress)),
		styleDim.Render(m.seeding.copyNote + " (press y to copy again)"),
	}, "\n\n"))
}

// seedStats is the seeding status line; parts with nothing to show yet are left out.
func seedStats(p engine.BakeProgress) string {
	var parts []string
	if p.Speed > 0 {
		parts = append(parts, units.FormatSpeed(p.Speed)+" UL")
	}
	if p.DownloadedBytes > 0 {
		parts = append(parts, units.FormatBytes(p.DownloadedBytes)+" uploaded")
	}
	parts = append(parts, fmt.Sprintf("%d peers", p.Connections))
	return strings.Join(parts, "  ·  ")
}

// copyMagnet copies magnet and returns the line telling the user whether it worked.
func copyMagnet(magnet string) string {
	if err := system.WriteClipboard(magnet); err != nil {
		return "copy failed: " + err.Error()
	}
	return "Magnet copied to clipboard!"
}
