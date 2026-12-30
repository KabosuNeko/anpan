package tui

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/KabosuNeko/anpan/internal/core"
	"github.com/KabosuNeko/anpan/internal/engine"
	"github.com/KabosuNeko/anpan/internal/system"
)

func TestAppHistoryNavigation(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("HOMEDRIVE", "")
	t.Setenv("HOMEPATH", "")

	system.AddToHistory("https://example.com/first")
	system.AddToHistory("https://example.com/second")

	m := NewModel("0.0.0-test", "", "")
	m.urlInput.SetValue("typed-text")

	// Press Up: should remember typed-text and show most recent history
	upMsg := tea.KeyPressMsg{Code: tea.KeyUp}
	newM, _ := m.Update(upMsg)
	model := newM.(Model)

	if model.urlInput.Value() == "typed-text" {
		t.Errorf("Expected history item after pressing Up, got %s", model.urlInput.Value())
	}

	// Press Down: should restore typed-text
	downMsg := tea.KeyPressMsg{Code: tea.KeyDown}
	newM2, _ := model.Update(downMsg)
	model2 := newM2.(Model)

	if model2.urlInput.Value() != "typed-text" {
		t.Errorf("Expected restored draftInput 'typed-text', got %s", model2.urlInput.Value())
	}
}

func TestHistoryKeysInBothInputs(t *testing.T) {
	up, down := tea.KeyPressMsg{Code: tea.KeyUp}, tea.KeyPressMsg{Code: tea.KeyDown}
	typed := tea.KeyPressMsg{Code: 'x', Text: "x"}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())

	link := NewModel("test", "", "")
	search := NewModel("test", "", "")
	search.stage = StageSearch
	for name, tc := range map[string]struct {
		m      Model
		input  func(*Model) *textinput.Model
		submit func(m *Model, text string)
	}{
		"link": {link, func(m *Model) *textinput.Model { return &m.urlInput }, func(m *Model, text string) {
			m.beginInspect(text)
			m.stage = StageInput
		}},
		"search": {search, func(m *Model) *textinput.Model { return &m.browse.input }, func(m *Model, text string) {
			m.browse.region = "search"
			m.browse.input.SetValue(text)
			*m = press(t, *m, tea.KeyPressMsg{Code: tea.KeyEnter}, tea.KeyPressMsg{Code: '/', Text: "/"})
		}},
	} {
		m := tc.m
		tc.input(&m).SetValue("draft")
		if m = press(t, m, up, down); tc.input(&m).Value() != "draft" {
			t.Errorf("%s: an empty history changed the input to %q", name, tc.input(&m).Value())
		}
		tc.submit(&m, "old")
		tc.submit(&m, "new")
		tc.input(&m).Focus()
		tc.input(&m).SetValue("draft")
		for i, step := range []struct {
			key  tea.KeyPressMsg
			want string
		}{
			{down, "draft"}, {up, "new"}, {up, "old"}, {up, "old"}, {down, "new"}, {down, "draft"}, {down, "draft"},
			{up, "new"}, {typed, "newx"}, {up, "new"}, {down, "newx"}, // an edited entry is the new draft
		} {
			if m = press(t, m, step.key); tc.input(&m).Value() != step.want {
				t.Errorf("%s, key %d: got %q, want %q", name, i, tc.input(&m).Value(), step.want)
			}
		}
	}
}

func TestHistoryChangesDuringRecall(t *testing.T) {
	up, down, enter := tea.KeyPressMsg{Code: tea.KeyUp}, tea.KeyPressMsg{Code: tea.KeyDown}, tea.KeyPressMsg{Code: tea.KeyEnter}
	tab, focusSearch := tea.KeyPressMsg{Code: tea.KeyTab}, tea.KeyPressMsg{Code: '/', Text: "/"}
	type step struct {
		key  tea.KeyPressMsg
		want string
	}
	check := func(t *testing.T, m *Model, input *textinput.Model, steps ...step) {
		t.Helper()
		for i, s := range steps {
			if *m = press(t, *m, s.key); input.Value() != s.want {
				t.Fatalf("key %d: got %q, want %q", i, input.Value(), s.want)
			}
		}
	}
	newModel := func(t *testing.T) Model {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		system.AddToHistory("https://x/first")
		system.AddToHistory("https://x/second")
		m := NewModel("test", "", "")
		m.urlInput.SetValue("draft")
		return m
	}

	t.Run("a queued link is added but the position stays", func(t *testing.T) {
		m := newModel(t)
		check(t, &m, &m.urlInput, step{up, "https://x/second"})
		m.enqueue("https://x/new")
		check(t, &m, &m.urlInput, step{up, "https://x/second"}, step{up, "https://x/first"},
			step{down, "https://x/second"}, step{down, "https://x/new"}, step{down, "draft"})
	})

	t.Run("a pasted clipboard link is the new draft", func(t *testing.T) {
		m := newModel(t)
		m.clipboardURL = "https://x/clip"
		check(t, &m, &m.urlInput, step{up, "https://x/second"}, step{tab, "https://x/clip"},
			step{up, "https://x/second"}, step{down, "https://x/clip"})
	})

	t.Run("a repeated or empty search is not added", func(t *testing.T) {
		m := newModel(t)
		m.stage = StageSearch
		for _, q := range []string{"old", "new", ""} {
			m.browse.region = "search"
			m.browse.input.SetValue(q)
			m = press(t, m, enter)
		}
		check(t, &m, &m.browse.input, step{focusSearch, ""}, step{up, "new"}, step{enter, "new"}, step{focusSearch, "new"},
			step{up, "new"}, step{up, "old"}, step{up, "old"})
	})
}

func TestAppDestPromptNavigation(t *testing.T) {
	m := NewModel("0.0.0-test", "", "")
	m.stage = StageDest
	m.destIndex = 0
	m.isCustomDest = false

	// Press down
	downMsg := tea.KeyPressMsg{Code: tea.KeyDown}
	newM, _ := m.Update(downMsg)
	model := newM.(Model)
	if model.destIndex != 1 {
		t.Errorf("Expected destIndex 1, got %d", model.destIndex)
	}

	// Press 'o' for custom dest
	oMsg := tea.KeyPressMsg{Code: 'o', Text: "o"}
	newM2, _ := model.Update(oMsg)
	model2 := newM2.(Model)
	if !model2.isCustomDest {
		t.Errorf("Expected isCustomDest to be true")
	}

	// Press esc in custom dest: should return to dest options list
	escMsg := tea.KeyPressMsg{Code: tea.KeyEsc}
	newM3, _ := model2.Update(escMsg)
	model3 := newM3.(Model)
	if model3.isCustomDest {
		t.Errorf("Expected isCustomDest to be false after esc")
	}
	if model3.stage != StageDest {
		t.Errorf("Expected stage to still be StageDest, got %s", model3.stage)
	}
}

