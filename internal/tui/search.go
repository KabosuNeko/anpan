package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/anpan/internal/core"
	"github.com/KabosuNeko/anpan/internal/engine"
)

// browse is the state of the search screen.
type browse struct {
	category  string
	region    string // "sidebar" | "search" | "content" | "detail"
	input     textinput.Model
	history   inputHistory
	results   []engine.TorrentSearchResult
	cursor    int
	page      int
	sort      string
	minSeeds  int // 0 shows everything
	searching bool
	status    string
	detail    *engine.TorrentSearchResult
	seq       int
	cancel    context.CancelFunc
}

// visible returns the results that pass the seeds filter.
func (b browse) visible() []engine.TorrentSearchResult {
	if b.category == "seeding" { // it shows the session, not the results of the last search
		return nil
	}
	if b.minSeeds <= 0 {
		return b.results
	}
	var filtered []engine.TorrentSearchResult
	for _, r := range b.results {
		if r.Seeders >= b.minSeeds {
			filtered = append(filtered, r)
		}
	}
	return filtered
}

// selected returns the torrent under the cursor or shown in the detail view.
func (b browse) selected() (engine.TorrentSearchResult, bool) {
	if b.region == "detail" && b.detail != nil {
		return *b.detail, true
	}
	if results := b.visible(); b.region == "content" && len(results) > b.cursor {
		return results[b.cursor], true
	}
	return engine.TorrentSearchResult{}, false
}

func (b *browse) focus(region string) {
	b.region = region
	if region == "search" {
		b.input.Focus()
	} else {
		b.input.Blur()
	}
}

// cycleFocus moves to the next (dir 1) or previous (dir -1) region.
func (b *browse) cycleFocus(dir int) {
	if b.region == "detail" {
		b.toggleDetail()
		return
	}
	b.focus(cycleChoice([]string{"sidebar", "search", "content"}, b.region, 0, dir))
}

// toggleDetail opens the detail view of the torrent under the cursor or closes it.
func (b *browse) toggleDetail() {
	if b.region == "detail" {
		b.region = "content"
		b.detail = nil
	} else if results := b.visible(); len(results) > b.cursor {
		r := results[b.cursor] // a copy: sorting moves the results around
		b.region = "detail"
		b.detail = &r
	}
}

func (b *browse) cycleSeedsFilter() {
	b.minSeeds = cycleChoice([]int{0, 1, 5, 20}, b.minSeeds, 0, 1)
	shown := len(b.visible())
	b.cursor = max(min(b.cursor, shown-1), 0)
	b.status = fmt.Sprintf("Filter: All seeds (%d items)", shown)
	if b.minSeeds > 0 {
		b.status = fmt.Sprintf("Filter: Seeders ≥ %d (%d items)", b.minSeeds, shown)
	}
}

func (b *browse) cycleSort() {
	// An unknown sort from the config sorts by seeds, the choice after the last one.
	b.sort = cycleChoice(defaultSearchSortChoices, b.sort, len(defaultSearchSortChoices)-1, 1)
	engine.SortSearchResults(b.results, b.sort)
	b.status = "Sorted by " + FormatSortLabel(b.sort)
}

// startSearch runs a torrent search; only the newest request's results are shown.
func (m *Model) startSearch(query, category string, page int) tea.Cmd {
	if m.browse.cancel != nil {
		m.browse.cancel()
	}
	ctx, cancel := context.WithTimeout(m.ctx, 12*time.Second)
	m.browse.cancel = cancel
	m.browse.seq++
	seq := m.browse.seq
	sortBy := m.browse.sort
	return func() tea.Msg {
		defer cancel()
		results, err := engine.SearchTorrents(ctx, query, &engine.SearchOptions{
			Category: category,
			SortBy:   sortBy,
			Page:     page,
		})
		return searchResultsMsg{results: results, err: err, seq: seq}
	}
}

// search shows that a search runs and starts it in the open category.
func (m *Model) search(query string, page int) tea.Cmd {
	m.browse.searching = true
	m.browse.page = page
	return tea.Batch(m.spinner.Tick, m.startSearch(query, m.browse.category, page))
}

// searchDone shows new results. A page that has none or fails leaves the last one open.
func (m *Model) searchDone(msg searchResultsMsg) tea.Cmd {
	b := &m.browse
	if msg.seq != b.seq {
		return nil
	}
	b.searching = false
	page := b.page
	if page > 1 && (msg.err != nil || len(msg.results) == 0) {
		b.page--
		b.status = fmt.Sprintf("No more results on page %d (returned to page %d)", page, b.page)
		if msg.err != nil {
			b.status = fmt.Sprintf("Page error: %s (returned to page %d)", msg.err.Error(), b.page)
		}
		return toastAfter(3 * time.Second)
	}
	if msg.err != nil {
		b.status = "Search failed: " + msg.err.Error()
		return toastAfter(3 * time.Second)
	}
	b.results = msg.results
	engine.SortSearchResults(b.results, b.sort)
	b.cursor = 0
	if page > 1 {
		b.status = fmt.Sprintf("Loaded page %d (%d items)", page, len(b.results))
		return toastAfter(2 * time.Second)
	}
	return nil
}

