package tui

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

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
	StageInput: {
		{"↑↓", "history"},
		{"↵", "bake"},
		{"^f", "search torrent"},
		{"^e", "seed"},
		{"^s", "settings"},
		{"^c", "quit"},
	},
	StageProbing: {
		{"esc", "cancel"},
		{"^c", "quit"},
	},
	StageDirectPrompt: {
		{"↑↓", "choose"},
		{"↵", "download"},
		{"esc", "cancel"},
		{"^c", "quit"},
	},
	StageTorrentPrompt: {
		{"↑↓", "choose"},
		{"↵", "download"},
		{"esc", "cancel"},
		{"^c", "quit"},
	},
	StagePlaylistPrompt: {
		{"↑↓", "choose"},
		{"↵", "select"},
		{"esc", "cancel"},
		{"^c", "quit"},
	},
	StageSelecting: {
		{"↑↓", "choose"},
		{"↵", "download"},
		{"esc", "back"},
		{"^c", "quit"},
	},
	StageDest: {
		{"↑↓", "choose"},
		{"↵", "confirm"},
		{"o", "custom"},
		{"esc", "back"},
		{"^c", "quit"},
	},
	StageBaking: {
		{"a", "add link"},
		{"esc", "cancel"},
		{"^c", "quit"},
	},
	StageBaked: {
		{"↵", "again"},
		{"^s", "settings"},
		{"^c", "quit"},
	},
	StageError: {
		{"↵", "retry"},
		{"^c", "quit"},
	},
	StageSettings: {
		{"tab/[/]", "tab"},
		{"↑↓", "select"},
		{"⇄", "cycle"},
		{"↵", "edit"},
		{"esc", "close"},
	},
	StageSearch: {
		{"↑↓←→", "move"},
		{"↵/d", "download"},
		{"o", "folder"},
		{"y", "copy"},
		{"s", "sort"},
		{"/", "search"},
		{"tab", "switch"},
		{"esc", "back"},
		{"^c", "quit"},
	},
	StageSeedPrompt: {
		{"↵", "seed"},
		{"esc", "cancel"},
		{"^c", "quit"},
	},
	StageSeeding: {
		{"y", "copy magnet"},
		{"esc", "stop"},
		{"^c", "quit"},
	},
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
	err  error
}

type searchResultsMsg struct {
	results []engine.TorrentSearchResult
	err     error
	seq     int
}

type seedCreatedMsg struct {
	torrentPath string
	magnet      string
	infoHash    string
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
	initialURL    string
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
	history      []string
	historyPos   int
	draftInput   string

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
	browseCategory   string
	browseRegion     string
	browseInput      textinput.Model
	browseResults    []engine.TorrentSearchResult
	browseCursor     int
	browsePage       int
	browseSort       string
	browseSearching  bool
	browseStatus     string
	browseDetail     *engine.TorrentSearchResult
	browseMinSeeds   int
	searchHistory    []string
	searchHistoryPos int
	searchSeq        int
	draftSearch      string

	// Seeding stage
	seedInput       textinput.Model
	seedingActive   bool
	seedingName     string
	seedingMagnet   string
	seedingCopyNote string
	seedingCancel   context.CancelFunc
	seedingProgress engine.BakeProgress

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
	if m.bridge != nil {
		m.bridge.SetProgram(p)
	}
}

