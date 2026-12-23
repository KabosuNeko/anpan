package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestRootCmdFlags(t *testing.T) {
	if rootCmd.Use != "anpan [url|magnet|file...]" {
		t.Errorf("unexpected Use: %s", rootCmd.Use)
	}

	outDirFlag := rootCmd.Flags().Lookup("out-dir")
	if outDirFlag == nil || outDirFlag.Shorthand != "o" {
		t.Errorf("expected -o/--out-dir flag")
	}

	iFlag := rootCmd.Flags().Lookup("input")
	if iFlag == nil || iFlag.Shorthand != "i" {
		t.Errorf("expected -i/--input flag")
	}

	fFlag := rootCmd.Flags().Lookup("file")
	if fFlag == nil || fFlag.Shorthand != "f" {
		t.Errorf("expected -f/--file flag")
	}

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetArgs([]string{"--help"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("help command failed: %v", err)
	}
}

func TestUpdateCmd(t *testing.T) {
	if updateCmd.Use != "update" {
		t.Errorf("unexpected Use: %s", updateCmd.Use)
	}
}

func TestUninstallCmd(t *testing.T) {
	if uninstallCmd.Use != "uninstall" {
		t.Errorf("unexpected Use: %s", uninstallCmd.Use)
	}
	pFlag := uninstallCmd.Flags().Lookup("purge")
	if pFlag == nil || pFlag.Shorthand != "p" {
		t.Errorf("expected -p/--purge flag")
	}
	yFlag := uninstallCmd.Flags().Lookup("yes")
	if yFlag == nil || yFlag.Shorthand != "y" {
		t.Errorf("expected -y/--yes flag")
	}
}

func TestRootAcceptsLinksAsArguments(t *testing.T) {
	for _, args := range [][]string{{"https://youtu.be/x"}, {"-o", "/tmp", "magnet:?xt=urn:btih:x"}, {"a.torrent", "b.torrent"}} {
		cmd, rest, err := rootCmd.Find(args)
		if err != nil || cmd != rootCmd {
			t.Errorf("Find(%q) = %v, %v; want the root command", args, cmd.Name(), err)
			continue
		}
		if err := cmd.ValidateArgs(rest); err != nil {
			t.Errorf("ValidateArgs(%q) = %v", rest, err)
		}
	}
	if cmd, _, err := rootCmd.Find([]string{"search", "ubuntu"}); err != nil || cmd != searchCmd {
		t.Errorf("subcommands must still be found, got %v, %v", cmd.Name(), err)
	}
}

func TestReadLinksSkipsByteOrderMark(t *testing.T) {
	list := filepath.Join(t.TempDir(), "links.txt")
	if err := os.WriteFile(list, []byte("\ufeffhttps://x/a\r\n# note\n\nhttps://x/b"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := readLinks(list)
	if want := []string{"https://x/a", "https://x/b"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("readLinks = %q, %v; want %q", got, err, want)
	}
}