func (m *Model) openSearch() tea.Cmd {
	m.stage = StageSearch
	m.browse.category = m.config.DefaultSearchCat
	if m.browse.category == "seeding" { // from a config edited by hand: the tab shows no results
		m.browse.category = "all"
	}
	m.browse.focus("search")
	m.browse.page = 1
	if len(m.browse.results) == 0 {
		return m.search("", 1)
	}
	return nil
}

// cycleCategory moves the sidebar selection by dir, wrapping around, and searches
// for the newly selected category.
func (m *Model) cycleCategory(dir int) tea.Cmd {
	idx := max(slices.IndexFunc(BrowseCategories, func(c BrowseCategory) bool { return c.Key == m.browse.category }), 0)
	m.browse.category = BrowseCategories[(idx+dir+len(BrowseCategories))%len(BrowseCategories)].Key
	if m.browse.category == "seeding" {
		return nil
	}
	m.browse.cursor = 0
	return m.search(m.browse.input.Value(), 1)
}

// turnPage loads the page delta pages further on; the seeding tab has none.
func (m *Model) turnPage(delta int) tea.Cmd {
	page := m.browse.page + delta
	if page < 1 || m.browse.category == "seeding" {
		return nil
	}
	m.browse.cursor = 0
	return m.search(m.browse.input.Value(), page)
}

// submitSearch searches for the text of the search box; a magnet link in it is opened instead.
func (m *Model) submitSearch() tea.Cmd {
	b := &m.browse
	q := strings.TrimSpace(b.input.Value())
	if strings.HasPrefix(strings.ToLower(q), "magnet:?") || engine.IsInfoHash(q) {
		b.input.Reset()
		b.input.Blur()
		m.urlInput.SetValue(q)
		return m.beginInspect(q)
	}
	b.history.submit(q)
	b.focus("content")
	if b.category == "seeding" { // that tab would hide the results
		b.category = "all"
	}
	return m.search(q, 1)
}

// searchBoxKey handles the keys of the search box; all others are text.
func (m *Model) searchBoxKey(key string) (_ tea.Cmd, handled bool) {
	switch key {
	case "enter":
		return m.submitSearch(), true
	case "esc":
		m.browse.focus("content")
	case "up", "ctrl+k":
		m.browse.history.step(&m.browse.input, true)
	case "down", "ctrl+j":
		m.browse.history.step(&m.browse.input, false)
	default:
		return nil, false
	}
	return nil, true
}

// searchKey handles the keys of the search screen.
func (m *Model) searchKey(key string) (_ tea.Cmd, handled bool) {
	b := &m.browse
	switch key {
	case "tab":
		b.cycleFocus(1)
		return nil, true
	case "shift+tab":
		b.cycleFocus(-1)
		return nil, true
	}
	if b.region == "search" {
		return m.searchBoxKey(key)
	}
	if cmd, handled := m.torrentKey(key); handled {
		return cmd, true
	}

	switch key {
	case "esc":
		if b.region == "detail" {
			b.toggleDetail()
		} else {
			m.stage = StageInput
		}
	case "/":
		b.focus("search")
	case "[", "<", "p":
		return m.turnPage(-1), true
	case "]", ">", "n":
		return m.turnPage(1), true
	case "f", "F":
		b.cycleSeedsFilter()
		return toastAfter(2 * time.Second), true
	case "s":
		b.cycleSort()
		return toastAfter(2 * time.Second), true
	case "i", "I":
		b.toggleDetail()
	case "enter", "right", "l", "space":
		if b.region == "sidebar" {
			b.region = "content"
		} else if key != "enter" {
			b.toggleDetail()
		}
	case "left", "h":
		if b.region == "content" {
			b.region = "sidebar"
		}
	case "up", "ctrl+k", "down", "ctrl+j":
		up := key == "up" || key == "ctrl+k"
		switch {
		case b.region == "sidebar" && up:
			return m.cycleCategory(-1), true
		case b.region == "sidebar":
			return m.cycleCategory(1), true
		case b.region == "content" && up && b.cursor == 0:
			b.focus("search")
		case b.region == "content":
			stepCursor(key, &b.cursor, len(b.visible()))
		}
	default:
		return nil, b.region == "content" && pageCursor(key, &b.cursor, len(b.visible()))
	}
	return nil, true
}

// torrentKey handles the keys that act on the selected torrent.
func (m *Model) torrentKey(key string) (_ tea.Cmd, handled bool) {
	r, ok := m.browse.selected()
	if !ok {
		return nil, false
	}
	switch key {
	case "enter", "d":
		return m.beginTorrentDownload(r, false), true
	case "D", "o", "O":
		return m.beginTorrentDownload(r, true), true
	case "c":
		m.targetTorrent(r)
		return m.listTorrentFiles(), true
	case "y", "Y":
		m.browse.status = copyMagnet(r.Magnet)
		return toastAfter(2 * time.Second), true
	}
	return nil, false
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
	sub := fmt.Sprintf("BitTorrent · %s", r.Source)
	if forceDest {
		m.promptDest(r.Title, sub)
		return nil
	}
	return m.bakeOrAsk(r.Title, sub, 1)
}

func toastAfter(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return toastClearMsg{} })
}