func TestAppPreferQuality(t *testing.T) {
	m := NewModel("0.0.0-test", "", "")
	m.config.PreferQuality = "audio"
	m.config.AskSaveDir = false

	portions := []engine.Portion{
		{Label: "1080p · MP4", Kind: engine.PortionKindVideo},
		{Label: "Audio · MP3", Kind: engine.PortionKindAudio},
	}
	res := &engine.ProbeResult{
		Meta: engine.VideoMeta{Title: "Test Video"},
	}

	newM, _ := m.Update(probeResultMsg{
		probeResult: res,
		portions:    portions,
	})
	model := newM.(Model)

	if model.stage != StageBaking {
		t.Errorf("Expected StageBaking when preferQuality matched and askSaveDir is false, got %s", model.stage)
	}
	if model.selectedPortion != 1 {
		t.Errorf("Expected audio portion (index 1) to be selected, got %d", model.selectedPortion)
	}
}

func TestAppArchiveMultiFile(t *testing.T) {
	m := NewModel("0.0.0-test", "", "")
	target := &core.TargetInspection{
		Type: core.TargetArchive,
		URL:  "https://coomer.su/onlyfans/user/test/post/123",
		ArchivePost: &engine.ArchivePost{
			Title: "Test Archive Post",
			Files: []engine.ArchiveFile{
				{Name: "file1.jpg", URL: "https://example.com/1.jpg"},
				{Name: "file2.jpg", URL: "https://example.com/2.jpg"},
			},
		},
	}

	newM, _ := m.Update(inspectMsg{target: target})
	model := newM.(Model)

	if model.stage != StageSelecting {
		t.Errorf("Expected StageSelecting for multi-file archive, got %s", model.stage)
	}
	if len(model.portions) != 3 {
		t.Fatalf("Expected 3 portions (all + 2 files), got %d", len(model.portions))
	}

	// Select portion 0 (all files)
	enterMsg := tea.KeyPressMsg{Code: tea.KeyEnter}
	model.config.AskSaveDir = false
	newM2, _ := model.Update(enterMsg)
	model2 := newM2.(Model)

	if model2.stage != StageBaking {
		t.Errorf("Expected StageBaking, got %s", model2.stage)
	}
	if len(model2.selectedArchiveFiles) != 2 {
		t.Errorf("Expected 2 archive files selected, got %d", len(model2.selectedArchiveFiles))
	}
}

func TestAppCtrlFSearch(t *testing.T) {
	m := NewModel("0.0.0-test", "", "")

	// Press ctrl+f from StageInput
	ctrlFMsg := tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl}
	newM, cmd := m.Update(ctrlFMsg)
	model := newM.(Model)

	if model.stage != StageSearch {
		t.Fatalf("Expected stage StageSearch after ctrl+f, got %s", model.stage)
	}
	if model.browse.region != "search" {
		t.Errorf("Expected browseRegion 'search', got %s", model.browse.region)
	}
	if cmd == nil {
		t.Errorf("Expected batch cmd for search spinner and search query")
	}

	// Tab should switch region to content
	tabMsg := tea.KeyPressMsg{Code: tea.KeyTab}
	newM2, _ := model.Update(tabMsg)
	model2 := newM2.(Model)
	if model2.browse.region != "content" {
		t.Errorf("Expected browseRegion 'content' after Tab, got %s", model2.browse.region)
	}

	// Tab again should switch region to sidebar
	newM3, _ := model2.Update(tabMsg)
	model3 := newM3.(Model)
	if model3.browse.region != "sidebar" {
		t.Errorf("Expected browseRegion 'sidebar' after second Tab, got %s", model3.browse.region)
	}

	// Down in sidebar should change category
	downMsg := tea.KeyPressMsg{Code: tea.KeyDown}
	newM4, _ := model3.Update(downMsg)
	model4 := newM4.(Model)
	if model4.browse.category != "anime" {
		t.Errorf("Expected category 'anime' after down in sidebar, got %s", model4.browse.category)
	}

	// Escape from content should return to StageInput
	model4.browse.region = "content"
	escMsg := tea.KeyPressMsg{Code: tea.KeyEsc}
	newM5, _ := model4.Update(escMsg)
	model5 := newM5.(Model)
	if model5.stage != StageInput {
		t.Errorf("Expected StageInput after Esc from content, got %s", model5.stage)
	}
}

func TestAppCtrlESeed(t *testing.T) {
	m := NewModel("0.0.0-test", "", "")

	// Press ctrl+e from StageInput
	ctrlEMsg := tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl}
	newM, _ := m.Update(ctrlEMsg)
	model := newM.(Model)

	if model.stage != StageSeedPrompt {
		t.Fatalf("Expected stage StageSeedPrompt after ctrl+e, got %s", model.stage)
	}

	// Press Esc: should return to StageInput
	escMsg := tea.KeyPressMsg{Code: tea.KeyEsc}
	newM2, _ := model.Update(escMsg)
	model2 := newM2.(Model)
	if model2.stage != StageInput {
		t.Errorf("Expected StageInput after Esc from seed prompt, got %s", model2.stage)
	}
}

