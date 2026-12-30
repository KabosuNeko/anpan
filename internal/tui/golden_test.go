//go:build !windows

package tui

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/anpan/internal/core"
	"github.com/KabosuNeko/anpan/internal/engine"
	"github.com/KabosuNeko/anpan/internal/system"
)

var (
	updateGolden = flag.Bool("update", false, "rewrite the files in testdata")
	goldenDir, _ = filepath.Abs("testdata")                  // the tests change the working directory
	copyReason   = regexp.MustCompile(`copy failed: [^;)]*`) // depends on the clipboard programs of the computer
	ansiColors   = regexp.MustCompile(`\x1b\[[0-9;]*m`)
)

func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join(goldenDir, name)
	if *updateGolden {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	gotLines, wantLines := strings.Split(got, "\n"), strings.Split(string(data), "\n")
	shown := 0
	for i := range max(len(gotLines), len(wantLines)) {
		var g, w string
		if i < len(gotLines) {
			g = gotLines[i]
		}
		if i < len(wantLines) {
			w = wantLines[i]
		}
		if g != w {
			t.Errorf("%s:%d\n got %s\nwant %s", name, i+1, g, w)
			if shown++; shown == 10 {
				t.Fatal("more differences follow; after an intended change run: go test ./internal/tui -run Golden -update")
			}
		}
	}
}

// screen is one state of the program that the golden tests start from.
type screen struct {
	name  string
	setup func(m *Model)
}

func goldenResults() []engine.TorrentSearchResult {
	results := []engine.TorrentSearchResult{
		{Title: "Alpha (2024) [1080p]", InfoHash: "aa", Magnet: "magnet:?xt=urn:btih:aa", SizeBytes: 5 << 30, Seeders: 900, Leechers: 9, Source: "YTS", Category: "movies"},
		{Title: "Beta - 01 with a very long title that has to be cut somewhere on every screen there is, even on a wide one, no matter what", InfoHash: "bb", Magnet: "magnet:?xt=urn:btih:bb&dn=" + strings.Repeat("b", 100), SizeBytes: 300 << 20, Seeders: 15, Source: "SubsPlease", Category: "anime"},
		{Title: "Gamma", InfoHash: "cc", Magnet: "magnet:?xt=urn:btih:cc", Leechers: 2, Source: "somewhere"},
	}
	for i := range 25 {
		results = append(results, engine.TorrentSearchResult{Title: fmt.Sprintf("Item %d", i), InfoHash: fmt.Sprint(i), Magnet: "magnet:?xt=urn:btih:" + fmt.Sprint(i), SizeBytes: int64(i) << 20, Source: "TPB"})
	}
	return results
}

