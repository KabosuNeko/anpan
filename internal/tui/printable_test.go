package tui

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"unicode"

	"github.com/KabosuNeko/anpan/internal/core"
	"github.com/KabosuNeko/anpan/internal/engine"
)

// Text from sites must not reach the terminal with its control characters, on any screen.
func TestScreensDropControlCharacters(t *testing.T) {
	evil := "Tiếng Việt 日本 👨‍👩‍👧\x1b]52;c;ZXZpbA==\x07\x1b[2J\x1b[5m\u009b31m\u202egnp"
	colors := regexp.MustCompile(`\x1b\[[0-9;]*m`)
	base := func() Model {
		m := bakingModel(t)
		m.target.Name, m.target.Filename = evil, evil
		m.probeResult = &engine.ProbeResult{Meta: engine.VideoMeta{Title: evil, Uploader: evil}}
		m.playlistMeta = &engine.PlaylistMeta{Title: evil, Uploader: evil}
		m.portions = []engine.Portion{{Label: evil}}
		m.destTargetTitle, m.destTargetSub = evil, evil
		m.seeding.active, m.seeding.name, m.seeding.magnet = true, evil, evil
		m.browse.status, m.probeHint, m.statusText, m.errText, m.latestVersion = evil, evil, evil, evil, evil
		m.FinalPath, m.queueFailed = "/dl/"+evil, []string{evil}
		m.browse.results = []engine.TorrentSearchResult{{Title: evil, Magnet: evil, InfoHash: evil, Category: evil, Source: evil}}
		m.browse.detail = &m.browse.results[0]
		return m
	}
	check := func(name string, m Model) {
		t.Helper()
		out := m.View().Content
		text := colors.ReplaceAllString(out, "")
		bad := func(r rune) bool { return r == '\u202e' || r != '\n' && unicode.IsControl(r) }
		if i := strings.IndexFunc(text, bad); i >= 0 || strings.Contains(out, "\x1b[5m") {
			t.Errorf("%s: control characters reached the terminal", name)
		}
		if name != "input" && !strings.Contains(text, "Tiếng Việt 日本 👨‍👩‍👧") {
			t.Errorf("%s: the text itself is gone:\n%s", name, text)
		}
	}
	for _, stage := range []StageName{StageProbing, StageDirectPrompt, StageTorrentPrompt, StagePlaylistPrompt, StageSelecting, StageDest, StageBaking, StageBaked, StageError, StageSeeding} {
		m := base()
		m.stage = stage
		check(string(stage), m)
	}
	for _, region := range []string{"content", "detail"} {
		m := base()
		m.width = 120
		m.stage, m.browse.region = StageSearch, region
		check("search "+region, m)
	}
	m := base()
	m.stage, m.browse.category = StageSearch, "seeding"
	check("search seeding", m)

	m = bakingModel(t)
	m.setTarget(&core.TargetInspection{Type: core.TargetDirect, URL: "https://x/a", Name: "a"})
	m.bakeInto("/dl", 1)
	check("input", send(m, bakeDoneMsg{err: errors.New(evil)}))
}