func TestAppSearchActionsAndSort(t *testing.T) {
	m := NewModel("0.0.0-test", "", "")
	m.stage = StageSearch
	m.browse.region = "content"
	m.browse.results = []engine.TorrentSearchResult{
		{
			Title:     "B Movie (2024)",
			SizeBytes: 1000,
			Seeders:   10,
			Magnet:    "magnet:?xt=urn:btih:1111",
			Source:    "yts",
		},
		{
			Title:     "A Movie (2024)",
			SizeBytes: 5000,
			Seeders:   50,
			Magnet:    "magnet:?xt=urn:btih:2222",
			Source:    "yts",
		},
	}
	m.browse.cursor = 0
	m.config.AskSaveDir = false

	// Test sort key 's': seeds -> size -> size-asc -> peers -> name -> source -> seeds
	sMsg := tea.KeyPressMsg{Code: 's', Text: "s"}
	newM, _ := m.Update(sMsg)
	model := newM.(Model)
	if model.browse.sort != "size" {
		t.Errorf("Expected browseSort 'size', got %s", model.browse.sort)
	}
	// With sort by size desc, item with 5000 bytes should be first
	if model.browse.results[0].SizeBytes != 5000 {
		t.Errorf("Expected largest result first after size sort, got %d", model.browse.results[0].SizeBytes)
	}

	// Press 's' again -> size-asc
	newM, _ = model.Update(sMsg)
	model = newM.(Model)
	if model.browse.sort != "size-asc" {
		t.Errorf("Expected browseSort 'size-asc', got %s", model.browse.sort)
	}
	if model.browse.results[0].SizeBytes != 1000 {
		t.Errorf("Expected smallest result first after size-asc sort, got %d", model.browse.results[0].SizeBytes)
	}

	// Press 's' again -> peers
	newM, _ = model.Update(sMsg)
	model = newM.(Model)
	if model.browse.sort != "peers" {
		t.Errorf("Expected browseSort 'peers', got %s", model.browse.sort)
	}

	// Press 's' again -> name
	newM, _ = model.Update(sMsg)
	model = newM.(Model)
	if model.browse.sort != "name" {
		t.Errorf("Expected browseSort 'name', got %s", model.browse.sort)
	}

	// Press 's' again -> source
	newM, _ = model.Update(sMsg)
	model = newM.(Model)
	if model.browse.sort != "source" {
		t.Errorf("Expected browseSort 'source', got %s", model.browse.sort)
	}

	// Press 's' again -> seeds
	newM, _ = model.Update(sMsg)
	model = newM.(Model)
	if model.browse.sort != "seeds" {
		t.Errorf("Expected browseSort 'seeds', got %s", model.browse.sort)
	}

	// Test download key 'd': should start bake
	dMsg := tea.KeyPressMsg{Code: 'd', Text: "d"}
	newM2, _ := model.Update(dMsg)
	model2 := newM2.(Model)
	if model2.stage != StageBaking {
		t.Errorf("Expected StageBaking after pressing 'd' on result, got %s", model2.stage)
	}
	if model2.target == nil || model2.target.Name != "A Movie (2024)" {
		t.Errorf("Expected target name 'A Movie (2024)', got %+v", model2.target)
	}
}

func TestAppInspectTargetSearchAndSeed(t *testing.T) {
	m := NewModel("0.0.0-test", "", "")

	// 1. Inspect TargetSearch
	searchTarget := &core.TargetInspection{
		Type:        core.TargetSearch,
		SearchQuery: "cyberpunk",
	}
	newM, _ := m.Update(inspectMsg{target: searchTarget})
	model := newM.(Model)

	if model.stage != StageSearch {
		t.Errorf("Expected StageSearch for TargetSearch, got %s", model.stage)
	}
	if model.browse.input.Value() != "cyberpunk" {
		t.Errorf("Expected browseInput 'cyberpunk', got %s", model.browse.input.Value())
	}

	// 2. Inspect TargetSeed
	seedTarget := &core.TargetInspection{
		Type:   core.TargetSeed,
		Target: "/path/to/my/folder",
	}
	newM2, _ := m.Update(inspectMsg{target: seedTarget})
	model2 := newM2.(Model)

	if model2.stage != StageSeedPrompt {
		t.Errorf("Expected StageSeedPrompt for TargetSeed, got %s", model2.stage)
	}
	if model2.seedInput.Value() != "/path/to/my/folder" {
		t.Errorf("Expected seedInput '/path/to/my/folder', got %s", model2.seedInput.Value())
	}
}

func TestAppSearchViewNoMascot(t *testing.T) {
	m := NewModel("0.0.0-test", "", "")
	m.stage = StageSearch
	m.width = 80
	m.height = 24

	view := m.View()
	content := view.Content

	// Verify mascot is NOT rendered in search mode
	if strings.Contains(content, "(.. )") || strings.Contains(content, "feed a link, bake a file") {
		t.Errorf("Expected mascot and tagline to be omitted in StageSearch")
	}

	// Verify clean header and search UI are rendered
	if !strings.Contains(content, "anpan") || !strings.Contains(content, "torrent search & browse") {
		t.Errorf("Expected header in StageSearch, got: %s", content)
	}
	if !strings.Contains(content, "Search") {
		t.Errorf("Expected Search box in StageSearch")
	}
}

func TestAppSearchPagination(t *testing.T) {
	m := NewModel("0.0.0-test", "", "")
	m.stage = StageSearch
	m.browse.region = "content"
	m.browse.page = 1

	for i := 0; i < 30; i++ {
		m.browse.results = append(m.browse.results, engine.TorrentSearchResult{
			Title:   fmt.Sprintf("Item %d", i),
			Seeders: 100 - i,
		})
	}

	// Next page key ']'
	nextMsg := tea.KeyPressMsg{Code: ']', Text: "]"}
	newM, cmd := m.Update(nextMsg)
	model := newM.(Model)
	if model.browse.page != 2 {
		t.Errorf("Expected browsePage 2 after ']', got %d", model.browse.page)
	}
	if cmd == nil {
		t.Errorf("Expected search cmd triggered for page 2")
	}

	// Prev page key '['
	prevMsg := tea.KeyPressMsg{Code: '[', Text: "["}
	newM2, cmd2 := model.Update(prevMsg)
	model2 := newM2.(Model)
	if model2.browse.page != 1 {
		t.Errorf("Expected browsePage 1 after '[', got %d", model2.browse.page)
	}
	if cmd2 == nil {
		t.Errorf("Expected search cmd triggered for page 1")
	}

	// Jump down 'pgdown'
	pgDownMsg := tea.KeyPressMsg{Code: tea.KeyPgDown}
	newM3, _ := model2.Update(pgDownMsg)
	model3 := newM3.(Model)
	if model3.browse.cursor != 10 {
		t.Errorf("Expected cursor 10 after pgdown, got %d", model3.browse.cursor)
	}

	// Jump end 'end'
	endMsg := tea.KeyPressMsg{Code: tea.KeyEnd}
	newM4, _ := model3.Update(endMsg)
	model4 := newM4.(Model)
	if model4.browse.cursor != len(model4.browse.results)-1 {
		t.Errorf("Expected cursor at end (%d), got %d", len(model4.browse.results)-1, model4.browse.cursor)
	}

	// Jump home 'home'
	homeMsg := tea.KeyPressMsg{Code: tea.KeyHome}
	newM5, _ := model4.Update(homeMsg)
	model5 := newM5.(Model)
	if model5.browse.cursor != 0 {
		t.Errorf("Expected cursor 0 after home, got %d", model5.browse.cursor)
	}
}