func NewModel(version, initialURL, initialOutDir string) Model {
	ti := textinput.New()
	ti.Prompt = ""
	ti.Focus()
	ti.CharLimit = 2048

	di := textinput.New()
	di.Prompt = ""
	di.CharLimit = 512

	sdi := textinput.New()
	sdi.Prompt = ""
	sdi.CharLimit = 512

	bi := textinput.New()
	bi.Prompt = ""
	bi.Placeholder = "Search or paste a magnet link…"
	bi.CharLimit = ti.CharLimit // a magnet with many trackers is long

	si := textinput.New()
	si.Prompt = ""
	si.Placeholder = "/path/to/folder or file to seed..."
	si.CharLimit = 512

	qi := textinput.New()
	qi.Prompt = ""
	qi.Placeholder = "https://... or magnet:?..."
	qi.CharLimit = 32768 // many links can be pasted at once

	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = styleRegular

	ctx, cancel := context.WithCancel(context.Background())

	cfg := system.LoadConfig()
	ApplyTheme(cfg.ColorTheme)

	m := Model{
		version:          version,
		initialURL:       initialURL,
		initialOutDir:    initialOutDir,
		stage:            StageInput,
		config:           cfg,
		bridge:           &ProgramBridge{},
		background:       &tasks{},
		history:          system.LoadHistory(),
		historyPos:       -1,
		searchHistoryPos: -1,
		urlInput:         ti,
		destInput:        di,
		settingsDir:      sdi,
		browseInput:      bi,
		seedInput:        si,
		queueInput:       qi,
		browseCategory:   cfg.DefaultSearchCat,
		browseRegion:     "content",
		browseSort:       cfg.DefaultSearchSort,
		browsePage:       1,
		browseMinSeeds:   0,
		spinner:          s,
		width:            80,
		height:           24,
		ctx:              ctx,
		cancelCtx:        cancel,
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

// beginInspect starts work on what the user entered.
func (m *Model) beginInspect(val string) tea.Cmd {
	system.AddToHistory(val)
	m.history = system.LoadHistory()
	m.historyPos = -1
	m.stage = StageProbing
	m.statusText = "probing target…"
	return tea.Batch(m.spinner.Tick, m.startInspect(val))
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

// asOp tags the message cmd returns with the current operation.
func (m Model) asOp(cmd tea.Cmd) tea.Cmd {
	return func() tea.Msg { return opMsg{seq: m.opSeq, msg: cmd()} }
}

// sendOp delivers a progress message of the current operation.
func (m Model) sendOp(msg tea.Msg) {
	m.bridge.Send(opMsg{seq: m.opSeq, msg: msg})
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

// sendStatus shows a progress line while probing (e.g. while yt-dlp is being fetched).
func (m Model) sendStatus(s string) {
	m.sendOp(statusMsg(s))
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

func (m Model) startBake() tea.Cmd {
	return m.asOp(func() tea.Msg {
		// On quit the process must outlive the download, which saves or cleans up its files.
		m.background.Add(1)
		defer m.background.Done()

		outDir := m.chosenDest
		if outDir == "" {
			outDir = m.outputDir()
		}

		handlers := m.bakeHandlers()
		if m.target.Type != core.TargetVideo {
			target := *m.target
			if len(m.selectedArchiveFiles) > 0 {
				post := *m.archivePost
				post.Files = m.selectedArchiveFiles
				target.ArchivePost = &post
			}
			path, err := core.Download(m.ctx, m.config, &target, outDir, handlers)
			return bakeDoneMsg{path: path, err: err}
		}

		ytdlp, err := engine.EnsureYtDlpBinary(m.ctx, m.sendStatus)
		if err != nil {
			return bakeDoneMsg{err: err}
		}
		opts := core.VideoOptions(m.config, ytdlp)
		opts.URL = m.target.CleanURL
		opts.TimeRange = m.target.TimeRange
		opts.Portion = m.portions[m.selectedPortion]
		opts.OutputDir = outDir
		opts.IsPlaylist = m.isPlaylistMode
		if m.probeResult != nil && m.probeResult.CachedJSONPath != "" {
			opts.CachedJSONPath = m.probeResult.CachedJSONPath
			defer os.Remove(opts.CachedJSONPath)
		}
		path, err := engine.BakeVideo(m.ctx, opts, handlers)
		return bakeDoneMsg{path: path, err: err}
	})
}

func (m Model) bakeHandlers() engine.BakeHandlers {
	return engine.BakeHandlers{
		OnProgress:     func(p engine.BakeProgress) { m.sendOp(bakeProgressMsg(p)) },
		OnProcessing:   func() { m.sendOp(bakeProcessingMsg{}) },
		OnSeedProgress: func(p engine.BakeProgress) { m.sendOp(bakeSeedingMsg(p)) },
	}
}

func isQueueLink(word string) bool {
	lower := strings.ToLower(word)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "magnet:?") || engine.IsInfoHash(word)
}

// enqueue adds the links in text to the queue.
func (m *Model) enqueue(text string) {
	added := 0
	words := strings.Fields(text)
	for i, link := range words {
		if isQueueLink(link) {
			end := i + 1
			for end < len(words) && !isQueueLink(words[end]) {
				end++
			}
			// "link 01:20-03:45" takes a part, as in the main input.
			if p := core.ParseURLInput(strings.Join(words[i:end], " ")); p.CleanURL == link && p.TimeRange != "" && strings.Contains(link, "://") {
				link += " " + p.TimeRange
			}
			m.queue = append(m.queue, link)
			system.AddToHistory(link)
			added++
		}
	}
	m.queueNote = ""
	if added == 0 {
		m.queueNote = "not a link"
	}
	m.history = system.LoadHistory()
}

// queueStep records how the running download ended and starts the next link,
// or shows the result of all of them after the last.
func (m *Model) queueStep(path string, err error) tea.Cmd {
	if err != nil {
		m.queueFailed = append(m.queueFailed, fmt.Sprintf("%s: %v", m.bakeTitle(), err))
	} else {
		m.queueDone++
		if m.FailedItems > 0 {
			m.queueFailed = append(m.queueFailed, fmt.Sprintf("%s: %v", m.bakeTitle(), m.partialErr))
		}
	}
	m.FailedItems = 0
	if len(m.queue) == 0 {
		m.FailedItems = len(m.queueFailed)
		if m.queueDone == 0 {
			m.stage = StageError
			m.errText = strings.Join(m.queueFailed, "\n")
			return nil
		}
		m.stage = StageBaked
		if m.queueDone > 1 || err != nil { // more than one path, or that of an earlier download
			path = m.chosenDest
		}
		m.FinalPath = path
		return nil
	}

	link := m.queue[0]
	m.queue = m.queue[1:]
	m.setTarget(&core.TargetInspection{})
	m.destTargetTitle = link
	m.stage = StageBaking
	m.processing = false
	m.postSeeding = false
	m.bakingProgress = engine.BakeProgress{}
	ctx, cfg, dest, handlers := m.ctx, m.config, m.chosenDest, m.bakeHandlers()
	background := m.background
	return tea.Batch(m.spinner.Tick, m.asOp(func() tea.Msg {
		background.Add(1)
		defer background.Done()
		target, err := core.InspectTarget(ctx, link)
		if err != nil {
			return bakeDoneMsg{err: err}
		}
		path, err := core.Download(ctx, cfg, target, dest, handlers)
		return bakeDoneMsg{path: path, err: err}
	}))
}

// bakeTitle names the running download.
func (m Model) bakeTitle() string {
	if m.destTargetTitle != "" {
		return m.destTargetTitle
	}
	if m.target != nil && m.target.Name != "" {
		return m.target.Name
	}
	if m.target != nil && m.target.Filename != "" {
		return m.target.Filename
	}
	if m.archivePost != nil && m.archivePost.Title != "" {
		return m.archivePost.Title
	}
	if m.probeResult != nil && m.probeResult.Meta.Title != "" {
		return m.probeResult.Meta.Title
	}
	return "Download"
}

// Failures says what is missing from a finished download, and why.
func (m Model) Failures() []string {
	if len(m.queueFailed) == 0 && m.FailedItems > 0 && m.partialErr != nil {
		return []string{m.partialErr.Error()}
	}
	return m.queueFailed
}

// queueUsed reports whether links were added to the running download.
func (m Model) queueUsed() bool {
	return len(m.queue) > 0 || m.queueDone > 0 || len(m.queueFailed) > 0
}

// startSearch runs a torrent search; only the newest request's results are shown.
func (m *Model) startSearch(query, category string, page int) tea.Cmd {
	m.searchSeq++
	seq := m.searchSeq
	sortBy := m.browseSort
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 12*time.Second)
		defer cancel()
		if page < 1 {
			page = 1
		}
		results, err := engine.SearchTorrents(ctx, query, &engine.SearchOptions{
			Category: category,
			SortBy:   sortBy,
			Page:     page,
		})
		return searchResultsMsg{results: results, err: err, seq: seq}
	}
}

func (m Model) getFilteredBrowseResults() []engine.TorrentSearchResult {
	if m.browseMinSeeds <= 0 {
		return m.browseResults
	}
	var filtered []engine.TorrentSearchResult
	for _, r := range m.browseResults {
		if r.Seeders >= m.browseMinSeeds {
			filtered = append(filtered, r)
		}
	}
	return filtered
}

// selectedTorrent returns the torrent under the browse cursor or shown in the detail view.
func (m Model) selectedTorrent() (engine.TorrentSearchResult, bool) {
	if m.browseRegion == "detail" && m.browseDetail != nil {
		return *m.browseDetail, true
	}
	results := m.getFilteredBrowseResults()
	if m.browseRegion == "content" && len(results) > m.browseCursor {
		return results[m.browseCursor], true
	}
	return engine.TorrentSearchResult{}, false
}

func (m *Model) targetTorrent(r engine.TorrentSearchResult) {
	m.urlInput.Reset() // an older link, not the one to retry
	m.setTarget(&core.TargetInspection{
		Type:   core.TargetTorrent,
		Target: r.Magnet,
		Name:   r.Title,
	})
}

// beginTorrentDownload targets r and either prompts for a save folder or bakes
// straight into the configured output directory.
func (m *Model) beginTorrentDownload(r engine.TorrentSearchResult, forceDest bool) tea.Cmd {
	m.targetTorrent(r)
	if forceDest || (m.config.AskSaveDir && m.initialOutDir == "") {
		m.promptDest(r.Title, fmt.Sprintf("BitTorrent · %s", r.Source))
		return nil
	}
	return m.bakeInto(m.outputDir(), 1)
}

// promptDest opens the destination picker for the pending download.
func (m *Model) promptDest(title, sub string) {
	m.stage = StageDest
	m.isCustomDest = false
	m.destIndex = 0
	m.destTargetTitle = title
	m.destTargetSub = sub
}

// bakeInto starts baking into dest with the expected number of parts.
func (m *Model) bakeInto(dest string, parts int) tea.Cmd {
	m.chosenDest = dest
	m.queue, m.queueDone, m.queueFailed = nil, 0, nil
	m.FailedItems, m.partialErr = 0, nil
	m.addingLink, m.queueNote = false, ""
	m.stage = StageBaking
	m.processing = false
	m.postSeeding = false
	m.bakingProgress = engine.BakeProgress{TotalParts: parts}
	return m.startBake()
}

// switchSettingsTab moves to the next (dir 1) or previous (dir -1) settings tab.
func (m *Model) switchSettingsTab(dir int) {
	m.settingsTab = (m.settingsTab + dir + len(SettingCategories)) % len(SettingCategories)
	m.settingsIndex = 0
}

// cycleSetting steps the selected setting to its next (dir 1) or previous (dir -1) value and saves it.
func (m *Model) cycleSetting(dir int) {
	if items := SettingCategories[m.settingsTab].Items; m.settingsIndex < len(items) {
		CycleConfig(&m.config, items[m.settingsIndex].Key, dir)
		m.saveConfig()
	}
}

// saveConfig writes the settings; a failure is shown, since the change would be lost at the next start.
func (m *Model) saveConfig() {
	if err := system.SaveConfig(m.config); err != nil {
		m.stage = StageError
		m.errText = "could not save settings: " + err.Error()
	}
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

func toastAfter(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return toastClearMsg{} })
}

// stepSearchHistory walks the search history; up moves to older entries, down to newer ones.
func (m *Model) stepSearchHistory(up bool) {
	if up {
		if len(m.searchHistory) == 0 {
			return
		}
		if m.searchHistoryPos == -1 {
			m.draftSearch = m.browseInput.Value()
			m.searchHistoryPos = 0
		} else if m.searchHistoryPos < len(m.searchHistory)-1 {
			m.searchHistoryPos++
		}
		m.browseInput.SetValue(m.searchHistory[m.searchHistoryPos])
		m.browseInput.CursorEnd()
		return
	}
	if m.searchHistoryPos != -1 {
		if m.searchHistoryPos > 0 {
			m.searchHistoryPos--
			m.browseInput.SetValue(m.searchHistory[m.searchHistoryPos])
			m.browseInput.CursorEnd()
		} else {
			m.searchHistoryPos = -1
			m.browseInput.SetValue(m.draftSearch)
			m.browseInput.CursorEnd()
		}
	}
}

// stepURLHistory walks the URL history; up moves to older entries, down to newer ones.
func (m *Model) stepURLHistory(up bool) {
	if up {
		if len(m.history) == 0 {
			return
		}
		if m.historyPos == -1 {
			m.draftInput = m.urlInput.Value()
			m.historyPos = 0
		} else if m.historyPos < len(m.history)-1 {
			m.historyPos++
		}
		m.urlInput.SetValue(m.history[m.historyPos])
		m.urlInput.CursorEnd()
		return
	}
	if m.historyPos != -1 {
		if m.historyPos > 0 {
			m.historyPos--
			m.urlInput.SetValue(m.history[m.historyPos])
			m.urlInput.CursorEnd()
		} else {
			m.historyPos = -1
			m.urlInput.SetValue(m.draftInput)
			m.urlInput.CursorEnd()
		}
	}
}

// cycleCategory moves the sidebar selection by delta, wrapping around, and searches
// for the newly selected category.
func (m *Model) cycleCategory(delta int) tea.Cmd {
	idx := 0
	for i, c := range BrowseCategories {
		if c.Key == m.browseCategory {
			idx = i
			break
		}
	}
	idx = (idx + delta + len(BrowseCategories)) % len(BrowseCategories)
	m.browseCategory = BrowseCategories[idx].Key
	if m.browseCategory == "seeding" {
		return nil
	}
	m.browseSearching = true
	m.browseCursor = 0
	m.browsePage = 1
	cmd := m.startSearch(m.browseInput.Value(), m.browseCategory, 1)
	return tea.Batch(m.spinner.Tick, cmd)
}

// cycleBrowseFocus moves focus between the browse regions; forward follows tab order.
func (m *Model) cycleBrowseFocus(forward bool) {
	switch m.browseRegion {
	case "sidebar":
		if forward {
			m.browseRegion = "search"
			m.browseInput.Focus()
		} else {
			m.browseRegion = "content"
		}
	case "search":
		if forward {
			m.browseRegion = "content"
		} else {
			m.browseRegion = "sidebar"
		}
		m.browseInput.Blur()
	case "content":
		if forward {
			m.browseRegion = "sidebar"
		} else {
			m.browseRegion = "search"
			m.browseInput.Focus()
		}
	case "detail":
		m.browseRegion = "content"
		m.browseDetail = nil
	default:
		m.browseRegion = "sidebar"
	}
}

func (m Model) startSeed(targetPath string) tea.Cmd {
	return m.asOp(func() tea.Msg {
		res, err := engine.CreateTorrent(targetPath, "", nil)
		if err != nil {
			return seedCreatedMsg{err: err}
		}
		name := filepath.Base(targetPath)
		return seedCreatedMsg{
			torrentPath: res.TorrentPath,
			magnet:      res.Magnet,
			infoHash:    res.InfoHash,
			name:        name,
		}
	})
}

func (m *Model) startSeedingProcess(torrentPath, dataDir string) tea.Cmd {
	if m.seedingCancel != nil {
		m.seedingCancel()
	}
	seedCtx, cancel := context.WithCancel(context.Background())
	m.seedingCancel = cancel
	m.seedingProgress = engine.BakeProgress{}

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

// updateKey handles key presses; handled is false when the key should reach the focused text input.
func (m Model) updateKey(msg tea.KeyMsg) (_ tea.Model, _ tea.Cmd, handled bool) {
	if m.stage == StageBaking && m.addingLink && msg.String() != "ctrl+c" {
		switch msg.String() {
		case "esc":
			m.addingLink = false
		case "enter":
			m.enqueue(m.queueInput.Value())
			m.addingLink = false
		default:
			return m, nil, false
		}
		m.queueInput.Reset()
		return m, nil, true
	}
	switch msg.String() {
	case "a":
		if m.stage == StageBaking {
			m.addingLink = true
			m.queueNote = ""
			return m, m.queueInput.Focus(), true
		}

	case "ctrl+c":
		m.Cancelled = true
		return m, tea.Quit, true

	case "ctrl+s":
		if m.stage == StageInput || m.stage == StageBaked {
			m.stage = StageSettings
			m.settingsTab = 0
			m.settingsIndex = 0
			return m, nil, true
		}

	case "ctrl+f", "ctrl+e":
		// Leaving a running operation would hide it with no way to cancel it.
		if m.stage == StageProbing || m.stage == StageBaking {
			return m, nil, true
		}
		if msg.String() == "ctrl+e" {
			m.stage = StageSeedPrompt
			m.seedInput.Reset()
			m.seedInput.Focus()
			return m, nil, true
		}
		m.stage = StageSearch
		m.browseCategory = m.config.DefaultSearchCat
		m.browseRegion = "search"
		m.browseInput.Focus()
		m.browsePage = 1
		if len(m.browseResults) == 0 {
			m.browseSearching = true
			cmd := m.startSearch("", m.browseCategory, 1)
			return m, tea.Batch(m.spinner.Tick, cmd), true
		}
		return m, nil, true

	case "esc":
		if m.stage == StageSearch {
			if m.browseRegion == "detail" {
				m.browseRegion = "content"
				m.browseDetail = nil
				return m, nil, true
			}
			if m.browseRegion == "search" {
				m.browseRegion = "content"
				m.browseInput.Blur()
				return m, nil, true
			}
			m.stage = StageInput
			return m, nil, true
		}
		if m.stage == StageSeedPrompt {
			m.stage = StageInput
			return m, nil, true
		}
		if m.stage == StageSeeding {
			if m.seedingCancel != nil {
				m.seedingCancel()
			}
			m.seedingActive = false
			m.stage = StageInput
			return m, nil, true
		}
		if m.stage == StageSettings {
			if m.editingDir {
				m.editingDir = false
				return m, nil, true
			}
			m.stage = StageInput
			return m, nil, true
		}
		if m.stage == StageDest {
			if m.isCustomDest {
				m.isCustomDest = false
				return m, nil, true
			}
			if len(m.portions) > 0 {
				m.stage = StageSelecting
				return m, nil, true
			}
			m.stage = StageInput
			return m, nil, true
		}
		if m.stage == StageProbing || m.stage == StageBaking {
			m.cancelCtx()
			m.ctx, m.cancelCtx = context.WithCancel(context.Background())
			if m.stage == StageBaking && (len(m.queue) > 0 || m.postSeeding && m.queueUsed()) {
				m.opSeq++
				var err error
				if !m.postSeeding {
					err = errors.New("cancelled")
				}
				return m, m.queueStep(m.chosenDest, err), true
			}
			if m.stage == StageBaking && m.postSeeding {
				m.opSeq++
				m.stage = StageBaked
				m.FinalPath = m.chosenDest
				return m, nil, true
			}
			if m.ExitWhenDone && m.stage == StageBaking {
				// The cancelled download reports back once its partial files
				// are gone; that result moves the batch to its next item.
				m.stage = StageInput
				return m, nil, true
			}
			m.opSeq++
			m.stage = StageInput
			if m.ExitWhenDone {
				m.stage = StageError
				m.errText = "cancelled"
			}
			return m, nil, true
		}
		if m.stage == StageDirectPrompt || m.stage == StageTorrentPrompt || m.stage == StagePlaylistPrompt || m.stage == StageSelecting {
			m.cleanupProbeCache()
			m.stage = StageInput
			return m, nil, true
		}

	case "tab":
		if m.stage == StageSettings && !m.editingDir {
			m.switchSettingsTab(1)
			return m, nil, true
		}
		if m.stage == StageSearch {
			m.cycleBrowseFocus(true)
			return m, nil, true
		}
		if m.stage == StageInput && m.clipboardURL != "" {
			m.urlInput.SetValue(m.clipboardURL)
			m.historyPos = -1
			return m, nil, true
		}

	case "shift+tab":
		if m.stage == StageSettings && !m.editingDir {
			m.switchSettingsTab(-1)
			return m, nil, true
		}
		if m.stage == StageSearch {
			m.cycleBrowseFocus(false)
			return m, nil, true
		}

	case "d":
		if m.stage == StageSearch {
			if r, ok := m.selectedTorrent(); ok {
				return m, m.beginTorrentDownload(r, false), true
			}
		}

	case "c":
		if m.stage == StageSearch {
			if r, ok := m.selectedTorrent(); ok {
				m.targetTorrent(r)
				return m, m.listTorrentFiles(), true
			}
		}

	case "D":
		if m.stage == StageSearch {
			if r, ok := m.selectedTorrent(); ok {
				return m, m.beginTorrentDownload(r, true), true
			}
		}

	case "i", "I":
		if m.stage == StageSearch {
			if m.browseRegion == "detail" {
				m.browseRegion = "content"
				m.browseDetail = nil
				return m, nil, true
			}
			results := m.getFilteredBrowseResults()
			if (m.browseRegion == "content" || m.browseRegion == "sidebar") && len(results) > m.browseCursor {
				m.browseRegion = "detail"
				selected := results[m.browseCursor]
				m.browseDetail = &selected
				return m, nil, true
			}
		}

	case "f", "F":
		if m.stage == StageSearch && m.browseRegion != "search" {
			switch m.browseMinSeeds {
			case 0:
				m.browseMinSeeds = 1
			case 1:
				m.browseMinSeeds = 5
			case 5:
				m.browseMinSeeds = 20
			case 20:
				m.browseMinSeeds = 0
			default:
				m.browseMinSeeds = 0
			}
			results := m.getFilteredBrowseResults()
			if m.browseCursor >= len(results) {
				if len(results) > 0 {
					m.browseCursor = len(results) - 1
				} else {
					m.browseCursor = 0
				}
			}
			if m.browseMinSeeds > 0 {
				m.browseStatus = fmt.Sprintf("Filter: Seeders ≥ %d (%d items)", m.browseMinSeeds, len(results))
			} else {
				m.browseStatus = fmt.Sprintf("Filter: All seeds (%d items)", len(results))
			}
			return m, toastAfter(2 * time.Second), true
		}

	case "o", "O":
		if m.stage == StageSearch {
			if r, ok := m.selectedTorrent(); ok {
				return m, m.beginTorrentDownload(r, true), true
			}
		}
		if m.stage == StageDest && !m.isCustomDest {
			m.isCustomDest = true
			m.destInput.SetValue(m.outputDir())
			m.destInput.Focus()
			return m, nil, true
		}

	case "y", "Y":
		if m.stage == StageSearch {
			results := m.getFilteredBrowseResults()
			if m.browseRegion == "content" && len(results) > m.browseCursor {
				r := results[m.browseCursor]
				m.browseStatus = copyMagnet(r.Magnet)
				return m, toastAfter(2 * time.Second), true
			}
			if m.browseRegion == "detail" && m.browseDetail != nil {
				m.browseStatus = copyMagnet(m.browseDetail.Magnet)
				return m, toastAfter(2 * time.Second), true
			}
		}
		if m.stage == StageSeeding && m.seedingMagnet != "" {
			m.seedingCopyNote = copyMagnet(m.seedingMagnet)
			return m, nil, true
		}

	case "s":
		if m.stage == StageSearch && m.browseRegion != "search" {
			switch m.browseSort {
			case "seeds":
				m.browseSort = "size"
			case "size":
				m.browseSort = "size-asc"
			case "size-asc":
				m.browseSort = "peers"
			case "peers":
				m.browseSort = "name"
			case "name":
				m.browseSort = "source"
			case "source":
				m.browseSort = "seeds"
			default:
				m.browseSort = "seeds"
			}
			engine.SortSearchResults(m.browseResults, m.browseSort)
			m.browseStatus = "Sorted by " + FormatSortLabel(m.browseSort)
			return m, toastAfter(2 * time.Second), true
		}

	case "[", "<", "p":
		if m.stage == StageSettings && !m.editingDir {
			m.switchSettingsTab(-1)
			return m, nil, true
		}
		if m.stage == StageSearch && m.browseRegion != "search" {
			if m.browsePage > 1 {
				m.browsePage--
				m.browseSearching = true
				m.browseCursor = 0
				cmd := m.startSearch(m.browseInput.Value(), m.browseCategory, m.browsePage)
				return m, tea.Batch(m.spinner.Tick, cmd), true
			}
			return m, nil, true
		}

	case "]", ">", "n":
		if m.stage == StageSettings && !m.editingDir {
			m.switchSettingsTab(1)
			return m, nil, true
		}
		if m.stage == StageSearch && m.browseRegion != "search" {
			m.browsePage++
			m.browseSearching = true
			m.browseCursor = 0
			cmd := m.startSearch(m.browseInput.Value(), m.browseCategory, m.browsePage)
			return m, tea.Batch(m.spinner.Tick, cmd), true
		}

	case "1", "2", "3", "4":
		if m.stage == StageSettings && !m.editingDir {
			tIdx := int(msg.String()[0] - '1')
			if tIdx >= 0 && tIdx < len(SettingCategories) {
				m.settingsTab = tIdx
				m.settingsIndex = 0
				return m, nil, true
			}
		}

	case "pgdown", "ctrl+d":
		if m.stage == StageSelecting {
			m.selectedPortion = max(min(m.selectedPortion+10, len(m.portions)-1), 0)
			return m, nil, true
		}
		if m.stage == StageSearch && m.browseRegion == "content" {
			results := m.getFilteredBrowseResults()
			m.browseCursor += 10
			if m.browseCursor >= len(results) {
				m.browseCursor = len(results) - 1
			}
			if m.browseCursor < 0 {
				m.browseCursor = 0
			}
			return m, nil, true
		}

	case "pgup", "ctrl+u":
		if m.stage == StageSelecting {
			m.selectedPortion = max(m.selectedPortion-10, 0)
			return m, nil, true
		}
		if m.stage == StageSearch && m.browseRegion == "content" {
			m.browseCursor -= 10
			if m.browseCursor < 0 {
				m.browseCursor = 0
			}
			return m, nil, true
		}

	case "home":
		if m.stage == StageSelecting {
			m.selectedPortion = 0
			return m, nil, true
		}
		if m.stage == StageSearch && m.browseRegion == "content" {
			m.browseCursor = 0
			return m, nil, true
		}

	case "end":
		if m.stage == StageSelecting {
			m.selectedPortion = max(len(m.portions)-1, 0)
			return m, nil, true
		}
		if m.stage == StageSearch && m.browseRegion == "content" {
			results := m.getFilteredBrowseResults()
			if len(results) > 0 {
				m.browseCursor = len(results) - 1
			}
			return m, nil, true
		}

	case "/":
		if m.stage == StageSearch && m.browseRegion != "search" {
			m.browseRegion = "search"
			m.browseInput.Focus()
			return m, nil, true
		}

	case "enter":
		switch m.stage {
		case StageSearch:
			if m.browseRegion == "search" {
				q := strings.TrimSpace(m.browseInput.Value())
				if strings.HasPrefix(strings.ToLower(q), "magnet:?") || engine.IsInfoHash(q) {
					m.browseInput.Reset()
					m.browseInput.Blur()
					m.urlInput.SetValue(q)
					return m, m.beginInspect(q), true
				}
				if q != "" {
					if len(m.searchHistory) == 0 || m.searchHistory[0] != q {
						m.searchHistory = append([]string{q}, m.searchHistory...)
					}
				}
				m.searchHistoryPos = -1
				m.draftSearch = ""
				m.browseSearching = true
				m.browseRegion = "content"
				m.browseInput.Blur()
				m.browsePage = 1
				cmd := m.startSearch(q, m.browseCategory, 1)
				return m, tea.Batch(m.spinner.Tick, cmd), true
			}
			if m.browseRegion == "sidebar" {
				m.browseRegion = "content"
				return m, nil, true
			}
			if r, ok := m.selectedTorrent(); ok {
				return m, m.beginTorrentDownload(r, false), true
			}
			return m, nil, true

		case StageSeedPrompt:
			val := strings.TrimSpace(m.seedInput.Value())
			if val == "" {
				return m, nil, true
			}
			clean := core.CleanLocalPath(val)
			if _, err := os.Stat(clean); err != nil {
				m.stage = StageError
				m.errText = fmt.Sprintf("Seed target not found: %s", clean)
				return m, nil, true
			}
			m.stage = StageProbing
			m.statusText = "creating .torrent and seeding…"
			return m, tea.Batch(m.spinner.Tick, m.startSeed(clean)), true

		case StageSettings:
			if m.editingDir {
				val := strings.TrimSpace(m.settingsDir.Value())
				if val != "" {
					m.config.OutDir = units.ResolveUserPath(val)
					m.saveConfig()
				}
				m.editingDir = false
				return m, nil, true
			}
			if items := SettingCategories[m.settingsTab].Items; m.settingsIndex < len(items) && items[m.settingsIndex].Key == "outDir" {
				m.editingDir = true
				m.settingsDir.SetValue(m.config.OutDir)
				m.settingsDir.Focus()
				return m, nil, true
			}
			m.cycleSetting(1)
			return m, nil, true

		case StageInput:
			val := strings.TrimSpace(m.urlInput.Value())
			if val == "" {
				return m, nil, true
			}
			return m, m.beginInspect(val), true

		case StageDirectPrompt:
			if m.promptChoice == 0 {
				if m.config.AskSaveDir && m.initialOutDir == "" {
					m.promptDest(m.target.Filename, fmt.Sprintf("%d connections · direct file", m.config.Connections))
					return m, nil, true
				}
				return m, m.bakeInto(m.outputDir(), 1), true
			}
			m.stage = StageInput
			return m, nil, true

		case StageTorrentPrompt:
			if m.promptChoice == 0 {
				if m.config.AskSaveDir && m.initialOutDir == "" {
					m.promptDest(m.target.Name, "BitTorrent P2P transfer · aria2c")
					return m, nil, true
				}
				return m, m.bakeInto(m.outputDir(), 1), true
			}
			if m.promptChoice == 1 {
				return m, m.listTorrentFiles(), true
			}
			m.stage = StageInput
			return m, nil, true

		case StagePlaylistPrompt:
			if m.promptChoice == 0 {
				m.isPlaylistMode = true
				plPortions := engine.ExtractPlaylistPortions(&engine.ExtractPortionsOptions{
					EmbedMetadata:  &m.config.EmbedMetadata,
					VideoContainer: m.config.VideoContainer,
					VideoCodec:     m.config.VideoCodec,
					AudioFormat:    m.config.AudioFormat,
				})
				m.portions = plPortions
				m.selectedPortion = 0
				m.stage = StageSelecting
				return m, nil, true
			}
			// Single track
			m.isPlaylistMode = false
			m.stage = StageProbing
			m.statusText = "probing single track…"
			return m, tea.Batch(m.spinner.Tick, m.startProbeVideo(m.target, false)), true

		case StageSelecting:
			if len(m.torrentFiles) > 0 {
				target := *m.target
				target.SelectFiles = nil
				for i, f := range m.torrentFiles {
					if m.picked[i+1] || (len(m.picked) == 0 && m.selectedPortion == i+1) {
						target.SelectFiles = append(target.SelectFiles, f.Index)
					}
				}
				m.target = &target
				if m.config.AskSaveDir && m.initialOutDir == "" {
					m.promptDest(target.Name, "BitTorrent P2P transfer · aria2c")
					return m, nil, true
				}
				return m, m.bakeInto(m.outputDir(), 1), true
			}
			if m.target != nil && m.target.Type == core.TargetArchive && m.archivePost != nil {
				if m.selectedPortion == 0 {
					// Download all files
					m.selectedArchiveFiles = m.archivePost.Files
				} else if m.selectedPortion-1 < len(m.archivePost.Files) {
					// Download single file
					m.selectedArchiveFiles = []engine.ArchiveFile{m.archivePost.Files[m.selectedPortion-1]}
				}
				if len(m.picked) > 0 {
					m.selectedArchiveFiles = nil
					for i, f := range m.archivePost.Files {
						if m.picked[i+1] {
							m.selectedArchiveFiles = append(m.selectedArchiveFiles, f)
						}
					}
				}
				if m.config.AskSaveDir && m.initialOutDir == "" {
					m.promptDest(m.archivePost.Title, fmt.Sprintf("Archive batch (%d items)", len(m.selectedArchiveFiles)))
					return m, nil, true
				}
				return m, m.bakeInto(m.outputDir(), len(m.selectedArchiveFiles)), true
			}

			if m.config.AskSaveDir && m.initialOutDir == "" {
				m.promptDest(m.destTargetTitle, m.destTargetSub)
				return m, nil, true
			}
			return m, m.bakeInto(m.outputDir(), 1), true

		case StageDest:
			if m.isCustomDest {
				val := strings.TrimSpace(m.destInput.Value())
				if val == "" {
					val = m.config.OutDir
				}
				return m, m.bakeInto(units.ResolveUserPath(val), 1), true
			}
			opts := BuildDestOptions(m.outputDir())
			if m.destIndex >= 0 && m.destIndex < len(opts) {
				opt := opts[m.destIndex]
				if opt.IsCustom {
					m.isCustomDest = true
					m.destInput.SetValue(m.outputDir())
					m.destInput.Focus()
					return m, nil, true
				}
				return m, m.bakeInto(opt.Path, 1), true
			}
		case StageBaked:
			m.stage = StageInput
			m.urlInput.Reset()
			m.urlInput.SetValue(m.queueInput.Value()) // typed when the last download ended
			m.queueInput.Reset()
			m.urlInput.Focus()
			return m, nil, true

		case StageError:
			m.stage = StageInput
			if m.urlInput.Value() == "" && m.target != nil && m.target.Type == core.TargetTorrent {
				m.urlInput.SetValue(m.target.Target) // it came from the search
			}
			m.urlInput.Focus()
			return m, nil, true
		}

	case "up", "ctrl+k":
		if m.stage == StageSearch {
			if m.browseRegion == "search" {
				m.stepSearchHistory(true)
				return m, nil, true
			}
			if m.browseRegion == "sidebar" {
				return m, m.cycleCategory(-1), true
			}
			if m.browseRegion == "content" {
				if m.browseCursor > 0 {
					m.browseCursor--
				} else if m.browseCursor == 0 {
					m.browseRegion = "search"
					m.browseInput.Focus()
				}
				return m, nil, true
			}
		}
		if m.stage == StageInput {
			m.stepURLHistory(true)
			return m, nil, true
		}
		if m.stage == StageDest && !m.isCustomDest {
			if m.destIndex > 0 {
				m.destIndex--
			}
			return m, nil, true
		}
		if m.stage == StageSettings {
			if !m.editingDir && m.settingsIndex > 0 {
				m.settingsIndex--
			}
			return m, nil, true
		}
		if m.stage == StageDirectPrompt || m.stage == StageTorrentPrompt || m.stage == StagePlaylistPrompt {
			if m.promptChoice > 0 {
				m.promptChoice--
			}
			return m, nil, true
		}
		if m.stage == StageSelecting && m.selectedPortion > 0 {
			m.selectedPortion--
			return m, nil, true
		}

	case "down", "ctrl+j":
		if m.stage == StageSearch {
			if m.browseRegion == "search" {
				m.stepSearchHistory(false)
				return m, nil, true
			}
			if m.browseRegion == "sidebar" {
				return m, m.cycleCategory(1), true
			}
			if m.browseRegion == "content" {
				results := m.getFilteredBrowseResults()
				if m.browseCursor < len(results)-1 {
					m.browseCursor++
				}
				return m, nil, true
			}
		}
		if m.stage == StageInput {
			m.stepURLHistory(false)
			return m, nil, true
		}
		if m.stage == StageDest && !m.isCustomDest {
			opts := BuildDestOptions(m.outputDir())
			if m.destIndex < len(opts)-1 {
				m.destIndex++
			}
			return m, nil, true
		}
		if m.stage == StageSettings {
			cat := SettingCategories[m.settingsTab]
			if !m.editingDir && m.settingsIndex < len(cat.Items)-1 {
				m.settingsIndex++
			}
			return m, nil, true
		}
		if m.stage == StageDirectPrompt || m.stage == StageTorrentPrompt || m.stage == StagePlaylistPrompt {
			if m.promptChoice < 1 || (m.stage == StageTorrentPrompt && m.promptChoice < 2) {
				m.promptChoice++
			}
			return m, nil, true
		}
		if m.stage == StageSelecting && m.selectedPortion < len(m.portions)-1 {
			m.selectedPortion++
			return m, nil, true
		}

	case "left", "h":
		if m.stage == StageSearch && m.browseRegion != "search" {
			if m.browseRegion == "content" {
				m.browseRegion = "sidebar"
				return m, nil, true
			}
		}
		if m.stage == StageSettings && !m.editingDir {
			m.cycleSetting(-1)
			return m, nil, true
		}

	case "right", "l", " ", "space":
		if m.stage == StageSelecting && msg.Key().Code == tea.KeySpace && m.pickable() {
			m.togglePick()
			return m, nil, true
		}
		if m.stage == StageSearch && m.browseRegion != "search" {
			if m.browseRegion == "sidebar" {
				m.browseRegion = "content"
				return m, nil, true
			}
			if m.browseRegion == "content" {
				results := m.getFilteredBrowseResults()
				if len(results) > m.browseCursor {
					m.browseRegion = "detail"
					selected := results[m.browseCursor]
					m.browseDetail = &selected
					return m, nil, true
				}
			}
			if m.browseRegion == "detail" {
				m.browseRegion = "content"
				m.browseDetail = nil
				return m, nil, true
			}
		}
		if m.stage == StageSettings && !m.editingDir {
			m.cycleSetting(1)
			return m, nil, true
		}
	}
	return m, nil, false
}

// Update applies msg and, in batch mode, quits once the target has finished.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.ExitWhenDone && m.Finished() { // the program is about to quit: only ctrl+c still counts
		if key, ok := msg.(tea.KeyPressMsg); !ok || key.String() != "ctrl+c" {
			return m, nil
		}
	}
	next, cmd := m.update(msg)
	nm := next.(Model)
	if nm.ExitWhenDone && (nm.stage == StageBaked || nm.stage == StageError) {
		if nm.stage == StageError {
			nm.Failed = nm.errText
		}
		return nm, tea.Batch(cmd, tea.Quit)
	}
	return nm, cmd
}

