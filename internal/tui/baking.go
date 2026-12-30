package tui

import (
	"context"
	"errors"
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
	m.history.reload()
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

// bakingKey handles the keys while a download runs.
func (m *Model) bakingKey(key string) (_ tea.Cmd, handled bool) {
	switch key {
	case "a":
		m.addingLink = true
		m.queueNote = ""
		return m.queueInput.Focus(), true
	case "esc":
		return m.cancelBake(), true
	}
	return nil, false
}

// addLinkKey handles the keys of the input for the next link.
func (m *Model) addLinkKey(key string) (_ tea.Cmd, handled bool) {
	switch key {
	case "enter":
		m.enqueue(m.queueInput.Value())
	case "esc":
	default:
		return nil, false
	}
	m.addingLink = false
	m.queueInput.Reset()
	return nil, true
}

// cancelBake stops the running download, or ends the seeding of a complete one, and goes on with the queue.
func (m *Model) cancelBake() tea.Cmd {
	m.cancelOp()
	if m.ExitWhenDone && !m.postSeeding && len(m.queue) == 0 {
		// The cancelled download reports back once its partial files
		// are gone; that result moves the batch to its next item.
		m.stage = StageInput
		return nil
	}
	m.opSeq++
	switch {
	case len(m.queue) > 0 && !m.postSeeding:
		return m.queueStep(m.chosenDest, errors.New("cancelled"))
	case m.postSeeding && m.queueUsed():
		return m.queueStep(m.chosenDest, nil)
	case m.postSeeding:
		m.stage = StageBaked
		m.FinalPath = m.chosenDest
	default:
		m.stage = StageInput
	}
	return nil
}

// bakeDone records how a download ended and starts the next one of the queue.
func (m *Model) bakeDone(path string, err error) tea.Cmd {
	m.FailedItems, m.partialErr = 0, nil
	var partial *engine.PartialPlaylistError
	if errors.As(err, &partial) {
		m.FailedItems, m.partialErr = partial.Failed, partial
	} else if err != nil {
		m.fail(err.Error())
		m.notify("✗ Download failed: " + err.Error())
		if m.queueUsed() {
			return m.queueStep("", err)
		}
		return nil
	}
	m.stage = StageBaked
	m.FinalPath = path
	m.saveLyrics(path)

	title := filepath.Base(path)
	switch {
	case m.probeResult != nil && m.probeResult.Meta.Title != "":
		title = m.probeResult.Meta.Title
	case m.playlistMeta != nil && m.playlistMeta.Title != "":
		title = m.playlistMeta.Title
	case m.archivePost != nil && m.archivePost.Title != "":
		title = m.archivePost.Title
	case m.target != nil && m.target.Name != "":
		title = m.target.Name
	}
	if m.FailedItems > 0 {
		title += fmt.Sprintf(" (%d failed)", m.FailedItems)
	}
	m.notify("✓ Finished: " + title)
	if m.queueUsed() {
		return m.queueStep(path, nil)
	}
	return nil
}

// saveLyrics fetches the synced lyrics of a finished audio track in the background.
func (m *Model) saveLyrics(audioPath string) {
	if m.config.Lyrics == "off" || len(m.portions) <= m.selectedPortion || m.portions[m.selectedPortion].Kind != engine.PortionKindAudio ||
		m.probeResult == nil || m.probeResult.Meta.Title == "" {
		return
	}
	meta, background := m.probeResult.Meta, m.background
	duration := float64(0)
	if meta.Duration != nil {
		duration = *meta.Duration
	}
	background.Add(1)
	go func() {
		defer background.Done()
		if lyr, err := engine.FetchLyrics(context.Background(), meta.Title, meta.Uploader, duration); err == nil && lyr != nil {
			_, _ = engine.SaveLrcFile(audioPath, lyr)
		}
	}()
}

func (m Model) bakingView(width int) string {
	p := m.bakingProgress
	var content string
	switch {
	case m.postSeeding:
		content = styleRegular.Render("downloaded, now seeding") + "\n" + styleSuccess.Render(seedStats(p))
	case m.processing:
		content = m.spinner.View() + " " + styleDim.Render("processing / merging…")
	case p.DownloadedBytes > 0 || p.TotalBytes != nil || p.FilesTotal > 0:
		content = m.progressView(width)
	default:
		content = m.spinner.View() + " " + styleDim.Render("connecting to server…"+m.aria2cNote())
	}
	view := centered(width, styleRegular.Render(units.Truncate(m.bakeTitle(), width))) + "\n\n" + centered(width, content)

	var queue []string
	for _, part := range []struct {
		count int
		label string
	}{{len(m.queue), "waiting"}, {m.queueDone, "done"}, {len(m.queueFailed), "failed"}} {
		if part.count > 0 {
			queue = append(queue, fmt.Sprintf("%d %s", part.count, part.label))
		}
	}
	if m.queueNote != "" {
		queue = append(queue, m.queueNote)
	}
	if len(queue) > 0 {
		view += "\n\n" + centered(width, styleDim.Render(strings.Join(queue, " · ")))
	}
	if m.addingLink {
		m.queueInput.SetWidth(width - 12)
		view += "\n\n" + RenderTrayInput("next link", width, m.queueInput.View(), "add ", strings.TrimSpace(m.queueInput.Value()) == "")
	}
	return view
}

func (m Model) aria2cNote() string {
	if !m.config.Aria2c {
		return ""
	}
	return fmt.Sprintf("  · aria2c (%d)", m.config.Connections)
}

// progressView shows a bar when the size is known, and else what has arrived so far.
func (m Model) progressView(width int) string {
	p := m.bakingProgress
	part := ""
	switch {
	case p.FilesTotal > 0:
		part = fmt.Sprintf("[%d/%d files] ", p.FilesDone, p.FilesTotal)
	case p.PlaylistItem > 0 && p.PlaylistTotal > 0:
		part = fmt.Sprintf("[%d/%d] ", p.PlaylistItem, p.PlaylistTotal)
	case p.TotalParts > 1:
		part = fmt.Sprintf("[%d/%d] ", p.Part+1, p.TotalParts)
	}
	source := m.aria2cNote()
	if p.Seeders != nil {
		source = fmt.Sprintf("  · P2P (%d peers, %d seeds)", p.Connections, *p.Seeders)
	}
	speed := units.FormatSpeed(p.Speed)

	fraction := p.Fraction
	if p.FilesTotal == 0 {
		if p.TotalBytes == nil || *p.TotalBytes <= 0 {
			if p.DownloadedBytes == 0 {
				part = m.spinner.View() + " " + part
			}
			stats := fmt.Sprintf("%s%8s  %-10s%s", part, units.FormatBytes(p.DownloadedBytes), speed, source)
			return styleDim.Render(strings.TrimSpace(stats))
		}
		fraction = p.DownloadedBytes / *p.TotalBytes
	}
	eta := units.FormatDuration(p.ETA)
	if eta != "" {
		eta += " left"
	}
	stats := fmt.Sprintf("%s%10s  %-12s%s", part, speed, eta, source)
	return RenderCrustBar(fraction, min(40, width-10)) + "\n" + styleDim.Render(strings.TrimSpace(stats))
}