func TestAppSearchGamesCategory(t *testing.T) {
	m := NewModel("0.0.0-test", "", "")
	m.stage = StageSearch
	m.browse.region = "sidebar"
	m.browse.category = "all"

	// Press down 4 times: all -> anime -> movies -> tv -> games
	downMsg := tea.KeyPressMsg{Code: tea.KeyDown}
	cur := m
	for i := 0; i < 4; i++ {
		newM, _ := cur.Update(downMsg)
		cur = newM.(Model)
	}

	if cur.browse.category != "games" {
		t.Errorf("Expected category 'games' after 4 down presses, got %s", cur.browse.category)
	}
}

func TestAppInspectorDetail(t *testing.T) {
	m := NewModel("0.0.0-test", "", "")
	m.stage = StageSearch
	m.browse.region = "content"
	m.browse.results = []engine.TorrentSearchResult{
		{Title: "Ubuntu 24.04 ISO", Magnet: "magnet:?xt=urn:btih:1111", Seeders: 100},
		{Title: "Debian 12 ISO", Magnet: "magnet:?xt=urn:btih:2222", Seeders: 50},
	}
	m.browse.cursor = 0

	// 1. Press 'i': should enter detail view
	iMsg := tea.KeyPressMsg{Code: 'i', Text: "i"}
	newM, _ := m.Update(iMsg)
	m1 := newM.(Model)
	if m1.browse.region != "detail" || m1.browse.detail == nil {
		t.Fatalf("Expected detail view, got region %s, detail: %v", m1.browse.region, m1.browse.detail)
	}
	if m1.browse.detail.Title != "Ubuntu 24.04 ISO" {
		t.Errorf("Expected Ubuntu detail, got %s", m1.browse.detail.Title)
	}

	// 2. Press 'i' again: should return to content
	newM2, _ := m1.Update(iMsg)
	m2 := newM2.(Model)
	if m2.browse.region != "content" || m2.browse.detail != nil {
		t.Errorf("Expected content view after toggle, got %s", m2.browse.region)
	}

	// 3. Press Space: should enter detail view
	spaceMsg := tea.KeyPressMsg{Code: ' ', Text: " "}
	newM3, _ := m2.Update(spaceMsg)
	m3 := newM3.(Model)
	if m3.browse.region != "detail" || m3.browse.detail == nil {
		t.Errorf("Expected detail view after space, got %s", m3.browse.region)
	}

	// 4. Press Esc: should return to content
	escMsg := tea.KeyPressMsg{Code: tea.KeyEsc}
	newM4, _ := m3.Update(escMsg)
	m4 := newM4.(Model)
	if m4.browse.region != "content" || m4.browse.detail != nil {
		t.Errorf("Expected content view after Esc, got %s", m4.browse.region)
	}
}

func TestAppMinSeedsFilter(t *testing.T) {
	m := NewModel("0.0.0-test", "", "")
	m.stage = StageSearch
	m.browse.region = "content"
	m.browse.results = []engine.TorrentSearchResult{
		{Title: "Dead Torrent", Seeders: 0},
		{Title: "Low Seeds Torrent", Seeders: 3},
		{Title: "Medium Seeds Torrent", Seeders: 10},
		{Title: "High Seeds Torrent", Seeders: 25},
	}

	if len(m.browse.visible()) != 4 {
		t.Fatalf("Expected 4 results initially, got %d", len(m.browse.visible()))
	}

	fMsg := tea.KeyPressMsg{Code: 'f', Text: "f"}

	// 1st press: seeds >= 1 (3 items)
	newM1, _ := m.Update(fMsg)
	m1 := newM1.(Model)
	if m1.browse.minSeeds != 1 {
		t.Errorf("Expected browseMinSeeds 1, got %d", m1.browse.minSeeds)
	}
	if len(m1.browse.visible()) != 3 {
		t.Errorf("Expected 3 filtered results, got %d", len(m1.browse.visible()))
	}

	// 2nd press: seeds >= 5 (2 items)
	newM2, _ := m1.Update(fMsg)
	m2 := newM2.(Model)
	if m2.browse.minSeeds != 5 {
		t.Errorf("Expected browseMinSeeds 5, got %d", m2.browse.minSeeds)
	}
	if len(m2.browse.visible()) != 2 {
		t.Errorf("Expected 2 filtered results, got %d", len(m2.browse.visible()))
	}

	// 3rd press: seeds >= 20 (1 item)
	newM3, _ := m2.Update(fMsg)
	m3 := newM3.(Model)
	if m3.browse.minSeeds != 20 {
		t.Errorf("Expected browseMinSeeds 20, got %d", m3.browse.minSeeds)
	}
	if len(m3.browse.visible()) != 1 {
		t.Errorf("Expected 1 filtered result, got %d", len(m3.browse.visible()))
	}

	// 4th press: seeds >= 0 (all 4 items)
	newM4, _ := m3.Update(fMsg)
	m4 := newM4.(Model)
	if m4.browse.minSeeds != 0 {
		t.Errorf("Expected browseMinSeeds 0, got %d", m4.browse.minSeeds)
	}
	if len(m4.browse.visible()) != 4 {
		t.Errorf("Expected 4 results reset, got %d", len(m4.browse.visible()))
	}
}

func TestAppSearchHistoryNavigation(t *testing.T) {
	m := NewModel("0.0.0-test", "", "")
	m.stage = StageSearch
	m.browse.region = "search"
	m.browse.history.items = []string{"ubuntu", "debian"}
	m.browse.input.SetValue("arch")

	upMsg := tea.KeyPressMsg{Code: tea.KeyUp}
	downMsg := tea.KeyPressMsg{Code: tea.KeyDown}

	// Press Up -> "ubuntu"
	newM1, _ := m.Update(upMsg)
	m1 := newM1.(Model)
	if m1.browse.input.Value() != "ubuntu" {
		t.Errorf("Expected 'ubuntu', got %s", m1.browse.input.Value())
	}

	// Press Up -> "debian"
	newM2, _ := m1.Update(upMsg)
	m2 := newM2.(Model)
	if m2.browse.input.Value() != "debian" {
		t.Errorf("Expected 'debian', got %s", m2.browse.input.Value())
	}

	// Press Down -> "ubuntu"
	newM3, _ := m2.Update(downMsg)
	m3 := newM3.(Model)
	if m3.browse.input.Value() != "ubuntu" {
		t.Errorf("Expected 'ubuntu', got %s", m3.browse.input.Value())
	}

	// Press Down -> "arch" (restored draft)
	newM4, _ := m3.Update(downMsg)
	m4 := newM4.(Model)
	if m4.browse.input.Value() != "arch" {
		t.Errorf("Expected 'arch', got %s", m4.browse.input.Value())
	}

	// Submit search: should prepend to history
	m4.browse.input.SetValue("fedora")
	enterMsg := tea.KeyPressMsg{Code: tea.KeyEnter}
	newM5, _ := m4.Update(enterMsg)
	m5 := newM5.(Model)
	if len(m5.browse.history.items) != 3 || m5.browse.history.items[0] != "fedora" {
		t.Errorf("Expected 'fedora' at head of searchHistory, got %v", m5.browse.history.items)
	}
}