func goldenScreens() []screen {
	total, zero, seeds, duration := float64(4<<20), float64(0), 7, float64(215)
	video := func(m *Model) {
		m.setTarget(&core.TargetInspection{Type: core.TargetVideo, CleanURL: "https://x/v"})
		m.probeResult = &engine.ProbeResult{Meta: engine.VideoMeta{Title: "A video", Uploader: "Someone", Duration: &duration}}
		m.portions = []engine.Portion{{Label: "1080p · MP4", Kind: engine.PortionKindVideo}, {Label: "720p · MP4", Kind: engine.PortionKindVideo}, {Label: "MP3", Kind: engine.PortionKindAudio}}
	}
	selecting := func(m *Model) { video(m); m.stage = StageSelecting }
	archive := func(m *Model) {
		post := &engine.ArchivePost{Title: "A post", Service: "site"}
		for i := range 30 {
			post.Files = append(post.Files, engine.ArchiveFile{Name: fmt.Sprintf("file-%d.jpg", i+1)})
		}
		*m = send(*m, inspectMsg{target: &core.TargetInspection{Type: core.TargetArchive, ArchivePost: post}})
	}
	torrent := func(m *Model) {
		*m = send(*m, inspectMsg{target: &core.TargetInspection{Type: core.TargetTorrent, Target: "magnet:?xt=a", Name: "A torrent"}})
	}
	torrentFiles := func(m *Model) {
		torrent(m)
		*m = send(*m, torrentFilesMsg{files: []engine.TorrentFile{{Index: 1, Path: "A torrent/e1.mkv", Size: 1 << 30}, {Index: 2, Path: "A torrent/" + strings.Repeat("sub/", 15) + "e2.mkv", Size: 5}}})
	}
	dest := func(m *Model) { torrent(m); m.promptDest("A torrent", "BitTorrent") }
	baking := func(p engine.BakeProgress) func(m *Model) {
		return func(m *Model) { torrent(m); m.bakeInto("/dl", 1); m.bakingProgress = p }
	}
	queued := func(m *Model) {
		baking(engine.BakeProgress{DownloadedBytes: 1 << 20, TotalBytes: &total})(m)
		m.queue, m.queueDone, m.queueFailed = []string{"https://x/2", "https://x/3"}, 1, []string{"https://x/1: gone"}
	}
	settings := func(tab, index int) func(m *Model) {
		return func(m *Model) { m.stage, m.settingsTab, m.settingsIndex = StageSettings, tab, index }
	}
	search := func(region string) func(m *Model) {
		return func(m *Model) { goldenSearch(m, region) }
	}
	return []screen{
		{"input", func(m *Model) {}},
		{"input-clipboard", func(m *Model) { m.clipboardURL = "https://x/clip"; m.urlInput.SetValue("typed") }},
		{"input-update", func(m *Model) { m.latestVersion, m.updateHint = "9.9.9", "run: anpan update" }},
		{"probing", func(m *Model) { m.stage, m.statusText = StageProbing, "probing target…" }},
		{"probing-batch", func(m *Model) { m.stage, m.ExitWhenDone = StageProbing, true }},
		{"direct", func(m *Model) {
			*m = send(*m, inspectMsg{target: &core.TargetInspection{Type: core.TargetDirect, URL: "https://x/a.zip", Filename: "a.zip"}})
		}},
		{"direct-cancel", func(m *Model) {
			*m = send(*m, inspectMsg{target: &core.TargetInspection{Type: core.TargetDirect, URL: "https://x/a.zip", Filename: "a.zip"}})
			m.promptChoice = 1
		}},
		{"direct-noask", func(m *Model) {
			m.config.AskSaveDir = false
			*m = send(*m, inspectMsg{target: &core.TargetInspection{Type: core.TargetDirect, URL: "https://x/a.zip", Filename: "a.zip"}})
		}},
		{"direct-outdir", func(m *Model) {
			m.initialOutDir = "/flag"
			*m = send(*m, inspectMsg{target: &core.TargetInspection{Type: core.TargetDirect, URL: "https://x/a.zip", Filename: "a.zip"}})
		}},
		{"torrent", torrent},
		{"torrent-files", func(m *Model) { torrent(m); m.promptChoice = 1 }},
		{"torrent-cancel", func(m *Model) { torrent(m); m.promptChoice = 2 }},
		{"torrent-noask", func(m *Model) { m.config.AskSaveDir = false; torrent(m) }},
		{"playlist", func(m *Model) {
			video(m)
			*m = send(*m, probePlaylistMsg{meta: &engine.PlaylistMeta{Title: "A list", Uploader: "Someone", TrackCount: 12}})
		}},
		{"playlist-single", func(m *Model) {
			video(m)
			*m = send(*m, probePlaylistMsg{meta: &engine.PlaylistMeta{Title: "A list", Uploader: "Someone", TrackCount: 12}})
			m.promptChoice = 1
		}},
		{"select-video", selecting},
		{"select-video-last", func(m *Model) { selecting(m); m.selectedPortion, m.probeHint = 2, "install deno" }},
		{"select-video-noask", func(m *Model) { selecting(m); m.config.AskSaveDir = false }},
		{"select-archive", archive},
		{"select-archive-one", func(m *Model) { archive(m); m.selectedPortion = 25 }},
		{"select-archive-picked", func(m *Model) { archive(m); m.selectedPortion, m.picked = 2, map[int]bool{1: true, 2: true} }},
		{"select-archive-noask", func(m *Model) { archive(m); m.config.AskSaveDir = false }},
		{"select-torrent", torrentFiles},
		{"select-torrent-one", func(m *Model) { torrentFiles(m); m.selectedPortion = 2 }},
		{"select-torrent-noask", func(m *Model) { torrentFiles(m); m.config.AskSaveDir = false; m.selectedPortion = 1 }},
		{"dest", dest},
		{"dest-last", func(m *Model) { dest(m); m.destIndex = 3 }},
		{"dest-from-formats", func(m *Model) { selecting(m); m.promptDest("A video", "1080p") }},
		{"dest-custom", func(m *Model) { dest(m); m.isCustomDest = true; m.destInput.SetValue("/data"); m.destInput.Focus() }},
		{"baking-start", baking(engine.BakeProgress{TotalParts: 1})},
		{"baking", baking(engine.BakeProgress{DownloadedBytes: 1 << 20, TotalBytes: &total, Speed: 2048, ETA: 90, Part: 1, TotalParts: 2})},
		{"baking-peers", baking(engine.BakeProgress{DownloadedBytes: 1 << 20, TotalBytes: &total, Connections: 5, Seeders: &seeds})},
		{"baking-playlist", baking(engine.BakeProgress{DownloadedBytes: 1 << 20, Speed: 2048, PlaylistItem: 2, PlaylistTotal: 9})},
		{"baking-files", baking(engine.BakeProgress{FilesDone: 3, FilesTotal: 9, Fraction: 0.5, Speed: 10})},
		{"baking-unknown", baking(engine.BakeProgress{TotalBytes: &zero})},
		{"baking-noaria", func(m *Model) { m.config.Aria2c = false; baking(engine.BakeProgress{DownloadedBytes: 5})(m) }},
		{"baking-processing", func(m *Model) { baking(engine.BakeProgress{})(m); m.processing = true }},
		{"baking-seeding", func(m *Model) {
			baking(engine.BakeProgress{DownloadedBytes: 9 << 20, Speed: 2048, Connections: 3})(m)
			m.postSeeding = true
		}},
		{"baking-batch", func(m *Model) { baking(engine.BakeProgress{})(m); m.ExitWhenDone = true }},
		{"queue", queued},
		{"queue-seeding", func(m *Model) { queued(m); m.queue, m.postSeeding = nil, true }},
		{"queue-adding", func(m *Model) {
			queued(m)
			m.addingLink = true
			m.queueInput.SetValue("https://x/4")
			m.queueInput.Focus()
		}},
		{"queue-adding-text", func(m *Model) { queued(m); m.addingLink = true; m.queueInput.SetValue("nope"); m.queueInput.Focus() }},
		{"queue-note", func(m *Model) { queued(m); m.queueNote = "not a link" }},
		{"baked", func(m *Model) {
			m.stage, m.FinalPath = StageBaked, "/dl/a.zip"
			m.queueInput.SetValue("https://x/late")
		}},
		{"baked-partial", func(m *Model) {
			m.stage, m.FinalPath, m.FailedItems, m.partialErr = StageBaked, "/dl", 2, errors.New("disk full")
			m.latestVersion = "9.9.9"
		}},
		{"baked-failures", func(m *Model) {
			m.stage, m.FinalPath, m.FailedItems = StageBaked, "/dl", 7
			m.queueFailed = []string{"1: a", "2: b", "3: c", "4: d", "5: e", "6: f", "7: " + strings.Repeat("long ", 40)}
		}},
		{"error", func(m *Model) {
			torrent(m)
			m.stage, m.errText = StageError, strings.Repeat("something went wrong ", 8)
		}},
		{"seed-prompt", func(m *Model) { m.stage = StageSeedPrompt; m.seedInput.Focus() }},
		{"seed-prompt-missing", func(m *Model) { m.stage = StageSeedPrompt; m.seedInput.SetValue("/no/such/file"); m.seedInput.Focus() }},
		{"seed-prompt-ok", func(m *Model) { m.stage = StageSeedPrompt; m.seedInput.SetValue("."); m.seedInput.Focus() }},
		{"seeding", func(m *Model) {
			m.stage, m.seedingActive, m.seedingName, m.seedingMagnet = StageSeeding, true, "my files", "magnet:?xt=s"
			m.seedingProgress = engine.BakeProgress{DownloadedBytes: 9 << 20, Speed: 2048, Connections: 3}
			m.seedingCopyNote = "Magnet copied to clipboard!"
		}},
		{"seeding-unnamed", func(m *Model) { m.stage = StageSeeding }},
		{"settings-general", settings(0, 0)},
		{"settings-dir", settings(0, 1)},
		{"settings-dir-edit", func(m *Model) {
			settings(0, 1)(m)
			m.editingDir = true
			m.settingsDir.SetValue("/data")
			m.settingsDir.Focus()
		}},
		{"settings-dir-edit-empty", func(m *Model) { settings(0, 1)(m); m.editingDir = true; m.settingsDir.Focus() }},
		{"settings-theme", settings(0, 2)},
		{"settings-video", settings(1, 6)},
		{"settings-audio", settings(2, 1)},
		{"settings-torrent", settings(3, 1)},
		{"search-input", search("search")},
		{"search-input-query", func(m *Model) { goldenSearch(m, "search"); m.browseInput.SetValue("frieren") }},
		{"search-input-magnet", func(m *Model) { goldenSearch(m, "search"); m.browseInput.SetValue("magnet:?xt=q") }},
		{"search-input-history", func(m *Model) { goldenSearch(m, "search"); m.searchHistory.items = []string{"new", "old"} }},
		{"search-content", search("content")},
		{"search-content-noask", func(m *Model) { goldenSearch(m, "content"); m.config.AskSaveDir = false }},
		{"search-content-middle", func(m *Model) { goldenSearch(m, "content"); m.browseCursor, m.browsePage = 14, 3 }},
		{"search-content-last", func(m *Model) { goldenSearch(m, "content"); m.browseCursor = 27; m.browseInput.SetValue("frieren") }},
		{"search-content-filter", func(m *Model) { goldenSearch(m, "content"); m.browseMinSeeds, m.browseCursor = 5, 1 }},
		{"search-content-sort", func(m *Model) { goldenSearch(m, "content"); m.browseSort = "odd"; m.browseStatus = "note" }},
		{"search-content-many", func(m *Model) {
			goldenSearch(m, "content")
			for range 40 {
				m.browseResults = append(m.browseResults, m.browseResults[2:28]...)
			}
		}},
		{"search-content-empty", func(m *Model) { goldenSearch(m, "content"); m.browseResults = nil }},
		{"search-content-none", func(m *Model) {
			goldenSearch(m, "content")
			m.browseResults = nil
			m.browseInput.SetValue("nothing like it")
		}},
		{"search-content-searching", func(m *Model) { goldenSearch(m, "content"); m.browseSearching = true }},
		{"search-sidebar", search("sidebar")},
		{"search-sidebar-last", func(m *Model) { goldenSearch(m, "sidebar"); m.browseCategory = "games" }},
		{"search-sidebar-unknown", func(m *Model) { goldenSearch(m, "sidebar"); m.browseCategory = "odd" }},
		{"search-detail", func(m *Model) { goldenSearch(m, "detail"); m.browseDetail = &m.browseResults[1]; m.browseCursor = 1 }},
		{"search-detail-bare", func(m *Model) { goldenSearch(m, "detail"); m.browseDetail = &engine.TorrentSearchResult{Title: "Bare"} }},
		{"search-seeding-off", func(m *Model) { goldenSearch(m, "content"); m.browseCategory = "seeding" }},
		{"search-seeding", func(m *Model) {
			goldenSearch(m, "sidebar")
			m.browseCategory, m.seedingActive, m.seedingName, m.seedingMagnet = "seeding", true, "my files", "magnet:?xt=s"
			m.seedingProgress = engine.BakeProgress{DownloadedBytes: 9 << 20, Speed: 2048, Connections: 3}
		}},
	}
}

