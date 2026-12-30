package tui

import (
	"context"
	"os"
	"sync"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/KabosuNeko/anpan/internal/core"
	"github.com/KabosuNeko/anpan/internal/engine"
	"github.com/KabosuNeko/anpan/internal/system"
	"github.com/KabosuNeko/anpan/internal/units"
)

type StageName string

const (
	StageInput          StageName = "input"
	StageProbing        StageName = "probing"
	StageDirectPrompt   StageName = "direct_prompt"
	StageTorrentPrompt  StageName = "torrent_prompt"
	StagePlaylistPrompt StageName = "playlist_prompt"
	StageSelecting      StageName = "selecting"
	StageDest           StageName = "dest"
	StageBaking         StageName = "baking"
	StageBaked          StageName = "baked"
	StageError          StageName = "error"
	StageSettings       StageName = "settings"
	StageSearch         StageName = "search"
	StageSeedPrompt     StageName = "seed_prompt"
	StageSeeding        StageName = "seeding"
)

var stageHints = map[StageName][][2]string{
	StageInput:          {{"↑↓", "history"}, {"↵", "bake"}, {"^f", "search torrent"}, {"^e", "seed"}, {"^s", "settings"}, {"^c", "quit"}},
	StageProbing:        {{"esc", "cancel"}, {"^c", "quit"}},
	StageDirectPrompt:   {{"↑↓", "choose"}, {"↵", "download"}, {"esc", "cancel"}, {"^c", "quit"}},
	StageTorrentPrompt:  {{"↑↓", "choose"}, {"↵", "download"}, {"esc", "cancel"}, {"^c", "quit"}},
	StagePlaylistPrompt: {{"↑↓", "choose"}, {"↵", "select"}, {"esc", "cancel"}, {"^c", "quit"}},
	StageSelecting:      {{"↑↓", "choose"}, {"↵", "download"}, {"esc", "back"}, {"^c", "quit"}},
	StageDest:           {{"↑↓", "choose"}, {"↵", "confirm"}, {"o", "custom"}, {"esc", "back"}, {"^c", "quit"}},
	StageBaking:         {{"a", "add link"}, {"esc", "cancel"}, {"^c", "quit"}},
	StageBaked:          {{"↵", "again"}, {"^s", "settings"}, {"^c", "quit"}},
	StageError:          {{"↵", "retry"}, {"^c", "quit"}},
	StageSettings:       {{"tab/[/]", "tab"}, {"↑↓", "select"}, {"⇄", "cycle"}, {"↵", "edit"}, {"esc", "close"}},
	StageSeedPrompt:     {{"↵", "seed"}, {"esc", "cancel"}, {"^c", "quit"}},
	StageSeeding:        {{"y", "copy magnet"}, {"esc", "stop"}, {"^c", "quit"}},
}

// hints returns the footer of the open screen, short enough for its width.
func (m Model) hints(width int) [][2]string {
	switch {
	case m.stage == StageBaking && m.addingLink:
		return [][2]string{{"↵", "add"}, {"esc", "close"}, {"^c", "quit"}}
	case m.stage == StageBaking && m.postSeeding:
		return [][2]string{{"a", "add link"}, {"esc", "stop seeding"}, {"^c", "quit"}}
	case m.stage == StageSelecting && m.pickable():
		return [][2]string{{"↑↓", "move"}, {"space", "choose"}, {"↵", "download"}, {"esc", "back"}, {"^c", "quit"}}
	case m.stage == StageInput && width < 58:
		return [][2]string{{"↵", "bake"}, {"^f", "search torrent"}, {"^c", "quit"}}
	case m.stage == StageInput && width < 70:
		return stageHints[StageInput][1:]
	}
	return stageHints[m.stage]
}

type inspectMsg struct {
	target *core.TargetInspection
	err    error
}

type probeResultMsg struct {
	probeResult *engine.ProbeResult
	portions    []engine.Portion
	err         error
}

