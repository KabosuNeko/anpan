package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/anpan/internal/core"
	"github.com/KabosuNeko/anpan/internal/engine"
)

func bakingModel(t *testing.T) Model {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	m := NewModel("test", "", "")
	m.width, m.height = 80, 40
	m.config.Notifications = false
	m.setTarget(&core.TargetInspection{Type: core.TargetDirect, URL: "https://x/first", Name: "first"})
	m.bakeInto("/dl", 1)
	return m
}

func TestQueueRunsLinksOneAfterAnother(t *testing.T) {
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	m := bakingModel(t)
	// Letters that are shortcuts elsewhere must reach the input, and a paste opens it.
	m = send(m, tea.KeyPressMsg{Code: 'a', Text: "a"}, tea.KeyPressMsg{Code: 's', Text: "s"}, enter)
	if len(m.queue) != 0 || !strings.Contains(m.View().Content, "not a link") {
		t.Errorf("queue %v, want plain text to be refused", m.queue)
	}
	m = send(m, tea.PasteMsg{Content: "https://x/second\nhttps://x/third --conf-path=/x"}, enter)
	if len(m.queue) != 2 || !strings.Contains(m.View().Content, "2 waiting") {
		t.Fatalf("queue %v, want both links", m.queue)
	}

	m = send(m, bakeDoneMsg{path: "/dl/first"})
	if m.stage != StageBaking || m.bakeTitle() != "https://x/second" || m.chosenDest != "/dl" {
		t.Fatalf("stage %s, title %q, folder %q; want the second link in the same folder", m.stage, m.bakeTitle(), m.chosenDest)
	}
	m = send(m, bakeDoneMsg{err: errors.New("HTTP 404")}, bakeDoneMsg{path: "/dl/third"})
	if m.stage != StageBaked || m.FinalPath != "/dl" || m.FailedItems != 1 {
		t.Errorf("stage %s, path %q, failed %d", m.stage, m.FinalPath, m.FailedItems)
	}
	if out := m.View().Content; !strings.Contains(out, "https://x/second: HTTP 404") {
		t.Errorf("the failed link is not named:\n%s", out)
	}
}

