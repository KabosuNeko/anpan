package cmd

import (
	"testing"

	"github.com/KabosuNeko/anpan/internal/system"
)

func TestWatchCmdFlags(t *testing.T) {
	if watchCmd.Use != "watch [folder]" {
		t.Errorf("expected watch command use, got %s", watchCmd.Use)
	}

	connsFlag := watchCmd.Flag("connections")
	if connsFlag == nil || connsFlag.DefValue != "16" {
		t.Errorf("expected connections flag with default 16")
	}

	intervalFlag := watchCmd.Flag("interval")
	if intervalFlag == nil || intervalFlag.DefValue != "3" {
		t.Errorf("expected interval flag with default 3")
	}
}

func TestWatchConfigFlagsOverrideSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	saved := system.DefaultConfig()
	saved.SpeedLimit, saved.Connections, saved.TorrentSeedRatio = "5M", 4, "2.0"
	if err := system.SaveConfig(saved); err != nil {
		t.Fatal(err)
	}
	resetFlags := func() {
		for _, name := range []string{"limit", "connections"} {
			f := watchCmd.Flag(name)
			_ = f.Value.Set(f.DefValue)
			f.Changed = false
		}
	}
	t.Cleanup(resetFlags)

	for _, tc := range []struct {
		name  string
		args  []string
		limit string
		conns int
	}{
		{"no flags", nil, "5M", 4},
		{"limit", []string{"--limit", "10M"}, "10M", 4},
		{"empty limit is unlimited", []string{"-l", ""}, "", 4},
		{"connections", []string{"--connections", "8"}, "5M", 8},
		{"connections equal to the flag default", []string{"-x", "16"}, "5M", 16},
		{"both", []string{"-l", "1M", "-x", "2"}, "1M", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetFlags()
			if err := watchCmd.ParseFlags(tc.args); err != nil {
				t.Fatal(err)
			}
			got := watchConfig(watchCmd)
			if got.SpeedLimit != tc.limit || got.Connections != tc.conns {
				t.Errorf("limit %q, connections %d; want %q, %d", got.SpeedLimit, got.Connections, tc.limit, tc.conns)
			}
			if got.TorrentSeedRatio != "off" {
				t.Errorf("seed ratio %q, want off", got.TorrentSeedRatio)
			}
		})
	}
}