type probePlaylistMsg struct {
	meta *engine.PlaylistMeta
}

type searchResultsMsg struct {
	results []engine.TorrentSearchResult
	err     error
	seq     int
}

type seedCreatedMsg struct {
	torrentPath string
	magnet      string
	name        string
	err         error
}

type torrentFilesMsg struct {
	files []engine.TorrentFile
	err   error
}

type toastClearMsg struct{}

type statusMsg string

type seedFailedMsg struct {
	err error
}

type bakeProgressMsg engine.BakeProgress

type seedProgressMsg engine.BakeProgress

type bakeProcessingMsg struct{}

// bakeSeedingMsg reports a downloaded torrent that is seeding up to the configured ratio.
type bakeSeedingMsg engine.BakeProgress

type updateCheckMsg struct {
	latestVersion string
	hint          string
}

// opMsg carries the result of a probe, seed or download together with the
// operation that sent it, so results of a cancelled one are dropped.
type opMsg struct {
	seq int
	msg tea.Msg
}

type bakeDoneMsg struct {
	path string
	err  error
}

type ProgramBridge struct {
	mu sync.Mutex
	p  *tea.Program
}

func (b *ProgramBridge) SetProgram(p *tea.Program) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.p = p
}

func (b *ProgramBridge) Send(msg tea.Msg) {
	b.mu.Lock()
	p := b.p
	b.mu.Unlock()
	if p != nil {
		p.Send(msg)
	}
}

type Model struct {
	version       string
	latestVersion string
	updateHint    string
	initialOutDir string
	width         int
	height        int
	stage         StageName
	statusText    string
	errText       string
	config        system.AnpanConfig

	bridge *ProgramBridge

	// Input stage & history
	urlInput     textinput.Model
	clipboardURL string
	history      inputHistory

	// Probing stage
	spinner spinner.Model

	// Target & Extracted data
	target               *core.TargetInspection
	probeResult          *engine.ProbeResult
	probeHint            string
	playlistMeta         *engine.PlaylistMeta
	isPlaylistMode       bool
	archivePost          *engine.ArchivePost
	selectedArchiveFiles []engine.ArchiveFile
	portions             []engine.Portion
	selectedPortion      int
	torrentFiles         []engine.TorrentFile
	picked               map[int]bool // rows marked with space in a list of files
	promptChoice         int          // 0: download/full, 1: cancel/single

	// Dest stage
	destIndex       int
	isCustomDest    bool
	destTargetTitle string
	destTargetSub   string
	destInput       textinput.Model
	chosenDest      string

	// Baking stage
	bakingProgress engine.BakeProgress
	processing     bool
	postSeeding    bool // the torrent is complete and still uploading

	// Links added while a download runs; they follow it into the same folder.
	queue       []string
	queueDone   int
	queueFailed []string // "link: reason"
	addingLink  bool
	queueInput  textinput.Model
	queueNote   string

	// Settings stage
	settingsTab   int
	settingsIndex int
	editingDir    bool
	settingsDir   textinput.Model

	// Browse & Search stage
	browse browse

	// Seeding stage
	seedInput textinput.Model
	seeding   seeding

	// Final outcome
	FinalPath string
	// FailedItems counts the playlist items or files missing from a finished download.
	FailedItems int
	// partialErr says why FailedItems are missing.
	partialErr error
	// Cancelled is set when the user quit with ctrl+c.
	Cancelled bool
	// Failed holds the error text when the run ended in StageError.
	Failed string
	// ExitWhenDone quits the program once the target is baked or has failed (batch mode).
	ExitWhenDone bool
	// UpdateHint, when set, says how to update. It is called once, and only when there is an update.
	UpdateHint func() string

	// background tracks work (downloads, seeding, lyrics) that must finish before the process exits.
	background *tasks

	ctx       context.Context
	cancelCtx context.CancelFunc
	// opSeq identifies the running operation; cancelling moves it on.
	opSeq int
}