func TestAppCustomDestD(t *testing.T) {
	m := NewModel("0.0.0-test", "", "")
	m.stage = StageSearch
	m.browse.region = "content"
	m.browse.results = []engine.TorrentSearchResult{
		{Title: "Arch Linux 2026.09", Magnet: "magnet:?xt=urn:btih:3333", Source: "nyaa"},
	}
	m.browse.cursor = 0

	dMsg := tea.KeyPressMsg{Code: 'D', Text: "D"}
	newM, _ := m.Update(dMsg)
	m1 := newM.(Model)

	if m1.stage != StageDest {
		t.Errorf("Expected StageDest after Shift+D, got %s", m1.stage)
	}
	if m1.destTargetTitle != "Arch Linux 2026.09" {
		t.Errorf("Expected destTargetTitle 'Arch Linux 2026.09', got %s", m1.destTargetTitle)
	}
}

func TestAppSearchPageKeysPN(t *testing.T) {
	m := NewModel("0.0.0-test", "", "")
	m.stage = StageSearch
	m.browse.region = "content"
	m.browse.category = "all"
	m.browse.input.SetValue("ubuntu")
	m.browse.page = 1

	// 'n' moves to page 2 and triggers search
	nMsg := tea.KeyPressMsg{Code: 'n', Text: "n"}
	newM1, cmd1 := m.Update(nMsg)
	m1 := newM1.(Model)
	if m1.browse.page != 2 {
		t.Errorf("Expected browsePage 2 after 'n', got %d", m1.browse.page)
	}
	if cmd1 == nil {
		t.Errorf("Expected command returned for next page search")
	}

	// 'p' moves back to page 1
	pMsg := tea.KeyPressMsg{Code: 'p', Text: "p"}
	newM2, cmd2 := m1.Update(pMsg)
	m2 := newM2.(Model)
	if m2.browse.page != 1 {
		t.Errorf("Expected browsePage 1 after 'p', got %d", m2.browse.page)
	}
	if cmd2 == nil {
		t.Errorf("Expected command returned for prev page search")
	}

	// 'p' at page 1 does not decrement further
	newM3, cmd3 := m2.Update(pMsg)
	m3 := newM3.(Model)
	if m3.browse.page != 1 {
		t.Errorf("Expected browsePage to stay at 1, got %d", m3.browse.page)
	}
	if cmd3 != nil {
		t.Errorf("Expected nil command when already on page 1")
	}
}

func TestAppTabbedSettingsNavigation(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)

	m := NewModel("0.0.0-test", "", "")

	// 1. Open settings
	ctrlSMsg := tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl, Text: "ctrl+s"}
	newM, _ := m.Update(ctrlSMsg)
	m1 := newM.(Model)

	if m1.stage != StageSettings {
		t.Fatalf("Expected StageSettings, got %s", m1.stage)
	}
	if m1.settingsTab != 0 || m1.settingsIndex != 0 {
		t.Errorf("Expected tab 0 index 0, got tab %d index %d", m1.settingsTab, m1.settingsIndex)
	}

	// 2. Press Tab -> Tab 1 (Video)
	tabMsg := tea.KeyPressMsg{Code: tea.KeyTab}
	newM2, _ := m1.Update(tabMsg)
	m2 := newM2.(Model)
	if m2.settingsTab != 1 {
		t.Errorf("Expected tab 1 after Tab, got %d", m2.settingsTab)
	}

	// 3. Press ']' -> Tab 2 (Audio)
	bracketNextMsg := tea.KeyPressMsg{Code: ']', Text: "]"}
	newM3, _ := m2.Update(bracketNextMsg)
	m3 := newM3.(Model)
	if m3.settingsTab != 2 {
		t.Errorf("Expected tab 2 after ']', got %d", m3.settingsTab)
	}

	// 4. Press '4' -> Tab 3 (Torrent)
	num4Msg := tea.KeyPressMsg{Code: '4', Text: "4"}
	newM4, _ := m3.Update(num4Msg)
	m4 := newM4.(Model)
	if m4.settingsTab != 3 {
		t.Errorf("Expected tab 3 after '4', got %d", m4.settingsTab)
	}

	// 5. Press '[' -> Tab 2 (Audio)
	bracketPrevMsg := tea.KeyPressMsg{Code: '[', Text: "["}
	newM5, _ := m4.Update(bracketPrevMsg)
	m5 := newM5.(Model)
	if m5.settingsTab != 2 {
		t.Errorf("Expected tab 2 after '[', got %d", m5.settingsTab)
	}

	// 6. Press Shift+Tab -> Tab 1 (Video)
	shiftTabMsg := tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	newM6, _ := m5.Update(shiftTabMsg)
	m6 := newM6.(Model)
	if m6.settingsTab != 1 {
		t.Errorf("Expected tab 1 after Shift+Tab, got %d", m6.settingsTab)
	}

	// 7. Navigate down to item 3 (subtitles: 0:container, 1:codec, 2:quality, 3:subtitles)
	downMsg := tea.KeyPressMsg{Code: tea.KeyDown}
	cur := m6
	for i := 0; i < 3; i++ {
		next, _ := cur.Update(downMsg)
		cur = next.(Model)
	}
	if cur.settingsIndex != 3 {
		t.Errorf("Expected settingsIndex 3, got %d", cur.settingsIndex)
	}

	// 8. Cycle setting right: subtitles ("off" -> "embed")
	rightMsg := tea.KeyPressMsg{Code: tea.KeyRight}
	newM7, _ := cur.Update(rightMsg)
	m7 := newM7.(Model)
	if m7.config.Subtitles != "embed" {
		t.Errorf("Expected subtitles 'embed', got %s", m7.config.Subtitles)
	}

	// 9. Press Esc -> StageInput
	escMsg := tea.KeyPressMsg{Code: tea.KeyEsc}
	newM8, _ := m7.Update(escMsg)
	m8 := newM8.(Model)
	if m8.stage != StageInput {
		t.Errorf("Expected stage StageInput after esc, got %s", m8.stage)
	}
}