// Finished reports whether the run ended with a result, not by a signal or ctrl+c.
func (m Model) Finished() bool {
	return m.stage == StageBaked || m.stage == StageError
}

// Stop cancels what still runs and waits until it has saved or cleaned up its files.
// Call it after every run: a signal ends the program without the model hearing of it.
func (m Model) Stop() {
	m.cancelCtx()
	if m.seedingCancel != nil {
		m.seedingCancel()
	}
	m.background.Wait()
	m.cleanupProbeCache()
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		panelWidth := 70
		if m.width > 0 && m.width < 74 {
			panelWidth = max(m.width-4, 20)
		}
		// TrayInput button "bake" has width = len("bake") + 4 = 8.
		// leftW = panelWidth - 8. Inner field is leftW - 4 = panelWidth - 12.
		m.urlInput.SetWidth(panelWidth - 12)
		return m, nil

	case tea.KeyMsg:
		next, cmd, handled := m.updateKey(msg)
		if handled {
			return next, cmd
		}
		m = next.(Model)

	case tea.PasteMsg:
		if m.stage == StageBaking && !m.addingLink {
			m.addingLink = true
			m.queueInput.Focus()
		}

	case opMsg:
		if msg.seq != m.opSeq {
			return m, nil
		}
		return m.update(msg.msg)

	case updateCheckMsg:
		m.latestVersion, m.updateHint = msg.latestVersion, msg.hint
		return m, nil

	case bakeProcessingMsg:
		m.processing = true
		return m, nil

	case bakeSeedingMsg:
		m.postSeeding = true
		m.bakingProgress = engine.BakeProgress(msg)
		return m, nil

	case inspectMsg:
		if msg.err != nil {
			m.stage = StageError
			m.errText = msg.err.Error()
			return m, nil
		}
		m.setTarget(msg.target)

		switch msg.target.Type {
		case core.TargetDirect:
			m.promptChoice = 0
			m.stage = StageDirectPrompt
			return m, nil

		case core.TargetTorrent:
			m.promptChoice = 0
			m.stage = StageTorrentPrompt
			return m, nil

		case core.TargetArchive:
			m.archivePost = msg.target.ArchivePost
			if m.archivePost != nil && m.archivePost.WebpageURL != "" {
				system.AddToHistory(m.archivePost.WebpageURL)
				m.history = system.LoadHistory()
				m.historyPos = -1
			}

			if msg.target.ArchivePost != nil && len(msg.target.ArchivePost.Files) > 1 {
				// Multiple files: prompt user to download all or pick a specific file
				var portions []engine.Portion
				portions = append(portions, engine.Portion{
					Label: fmt.Sprintf("📦 all files (%d items) · %s", len(msg.target.ArchivePost.Files), msg.target.ArchivePost.Title),
					Kind:  engine.PortionKindVideo,
				})
				for _, f := range msg.target.ArchivePost.Files {
					portions = append(portions, engine.Portion{
						Label: fmt.Sprintf("📄 %s", f.Name),
						Kind:  engine.PortionKindVideo,
					})
				}
				m.portions = portions
				m.selectedPortion = 0
				m.stage = StageSelecting
				return m, nil
			}

			// Single file
			if msg.target.ArchivePost != nil && len(msg.target.ArchivePost.Files) == 1 {
				m.selectedArchiveFiles = msg.target.ArchivePost.Files
			}
			if m.config.AskSaveDir && m.initialOutDir == "" {
				title := m.destTargetTitle
				if msg.target.ArchivePost != nil {
					title = msg.target.ArchivePost.Title
				}
				m.promptDest(title, "Archive file download")
				return m, nil
			}
			return m, m.bakeInto(m.outputDir(), 1)

		case core.TargetVideo:
			m.statusText = "extracting formats with yt-dlp…"
			return m, m.startProbeVideo(msg.target, true)

		case core.TargetSearch:
			m.stage = StageSearch
			m.browseCategory = "all"
			m.browseRegion = "content"
			m.browseInput.SetValue(msg.target.SearchQuery)
			m.browseInput.Blur()
			m.browseSearching = true
			m.browseCursor = 0
			m.browsePage = 1
			cmd := m.startSearch(msg.target.SearchQuery, "all", 1)
			return m, tea.Batch(m.spinner.Tick, cmd)

		case core.TargetSeed:
			m.stage = StageSeedPrompt
			m.seedInput.SetValue(msg.target.Target)
			m.seedInput.Focus()
			return m, nil
		}

	case searchResultsMsg:
		if msg.seq != m.searchSeq {
			return m, nil
		}
		m.browseSearching = false
		if msg.err != nil {
			if m.browsePage > 1 {
				m.browsePage--
				m.browseStatus = fmt.Sprintf("Page error: %s (returned to page %d)", msg.err.Error(), m.browsePage)
			} else {
				m.browseStatus = "Search failed: " + msg.err.Error()
			}
			return m, toastAfter(3 * time.Second)
		}
		if len(msg.results) == 0 && m.browsePage > 1 {
			failedPage := m.browsePage
			m.browsePage--
			m.browseStatus = fmt.Sprintf("No more results on page %d (returned to page %d)", failedPage, m.browsePage)
			return m, toastAfter(3 * time.Second)
		}
		m.browseResults = msg.results
		engine.SortSearchResults(m.browseResults, m.browseSort)
		m.browseCursor = 0
		if m.browsePage > 1 {
			m.browseStatus = fmt.Sprintf("Loaded page %d (%d items)", m.browsePage, len(m.browseResults))
			return m, toastAfter(2 * time.Second)
		}
		return m, nil
	case seedCreatedMsg:
		if msg.err != nil {
			m.stage = StageError
			m.errText = msg.err.Error()
			return m, nil
		}
		m.seedingCopyNote = copyMagnet(msg.magnet)
		if _, err := engine.FindAria2c(); err != nil {
			m.stage = StageError
			m.errText = fmt.Sprintf("torrent created at %s (%s), but aria2c was not found; install aria2c to seed", msg.torrentPath, m.seedingCopyNote)
			return m, nil
		}
		m.seedingActive = true
		m.seedingName = msg.name
		m.seedingMagnet = msg.magnet
		m.stage = StageSeeding
		if m.config.Notifications {
			system.SendNotification("anpan", fmt.Sprintf("✓ Seeding started: %s", msg.name))
		}
		return m, m.startSeedingProcess(msg.torrentPath, filepath.Dir(msg.torrentPath))

	case statusMsg:
		if m.stage == StageProbing {
			m.statusText = string(msg)
		}
		return m, nil

	case seedFailedMsg:
		if !m.seedingActive {
			return m, nil
		}
		m.seedingActive = false
		m.stage = StageError
		m.errText = "seeding stopped: " + msg.err.Error()
		return m, nil

	case torrentFilesMsg:
		if msg.err != nil {
			m.stage = StageError
			m.errText = msg.err.Error()
			return m, nil
		}
		m.torrentFiles = msg.files
		m.portions = []engine.Portion{{Label: fmt.Sprintf("📦 all files (%d items)", len(msg.files)), Kind: engine.PortionKindVideo}}
		for _, f := range msg.files {
			// The end of a path tells more than its start.
			name := []rune(strings.TrimPrefix(f.Path, m.target.Name+"/"))
			if len(name) > 44 {
				name = append([]rune("…"), name[len(name)-43:]...)
			}
			m.portions = append(m.portions, engine.Portion{Label: fmt.Sprintf("📄 %s · %s", string(name), units.FormatBytes(f.Size)), Kind: engine.PortionKindVideo})
		}
		m.selectedPortion = 0
		m.stage = StageSelecting
		return m, nil

	case toastClearMsg:
		m.browseStatus = ""
		return m, nil

	case probePlaylistMsg:
		if msg.err != nil {
			m.stage = StageError
			m.errText = msg.err.Error()
			return m, nil
		}
		m.playlistMeta = msg.meta
		m.promptChoice = 0
		if m.target != nil && core.HasVideoID(m.target.CleanURL) {
			// A video opened from a playlist: default to that video, not the whole list.
			m.promptChoice = 1
		}
		m.stage = StagePlaylistPrompt
		return m, nil

	case probeResultMsg:
		if msg.err != nil {
			m.stage = StageError
			m.errText = msg.err.Error()
			return m, nil
		}
		if m.probeResult != nil && m.probeResult.CachedJSONPath != msg.probeResult.CachedJSONPath {
			m.cleanupProbeCache()
		}
		m.probeResult = msg.probeResult
		m.probeHint = engine.JSRuntimeHint(msg.probeResult.Meta)
		m.portions = msg.portions
		m.selectedPortion = 0

		// Auto-selection based on preferQuality
		if len(m.portions) > 0 {
			chosenIdx := -1
			if m.config.PreferQuality == "best" {
				chosenIdx = 0
			} else if m.config.PreferQuality == "audio" {
				for i, p := range m.portions {
					if p.Kind == engine.PortionKindAudio {
						chosenIdx = i
						break
					}
				}
			} else if m.config.PreferQuality == "1080p" {
				for i, p := range m.portions {
					if strings.HasPrefix(p.Label, "1080p") {
						chosenIdx = i
						break
					}
				}
			}

			if chosenIdx != -1 {
				m.selectedPortion = chosenIdx
				if m.config.AskSaveDir && m.initialOutDir == "" {
					m.promptDest(m.probeResult.Meta.Title, m.portions[chosenIdx].Label)
					return m, nil
				}
				return m, m.bakeInto(m.outputDir(), 1)
			}
		}

		m.stage = StageSelecting
		return m, nil

	case bakeProgressMsg:
		m.bakingProgress = engine.BakeProgress(msg)
		m.processing = false // the next playlist item is downloading
		return m, nil

	case seedProgressMsg:
		m.seedingProgress = engine.BakeProgress(msg)
		return m, nil

	case bakeDoneMsg:
		m.FailedItems, m.partialErr = 0, nil
		var partial *engine.PartialPlaylistError
		if errors.As(msg.err, &partial) {
			m.FailedItems, m.partialErr = partial.Failed, partial
		} else if msg.err != nil {
			m.stage = StageError
			m.errText = msg.err.Error()
			if m.config.Notifications {
				system.SendNotification("anpan", fmt.Sprintf("✗ Download failed: %s", msg.err.Error()))
			}
			if m.queueUsed() {
				return m, m.queueStep("", msg.err)
			}
			return m, nil
		}
		m.stage = StageBaked
		m.FinalPath = msg.path

		// Fetch and save synced lyrics for audio tracks
		if m.config.Lyrics != "off" && len(m.portions) > m.selectedPortion && m.portions[m.selectedPortion].Kind == engine.PortionKindAudio {
			trackTitle := ""
			artist := ""
			duration := float64(0)
			if m.probeResult != nil {
				trackTitle = m.probeResult.Meta.Title
				artist = m.probeResult.Meta.Uploader
				if m.probeResult.Meta.Duration != nil {
					duration = *m.probeResult.Meta.Duration
				}
			}
			if trackTitle != "" && m.background != nil {
				m.background.Add(1)
				go func(audioPath, title, art string, dur float64) {
					defer m.background.Done()
					if lyr, err := engine.FetchLyrics(context.Background(), title, art, dur); err == nil && lyr != nil {
						_, _ = engine.SaveLrcFile(audioPath, lyr)
					}
				}(msg.path, trackTitle, artist, duration)
			}
		}

		if m.config.Notifications {
			itemTitle := filepath.Base(msg.path)
			if m.probeResult != nil && m.probeResult.Meta.Title != "" {
				itemTitle = m.probeResult.Meta.Title
			} else if m.playlistMeta != nil && m.playlistMeta.Title != "" {
				itemTitle = m.playlistMeta.Title
			} else if m.archivePost != nil && m.archivePost.Title != "" {
				itemTitle = m.archivePost.Title
			} else if m.target != nil && m.target.Name != "" {
				itemTitle = m.target.Name
			}
			if m.FailedItems > 0 {
				itemTitle += fmt.Sprintf(" (%d failed)", m.FailedItems)
			}
			system.SendNotification("anpan", fmt.Sprintf("✓ Finished: %s", itemTitle))
		}
		if m.queueUsed() {
			return m, m.queueStep(msg.path, nil)
		}
		return m, nil

	case spinner.TickMsg:
		if m.stage == StageProbing || m.stage == StageBaking || (m.stage == StageSearch && m.browseSearching) {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			return m, cmd
		}
	}

	var cmd tea.Cmd
	if m.stage == StageInput {
		prevVal := m.urlInput.Value()
		m.urlInput, cmd = m.urlInput.Update(msg)
		if m.urlInput.Value() != prevVal {
			m.historyPos = -1
		}
		return m, cmd
	} else if m.stage == StageBaking && m.addingLink {
		m.queueInput, cmd = m.queueInput.Update(msg)
		return m, cmd
	} else if m.stage == StageDest && m.isCustomDest {
		m.destInput, cmd = m.destInput.Update(msg)
		return m, cmd
	} else if m.stage == StageSettings && m.editingDir {
		m.settingsDir, cmd = m.settingsDir.Update(msg)
		return m, cmd
	} else if m.stage == StageSearch && m.browseRegion == "search" {
		prevVal := m.browseInput.Value()
		m.browseInput, cmd = m.browseInput.Update(msg)
		if m.browseInput.Value() != prevVal {
			m.searchHistoryPos = -1
		}
		return m, cmd
	} else if m.stage == StageSeedPrompt {
		m.seedInput, cmd = m.seedInput.Update(msg)
		return m, cmd
	}

	return m, nil
}