// tasks is a WaitGroup whose Add may run at the same time as Wait: work starts
// in its own goroutine, also while the program quits.
type tasks struct {
	sync.WaitGroup
	mu sync.Mutex
}

func (t *tasks) Add(n int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.WaitGroup.Add(n)
}

func (t *tasks) Wait() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.WaitGroup.Wait()
}

func (m Model) SetProgram(p *tea.Program) {
	m.bridge.SetProgram(p)
}

func newInput(placeholder string, limit int) textinput.Model {
	input := textinput.New()
	input.Prompt = ""
	input.Placeholder = placeholder
	input.CharLimit = limit
	return input
}

func NewModel(version, initialURL, initialOutDir string) Model {
	const linkLimit = 2048 // a magnet with many trackers is long
	urlInput := newInput("", linkLimit)
	urlInput.Focus()

	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = styleRegular

	ctx, cancel := context.WithCancel(context.Background())

	cfg := system.LoadConfig()
	ApplyTheme(cfg.ColorTheme)

	m := Model{
		version:       version,
		initialOutDir: initialOutDir,
		stage:         StageInput,
		config:        cfg,
		bridge:        &ProgramBridge{},
		background:    &tasks{},
		history:       inputHistory{items: system.LoadHistory()},
		urlInput:      urlInput,
		destInput:     newInput("", 512),
		settingsDir:   newInput("", 512),
		seedInput:     newInput("/path/to/folder or file to seed...", 512),
		queueInput:    newInput("https://... or magnet:?...", 32768), // many links can be pasted at once
		browse: browse{
			category: cfg.DefaultSearchCat,
			region:   "content",
			input:    newInput("Search or paste a magnet link…", linkLimit),
			sort:     cfg.DefaultSearchSort,
			page:     1,
		},
		spinner:   s,
		width:     80,
		height:    24,
		ctx:       ctx,
		cancelCtx: cancel,
	}

	clip := system.ReadClipboard()
	if clip != "" && core.IsLikelyTarget(clip) {
		m.clipboardURL = clip
		if cfg.AutoPaste && initialURL == "" {
			m.urlInput.SetValue(clip)
		} else {
			m.urlInput.Placeholder = units.Printable(clip) + "  ⇥ paste"
		}
	} else {
		m.urlInput.Placeholder = "https://... or magnet:?..."
	}

	if initialURL != "" {
		m.urlInput.SetValue(initialURL)
		m.stage = StageProbing
		m.statusText = "probing target…"
	}

	return m
}

func (m Model) Init() tea.Cmd {
	var cmds []tea.Cmd
	cmds = append(cmds, textinput.Blink)
	if m.stage == StageProbing {
		cmds = append(cmds, m.spinner.Tick, m.startInspect(m.urlInput.Value()))
	}
	cmds = append(cmds, m.checkUpdate)
	return tea.Batch(cmds...)
}

func (m Model) checkUpdate() tea.Msg {
	check := system.CheckUpdate(context.Background(), m.version, nil)
	if check == nil || !check.UpdateAvailable {
		return nil
	}
	msg := updateCheckMsg{latestVersion: check.LatestVersion, hint: "run: anpan update"}
	if m.UpdateHint != nil {
		msg.hint = m.UpdateHint()
	}
	return msg
}

// asOp tags the message cmd returns with the current operation.
func (m Model) asOp(cmd tea.Cmd) tea.Cmd {
	return func() tea.Msg { return opMsg{seq: m.opSeq, msg: cmd()} }
}

// sendOp delivers a progress message of the current operation.
func (m Model) sendOp(msg tea.Msg) {
	m.bridge.Send(opMsg{seq: m.opSeq, msg: msg})
}

// sendStatus shows a progress line while probing (e.g. while yt-dlp is being fetched).
func (m Model) sendStatus(s string) {
	m.sendOp(statusMsg(s))
}