func TestAppEscCancelKeepsContextUsable(t *testing.T) {
	m := NewModel("0.0.0-test", "", "")
	m.stage = StageBaking

	esc := tea.KeyPressMsg{Code: tea.KeyEsc}
	next, _ := m.Update(esc)
	got := next.(Model)

	if got.stage != StageInput {
		t.Fatalf("expected StageInput after esc, got %s", got.stage)
	}
	if got.ctx.Err() != nil {
		t.Fatalf("context must be replaced after cancelling a download, got %v", got.ctx.Err())
	}
}

func TestAppInitialOutDirWins(t *testing.T) {
	dir := t.TempDir()
	m := NewModel("0.0.0-test", "", dir)
	m.config.AskSaveDir = false
	m.stage = StageDirectPrompt
	m.target = &core.TargetInspection{Type: core.TargetDirect, URL: "http://example.com/file", Filename: "file"}
	m.promptChoice = 0

	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	next, _ := m.Update(enter)
	got := next.(Model)

	if got.chosenDest != dir {
		t.Fatalf("expected -o dir %q, got %q", dir, got.chosenDest)
	}
}

func TestAppTextInputsAcceptJK(t *testing.T) {
	m := NewModel("0.0.0-test", "", "")
	m.stage = StageInput
	m.urlInput.Reset()
	m.urlInput.Focus()
	for _, ch := range []rune{'j', 'k'} {
		next, _ := m.Update(tea.KeyPressMsg{Code: ch, Text: string(ch)})
		m = next.(Model)
	}
	if m.urlInput.Value() != "jk" {
		t.Fatalf("main input should accept j/k, got %q", m.urlInput.Value())
	}

	m2 := NewModel("0.0.0-test", "", "")
	m2.stage = StageSearch
	m2.browse.region = "search"
	m2.browse.history.items = []string{"older query"}
	m2.browse.input.Reset()
	m2.browse.input.Focus()
	for _, ch := range []rune{'j', 'k'} {
		next, _ := m2.Update(tea.KeyPressMsg{Code: ch, Text: string(ch)})
		m2 = next.(Model)
	}
	if m2.browse.input.Value() != "jk" {
		t.Fatalf("search input should accept j/k, got %q", m2.browse.input.Value())
	}
}

func TestAppCtrlJKStepsSearchHistory(t *testing.T) {
	m := NewModel("0.0.0-test", "", "")
	m.stage = StageSearch
	m.browse.region = "search"
	m.browse.history.items = []string{"newest query", "older query"}
	m.browse.input.Reset()
	m.browse.input.Focus()

	next, _ := m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	m = next.(Model)
	if m.browse.input.Value() != "newest query" {
		t.Fatalf("ctrl+k should recall the newest search, got %q", m.browse.input.Value())
	}

	next, _ = m.Update(tea.KeyPressMsg{Code: 'j', Mod: tea.ModCtrl})
	m = next.(Model)
	if m.browse.input.Value() != "" {
		t.Fatalf("ctrl+j should return to the draft, got %q", m.browse.input.Value())
	}
}

func containsQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	switch msg := cmd().(type) {
	case tea.QuitMsg:
		return true
	case tea.BatchMsg:
		for _, c := range msg {
			if containsQuit(c) {
				return true
			}
		}
	}
	return false
}

func TestAppExitWhenDone(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)

	m := NewModel("0.0.0-test", "", "")
	m.config.Notifications = false
	m.stage = StageBaking

	newM, cmd := m.Update(bakeDoneMsg{err: fmt.Errorf("boom")})
	if containsQuit(cmd) || newM.(Model).Failed != "" {
		t.Fatalf("interactive run must stay open after a failure")
	}

	m.ExitWhenDone = true
	newM, cmd = m.Update(bakeDoneMsg{err: fmt.Errorf("boom")})
	if !containsQuit(cmd) || newM.(Model).Failed != "boom" {
		t.Errorf("batch run should quit with Failed set, got Failed=%q", newM.(Model).Failed)
	}

	newM, cmd = m.Update(bakeDoneMsg{path: "/tmp/x.mp4"})
	if !containsQuit(cmd) || newM.(Model).FinalPath != "/tmp/x.mp4" {
		t.Errorf("batch run should quit after a successful bake")
	}

	newM, _ = m.Update(bakeDoneMsg{path: "/tmp/list", err: &engine.PartialPlaylistError{Failed: 2}})
	if got := newM.(Model); got.stage != StageBaked || got.FailedItems != 2 || got.Failed != "" {
		t.Errorf("partial playlist should count as downloaded, got stage=%v FailedItems=%d Failed=%q", got.stage, got.FailedItems, got.Failed)
	}
}

func TestAppSeedFailure(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)

	m := NewModel("0.0.0-test", "", "")
	m.stage = StageSeeding
	m.seeding.active = true

	newM, _ := m.Update(seedFailedMsg{err: fmt.Errorf("port in use")})
	got := newM.(Model)
	if got.stage != StageError || got.seeding.active || !strings.Contains(got.errText, "port in use") {
		t.Errorf("seed failure should show an error, got stage=%s errText=%q", got.stage, got.errText)
	}
}

func TestAppPlaylistPromptDefaultsToVideo(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)

	m := NewModel("0.0.0-test", "", "")
	meta := &engine.PlaylistMeta{Title: "list", TrackCount: 300}

	m.target = &core.TargetInspection{Type: core.TargetVideo, CleanURL: "https://www.youtube.com/watch?v=abc&list=PL1"}
	newM, _ := m.Update(probePlaylistMsg{meta: meta})
	if got := newM.(Model); got.stage != StagePlaylistPrompt || got.promptChoice != 1 {
		t.Errorf("video inside a playlist should default to single track, got choice %d", got.promptChoice)
	}

	m.target = &core.TargetInspection{Type: core.TargetVideo, CleanURL: "https://www.youtube.com/playlist?list=PL1"}
	newM, _ = m.Update(probePlaylistMsg{meta: meta})
	if got := newM.(Model); got.promptChoice != 0 {
		t.Errorf("playlist URL should default to full playlist, got choice %d", got.promptChoice)
	}
}