func goldenSearch(m *Model, region string) {
	m.stage, m.browseRegion, m.browseCategory, m.browseResults = StageSearch, region, "all", goldenResults()
	if region == "search" {
		m.browseInput.Focus()
	}
}

// goldenModel builds s from nothing, so that no case sees what another one saved.
func goldenModel(t *testing.T, home string, s screen) Model {
	t.Helper()
	if err := os.RemoveAll(filepath.Join(home, ".config")); err != nil {
		t.Fatal(err)
	}
	m := NewModel("1.0.0", "", "")
	m.config.Notifications = false
	m.config.Lyrics = "off"
	s.setup(&m)
	return m
}

func goldenHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", "") // no clipboard, notifications or aria2c of this computer
	work := filepath.Join(home, "work")
	if err := os.Mkdir(work, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(work)
	t.Cleanup(func() { ApplyTheme("bakery") })
	return home
}

func goldenState(m Model) []string {
	target := "none"
	if m.target != nil {
		target = fmt.Sprintf("%s %s%s %v", m.target.Type, m.target.Target, m.target.URL, m.target.SelectFiles)
	}
	var portions, archiveFiles []string
	for _, p := range m.portions {
		portions = append(portions, p.Label)
	}
	for _, f := range m.selectedArchiveFiles {
		archiveFiles = append(archiveFiles, f.Name)
	}
	detail := "none"
	if m.browseDetail != nil {
		detail = m.browseDetail.Title
	}
	first := "none"
	if len(m.browseResults) > 0 {
		first = m.browseResults[0].Title
	}
	return []string{
		fmt.Sprintf("stage=%s", m.stage),
		fmt.Sprintf("status=%s", m.statusText),
		fmt.Sprintf("err=%s", m.errText),
		fmt.Sprintf("url=%q %t", m.urlInput.Value(), m.urlInput.Focused()),
		fmt.Sprintf("history=%d %q", m.history.pos, m.history.items),
		fmt.Sprintf("target=%s", target),
		fmt.Sprintf("probed=%t", m.probeResult != nil),
		fmt.Sprintf("playlist=%t", m.isPlaylistMode),
		fmt.Sprintf("portions=%q", portions),
		fmt.Sprintf("archive=%q", archiveFiles),
		fmt.Sprintf("portion=%d", m.selectedPortion),
		fmt.Sprintf("picked=%v", m.picked),
		fmt.Sprintf("choice=%d", m.promptChoice),
		fmt.Sprintf("dest=%d %t %q %q", m.destIndex, m.isCustomDest, m.destTargetTitle, m.destTargetSub),
		fmt.Sprintf("destInput=%q %t", m.destInput.Value(), m.destInput.Focused()),
		fmt.Sprintf("chosen=%s", m.chosenDest),
		fmt.Sprintf("progress=%+v %t %t", m.bakingProgress.TotalParts, m.processing, m.postSeeding),
		fmt.Sprintf("queue=%q %d %q", m.queue, m.queueDone, m.queueFailed),
		fmt.Sprintf("adding=%t %q %t %s", m.addingLink, m.queueInput.Value(), m.queueInput.Focused(), m.queueNote),
		fmt.Sprintf("settings=%d %d %t", m.settingsTab, m.settingsIndex, m.editingDir),
		fmt.Sprintf("settingsDir=%q %t", m.settingsDir.Value(), m.settingsDir.Focused()),
		fmt.Sprintf("config=%+v", m.config),
		fmt.Sprintf("category=%s", m.browseCategory),
		fmt.Sprintf("region=%s", m.browseRegion),
		fmt.Sprintf("search=%q %t", m.browseInput.Value(), m.browseInput.Focused()),
		fmt.Sprintf("searchHistory=%d %q", m.searchHistory.pos, m.searchHistory.items),
		fmt.Sprintf("results=%d %s", len(m.browseResults), first),
		fmt.Sprintf("cursor=%d", m.browseCursor),
		fmt.Sprintf("page=%d", m.browsePage),
		fmt.Sprintf("sort=%s", m.browseSort),
		fmt.Sprintf("searching=%t %d", m.browseSearching, m.searchSeq),
		fmt.Sprintf("note=%s", m.browseStatus),
		fmt.Sprintf("detail=%s", detail),
		fmt.Sprintf("minSeeds=%d", m.browseMinSeeds),
		fmt.Sprintf("seed=%q %t", m.seedInput.Value(), m.seedInput.Focused()),
		fmt.Sprintf("seeding=%t %s %s %s", m.seedingActive, m.seedingName, m.seedingMagnet, m.seedingCopyNote),
		fmt.Sprintf("final=%s %d %v", m.FinalPath, m.FailedItems, m.partialErr),
		fmt.Sprintf("ended=%t %s", m.Cancelled, m.Failed),
		fmt.Sprintf("op=%d", m.opSeq),
		fmt.Sprintf("version=%s %s", m.latestVersion, m.updateHint),
		fmt.Sprintf("urlWidth=%d", m.urlInput.Width()),
	}
}