// cancelOp stops the running operation and lets the next one start. Moving opSeq on, which drops
// the result of the stopped one, is up to the caller.
func (m *Model) cancelOp() {
	m.cancelCtx()
	m.ctx, m.cancelCtx = context.WithCancel(context.Background())
}

// setTarget starts work on a new target, forgetting everything about the last one.
func (m *Model) setTarget(t *core.TargetInspection) {
	m.cleanupProbeCache()
	m.target = t
	m.probeResult = nil
	m.probeHint = ""
	m.playlistMeta = nil
	m.isPlaylistMode = false
	m.archivePost = nil
	m.selectedArchiveFiles = nil
	m.portions = nil
	m.selectedPortion = 0
	m.picked = nil
	m.torrentFiles = nil
	m.destTargetTitle, m.destTargetSub = "", ""
}

// outputDir resolves the destination for downloads: the -o flag wins over the configured default.
func (m Model) outputDir() string {
	if m.initialOutDir != "" {
		return units.ResolveUserPath(m.initialOutDir)
	}
	return m.config.OutDir
}

// cleanupProbeCache removes the cached yt-dlp metadata once it is no longer needed.
func (m *Model) cleanupProbeCache() {
	if m.probeResult != nil && m.probeResult.CachedJSONPath != "" {
		_ = os.Remove(m.probeResult.CachedJSONPath)
		m.probeResult.CachedJSONPath = ""
	}
}

func (m *Model) fail(reason string) {
	m.stage = StageError
	m.errText = reason
}

func (m Model) notify(text string) {
	if m.config.Notifications {
		system.SendNotification("anpan", text)
	}
}

// stepCursor moves cursor over n rows if key is up or down, and reports whether it was.
func stepCursor(key string, cursor *int, n int) bool {
	switch key {
	case "up", "ctrl+k":
		*cursor = max(*cursor-1, 0)
	case "down", "ctrl+j":
		*cursor = max(min(*cursor+1, n-1), 0)
	default:
		return false
	}
	return true
}

// pageCursor is stepCursor for a long list, with the keys for pages and both ends.
func pageCursor(key string, cursor *int, n int) bool {
	switch key {
	case "pgup", "ctrl+u":
		*cursor -= 10
	case "pgdown", "ctrl+d":
		*cursor += 10
	case "home":
		*cursor = 0
	case "end":
		*cursor = n - 1
	default:
		return stepCursor(key, cursor, n)
	}
	*cursor = max(min(*cursor, n-1), 0)
	return true
}

// key handles key presses; handled is false when the key should reach the focused text input.
func (m *Model) key(key string) (_ tea.Cmd, handled bool) {
	if key == "ctrl+c" {
		m.Cancelled = true
		return tea.Quit, true
	}
	if m.stage == StageBaking && m.addingLink {
		return m.addLinkKey(key)
	}
	if key == "ctrl+f" || key == "ctrl+e" {
		switch {
		case m.stage == StageProbing || m.stage == StageBaking:
			// Leaving a running operation would hide it with no way to cancel it.
		case key == "ctrl+f":
			return m.openSearch(), true
		default:
			m.openSeedPrompt()
		}
		return nil, true
	}
	switch m.stage {
	case StageInput:
		return m.inputKey(key)
	case StageProbing:
		return m.probingKey(key)
	case StageDirectPrompt, StageTorrentPrompt, StagePlaylistPrompt:
		return m.promptKey(key)
	case StageSelecting:
		return m.selectingKey(key)
	case StageDest:
		return m.destKey(key)
	case StageBaking:
		return m.bakingKey(key)
	case StageBaked, StageError:
		return m.resultKey(key)
	case StageSettings:
		return m.settingsKey(key)
	case StageSearch:
		return m.searchKey(key)
	case StageSeedPrompt:
		return m.seedPromptKey(key)
	case StageSeeding:
		return m.seedingKey(key)
	}
	return nil, false
}

