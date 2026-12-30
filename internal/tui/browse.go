package tui

import (
	"cmp"
	"fmt"
	"image/color"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/KabosuNeko/anpan/internal/engine"
	"github.com/KabosuNeko/anpan/internal/units"
)

type BrowseCategory struct {
	Key   string
	Label string
}

var BrowseCategories = []BrowseCategory{
	{Key: "all", Label: "All"},
	{Key: "anime", Label: "Anime"},
	{Key: "movies", Label: "Movies"},
	{Key: "tv", Label: "TV"},
	{Key: "games", Label: "Games"},
	{Key: "seeding", Label: "Seeding"},
}

func GetSourceBadge(src string) (string, color.Color) {
	tag := strings.ToUpper(src)
	switch strings.ToLower(src) {
	case "yts":
		return "YTS", colorBreadDough
	case "eztv":
		return "EZTV", colorBreadCrust
	case "nyaa":
		return "NYAA", colorBreadDough
	case "subsplease", "sub":
		return "SUB", colorBreadCrust
	case "thepiratebay", "tpb":
		return "TPB", colorBreadDough
	case "1337x", "1337":
		return "1337", colorBreadCrust
	case "fitgirl", "fitg":
		return "FITG", colorBreadDough
	default:
		if len(tag) > 4 {
			tag = tag[:4]
		}
		return tag, colorDim
	}
}

func FormatSortLabel(sortMode string) string {
	switch strings.ToLower(sortMode) {
	case "seeds":
		return "seeds ↓"
	case "size", "size-desc":
		return "size ↓"
	case "size-asc", "size-up", "smallest":
		return "size ↑"
	case "peers", "leechers", "activity":
		return "peers ↓"
	case "name":
		return "name A–Z"
	case "source":
		return "source A–Z"
	default:
		return sortMode
	}
}

func renderRoundedBox(title string, width int, contentLines []string, focused bool) string {
	width = max(width, 20)
	innerW := width - 2
	contentMaxW := max(width-4, 1)

	borderStyle := styleDim
	titleStyle := styleRegular
	if focused {
		borderStyle = styleTitle
		titleStyle = styleSelected
	}

	tail := max(innerW-lipgloss.Width(title)-3, 0)
	topBorder := borderStyle.Render("╭─ ") + titleStyle.Render(title) + borderStyle.Render(" "+strings.Repeat("─", tail)+"╮")

	var renderedLines []string
	for _, line := range contentLines {
		clipped := lipgloss.NewStyle().MaxWidth(contentMaxW).Render(line)
		pad := max(contentMaxW-lipgloss.Width(clipped), 0)
		renderedLines = append(renderedLines, borderStyle.Render("│ ")+clipped+strings.Repeat(" ", pad)+borderStyle.Render(" │"))
	}

	bottomBorder := borderStyle.Render("╰" + strings.Repeat("─", innerW) + "╯")

	all := append([]string{topBorder}, renderedLines...)
	all = append(all, bottomBorder)
	return strings.Join(all, "\n")
}

// view draws the search screen.
func (b browse) view(width, height int, seed seeding) string {
	if width <= 0 {
		width = 80
	}
	width = max(width, 48)
	const sidebarWidth = 16
	twoColumns := width >= 64
	rightWidth := width
	if twoColumns {
		rightWidth = width - sidebarWidth - 2
	}

	var title string
	var lines []string
	switch {
	case b.category == "seeding":
		title, lines = "Seeding", seedingLines(seed, rightWidth)
	case b.region == "detail" && b.detail != nil:
		title, lines = b.listTitle(), detailLines(*b.detail, rightWidth)
	default:
		title, lines = b.listTitle(), b.listLines(rightWidth, max(height-10, 8))
	}
	lines = append(lines, make([]string, max(max(height-10, 8)-len(lines), 0))...)
	right := b.searchBox(rightWidth) + "\n" +
		renderRoundedBox(title, rightWidth, lines, b.region == "content" || b.region == "detail")

	header := styleTitle.Render("🍞 anpan") + styleDim.Render(" · torrent search & browse")
	if b.status != "" {
		header += "  " + styleSuccess.Render("✓ "+b.status)
	}
	var main string
	if twoColumns {
		column := lipgloss.NewStyle()
		main = lipgloss.JoinHorizontal(lipgloss.Top, column.Width(sidebarWidth).Render(b.sidebar()), " ", column.Width(rightWidth).Render(right))
	} else {
		main = b.categoryBar() + "\n\n" + right
	}
	return header + "\n\n" + main + "\n\n" + centered(width, RenderFooterHints(browseHints(width)))
}

