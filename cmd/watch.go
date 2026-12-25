package cmd

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/KabosuNeko/anpan/internal/core"
	"github.com/KabosuNeko/anpan/internal/engine"
	"github.com/KabosuNeko/anpan/internal/system"
	"github.com/KabosuNeko/anpan/internal/units"
	"github.com/spf13/cobra"
)

var (
	watchOutDir      string
	watchLimit       string
	watchConnections int
	watchIntervalSec int

	watchCmd = &cobra.Command{
		Use:   "watch [folder]",
		Short: "Watch a directory and automatically download dropped torrents/magnets",
		Long: `Watch a directory (default: ~/Downloads/watch) for incoming .torrent, .magnet, or link files.

When a file is detected:
  - Download begins automatically in the background, at most 3 files at once
  - Video and gallery links work as in the app, in the quality set in the settings
  - Every link in the file is downloaded, one link per line
  - The completed file is moved to <watch_dir>/.processed/
  - A failed file is moved to <watch_dir>/.failed/ with the links that failed
  - A .txt file without any link is left alone
  - A desktop notification is sent upon completion

Examples:
  anpan watch
  anpan watch ~/Torrents/watch --out-dir ~/Downloads/Media --limit 10M`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			watchDir := "~/Downloads/watch"
			if len(args) > 0 {
				watchDir = args[0]
			}
			resolvedWatchDir := units.ResolveUserPath(watchDir)

			// Not the watch dir itself: downloaded .txt/.torrent files would be picked up as new jobs.
			resolvedOutDir := filepath.Join(resolvedWatchDir, "done")
			if watchOutDir != "" {
				resolvedOutDir = units.ResolveUserPath(watchOutDir)
			}

			fmt.Println("✦ anpan watch daemon started")
			printf("  Watching:     %s\n", resolvedWatchDir)
			printf("  Destination:  %s\n", resolvedOutDir)
			fmt.Println("  Drop .torrent, .magnet, or .txt links here to download automatically.")
			fmt.Println("  (Press Ctrl+C to stop)")

			ctx, cancel := signalContext("\n✦ Stopping watch daemon…")
			defer cancel()

			config := watchConfig(cmd)

			cfg := engine.WatcherConfig{
				WatchDir:      resolvedWatchDir,
				OutDir:        resolvedOutDir,
				CheckInterval: time.Duration(watchIntervalSec) * time.Second,
				Download: func(ctx context.Context, target, dir string) error {
					return watchDownload(ctx, config, target, dir)
				},
				OnDownloadDone: func(file string, target string) {
					printf("✓ Finished: %s\n", file)
					system.SendNotification("anpan", fmt.Sprintf("Download complete: %s", filepath.Base(file)))
				},
				OnError: func(file string, err error) {
					printf("✗ Failed (%s): %v\n", file, err)
				},
			}

			err := engine.StartWatcher(ctx, cfg)
			if err != nil && ctx.Err() == nil {
				return err
			}
			return nil
		},
	}
)

func watchConfig(cmd *cobra.Command) system.AnpanConfig {
	config := system.LoadConfig()
	if cmd.Flags().Changed("limit") {
		config.SpeedLimit = watchLimit
	}
	if cmd.Flags().Changed("connections") {
		config.Connections = watchConnections
	}
	config.TorrentSeedRatio = "off" // a seeding torrent would keep its place in the queue
	return config
}

func watchDownload(ctx context.Context, config system.AnpanConfig, link, dir string) error {
	direct := &core.TargetInspection{Type: core.TargetDirect, URL: link}
	target := direct
	if !strings.HasPrefix(strings.ToLower(link), "ftp://") {
		var err error
		if target, err = core.InspectTarget(ctx, link); err != nil {
			return err
		}
	}
	saved, err := core.Download(ctx, config, target, dir, engine.BakeHandlers{})
	if err != nil && saved == "" && target.Type == core.TargetVideo && strings.Contains(err.Error(), "Unsupported URL") {
		// Not a video page: a plain file whose link does not look like one.
		_, err = core.Download(ctx, config, direct, dir, engine.BakeHandlers{})
	}
	return err
}

func init() {
	watchCmd.Flags().StringVarP(&watchOutDir, "out-dir", "o", "", "Destination directory for downloaded content (default <watch_dir>/done)")
	watchCmd.Flags().StringVarP(&watchLimit, "limit", "l", "", "Download speed limit (e.g. 5M, 500K); if not set, uses speedLimit from config.json")
	watchCmd.Flags().IntVarP(&watchConnections, "connections", "x", 16, "Maximum aria2c connections; if not set, uses connections from config.json")
	watchCmd.Flags().IntVar(&watchIntervalSec, "interval", 3, "Scan interval in seconds")

	rootCmd.AddCommand(watchCmd)
}