// Update applies msg and, in batch mode, quits once the target has finished.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.ExitWhenDone && m.Finished() { // the program is about to quit: only ctrl+c still counts
		if key, ok := msg.(tea.KeyPressMsg); !ok || key.String() != "ctrl+c" {
			return m, nil
		}
	}
	cmd := m.update(msg)
	if m.ExitWhenDone && m.Finished() {
		if m.stage == StageError {
			m.Failed = m.errText
		}
		cmd = tea.Batch(cmd, tea.Quit)
	}
	return m, cmd
}

// Finished reports whether the run ended with a result, not by a signal or ctrl+c.
func (m Model) Finished() bool {
	return m.stage == StageBaked || m.stage == StageError
}

// Stop cancels what still runs and waits until it has saved or cleaned up its files.
// Call it after every run: a signal ends the program without the model hearing of it.
func (m Model) Stop() {
	m.cancelCtx()
	if m.seeding.cancel != nil {
		m.seeding.cancel()
	}
	m.background.Wait()
	m.cleanupProbeCache()
}

func (m *Model) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.urlInput.SetWidth(m.panelWidth() - 12)
		return nil

	case tea.KeyMsg:
		if cmd, handled := m.key(msg.String()); handled {
			return cmd
		}

	case tea.PasteMsg:
		if m.stage == StageBaking && !m.addingLink {
			m.addingLink = true
			m.queueInput.Focus()
		}

	case opMsg:
		if msg.seq != m.opSeq {
			return nil
		}
		return m.update(msg.msg)

	case updateCheckMsg:
		m.latestVersion, m.updateHint = msg.latestVersion, msg.hint
		return nil

	case statusMsg:
		if m.stage == StageProbing {
			m.statusText = string(msg)
		}
		return nil

	case inspectMsg:
		if msg.err != nil {
			m.fail(msg.err.Error())
			return nil
		}
		return m.inspected(msg.target)

	case probePlaylistMsg:
		m.playlistMeta = msg.meta
		m.promptChoice = 0
		if m.target != nil && core.HasVideoID(m.target.CleanURL) {
			// A video opened from a playlist: default to that video, not the whole list.
			m.promptChoice = 1
		}
		m.stage = StagePlaylistPrompt
		return nil

	case probeResultMsg:
		if msg.err != nil {
			m.fail(msg.err.Error())
			return nil
		}
		return m.probed(msg.probeResult, msg.portions)

	case torrentFilesMsg:
		if msg.err != nil {
			m.fail(msg.err.Error())
			return nil
		}
		m.torrentFilesListed(msg.files)
		return nil

	case bakeProgressMsg:
		m.bakingProgress = engine.BakeProgress(msg)
		m.processing = false // the next playlist item is downloading
		return nil

	case bakeProcessingMsg:
		m.processing = true
		return nil

	case bakeSeedingMsg:
		m.postSeeding = true
		m.bakingProgress = engine.BakeProgress(msg)
		return nil

	case bakeDoneMsg:
		return m.bakeDone(msg.path, msg.err)

	case searchResultsMsg:
		return m.searchDone(msg)

	case toastClearMsg:
		m.browse.status = ""
		return nil

	case seedCreatedMsg:
		if msg.err != nil {
			m.fail(msg.err.Error())
			return nil
		}
		return m.seedCreated(msg)

	case seedProgressMsg:
		m.seeding.progress = engine.BakeProgress(msg)
		return nil

	case seedFailedMsg:
		if m.seeding.active {
			m.seeding.active = false
			m.fail("seeding stopped: " + msg.err.Error())
		}
		return nil

	case spinner.TickMsg:
		if m.stage == StageProbing || m.stage == StageBaking || (m.stage == StageSearch && m.browse.searching) {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			return cmd
		}
	}
	return m.typeInto(msg)
}