func browseHints(width int) [][2]string {
	switch {
	case width >= 110:
		return [][2]string{{"↑↓←→", "move"}, {"↵/d", "download"}, {"D", "folder"}, {"c", "files"}, {"i", "info"}, {"f", "filter"}, {"s", "sort"}, {"y", "copy"}, {"tab", "switch"}, {"esc", "back"}, {"^c", "quit"}}
	case width >= 88:
		return [][2]string{{"↑↓", "move"}, {"↵", "dl"}, {"D", "folder"}, {"c", "files"}, {"i", "info"}, {"f", "filter"}, {"s", "sort"}, {"y", "copy"}, {"esc", "back"}}
	}
	return [][2]string{{"↑↓", "move"}, {"↵", "dl"}, {"i", "info"}, {"esc", "back"}}
}

func (b browse) sidebar() string {
	lines := []string{""}
	for _, cat := range BrowseCategories {
		switch {
		case cat.Key != b.category:
			lines = append(lines, styleDim.Render("  "+cat.Label))
		case b.region == "sidebar":
			lines = append(lines, styleTitle.Render("▌ ")+styleSelected.Render(cat.Label))
		default:
			lines = append(lines, styleDim.Render("▎ ")+styleRegular.Render(cat.Label))
		}
	}
	return strings.Join(lines, "\n")
}

// categoryBar takes the place of the sidebar on a narrow screen.
func (b browse) categoryBar() string {
	var labels []string
	for _, cat := range BrowseCategories {
		if cat.Key == b.category {
			labels = append(labels, styleTitle.Render("["+cat.Label+"]"))
		} else {
			labels = append(labels, styleDim.Render(cat.Label))
		}
	}
	return strings.Join(labels, "  ")
}

func (b browse) searchBox(width int) string {
	const hint = "Search keywords or paste magnet link…"
	focused, query := b.region == "search", b.input.Value()
	prompt, cursor := styleDim.Render("❯ "), ""
	if focused {
		prompt, cursor = styleTitle.Render("❯ "), styleTitle.Render("█")
	}
	var text string
	switch {
	case query != "":
		text = styleRegular.Render(query) + cursor
	case focused:
		text = cursor + styleDim.Render(" "+hint)
	default:
		text = styleDim.Render(hint)
	}
	return renderRoundedBox("Search", width, []string{prompt + text}, focused)
}

func seedingLines(seed seeding, width int) []string {
	if !seed.active {
		return []string{
			styleDim.Render("No active torrent seeding session."),
			"",
			styleRegular.Render("Press ") + styleTitle.Render("^E") + styleRegular.Render(" or drop a file/folder to seed to BitTorrent."),
		}
	}
	lines := []string{
		styleTitle.Render("Active Seeding Session"),
		"",
		styleRegular.Render("Name: ") + styleSelected.Render(seed.name),
	}
	if seed.progress.Speed > 0 {
		lines = append(lines, styleDim.Render("Upload Speed: ")+styleSuccess.Render(units.FormatSpeed(seed.progress.Speed)))
	}
	if seed.progress.DownloadedBytes > 0 {
		lines = append(lines, styleDim.Render("Uploaded: ")+styleRegular.Render(units.FormatBytes(seed.progress.DownloadedBytes)))
	}
	if seed.progress.Connections > 0 {
		lines = append(lines, styleDim.Render(fmt.Sprintf("Peers: %d", seed.progress.Connections)))
	}
	if seed.magnet != "" {
		lines = append(lines, "", styleDim.Render("Magnet: ")+styleSelected.Render(units.Truncate(seed.magnet, width-10)))
	}
	return lines
}

func detailLines(r engine.TorrentSearchResult, width int) []string {
	tag, color := GetSourceBadge(r.Source)
	health := "-"
	if r.Seeders > 0 || r.Leechers > 0 {
		health = fmt.Sprintf("%d seeders · %d leechers", r.Seeders, r.Leechers)
	}
	lines := []string{
		styleSelected.Render(units.Truncate(r.Title, width-10)) + "  " + lipgloss.NewStyle().Foreground(color).Bold(true).Render(tag),
		styleSubtle.Render(strings.Repeat("─", width-6)),
		"",
		styleDim.Render("Size:    ") + styleRegular.Render(sizeText(r)),
		styleDim.Render("Health:  ") + styleSuccess.Render(health),
	}
	if r.Category != "" {
		lines = append(lines, styleDim.Render("Category:")+styleDim.Render(" "+r.Category))
	}
	if r.InfoHash != "" {
		lines = append(lines, styleDim.Render("Hash:    ")+styleSelected.Render(r.InfoHash))
	}
	if r.Magnet != "" {
		lines = append(lines, styleDim.Render("Magnet:  ")+styleSelected.Render(units.Truncate(r.Magnet, width-14)))
	}
	keys := ""
	for _, k := range [][2]string{{"↵/d", "Download"}, {"D", "Folder"}, {"c", "Files"}, {"y", "Copy"}} {
		keys += styleTitle.Render(k[0]) + styleRegular.Render(" "+k[1]+"   ")
	}
	return append(lines, "", keys+styleDim.Render("esc/i Close"))
}