// goldenStep sends msg and describes everything it changed.
func goldenStep(home string, m Model, msg tea.Msg) string {
	seedStopped := false
	m.seedingCancel = func() { seedStopped = true }
	before, ctx := goldenState(m), m.ctx
	next, cmd := m.Update(msg)
	after := next.(Model)
	var changes []string
	for i, s := range goldenState(after) {
		if s != before[i] {
			name, _, _ := strings.Cut(s, "=")
			if name == "config" {
				for _, f := range diffFields(before[i], s) {
					changes = append(changes, "config."+f)
				}
				continue
			}
			changes = append(changes, s)
		}
	}
	if ctx.Err() != nil {
		changes = append(changes, "ctx cancelled")
	}
	if seedStopped {
		changes = append(changes, "seed stopped")
	}
	if key, ok := msg.(tea.KeyPressMsg); ok && key.String() == "ctrl+c" {
		changes = append(changes, fmt.Sprintf("quit=%t", containsQuit(cmd)))
	} else if cmd != nil {
		changes = append(changes, "cmd")
	}
	after.seedingCancel = nil
	after.Stop()
	ApplyTheme("bakery")
	out := strings.ReplaceAll(strings.Join(changes, "; "), home, "~")
	return copyReason.ReplaceAllString(out, "copy failed")
}

