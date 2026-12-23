package cmd

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"time"

	"github.com/KabosuNeko/anpan/internal/system"
	"github.com/spf13/cobra"
)

var updateCmd = &cobra.Command{
	Use:   "update",
	Short: "Update anpan to the latest version",
	RunE: func(cmd *cobra.Command, args []string) error {
		printf("✦ Checking for updates (current version: %s)...\n", Version)
		res := system.CheckUpdate(context.Background(), Version, &system.CheckUpdateOptions{Force: true})
		if res == nil {
			return fmt.Errorf("could not check latest version")
		}

		if !res.UpdateAvailable {
			printf("✓ You are already on the latest version (%s)\n", Version)
			return nil
		}

		printf("→ New version available: %s → v%s\n", Version, res.LatestVersion)

		execPath, err := currentExecutable()
		if err != nil {
			return err
		}

		if pacmanOwned(execPath) {
			fmt.Println("✦ anpan was installed with pacman (Arch Linux).")
			fmt.Println("→ Please update it with pacman, or with your AUR helper if it came from the AUR:")
			fmt.Println("   sudo pacman -Syu   (from a pacman repository)")
			fmt.Println("   yay -Syu --devel   (from the AUR, or paru -Syu --devel)")
			return nil
		}

		osName := runtime.GOOS
		archName := runtime.GOARCH

		assetExt := ".tar.gz"
		if osName == "windows" {
			assetExt = ".zip"
		}
		assetName := fmt.Sprintf("anpan-%s-%s%s", osName, archName, assetExt)
		downloadURL := fmt.Sprintf("https://github.com/KabosuNeko/anpan/releases/download/v%s/%s", res.LatestVersion, assetName)

		printf("→ Downloading %s ...\n", downloadURL)
		req, err := http.NewRequestWithContext(context.Background(), "GET", downloadURL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", "anpan/"+Version)
		client := &http.Client{Timeout: 10 * time.Minute}
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("download failed (HTTP %d), please install manually via install script", resp.StatusCode)
		}

		tmpArchive, err := os.CreateTemp("", "anpan-update-*"+assetExt)
		if err != nil {
			return err
		}
		defer os.Remove(tmpArchive.Name())

		if _, err := io.Copy(tmpArchive, resp.Body); err != nil {
			tmpArchive.Close()
			return err
		}
		tmpArchive.Close()

		sumsURL := fmt.Sprintf("https://github.com/KabosuNeko/anpan/releases/download/v%s/sha256sums.txt", res.LatestVersion)
		if err := system.VerifySHA256(context.Background(), tmpArchive.Name(), sumsURL, assetName, "anpan/"+Version); err != nil {
			return err
		}

		binary, err := extractBinary(tmpArchive.Name())
		if err != nil {
			return err
		}

		oldPath := execPath + ".old"
		_ = os.Remove(oldPath)
		_ = os.Rename(execPath, oldPath)

		if err := os.WriteFile(execPath, binary, 0o755); err != nil {
			_ = os.Rename(oldPath, execPath)
			return fmt.Errorf("failed to write binary (try running with sudo?): %w", err)
		}

		_ = os.Remove(oldPath)
		printf("✓ Successfully updated anpan to v%s!\n", res.LatestVersion)
		return nil
	},
}

func init() {
	rootCmd.AddCommand(updateCmd)
}