func sizeText(r engine.TorrentSearchResult) string {
	return cmp.Or(units.FormatBytes(float64(r.SizeBytes)), "-")
}

func (b browse) listTitle() string {
	title := "Results"
	if b.input.Value() == "" {
		title = "Latest"
	}
	count := len(b.visible())
	if count == 0 {
		return title
	}
	filter := ""
	if b.minSeeds > 0 {
		filter = fmt.Sprintf(" [≥%ds]", b.minSeeds)
	}
	return fmt.Sprintf("%s (%d%s) · Page %d", title, count, filter, max(b.page, 1))
}

// listHead is the line above the results, or in place of them.
func (b browse) listHead(count int) string {
	switch {
	case b.searching:
		return styleTitle.Render("Searching torrent sources…")
	case count == 0 && b.input.Value() != "":
		return styleDim.Render(fmt.Sprintf("No results for \"%s\". Try other keywords.", units.Truncate(b.input.Value(), 32)))
	case count == 0:
		return styleDim.Render("Type keywords above or browse latest releases")
	}
	head := fmt.Sprintf("%d results across sources", count)
	if b.sort != "" {
		head += " · sort: " + FormatSortLabel(b.sort)
	}
	if b.minSeeds > 0 {
		head += fmt.Sprintf(" · min seeds: %d+", b.minSeeds)
	}
	return styleDim.Render(head)
}

const (
	sizeWidth   = 9
	seedsWidth  = 7
	sourceWidth = 5
)

// listLines shows the results around the cursor.
func (b browse) listLines(width, height int) []string {
	results := b.visible()
	count := len(results)
	lines := []string{b.listHead(count), ""}
	if count == 0 {
		return lines
	}
	numWidth := 3
	if count >= 1000 {
		numWidth = 4
	}
	// 4 for the box, 2 for the pointer, 4 for the spaces between the columns.
	titleWidth := max(width-4-2-4-numWidth-sizeWidth-seedsWidth-sourceWidth, 12)
	lines = append(lines, styleDim.Render(fmt.Sprintf("  %*s %-*s %*s %*s %*s",
		numWidth, "#", titleWidth, "Title", sizeWidth, "Size", seedsWidth, "Seeds", sourceWidth, "Src")))

	rows := max(height-4, 5)
	cursor := min(max(b.cursor, 0), count-1)
	start := max(cursor-rows+1, 0)
	end := min(start+rows, count)
	for i := start; i < end; i++ {
		lines = append(lines, resultRow(results[i], fmt.Sprintf("%*d", numWidth, i+1), titleWidth, i == cursor && b.region == "content"))
	}
	return append(lines, styleDim.Render(fmt.Sprintf("[▲ %d–%d of %d ▼]   ·   page %d   (press \"[\" or \"]\" for prev/next page)", start+1, end, count, max(b.page, 1))))
}

func resultRow(r engine.TorrentSearchResult, num string, titleWidth int, selected bool) string {
	pointer, numStyle, titleStyle, sizeStyle := "  ", styleDim, styleRegular, styleDim
	if selected {
		pointer, numStyle, titleStyle, sizeStyle = styleTitle.Render("❯ "), styleTitle, styleSelected, styleRegular
	}
	seeds, seedsStyle := "-", styleDim
	if r.Seeders > 0 {
		seedsStyle = styleSuccess
	}
	if r.Seeders > 0 || r.Leechers > 0 {
		seeds = strconv.Itoa(r.Seeders)
	}
	title := units.Truncate(r.Title, titleWidth)
	tag, color := GetSourceBadge(r.Source)
	return pointer + strings.Join([]string{
		numStyle.Render(num),
		titleStyle.Render(title) + strings.Repeat(" ", max(titleWidth-lipgloss.Width(title), 0)),
		sizeStyle.Render(fmt.Sprintf("%*s", sizeWidth, sizeText(r))),
		seedsStyle.Render(fmt.Sprintf("%*s", seedsWidth, seeds)),
		lipgloss.NewStyle().Foreground(color).Bold(selected).Render(fmt.Sprintf("%*s", sourceWidth, tag)),
	}, " ")
}