// typeInto gives msg to the text input of the open screen, if it has one.
func (m *Model) typeInto(msg tea.Msg) tea.Cmd {
	var input *textinput.Model
	var history *inputHistory
	switch {
	case m.stage == StageInput:
		input, history = &m.urlInput, &m.history
	case m.stage == StageSearch && m.browse.region == "search":
		input, history = &m.browse.input, &m.browse.history
	case m.stage == StageBaking && m.addingLink:
		input = &m.queueInput
	case m.stage == StageDest && m.isCustomDest:
		input = &m.destInput
	case m.stage == StageSettings && m.editingDir:
		input = &m.settingsDir
	case m.stage == StageSeedPrompt:
		input = &m.seedInput
	default:
		return nil
	}
	before := input.Value()
	var cmd tea.Cmd
	*input, cmd = input.Update(msg)
	if history != nil && input.Value() != before {
		history.endRecall()
	}
	return cmd
}

// panelWidth is the width of every screen but the search.
func (m Model) panelWidth() int {
	if m.width > 0 && m.width < 74 {
		return max(m.width-4, 20)
	}
	return 70
}

func (m Model) View() tea.View {
	width, height := m.width, m.height
	if width <= 0 {
		width = 80
	}
	if height <= 0 {
		height = 24
	}
	var content string
	if m.stage == StageSearch {
		content = RenderBrowseView(BrowseViewState{
			Width: width - 2, Height: height, ActiveCategory: m.browse.category, FocusedRegion: m.browse.region,
			SearchInput: m.browse.input.Value(), Results: m.browse.visible(), Cursor: m.browse.cursor, Page: m.browse.page,
			SortMode: m.browse.sort, Searching: m.browse.searching, StatusMsg: m.browse.status, DetailResult: m.browse.detail,
			MinSeeds: m.browse.minSeeds, SeedingActive: m.seeding.active, SeedingName: m.seeding.name,
			SeedingProgress: m.seeding.progress, SeedingMagnet: m.seeding.magnet,
		})
	} else {
		content = m.panelView(height)
	}
	v := tea.NewView(lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, content))
	v.AltScreen = true
	return v
}

// panelView is the mascot, the open screen and its keys.
func (m Model) panelView(height int) string {
	width := m.panelWidth()
	header := RenderMascot(width) + "\n\n" +
		centered(width, styleRegular.Render("feed a link, bake a file.")) + "\n" +
		centered(width, styleDim.Render("youtube · x · instagram · soundcloud · torrent · and more"))
	if m.latestVersion != "" && (m.stage == StageInput || m.stage == StageBaked) {
		header += "\n\n" + centered(width, styleTitle.Render("✦ update available: ")+
			styleDim.Render(m.version)+
			styleTitle.Render(" → ")+
			styleSuccess.Render("v"+m.latestVersion)+
			styleDim.Render(" ("+m.updateHint+")"))
	}

	var screen string
	switch m.stage {
	case StageInput:
		screen = m.inputView(width)
	case StageProbing:
		screen = centered(width, m.spinner.View()+" "+styleDim.Render(m.statusText))
	case StageDirectPrompt, StageTorrentPrompt, StagePlaylistPrompt:
		screen = m.promptView(width)
	case StageSelecting:
		screen = m.selectingView(width, height-lipgloss.Height(header))
	case StageDest:
		m.destInput.SetWidth(width - 14)
		screen = RenderDestView(width, m.destTargetTitle, m.destTargetSub, m.isCustomDest, m.destIndex, m.destInput, m.outputDir())
	case StageBaking:
		screen = m.bakingView(width)
	case StageBaked:
		screen = m.bakedView(width)
	case StageError:
		screen = m.errorView(width)
	case StageSeedPrompt:
		screen = m.seedPromptView(width)
	case StageSeeding:
		screen = m.seedingView(width)
	case StageSettings:
		m.settingsDir.SetWidth(22)
		screen = RenderSettingsView(width, m.settingsTab, m.settingsIndex, m.editingDir, m.settingsDir, m.config)
	}
	return header + "\n\n" + screen + "\n\n" + centered(width, RenderFooterHints(m.hints(width)))
}