func (m Model) View() tea.View {
	vWidth := m.width
	if vWidth <= 0 {
		vWidth = 80
	}
	vHeight := m.height
	if vHeight <= 0 {
		vHeight = 24
	}

	if m.stage == StageSearch {
		browseState := BrowseViewState{
			Width:           vWidth - 2,
			Height:          vHeight,
			ActiveCategory:  m.browseCategory,
			FocusedRegion:   m.browseRegion,
			SearchInput:     m.browseInput.Value(),
			Results:         m.getFilteredBrowseResults(),
			Cursor:          m.browseCursor,
			Page:            m.browsePage,
			SortMode:        m.browseSort,
			Searching:       m.browseSearching,
			StatusMsg:       m.browseStatus,
			DetailResult:    m.browseDetail,
			MinSeeds:        m.browseMinSeeds,
			SeedingActive:   m.seedingActive,
			SeedingName:     m.seedingName,
			SeedingProgress: m.seedingProgress,
			SeedingMagnet:   m.seedingMagnet,
		}
		searchView := RenderBrowseView(browseState)
		placed := lipgloss.Place(vWidth, vHeight, lipgloss.Center, lipgloss.Center, searchView)
		v := tea.NewView(placed)
		v.AltScreen = true
		return v
	}

	panelWidth := 70
	if m.width > 0 && m.width < 74 {
		panelWidth = max(m.width-4, 20)
	}

	mascot := RenderMascot(panelWidth)
	tagline := lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(styleRegular.Render("feed a link, bake a file."))
	hintsLine := lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(styleDim.Render("youtube · x · instagram · soundcloud · torrent · and more"))

	var headerBlock string
	if m.latestVersion != "" && (m.stage == StageInput || m.stage == StageBaked) {
		updBanner := lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(
			styleTitle.Render("✦ update available: ") +
				styleDim.Render(m.version) +
				styleTitle.Render(" → ") +
				styleSuccess.Render("v"+m.latestVersion) +
				styleDim.Render(" ("+m.updateHint+")"),
		)
		headerBlock = fmt.Sprintf("%s\n\n%s\n%s\n\n%s", mascot, tagline, hintsLine, updBanner)
	} else {
		headerBlock = fmt.Sprintf("%s\n\n%s\n%s", mascot, tagline, hintsLine)
	}

	var stageBlock string

	switch m.stage {
	case StageSeedPrompt:
		m.seedInput.SetWidth(panelWidth - 8)
		box := RenderTrayInput("seed file or directory", panelWidth, m.seedInput.View(), "seed", strings.TrimSpace(m.seedInput.Value()) == "")
		info := lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(styleDim.Render("Enter local file or folder path. A .torrent and magnet link will be generated."))
		stageBlock = fmt.Sprintf("%s\n\n%s", info, box)

	case StageSeeding:
		title := m.seedingName
		if title == "" {
			title = "Seeding Active"
		}
		header := lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(styleRegular.Render(units.Truncate(title, panelWidth)))
		statsLine := lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(styleSuccess.Render(seedStats(m.seedingProgress)))
		magLine := lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(styleDim.Render(m.seedingCopyNote + " (press y to copy again)"))
		stageBlock = fmt.Sprintf("%s\n\n%s\n\n%s", header, statsLine, magLine)

	case StageInput:
		m.urlInput.SetWidth(panelWidth - 12)
		tray := RenderTrayInput("url / magnet / file", panelWidth, m.urlInput.View(), "bake", strings.TrimSpace(m.urlInput.Value()) == "")
		stageBlock = tray

	case StageProbing:
		spin := m.spinner.View() + " " + styleDim.Render(m.statusText)
		stageBlock = lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(spin)

	case StageDirectPrompt:
		header := styleRegular.Render(units.Truncate(m.target.Filename, panelWidth))
		sub := styleDim.Render(fmt.Sprintf("%d connections · direct file", m.config.Connections))
		info := lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(fmt.Sprintf("%s\n%s", header, sub))

		choices := []string{
			fmt.Sprintf("download file (%d connections)", m.config.Connections),
			"cancel",
		}
		var choiceLines []string
		for i, c := range choices {
			if i == m.promptChoice {
				choiceLines = append(choiceLines, styleDim.Render("❯ ")+styleRegular.Render(c))
			} else {
				choiceLines = append(choiceLines, "  "+styleDim.Render(c))
			}
		}
		card := RenderBunCard("direct file download", panelWidth, strings.Join(choiceLines, "\n"))
		stageBlock = fmt.Sprintf("%s\n\n%s", info, card)

	case StageTorrentPrompt:
		header := styleRegular.Render(units.Truncate(m.target.Name, panelWidth))
		sub := styleDim.Render("BitTorrent P2P transfer · aria2c")
		warning := styleDim.Render("⚠ P2P swarm exposes your public IP. Consider using a VPN.")
		info := lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(fmt.Sprintf("%s\n%s\n\n%s", header, sub, warning))

		choices := []string{
			"start BitTorrent download (P2P)",
			"choose files",
			"cancel",
		}
		var choiceLines []string
		for i, c := range choices {
			if i == m.promptChoice {
				choiceLines = append(choiceLines, styleDim.Render("❯ ")+styleRegular.Render(c))
			} else {
				choiceLines = append(choiceLines, "  "+styleDim.Render(c))
			}
		}
		card := RenderBunCard("bittorrent transfer", panelWidth, strings.Join(choiceLines, "\n"))
		stageBlock = fmt.Sprintf("%s\n\n%s", info, card)

	case StagePlaylistPrompt:
		title := m.playlistMeta.Title
		header := styleRegular.Render(units.Truncate(title, panelWidth))
		sub := styleDim.Render(fmt.Sprintf("%s · %d tracks", m.playlistMeta.Uploader, m.playlistMeta.TrackCount))
		info := lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(fmt.Sprintf("%s\n%s", header, sub))

		choices := []string{
			fmt.Sprintf("download full playlist (%d tracks)", m.playlistMeta.TrackCount),
			"download single track only",
		}
		var choiceLines []string
		for i, c := range choices {
			if i == m.promptChoice {
				choiceLines = append(choiceLines, styleDim.Render("❯ ")+styleRegular.Render(c))
			} else {
				choiceLines = append(choiceLines, "  "+styleDim.Render(c))
			}
		}
		card := RenderBunCard("playlist detected", panelWidth, strings.Join(choiceLines, "\n"))
		stageBlock = fmt.Sprintf("%s\n\n%s", info, card)

	case StageSelecting:
		title := "Media"
		sub := ""
		if m.probeResult != nil {
			title = m.probeResult.Meta.Title
			sub = m.probeResult.Meta.Uploader
			if m.probeResult.Meta.Duration != nil {
				sub += " · " + units.FormatDuration(*m.probeResult.Meta.Duration)
			}
		} else if m.target != nil && m.target.Type == core.TargetArchive && m.archivePost != nil {
			title = m.archivePost.Title
			sub = fmt.Sprintf("%d files · %s", len(m.archivePost.Files), m.archivePost.Service)
		} else if len(m.torrentFiles) > 0 {
			title = m.target.Name
			sub = fmt.Sprintf("%d files · BitTorrent", len(m.torrentFiles))
		}
		header := styleRegular.Render(units.Truncate(title, panelWidth))
		info := lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(fmt.Sprintf("%s\n%s", header, styleDim.Render(sub)))

		if m.probeHint != "" {
			info += "\n" + lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(styleDim.Render(m.probeHint))
		}

		// 8 lines: the card border, the footer and the blank lines between the blocks.
		rows := max(vHeight-lipgloss.Height(headerBlock)-lipgloss.Height(info)-8, 3)
		first := max(min(m.selectedPortion-rows/2, len(m.portions)-rows), 0)
		var items []string
		for i := first; i < min(first+rows, len(m.portions)); i++ {
			label := m.portions[i].Label
			if m.pickable() && i > 0 {
				mark := "[ ] "
				if m.picked[i] {
					mark = "[x] "
				}
				label = mark + label
			}
			label = units.Truncate(label, max(panelWidth, 30)-8)
			if i == m.selectedPortion {
				items = append(items, styleDim.Render("❯ ")+styleRegular.Render(label))
			} else {
				items = append(items, "  "+styleDim.Render(label))
			}
		}
		title = "format"
		if m.pickable() {
			title = "files"
		}
		if len(m.portions) > rows {
			title += fmt.Sprintf(" · %d/%d", m.selectedPortion+1, len(m.portions))
		}
		if len(m.picked) > 0 {
			title += fmt.Sprintf(" · %d chosen", len(m.picked))
		}
		card := RenderBunCard(title, panelWidth, strings.Join(items, "\n"))
		stageBlock = fmt.Sprintf("%s\n\n%s", info, card)

	case StageDest:
		m.destInput.SetWidth(panelWidth - 14)
		stageBlock = RenderDestView(panelWidth, m.destTargetTitle, m.destTargetSub, m.isCustomDest, m.destIndex, m.destInput, m.outputDir())

	case StageBaking:
		title := m.bakeTitle()
		header := lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(styleRegular.Render(units.Truncate(title, panelWidth)))

		var content string
		if m.postSeeding {
			content = lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(styleRegular.Render("downloaded, now seeding") + "\n" + styleSuccess.Render(seedStats(m.bakingProgress)))
		} else if m.processing {
			spin := m.spinner.View() + " " + styleDim.Render("processing / merging…")
			content = lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(spin)
		} else if m.bakingProgress.DownloadedBytes > 0 || m.bakingProgress.TotalBytes != nil || m.bakingProgress.FilesTotal > 0 {
			var partTag string
			if m.bakingProgress.FilesTotal > 0 {
				partTag = fmt.Sprintf("[%d/%d files] ", m.bakingProgress.FilesDone, m.bakingProgress.FilesTotal)
			} else if m.bakingProgress.PlaylistItem > 0 && m.bakingProgress.PlaylistTotal > 0 {
				partTag = fmt.Sprintf("[%d/%d] ", m.bakingProgress.PlaylistItem, m.bakingProgress.PlaylistTotal)
			} else if m.bakingProgress.TotalParts > 1 {
				partTag = fmt.Sprintf("[%d/%d] ", m.bakingProgress.Part+1, m.bakingProgress.TotalParts)
			}

			var extraConn string
			if m.bakingProgress.Seeders != nil {
				extraConn = fmt.Sprintf("  · P2P (%d peers, %d seeds)", m.bakingProgress.Connections, *m.bakingProgress.Seeders)
			} else if m.config.Aria2c {
				extraConn = fmt.Sprintf("  · aria2c (%d)", m.config.Connections)
			}

			if m.bakingProgress.FilesTotal > 0 || (m.bakingProgress.TotalBytes != nil && *m.bakingProgress.TotalBytes > 0) {
				pct := m.bakingProgress.Fraction
				if m.bakingProgress.FilesTotal == 0 {
					pct = m.bakingProgress.DownloadedBytes / *m.bakingProgress.TotalBytes
				}
				bar := RenderCrustBar(pct, min(40, panelWidth-10))
				barCentered := lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(bar)

				speed := ""
				if m.bakingProgress.Speed > 0 {
					speed = units.FormatSpeed(m.bakingProgress.Speed)
				}
				eta := ""
				if m.bakingProgress.ETA > 0 {
					eta = units.FormatDuration(m.bakingProgress.ETA) + " left"
				}
				metaLine := fmt.Sprintf("%s%10s  %-12s%s", partTag, speed, eta, extraConn)
				stats := lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(styleDim.Render(strings.TrimSpace(metaLine)))
				content = fmt.Sprintf("%s\n%s", barCentered, stats)
			} else {
				bytesStr := units.FormatBytes(m.bakingProgress.DownloadedBytes)
				speedStr := ""
				if m.bakingProgress.Speed > 0 {
					speedStr = units.FormatSpeed(m.bakingProgress.Speed)
				}
				spinPrefix := ""
				if m.bakingProgress.DownloadedBytes == 0 {
					spinPrefix = m.spinner.View() + " "
				}
				metaLine := fmt.Sprintf("%s%s%8s  %-10s%s", spinPrefix, partTag, bytesStr, speedStr, extraConn)
				content = lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(styleDim.Render(strings.TrimSpace(metaLine)))
			}
		} else {
			extra := ""
			if m.config.Aria2c {
				extra = fmt.Sprintf("  · aria2c (%d)", m.config.Connections)
			}
			conn := m.spinner.View() + " " + styleDim.Render("connecting to server…"+extra)
			content = lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(conn)
		}

		stageBlock = fmt.Sprintf("%s\n\n%s", header, content)
		var queueInfo []string
		if len(m.queue) > 0 {
			queueInfo = append(queueInfo, fmt.Sprintf("%d waiting", len(m.queue)))
		}
		if m.queueDone > 0 {
			queueInfo = append(queueInfo, fmt.Sprintf("%d done", m.queueDone))
		}
		if len(m.queueFailed) > 0 {
			queueInfo = append(queueInfo, fmt.Sprintf("%d failed", len(m.queueFailed)))
		}
		if m.queueNote != "" {
			queueInfo = append(queueInfo, m.queueNote)
		}
		if len(queueInfo) > 0 {
			stageBlock += "\n\n" + lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(styleDim.Render(strings.Join(queueInfo, " · ")))
		}
		if m.addingLink {
			m.queueInput.SetWidth(panelWidth - 12)
			stageBlock += "\n\n" + RenderTrayInput("next link", panelWidth, m.queueInput.View(), "add ", strings.TrimSpace(m.queueInput.Value()) == "")
		}

	case StageBaked:
		statusText := "downloaded"
		if m.FailedItems > 0 {
			statusText += fmt.Sprintf(" · %d failed", m.FailedItems)
		}
		status := lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(styleRegular.Render(statusText))
		home, _ := os.UserHomeDir()
		path := lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(styleDim.Render(units.ShortenPath(m.FinalPath, home, panelWidth)))
		failures := m.Failures()
		for _, f := range failures[max(len(failures)-5, 0):] {
			path += "\n" + lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(styleError.Render(units.Truncate("✗ "+f, 2*panelWidth)))
		}
		again := lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(styleRegular.Render("↵ download another"))
		stageBlock = fmt.Sprintf("%s\n%s\n\n%s", status, path, again)

	case StageError:
		errHeader := lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(styleError.Render("download failed"))
		errLines := units.WrapText(m.errText, panelWidth)
		var wrapped []string
		for _, l := range errLines {
			wrapped = append(wrapped, lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(styleDim.Render(l)))
		}
		retry := lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(styleRegular.Render("↵ retry"))
		stageBlock = fmt.Sprintf("%s\n%s\n\n%s", errHeader, strings.Join(wrapped, "\n"), retry)

	case StageSettings:
		m.settingsDir.SetWidth(22)
		stageBlock = RenderSettingsView(panelWidth, m.settingsTab, m.settingsIndex, m.editingDir, m.settingsDir, m.config)
	}

	hints := stageHints[m.stage]
	if m.stage == StageBaking && m.postSeeding {
		hints = [][2]string{{"a", "add link"}, {"esc", "stop seeding"}, {"^c", "quit"}}
	}
	if m.stage == StageBaking && m.addingLink {
		hints = [][2]string{{"↵", "add"}, {"esc", "close"}, {"^c", "quit"}}
	}
	if m.stage == StageSelecting && m.pickable() {
		hints = [][2]string{{"↑↓", "move"}, {"space", "choose"}, {"↵", "download"}, {"esc", "back"}, {"^c", "quit"}}
	}
	if m.stage == StageInput && panelWidth < 70 {
		hints = [][2]string{
			{"↵", "bake"},
			{"^f", "search torrent"},
			{"^e", "seed"},
			{"^s", "settings"},
			{"^c", "quit"},
		}
	}
	if m.stage == StageInput && panelWidth < 58 {
		hints = [][2]string{
			{"↵", "bake"},
			{"^f", "search torrent"},
			{"^c", "quit"},
		}
	}
	footer := lipgloss.NewStyle().Width(panelWidth).Align(lipgloss.Center).Render(RenderFooterHints(hints))

	boxContent := fmt.Sprintf("%s\n\n%s\n\n%s", headerBlock, stageBlock, footer)

	placed := lipgloss.Place(vWidth, vHeight, lipgloss.Center, lipgloss.Center, boxContent)

	v := tea.NewView(placed)
	v.AltScreen = true
	return v
}
