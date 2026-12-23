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
	Version   = "1.1.0"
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
				fmt.Printf("anpan — batch queue (%d items)\n", total)
			}

			failed := 0
			for i, target := range targets {
				if batch {
					fmt.Printf("\n[%d/%d] → %s\n", i+1, total, target)
				}

				model := tui.NewModel(Version, target, outputDir)
				model.ExitWhenDone = batch
				p := tea.NewProgram(model)
				model.SetProgram(p)

				finalModel, err := p.Run()
				m, ok := finalModel.(tui.Model)
				if ok {
					m.Stop()
				}
				if err != nil {
					if !batch || errors.Is(err, tea.ErrInterrupted) {
						return err
					}
					failed++
					fmt.Printf("✗ failed: %v\n", err)
					continue
				}
				if !ok {
					continue
				}
				switch {
				case m.FinalPath != "" && m.FailedItems > 0:
					fmt.Printf("done → %s (%d failed)\n", m.FinalPath, m.FailedItems)
					for _, reason := range m.Failures() {
						fmt.Printf("  ✗ %s\n", reason)
					}
				case m.FinalPath != "" && batch:
					fmt.Printf("✓ done → %s\n", m.FinalPath)
				case m.FinalPath != "":
					fmt.Printf("done → %s\n", m.FinalPath)
				case batch && m.Failed != "":
					failed++
					fmt.Printf("✗ failed: %s\n", m.Failed)
				}
				if batch && (m.Cancelled || !m.Finished()) { // ctrl+c or a signal
					fmt.Printf("\n✗ batch stopped (%d of %d items not run)\n", total-i-1, total)
					return nil
				}
			}

			if batch {
				fmt.Printf("\n✓ batch queue completed (%d items, %d failed)\n", total, failed)
			}

			check := system.CheckUpdate(context.Background(), Version, nil)
			if check != nil && check.UpdateAvailable {
				fmt.Printf("\033[33m✦ update available:\033[0m %s → \033[32mv%s\033[0m (run: \033[1manpan update\033[0m)\n", Version, check.LatestVersion)
			}

			return nil
		},
	}
)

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
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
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
