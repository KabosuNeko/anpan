package tui

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/anpan/internal/units"
)

type DestOption struct {
	Label    string
	Path     string
	IsCustom bool
}

func BuildDestOptions(defaultOutDir string) []DestOption {
	home, _ := os.UserHomeDir()
	cwd, _ := os.Getwd()

	cleanDef, _ := filepath.Abs(units.ResolveUserPath(defaultOutDir))
	cleanDownloads, _ := filepath.Abs(filepath.Join(home, "Downloads"))
	cleanVideos, _ := filepath.Abs(filepath.Join(home, "Videos"))
	cleanCwd, _ := filepath.Abs(cwd)

	var opts []DestOption
	opts = append(opts, DestOption{
		Label: fmt.Sprintf("[↵] %s (default)", units.ShortenPath(defaultOutDir, home, 28)),
		Path:  defaultOutDir,
	})

	if cleanDownloads != cleanDef {
		opts = append(opts, DestOption{
			Label: units.ShortenPath(filepath.Join(home, "Downloads"), home, 28),
			Path:  filepath.Join(home, "Downloads"),
		})
	}
	if cleanVideos != cleanDef {
		opts = append(opts, DestOption{
			Label: units.ShortenPath(filepath.Join(home, "Videos"), home, 28),
			Path:  filepath.Join(home, "Videos"),
		})
	}
	if cleanCwd != cleanDef {
		opts = append(opts, DestOption{
			Label: "Current folder (./)",
			Path:  cwd,
		})
	}
	opts = append(opts, DestOption{
		Label:    "[O] Custom path…",
		IsCustom: true,
	})

	return opts
}

// bakeOrAsk starts baking parts parts into the default folder, or first asks for the folder
// if the settings say so and the -o flag does not name one.
func (m *Model) bakeOrAsk(title, sub string, parts int) tea.Cmd {
	if m.config.AskSaveDir && m.initialOutDir == "" {
		m.promptDest(title, sub)
		return nil
	}
	return m.bakeInto(m.outputDir(), parts)
}

// promptDest opens the destination picker for the pending download.
func (m *Model) promptDest(title, sub string) {
	m.stage = StageDest
	m.isCustomDest = false
	m.destIndex = 0
	m.destTargetTitle = title
	m.destTargetSub = sub
}

func (m *Model) openCustomDest() {
	m.isCustomDest = true
	m.destInput.SetValue(m.outputDir())
	m.destInput.Focus()
}

// destKey handles the keys of the question where to save.
func (m *Model) destKey(key string) (_ tea.Cmd, handled bool) {
	if m.isCustomDest {
		switch key {
		case "esc":
			m.isCustomDest = false
			return nil, true
		case "enter":
			dest := cmp.Or(strings.TrimSpace(m.destInput.Value()), m.config.OutDir)
			return m.bakeInto(units.ResolveUserPath(dest), 1), true
		}
		return nil, false
	}

	opts := BuildDestOptions(m.outputDir())
	switch key {
	case "esc":
		m.stage = StageInput
		if len(m.portions) > 0 {
			m.stage = StageSelecting
		}
		return nil, true
	case "enter":
		if opt := opts[m.destIndex]; !opt.IsCustom {
			return m.bakeInto(opt.Path, 1), true
		}
		m.openCustomDest()
		return nil, true
	case "o", "O":
		m.openCustomDest()
		return nil, true
	}
	return nil, stepCursor(key, &m.destIndex, len(opts))
}

func RenderDestView(width int, title string, subtitle string, isCustom bool, destIndex int, customInput textinput.Model, defaultOutDir string) string {
	var topBlock string
	if title != "" {
		topBlock = centered(width, styleRegular.Render(units.Truncate(title, width))+"\n"+styleDim.Render(subtitle)) + "\n\n"
	}

	var content string
	if isCustom {
		prompt := styleDim.Render("enter directory path (↵ confirm, esc back):")
		inputStr := styleDim.Render("> ") + customInput.View()
		content = fmt.Sprintf("%s\n%s", prompt, inputStr)
	} else {
		opts := BuildDestOptions(defaultOutDir)
		var labels []string
		for _, o := range opts {
			labels = append(labels, o.Label)
		}
		content = renderChoices(labels, destIndex)
	}

	card := RenderBunCard("choose save folder", width, content)
	return topBlock + card
}
