package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/anpan/internal/engine"
	"github.com/KabosuNeko/anpan/internal/system"
	"github.com/KabosuNeko/anpan/internal/tui"
	"github.com/spf13/cobra"
)

var (
	Version   = "1.1.3"
	outputDir string
	inputFile string

	rootCmd = &cobra.Command{
		Use:   "anpan [url|magnet|file...]",
		Short: "anpan — feed a link, bake a file.",
		Long: `anpan — feed a link, bake a file.
(youtube · x · instagram · soundcloud · torrent · pixiv · and more)

Usage:
  anpan [url|magnet|file...] [options]
  anpan -i urls.txt

Examples:
  anpan https://youtu.be/dQw4w9WgXcQ
  anpan -o ~/Videos https://youtu.be/dQw4w9WgXcQ
  anpan -i list.txt
  anpan url1 url2 url3
  anpan                 (prompts for input)`,
		// Without this cobra takes a link for an unknown subcommand.
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			defer system.WaitNotifications()
			var targets []string

			if inputFile != "" {
				links, err := readLinks(inputFile)
				if err != nil {
					return fmt.Errorf("could not read input file: %w", err)
				}
				targets = links
			}

			for _, arg := range args {
				trimmed := strings.TrimSpace(arg)
				if trimmed != "" {
					targets = append(targets, trimmed)
				}
			}

			if len(targets) == 0 {
				targets = []string{""}
			}

			total := len(targets)
			batch := total > 1
			if batch {
				printf("anpan — batch queue (%d items)\n", total)
			}

			failed, incomplete := 0, 0
			batchErr := func() error {
				if failed+incomplete == 0 {
					return nil
				}
				cmd.SilenceUsage = true
				return fmt.Errorf("%d of %d items failed or are incomplete", failed+incomplete, total)
			}
			incompleteNote := func() string {
				if incomplete == 0 {
					return ""
				}
				return fmt.Sprintf(", %d incomplete", incomplete)
			}
			for i, target := range targets {
				if batch {
					printf("\n[%d/%d] → %s\n", i+1, total, target)
				}

				model := tui.NewModel(Version, target, outputDir)
				model.ExitWhenDone = batch
				model.UpdateHint = updateHint
				finalModel, err := runModel(model)
				m, ok := finalModel.(tui.Model)
				if ok {
					m.Stop()
				}
				if batch && ok && errors.Is(err, tea.ErrInterrupted) {
					m.Cancelled, err = true, nil
				}
				if err != nil {
					if !batch {
						return err
					}
					failed++
					printf("✗ failed: %v\n", err)
					continue
				}
				if !ok {
					continue
				}
				switch {
				case m.FinalPath != "" && len(m.Failures()) > 0:
					incomplete++
					printf("done → %s (%d failed)\n", m.FinalPath, max(m.FailedItems, len(m.Failures())))
					for _, reason := range m.Failures() {
						printf("  ✗ %s\n", reason)
					}
				case m.FinalPath != "" && batch:
					printf("✓ done → %s\n", m.FinalPath)
				case m.FinalPath != "":
					printf("done → %s\n", m.FinalPath)
				case batch && m.Failed != "":
					failed++
					printf("✗ failed: %s\n", m.Failed)
				case batch && len(m.Failures()) > 0: // stopped while its queue ran
					failed++
					for _, reason := range m.Failures() {
						printf("✗ failed: %s\n", reason)
					}
				}
				// By ctrl+c or a signal. After the last item there is nothing left to stop.
				if batch && (!m.Finished() || m.Cancelled && i < total-1) {
					note := ""
					if failed > 0 {
						note = fmt.Sprintf(", %d failed", failed)
					}
					printf("\n✗ batch stopped (%d of %d items not run%s%s)\n", total-i-1, total, note, incompleteNote())
					cmd.SilenceUsage, cmd.SilenceErrors = true, true // said above
					return errBatchStopped
				}
			}

			if batch {
				mark := "✓"
				if failed+incomplete > 0 {
					mark = "✗"
				}
				printf("\n%s batch queue completed (%d items, %d failed%s)\n", mark, total, failed, incompleteNote())
			}

			check := system.CheckUpdate(context.Background(), Version, nil)
			if check != nil && check.UpdateAvailable {
				printf("\033[33m✦ update available:\033[0m %s → \033[32mv%s\033[0m (\033[1m%s\033[0m)\n", Version, check.LatestVersion, updateHint())
			}

			if batch {
				return batchErr()
			}
			return nil
		},
	}
)

// runModel is a variable for the tests.
var runModel = func(m tui.Model) (tea.Model, error) {
	p := tea.NewProgram(m)
	m.SetProgram(p)
	return p.Run()
}

func init() {
	engine.UserAgent = "anpan/" + Version
	rootCmd.Flags().StringVarP(&outputDir, "out-dir", "o", "", "specify download output directory")
	rootCmd.Flags().StringVarP(&inputFile, "input", "i", "", "batch download from a text file (one URL per line)")
	rootCmd.Flags().StringVarP(&inputFile, "file", "f", "", "batch download from a text file (alias for -i)")
	rootCmd.Version = Version
}

// readLinks returns the lines of a link file without blank lines, comments
// and the byte order mark of Windows editors.
func readLinks(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var links []string
	for _, line := range strings.Split(strings.TrimPrefix(string(data), "\ufeff"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
			links = append(links, trimmed)
		}
	}
	return links, nil
}

func Execute() {
	rootCmd.SetErr(printableWriter{os.Stderr})
	os.Exit(exitCode(rootCmd.Execute()))
}

var errBatchStopped = errors.New("batch stopped")

// exitCode is 130 for a batch that was stopped, as shells report ctrl+c.
func exitCode(err error) int {
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errBatchStopped):
		return 130
	}
	return 1
}

// currentExecutable returns the resolved path of the running binary.
func currentExecutable() (string, error) {
	execPath, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("cannot locate current binary: %w", err)
	}
	execPath, err = filepath.EvalSymlinks(execPath)
	if err != nil {
		return "", fmt.Errorf("cannot resolve symlink: %w", err)
	}
	return execPath, nil
}

// pacmanOwned reports whether execPath is a system binary owned by a pacman package.
func pacmanOwned(execPath string) bool {
	if runtime.GOOS != "linux" ||
		(!strings.HasPrefix(execPath, "/usr/bin/") && !strings.HasPrefix(execPath, "/usr/local/bin/")) {
		return false
	}
	if _, err := exec.LookPath("pacman"); err != nil {
		return false
	}
	return exec.Command("pacman", "-Qo", execPath).Run() == nil
}

// updateHint says how to update this copy of anpan.
func updateHint() string {
	if execPath, err := currentExecutable(); err == nil && pacmanOwned(execPath) {
		return "use pacman/AUR helper"
	}
	return "run: anpan update"
}

// signalContext returns a context cancelled on SIGINT/SIGTERM, after printing msg.
func signalContext(msg string) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigChan
		fmt.Println(msg)
		cancel()
	}()
	return ctx, cancel
}
