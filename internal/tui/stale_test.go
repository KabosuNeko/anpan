package tui

import (
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/anpan/internal/core"
	"github.com/KabosuNeko/anpan/internal/engine"
)

var (
	keyEsc   = tea.KeyPressMsg{Code: tea.KeyEsc}
	keyEnter = tea.KeyPressMsg{Code: tea.KeyEnter}
)

func staleModel(t *testing.T) Model {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := NewModel("dev", "", t.TempDir())
	m.config.Notifications = false
	m.config.Lyrics = "off"
	m.config.PreferQuality = "best"
	return m
}

func send(m Model, msgs ...tea.Msg) Model {
	for _, msg := range msgs {
		next, _ := m.Update(msg)
		m = next.(Model)
	}
	return m
}

func TestCancelledSeedDoesNotStart(t *testing.T) {
	m := staleModel(t)
	m.stage = StageProbing
	created := m.asOp(func() tea.Msg { return seedCreatedMsg{torrentPath: "/tmp/x.torrent", name: "x"} })
	m = send(m, keyEsc)
	next, cmd := m.Update(created())
	if got := next.(Model); got.seeding.active || got.stage != StageInput || cmd != nil {
		t.Errorf("cancelled seed started: stage=%v active=%v", got.stage, got.seeding.active)
	}
}

func TestCancelledDownloadDoesNotTouchTheNext(t *testing.T) {
	m := staleModel(t)
	m.stage = StageBaking
	done := m.asOp(func() tea.Msg { return bakeDoneMsg{err: errors.New("download cancelled")} })
	m = send(m, keyEsc)
	m.stage = StageBaking
	if m = send(m, done()); m.stage != StageBaking {
		t.Errorf("result of the cancelled download changed the stage to %v", m.stage)
	}
	current := m.asOp(func() tea.Msg { return bakeDoneMsg{path: "/tmp/b.mp4"} })
	if m = send(m, current()); m.stage != StageBaked {
		t.Errorf("result of the running download was dropped, stage = %v", m.stage)
	}
}

func TestEscInBatchRunMovesOn(t *testing.T) {
	m := staleModel(t)
	m.ExitWhenDone = true
	m.stage = StageProbing
	next, cmd := m.Update(keyEsc)
	if !containsQuit(cmd) || next.(Model).Failed != "cancelled" {
		t.Errorf("esc while probing should end this item, got Failed=%q", next.(Model).Failed)
	}

	m.stage = StageBaking
	done := m.asOp(func() tea.Msg { return bakeDoneMsg{err: errors.New("download cancelled")} })
	next, cmd = m.Update(keyEsc)
	if containsQuit(cmd) {
		t.Error("esc must wait for the download to clean up its partial files")
	}
	next, cmd = next.(Model).Update(done())
	if !containsQuit(cmd) || next.(Model).Failed != "download cancelled" {
		t.Errorf("the cancelled download should end this item, got Failed=%q", next.(Model).Failed)
	}
}

func TestSingleVideoAfterPlaylist(t *testing.T) {
	m := staleModel(t)
	m = send(m,
		inspectMsg{target: &core.TargetInspection{Type: core.TargetVideo, CleanURL: "https://youtube.com/playlist?list=1"}},
		probePlaylistMsg{meta: &engine.PlaylistMeta{Title: "L"}},
		keyEnter, keyEnter)
	if !m.isPlaylistMode || m.stage != StageBaking {
		t.Fatalf("playlist should be downloading, stage=%v playlist=%v", m.stage, m.isPlaylistMode)
	}
	m = send(m, bakeProcessingMsg{}, bakeDoneMsg{path: "/tmp/L"}, keyEnter,
		inspectMsg{target: &core.TargetInspection{Type: core.TargetVideo, CleanURL: "https://youtube.com/watch?v=x"}},
		probeResultMsg{probeResult: &engine.ProbeResult{}, portions: []engine.Portion{{Label: "best"}}})
	if m.stage != StageBaking || m.isPlaylistMode || m.processing {
		t.Errorf("stage=%v playlist=%v processing=%v, want a fresh single download", m.stage, m.isPlaylistMode, m.processing)
	}
}

func TestTorrentAfterAudioForgetsTheOldTrack(t *testing.T) {
	m := staleModel(t)
	m.probeResult = &engine.ProbeResult{}
	m.portions = []engine.Portion{{Kind: engine.PortionKindAudio}}
	m.beginTorrentDownload(engine.TorrentSearchResult{Title: "x", Magnet: "magnet:?x"}, false)
	if m.portions != nil || m.probeResult != nil {
		t.Error("state of the previous download must not reach the torrent")
	}
}

func TestSearchAndSeedKeysKeepRunningDownload(t *testing.T) {
	for _, code := range []rune{'f', 'e'} {
		m := staleModel(t)
		m.stage = StageBaking
		ctx := m.ctx
		m = send(m, tea.KeyPressMsg{Code: code, Mod: tea.ModCtrl})
		if m.stage != StageBaking {
			t.Errorf("ctrl+%c left the running download, stage = %v", code, m.stage)
		}
		if send(m, keyEsc); ctx.Err() == nil {
			t.Errorf("esc after ctrl+%c should cancel the download", code)
		}
	}
}