func TestAppIgnoresStaleSearchResults(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)

	m := NewModel("0.0.0-test", "", "")
	m.stage = StageSearch
	_ = m.startSearch("", "all", 1)
	_ = m.startSearch("frieren", "all", 1)

	newM, _ := m.Update(searchResultsMsg{results: []engine.TorrentSearchResult{{Title: "frieren"}}, seq: 2})
	newM, _ = newM.(Model).Update(searchResultsMsg{results: []engine.TorrentSearchResult{{Title: "trending"}}, seq: 1})

	got := newM.(Model).browse.results
	if len(got) != 1 || got[0].Title != "frieren" {
		t.Errorf("stale results replaced the newest search: %+v", got)
	}
}

func TestAppNewSeedStopsPreviousSeeder(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)

	m := NewModel("0.0.0-test", "", "")
	stopped := false
	m.seeding.cancel = func() { stopped = true }
	_ = m.startSeedingProcess("a.torrent", dir)
	if !stopped {
		t.Errorf("starting a new seed must stop the previous aria2c seeder")
	}
	m.seeding.cancel()
}

func TestSeedStatsLeavesOutEmptyParts(t *testing.T) {
	if got := seedStats(engine.BakeProgress{}); got != "0 peers" {
		t.Errorf("seedStats before any upload = %q, want %q", got, "0 peers")
	}
	got := seedStats(engine.BakeProgress{Speed: 2048, DownloadedBytes: 3 << 20, Connections: 4})
	if !strings.Contains(got, "uploaded") || !strings.HasSuffix(got, "  ·  4 peers") || strings.HasPrefix(got, " ") {
		t.Errorf("seedStats = %q", got)
	}
}

func TestBatchDownloadShowsFileCount(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := NewModel("test", "", "")
	m.stage = StageBaking
	m.bakingProgress = engine.BakeProgress{FilesDone: 7, FilesTotal: 20, Fraction: 0.4}
	if out := m.View().Content; !strings.Contains(out, "[7/20 files]") || !strings.Contains(out, "40%") {
		t.Errorf("batch progress not shown:\n%s", out)
	}
}

func press(t *testing.T, m Model, keys ...tea.KeyPressMsg) Model {
	t.Helper()
	for _, k := range keys {
		next, _ := m.Update(k)
		m = next.(Model)
	}
	return m
}

func galleryModel(t *testing.T, files int) Model {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	m := NewModel("test", "", "")
	m.width, m.height = 80, 40
	m.config.AskSaveDir = false
	post := &engine.ArchivePost{Title: "post"}
	for i := range files {
		post.Files = append(post.Files, engine.ArchiveFile{Name: fmt.Sprintf("file-%d-%s.jpg", i+1, strings.Repeat("x", 90))})
	}
	next, _ := m.Update(inspectMsg{target: &core.TargetInspection{Type: core.TargetArchive, ArchivePost: post}})
	return next.(Model)
}

func TestLongFileListFollowsTheCursor(t *testing.T) {
	m := galleryModel(t, 200)
	for _, height := range []int{24, 40} {
		m.height = height
		for _, at := range []int{0, 1, 100, 200} {
			m.selectedPortion = at
			out := m.View().Content
			if got := lipgloss.Height(out); got > height {
				t.Errorf("cursor %d: the view has %d lines on a screen of %d", at, got, height)
			}
			if !strings.Contains(out, "❯") || (at > 0 && !strings.Contains(out, fmt.Sprintf("file-%d-", at))) {
				t.Errorf("height %d: row %d is not on the screen", height, at)
			}
		}
	}
	m = press(t, m, tea.KeyPressMsg{Code: tea.KeyHome}, tea.KeyPressMsg{Code: tea.KeyPgDown})
	if m.selectedPortion != 10 {
		t.Errorf("page down moved to %d, want 10", m.selectedPortion)
	}
}

func TestChooseSeveralFiles(t *testing.T) {
	space, down, enter := tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}, tea.KeyPressMsg{Code: tea.KeyDown}, tea.KeyPressMsg{Code: tea.KeyEnter}
	m := press(t, galleryModel(t, 5), down, space, down, space, space, tea.KeyPressMsg{Code: tea.KeyUp}, space)
	if !strings.Contains(m.View().Content, "2 chosen") {
		t.Error("the number of chosen files is not shown")
	}
	m = press(t, m, enter)
	var got []string
	for _, f := range m.selectedArchiveFiles {
		got = append(got, f.Name[:6])
	}
	if want := []string{"file-1", "file-3"}; !slices.Equal(got, want) {
		t.Errorf("chose %v, want %v", got, want)
	}
}

func TestSeedingAfterDownloadIsShownAndStops(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := NewModel("test", "", "")
	m.stage, m.chosenDest = StageBaking, "/dl"
	next, _ := m.Update(opMsg{seq: m.opSeq, msg: bakeSeedingMsg{DownloadedBytes: 5 << 20, Connections: 3}})
	m = next.(Model)
	if out := m.View().Content; !strings.Contains(out, "now seeding") || !strings.Contains(out, "stop seeding") {
		t.Errorf("seeding is not shown:\n%s", out)
	}
	m = press(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.stage != StageBaked || m.FinalPath != "/dl" {
		t.Errorf("stage %s, path %q: a complete download must stay complete", m.stage, m.FinalPath)
	}
}

func TestMagnetInSearchBoxStarts(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := NewModel("test", "", "")
	m.stage, m.browse.region = StageSearch, "search"
	magnet := "magnet:?xt=urn:btih:d540fc48eb12f2833163eed6421d449dd8f1ce1f&dn=" + strings.Repeat("x", 1000)
	m.browse.input.SetValue(magnet)
	if m = press(t, m, tea.KeyPressMsg{Code: tea.KeyEnter}); m.stage != StageProbing || m.urlInput.Value() != magnet {
		t.Errorf("stage %s, input of %d characters; want the whole magnet to be opened, not searched for", m.stage, len(m.urlInput.Value()))
	}
}

func TestRetryKeepsTheLink(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	m := NewModel("test", "", "")
	m.urlInput.SetValue("https://x/a")
	m.stage = StageError
	if got := press(t, m, enter).urlInput.Value(); got != "https://x/a" {
		t.Errorf("typed link became %q", got)
	}
	m.config.AskSaveDir = true
	m.beginTorrentDownload(engine.TorrentSearchResult{Title: "b", Magnet: "magnet:?xt=b"}, false)
	m.stage = StageError
	if got := press(t, m, enter).urlInput.Value(); got != "magnet:?xt=b" {
		t.Errorf("link from the search became %q", got)
	}
}

func TestChooseTorrentFiles(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	space, down, enter := tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}, tea.KeyPressMsg{Code: tea.KeyDown}, tea.KeyPressMsg{Code: tea.KeyEnter}
	open := func() Model {
		m := NewModel("test", "", "")
		m.config.AskSaveDir = false
		next, _ := m.Update(inspectMsg{target: &core.TargetInspection{Type: core.TargetTorrent, Target: "magnet:?xt=a", Name: "show"}})
		m = press(t, next.(Model), down, enter)
		if m.stage != StageProbing {
			t.Fatalf("stage %s, want the file list to be fetched", m.stage)
		}
		next, _ = m.Update(opMsg{seq: m.opSeq, msg: torrentFilesMsg{files: []engine.TorrentFile{{Index: 1, Path: "show/e1.mkv"}, {Index: 2, Path: "show/e2.mkv"}, {Index: 3, Path: "show/e3.mkv"}}}})
		return next.(Model)
	}
	for _, tc := range []struct {
		keys []tea.KeyPressMsg
		want []int
	}{
		{nil, nil},
		{[]tea.KeyPressMsg{down, down}, []int{2}},
		{[]tea.KeyPressMsg{down, space, down, space}, []int{1, 3}},
	} {
		m := press(t, open(), append(tc.keys, enter)...)
		if m.stage != StageBaking || !slices.Equal(m.target.SelectFiles, tc.want) {
			t.Errorf("stage %s, files %v; want %v", m.stage, m.target.SelectFiles, tc.want)
		}
	}
}