func goldenKeys() []tea.KeyPressMsg {
	var keys []tea.KeyPressMsg
	for _, code := range []rune{tea.KeyEsc, tea.KeyEnter, tea.KeyTab, tea.KeyUp, tea.KeyDown, tea.KeyLeft, tea.KeyRight, tea.KeyPgUp, tea.KeyPgDown, tea.KeyHome, tea.KeyEnd, tea.KeyBackspace} {
		keys = append(keys, tea.KeyPressMsg{Code: code})
	}
	keys = append(keys, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	for _, code := range "cdefjksu" {
		keys = append(keys, tea.KeyPressMsg{Code: code, Mod: tea.ModCtrl})
	}
	for _, code := range "acdDfFhiIlnoOpsyYz[]<>/12345" {
		keys = append(keys, tea.KeyPressMsg{Code: code, Text: string(code)})
	}
	return keys
}

func TestKeysGolden(t *testing.T) {
	home := goldenHome(t)
	var out strings.Builder
	for _, s := range goldenScreens() {
		fmt.Fprintf(&out, "== %s\n", s.name)
		for _, key := range goldenKeys() {
			if effect := goldenStep(home, goldenModel(t, home, s), key); effect != "" {
				fmt.Fprintf(&out, "%s: %s\n", key, effect)
			}
		}
	}
	checkGolden(t, "keys.txt", out.String())
}

func TestMessagesGolden(t *testing.T) {
	home := goldenHome(t)
	duration := float64(215)
	formats := []engine.Portion{{Label: "2160p · MP4", Kind: engine.PortionKindVideo}, {Label: "1080p · MP4", Kind: engine.PortionKindVideo}, {Label: "MP3", Kind: engine.PortionKindAudio}}
	probed := probeResultMsg{probeResult: &engine.ProbeResult{Meta: engine.VideoMeta{Title: "New video", Duration: &duration}}, portions: formats}
	screens := map[string]screen{}
	for _, s := range goldenScreens() {
		screens[s.name] = s
	}
	prefer := func(quality string, ask bool) func(m *Model) {
		return func(m *Model) { m.stage, m.config.PreferQuality, m.config.AskSaveDir = StageProbing, quality, ask }
	}
	inspect := func(target core.TargetInspection) tea.Msg { return inspectMsg{target: &target} }
	post := func(files int) *engine.ArchivePost {
		return &engine.ArchivePost{Title: "New post", WebpageURL: "https://x/post", Files: make([]engine.ArchiveFile, files)}
	}
	boom := errors.New("boom")
	var out strings.Builder
	for _, tc := range []struct {
		name string
		from any // the name of a screen or a setup
		msg  tea.Msg
	}{
		{"window", "input", tea.WindowSizeMsg{Width: 50, Height: 20}},
		{"window wide", "input", tea.WindowSizeMsg{Width: 200, Height: 20}},
		{"window tiny", "input", tea.WindowSizeMsg{Width: 5, Height: 5}},
		{"paste", "input", tea.PasteMsg{Content: "https://x/p"}},
		{"paste while baking", "baking", tea.PasteMsg{Content: "https://x/p"}},
		{"paste into search", "search-input", tea.PasteMsg{Content: "p"}},
		{"paste beside search", "search-content", tea.PasteMsg{Content: "p"}},
		{"paste into dest", "dest-custom", tea.PasteMsg{Content: "p"}},
		{"paste into dest list", "dest", tea.PasteMsg{Content: "p"}},
		{"paste into settings", "settings-dir-edit", tea.PasteMsg{Content: "p"}},
		{"paste into seed", "seed-prompt", tea.PasteMsg{Content: "p"}},
		{"old operation", "baking", opMsg{seq: 99, msg: bakeDoneMsg{path: "/dl/x"}}},
		{"operation", "baking", opMsg{seq: 0, msg: bakeDoneMsg{path: "/dl/x"}}},
		{"update", "input", updateCheckMsg{latestVersion: "9", hint: "h"}},
		{"processing", "baking", bakeProcessingMsg{}},
		{"seeding", "baking", bakeSeedingMsg{TotalParts: 5}},
		{"progress", "baking-processing", bakeProgressMsg{TotalParts: 5}},
		{"status", "probing", statusMsg("s")},
		{"late status", "input", statusMsg("s")},
		{"inspect error", "probing", inspectMsg{err: boom}},
		{"inspect direct", "probing", inspect(core.TargetInspection{Type: core.TargetDirect, URL: "https://x/a"})},
		{"inspect torrent", "probing", inspect(core.TargetInspection{Type: core.TargetTorrent, Target: "magnet:?"})},
		{"inspect video", "probing", inspect(core.TargetInspection{Type: core.TargetVideo, CleanURL: "https://x/v"})},
		{"inspect search", "select-archive", inspect(core.TargetInspection{Type: core.TargetSearch, SearchQuery: "q"})},
		{"inspect seed", "probing", inspect(core.TargetInspection{Type: core.TargetSeed, Target: "/s"})},
		{"inspect post", "probing", inspect(core.TargetInspection{Type: core.TargetArchive, ArchivePost: post(2)})},
		{"inspect post of one", "probing", inspect(core.TargetInspection{Type: core.TargetArchive, ArchivePost: post(1)})},
		{"inspect post of one, no question", func(m *Model) { m.config.AskSaveDir = false }, inspect(core.TargetInspection{Type: core.TargetArchive, ArchivePost: post(1)})},
		{"inspect no post", "probing", inspect(core.TargetInspection{Type: core.TargetArchive})},
		{"results", func(m *Model) { goldenSearch(m, "content"); m.browseCursor = 9 }, searchResultsMsg{results: goldenResults()[2:5]}},
		{"results of page", "search-content-middle", searchResultsMsg{results: goldenResults()[2:5]}},
		{"no results", "search-content", searchResultsMsg{}},
		{"no more pages", "search-content-middle", searchResultsMsg{}},
		{"search error", "search-content", searchResultsMsg{err: boom}},
		{"page error", "search-content-middle", searchResultsMsg{err: boom}},
		{"old results", "search-content", searchResultsMsg{seq: 9}},
		{"toast", "search-content-sort", toastClearMsg{}},
		{"seed error", "probing", seedCreatedMsg{err: boom}},
		{"seed without aria2c", "probing", seedCreatedMsg{torrentPath: "/t", magnet: "m", name: "n"}},
		{"seed failed", "seeding", seedFailedMsg{err: boom}},
		{"seed failed late", "input", seedFailedMsg{err: boom}},
		{"seed progress", "seeding", seedProgressMsg{}},
		{"files error", "probing", torrentFilesMsg{err: boom}},
		{"files", "torrent", torrentFilesMsg{files: []engine.TorrentFile{{Path: "A torrent/" + strings.Repeat("d/", 40) + "a", Size: 5}, {Path: "b"}}}},
		{"playlist", "select-video", probePlaylistMsg{meta: &engine.PlaylistMeta{}}},
		{"probe error", "probing", probeResultMsg{err: boom}},
		{"probe", prefer("ask", true), probed},
		{"probe best", prefer("best", true), probed},
		{"probe best, no question", prefer("best", false), probed},
		{"probe audio", prefer("audio", false), probed},
		{"probe 1080p", prefer("1080p", true), probed},
		{"probe unknown quality", prefer("odd", false), probed},
		{"probe without formats", prefer("best", true), probeResultMsg{probeResult: &engine.ProbeResult{}}},
		{"done", "baking", bakeDoneMsg{path: "/dl/x"}},
		{"failed", "baking", bakeDoneMsg{err: boom}},
		{"partly done", "baking", bakeDoneMsg{path: "/dl", err: &engine.PartialPlaylistError{Failed: 2, Reason: "r"}}},
		{"done, more waiting", "queue", bakeDoneMsg{path: "/dl/x"}},
		{"failed, more waiting", "queue", bakeDoneMsg{err: boom}},
		{"last done", "queue-seeding", bakeDoneMsg{path: "/dl/x"}},
		{"last failed", "queue-seeding", bakeDoneMsg{err: boom}},
		{"done in batch", "baking-batch", bakeDoneMsg{path: "/dl/x"}},
		{"failed in batch", "baking-batch", bakeDoneMsg{err: boom}},
	} {
		var s screen
		switch from := tc.from.(type) {
		case string:
			s = screens[from]
		case func(*Model):
			s.setup = from
		}
		m := goldenModel(t, home, s)
		fmt.Fprintf(&out, "%s: %s\n", tc.name, goldenStep(home, m, tc.msg))
	}
	checkGolden(t, "messages.txt", out.String())
}

func TestViewsGolden(t *testing.T) {
	home := goldenHome(t)
	var out strings.Builder
	for _, s := range goldenScreens() {
		widths := []int{40, 60, 100}
		if strings.HasPrefix(s.name, "search-") {
			widths = append(widths, 130)
		}
		for _, width := range widths {
			m := goldenModel(t, home, s)
			m.width, m.height = width, 30
			view := m.View()
			// The hash covers every width and the colors, the text shows what a screen looks like.
			hash := fnv.New32a()
			hash.Write([]byte(view.Content))
			fmt.Fprintf(&out, "== %s, width %d, altscreen %t, hash %08x\n", s.name, width, view.AltScreen, hash.Sum32())
			if width != 60 {
				continue
			}
			for l := range strings.SplitSeq(ansiColors.ReplaceAllString(view.Content, ""), "\n") {
				if l = strings.TrimRight(l, " "); l != "" {
					out.WriteString(l + "\n")
				}
			}
		}
	}
	checkGolden(t, "views.txt", out.String())
}

// Every setting is stepped through all its values in both directions, also from a value it does not offer.
func TestSettingsGolden(t *testing.T) {
	home := goldenHome(t)
	var out strings.Builder
	for _, tab := range SettingCategories {
		fmt.Fprintf(&out, "== %s, %s\n", tab.Title, tab.ShortTitle)
		for _, item := range tab.Items {
			load := func(value string) system.AnpanConfig { // the settings are named as in config.json
				cfg := system.DefaultConfig()
				if err := json.Unmarshal([]byte(`{"`+item.Key+`":`+value+`}`), &cfg); err != nil {
					return system.DefaultConfig() // a switch or a number
				}
				return cfg
			}
			fmt.Fprintf(&out, "%s, %q\n", item.Key, item.Label)
			for _, start := range []string{"null", `"odd"`, "5"} {
				for _, dir := range []int{1, -1} {
					cfg := load(start)
					fmt.Fprintf(&out, "  from %s, step %+d: %s", start, dir, FormatSettingVal(item.Key, cfg))
					for range 7 {
						before := fmt.Sprintf("%+v", cfg)
						CycleConfig(&cfg, item.Key, dir)
						if changed := diffFields(before, fmt.Sprintf("%+v", cfg)); len(changed) != 1 {
							t.Errorf("%s changed %v", item.Key, changed)
						}
						fmt.Fprintf(&out, " > %s", FormatSettingVal(item.Key, cfg))
						if item.Key == "colorTheme" {
							fmt.Fprintf(&out, " (%v)", colorBreadCrust)
						}
					}
					out.WriteString("\n")
				}
			}
		}
	}
	checkGolden(t, "settings.txt", strings.ReplaceAll(out.String(), home, "~"))
}

// diffFields returns the fields of a struct printed with %+v that differ.
func diffFields(before, after string) []string {
	old := strings.Fields(before)
	var changed []string
	for i, f := range strings.Fields(after) {
		if i >= len(old) || f != old[i] {
			changed = append(changed, f)
		}
	}
	return changed
}