func TestEscSkipsToTheNextLink(t *testing.T) {
	m := bakingModel(t)
	m.enqueue("https://x/second")
	old := m.opSeq
	m = send(m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.stage != StageBaking || m.bakeTitle() != "https://x/second" {
		t.Fatalf("stage %s, title %q; want the next link", m.stage, m.bakeTitle())
	}
	m = send(m, opMsg{seq: old, msg: bakeDoneMsg{err: errors.New("download cancelled")}})
	if m.stage != StageBaking {
		t.Error("the late result of the cancelled download ended the next one")
	}
	m = send(m, opMsg{seq: m.opSeq, msg: bakeDoneMsg{err: errors.New("HTTP 500")}})
	if out := m.View().Content; m.stage != StageError || !strings.Contains(out, "first: cancelled") || !strings.Contains(out, "HTTP 500") {
		t.Errorf("stage %s, want both reasons:\n%s", m.stage, out)
	}
}

func TestLinkTypedAtTheEndIsKept(t *testing.T) {
	m := bakingModel(t)
	m = send(m, tea.PasteMsg{Content: "https://x/late"}, bakeDoneMsg{path: "/dl/first"}, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.stage != StageInput || m.urlInput.Value() != "https://x/late" {
		t.Errorf("stage %s, input %q; want the link kept", m.stage, m.urlInput.Value())
	}
}

func TestLinkTypedAtTheEndCanBeContinued(t *testing.T) {
	m := bakingModel(t)
	m.urlInput.SetValue("https://x/first")
	m = send(m, tea.PasteMsg{Content: "https://x/second?id=12"}, bakeDoneMsg{path: "/dl/first"},
		tea.KeyPressMsg{Code: tea.KeyEnter}, tea.KeyPressMsg{Code: '3', Text: "3"})
	if got := m.urlInput.Value(); got != "https://x/second?id=123" {
		t.Errorf("input %q, want the new letter at the end", got)
	}
}

func TestQueueKeepsTheTimeRange(t *testing.T) {
	m := bakingModel(t)
	m.enqueue("https://x/a 01:20-03:45\nhttps://x/b 1:00 - 2:00 https://x/c and more magnet:?xt=urn:btih:x 1-2")
	want := []string{"https://x/a 01:20-03:45", "https://x/b 1:00-2:00", "https://x/c", "magnet:?xt=urn:btih:x"}
	if !slices.Equal(m.queue, want) {
		t.Errorf("queue %q, want %q", m.queue, want)
	}
}

// A signal can end the program between two links; the batch must not take that for the end.
func TestQueueIsNotFinishedBetweenLinks(t *testing.T) {
	m := bakingModel(t)
	m.enqueue("https://x/second")
	if m = send(m, bakeDoneMsg{path: "/dl/first"}); m.Finished() {
		t.Error("finished while the second link runs")
	}
	if m = send(m, bakeDoneMsg{path: "/dl/second"}); !m.Finished() {
		t.Error("not finished after the last link")
	}
}

func TestQueueNamesTheFailedFirstDownload(t *testing.T) {
	for name, target := range map[string]*core.TargetInspection{
		"file.zip": {Type: core.TargetDirect, Filename: "file.zip"},
		"my post":  {Type: core.TargetArchive, ArchivePost: &engine.ArchivePost{Title: "my post"}},
	} {
		m := bakingModel(t)
		m.setTarget(target)
		m.archivePost = target.ArchivePost
		if got := m.bakeTitle(); got != name {
			t.Errorf("title = %q, want %q", got, name)
		}
	}
}

func TestReasonOfPartialFailureIsShown(t *testing.T) {
	partial := bakeDoneMsg{path: "/dl/post", err: &engine.PartialPlaylistError{Failed: 2, Reason: "disk full"}}
	m := send(bakingModel(t), partial)
	if out := m.View().Content; m.stage != StageBaked || !strings.Contains(out, "disk full") {
		t.Errorf("stage %s, want the reason:\n%s", m.stage, out)
	}

	m = bakingModel(t)
	m.enqueue("https://x/second")
	m = send(m, partial, bakeDoneMsg{path: "/dl/second"})
	if out := m.View().Content; !strings.Contains(out, "first: 2 items failed: disk full") {
		t.Errorf("the queue does not give the reason:\n%s", out)
	}
}

func TestReasonIsShownForLongLinks(t *testing.T) {
	m := bakingModel(t)
	m.target.Name = "https://www.youtube.com/playlist?list=PL" + strings.Repeat("x", 32)
	m.enqueue("https://x/second")
	m = send(m, bakeDoneMsg{path: "/dl", err: &engine.PartialPlaylistError{Failed: 2, Reason: "disk full"}}, bakeDoneMsg{path: "/dl/second"})
	if out := m.View().Content; !strings.Contains(out, "disk full") {
		t.Errorf("the link hides the reason:\n%s", out)
	}
}

func TestCtrlCStaysCancelledWhenTheDownloadEnds(t *testing.T) {
	ctrlC := tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	done := bakeDoneMsg{path: "/dl/first"}
	for _, msgs := range [][]tea.Msg{{ctrlC, done}, {done, ctrlC}} {
		if m := send(bakingModel(t), msgs...); !m.Cancelled {
			t.Errorf("%v: not cancelled", msgs)
		}
	}
}

// The program quits a moment after a batch item ends; keys in between must not undo the result.
func TestBatchItemStaysFinished(t *testing.T) {
	m := bakingModel(t)
	m.ExitWhenDone = true
	m = send(m, bakeDoneMsg{path: "/dl/first"}, tea.KeyPressMsg{Code: tea.KeyEnter}, tea.KeyPressMsg{Code: tea.KeyEsc})
	if !m.Finished() || m.FinalPath != "/dl/first" {
		t.Errorf("stage %s, path %q", m.stage, m.FinalPath)
	}
	if m = send(m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}); !m.Cancelled {
		t.Error("ctrl+c was ignored")
	}
}

func TestSeedingIsNotBlamedForAnEarlierDownload(t *testing.T) {
	esc := tea.KeyPressMsg{Code: tea.KeyEsc}
	m := send(bakingModel(t), bakeDoneMsg{path: "/dl/list", err: &engine.PartialPlaylistError{Failed: 2, Reason: "private video"}})
	m.setTarget(&core.TargetInspection{Type: core.TargetTorrent, Name: "torrent"})
	m.bakeInto("/dl", 1)
	m.enqueue("https://x/second")
	m = send(m, bakeSeedingMsg{}, esc)
	if m.stage != StageBaking || m.queueDone != 1 || len(m.queueFailed) != 0 {
		t.Errorf("stage %s, done %d, failed %q", m.stage, m.queueDone, m.queueFailed)
	}
}

func TestEndingTheLastSeedKeepsTheFailures(t *testing.T) {
	m := bakingModel(t)
	m.enqueue("https://x/torrent")
	m = send(m, bakeDoneMsg{err: errors.New("disk full")}, bakeSeedingMsg{}, tea.KeyPressMsg{Code: tea.KeyEsc})
	out := m.View().Content
	if m.stage != StageBaked || m.FinalPath != "/dl" || m.FailedItems != 1 || !strings.Contains(out, "1 failed") || !strings.Contains(out, "first: disk full") {
		t.Errorf("stage %s, path %q, failed %d:\n%s", m.stage, m.FinalPath, m.FailedItems, out)
	}

	// Without a queue there is nothing to count.
	m = send(bakingModel(t), bakeSeedingMsg{}, tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.stage != StageBaked || m.FinalPath != "/dl" || m.FailedItems != 0 {
		t.Errorf("stage %s, path %q, failed %d", m.stage, m.FinalPath, m.FailedItems)
	}
}