func TestChooseFilesFromSearch(t *testing.T) {
	m := NewModel("test", "", "")
	m.stage, m.browse.region = StageSearch, "content"
	m.browse.results = []engine.TorrentSearchResult{{Title: "show", Magnet: "magnet:?xt=a", Seeders: 1}}
	m = press(t, m, tea.KeyPressMsg{Code: 'c', Text: "c"})
	if m.stage != StageProbing || m.target == nil || m.target.Target != "magnet:?xt=a" {
		t.Errorf("stage %s, target %+v; want the file list of the result", m.stage, m.target)
	}
}

func TestSeedingTabDoesNotActOnHiddenResults(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, key := range []tea.KeyPressMsg{{Code: tea.KeyEnter}, {Code: 'd', Text: "d"}, {Code: 'c', Text: "c"}, {Code: 'i', Text: "i"}} {
		m := NewModel("test", "", "")
		m.stage, m.browse.region, m.browse.category = StageSearch, "content", "seeding"
		m.browse.results = []engine.TorrentSearchResult{{Title: "hidden", Magnet: "magnet:?xt=a"}}
		if m = press(t, m, key); m.stage != StageSearch || m.browse.region != "content" {
			t.Errorf("%s: stage %s, region %s: it acted on a result that is not shown", key, m.stage, m.browse.region)
		}
	}
}

func TestSearchFromSeedingTabShowsAllResults(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, tc := range []struct {
		query, category string
		stage           StageName
	}{
		{"frieren", "all", StageSearch},
		{"magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567", "seeding", StageProbing},
		{"0123456789abcdef0123456789abcdef01234567", "seeding", StageProbing},
	} {
		m := NewModel("test", "", "")
		m.stage, m.browse.region, m.browse.category = StageSearch, "search", "seeding"
		m.browse.input.SetValue(tc.query)
		next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m = next.(Model)
		if m.browse.category != tc.category || m.stage != tc.stage || cmd == nil {
			t.Errorf("%s: category %s, stage %s, command %t; want %s, %s, true", tc.query, m.browse.category, m.stage, cmd != nil, tc.category, tc.stage)
		}
		m.Stop()
	}
}

func TestSeedingTabHasNoPages(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, key := range "[<p]>n" {
		m := NewModel("test", "", "")
		m.stage, m.browse.region, m.browse.category = StageSearch, "content", "seeding"
		m.browse.page, m.browse.cursor = 2, 3
		next, cmd := m.Update(tea.KeyPressMsg{Code: key, Text: string(key)})
		got := next.(Model)
		if cmd != nil || got.browse.seq != m.browse.seq || got.browse.page != 2 || got.browse.cursor != 3 || got.browse.searching {
			t.Errorf("%c: command %t, page %d, cursor %d, searching %t; want no change", key, cmd != nil, got.browse.page, got.browse.cursor, got.browse.searching)
		}
		got.Stop()
	}
}

func TestSeedingIsNoDefaultSearchCategory(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := NewModel("test", "", "")
	defer m.Stop()
	m.config.DefaultSearchCat = "seeding" // written by hand, the settings do not offer it
	m = press(t, m, tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
	if m.stage != StageSearch || m.browse.category != "all" {
		t.Errorf("stage %s, category %s; want the results of all categories", m.stage, m.browse.category)
	}
}

func TestCancelledSeedMakesNoTorrent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	file := filepath.Join(t.TempDir(), "disk.iso")
	if err := os.WriteFile(file, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := NewModel("test", "", "")
	m.stage = StageProbing
	seed := m.startSeed(file)
	press(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
	seed()
	if _, err := os.Stat(file + ".torrent"); err == nil {
		t.Error("a cancelled seed still read the file and wrote its .torrent")
	}
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestNewSearchStopsTheLastOne(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = roundTripper(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})

	m := NewModel("test", "", "")
	defer m.Stop()
	first := m.startSearch("a", "all", 1)
	done := make(chan struct{})
	go func() { first(); close(done) }()
	m.startSearch("b", "all", 1)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Error("the replaced search still runs")
	}
}

func TestSortingKeepsTheOpenDetail(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := NewModel("test", "", "")
	m.stage, m.browse.region, m.browse.sort = StageSearch, "content", "seeds"
	m.browse.results = []engine.TorrentSearchResult{{Title: "small", SizeBytes: 1, Seeders: 9}, {Title: "big", SizeBytes: 5}}
	m = press(t, m, tea.KeyPressMsg{Code: 'i', Text: "i"}, tea.KeyPressMsg{Code: 's', Text: "s"})
	if m.browse.results[0].Title != "big" || m.browse.detail == nil || m.browse.detail.Title != "small" {
		t.Errorf("first result %q, detail %+v; want the detail to stay", m.browse.results[0].Title, m.browse.detail)
	}
}
