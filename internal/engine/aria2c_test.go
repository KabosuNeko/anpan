package engine

import (
	"slices"
	"strings"
	"testing"

	"github.com/KabosuNeko/anpan/internal/units"
)

func TestParseAriaEta(t *testing.T) {
	if got := ParseAriaEta("2s"); got == nil || *got != 2 {
		t.Errorf("ParseAriaEta('2s') = %v, want 2", got)
	}
	if got := ParseAriaEta("5m"); got == nil || *got != 300 {
		t.Errorf("ParseAriaEta('5m') = %v, want 300", got)
	}
	if got := ParseAriaEta("2m30s"); got == nil || *got != 150 {
		t.Errorf("ParseAriaEta('2m30s') = %v, want 150", got)
	}
	if got := ParseAriaEta("1h20m"); got == nil || *got != 4800 {
		t.Errorf("ParseAriaEta('1h20m') = %v, want 4800", got)
	}
}

func TestParseAriaProgressLine(t *testing.T) {
	line1 := "[#2089b0 1.2MiB/4.5MiB(26%) CN:16 DL:1.1MiB ETA:2s]"
	res1 := ParseAriaProgressLine(line1)
	if res1 == nil {
		t.Fatalf("ParseAriaProgressLine returned nil for %s", line1)
	}
	if res1.DownloadedBytes != 1258291 || res1.TotalBytes == nil || *res1.TotalBytes != 4718592 || res1.Connections != 16 || res1.Speed != 1153433 || res1.ETA == nil || *res1.ETA != 2 {
		t.Errorf("Mismatch for line1: %+v", res1)
	}

	line2 := "[#a77dff 12MiB/1.4GiB(1%) CN:5 SD:2 DL:1.2MiB UL:32KiB ETA:5m]"
	res2 := ParseAriaProgressLine(line2)
	if res2 == nil {
		t.Fatalf("ParseAriaProgressLine returned nil for %s", line2)
	}
	if res2.DownloadedBytes != 12582912 || res2.TotalBytes == nil || *res2.TotalBytes != 1503238553 || res2.Connections != 5 || res2.Seeders == nil || *res2.Seeders != 2 || res2.Speed != 1258291 || res2.ETA == nil || *res2.ETA != 300 {
		t.Errorf("Mismatch for line2: %+v", res2)
	}

	line3 := "[#a77dff 0B/1.4GiB(0%) CN:5 SD:0 DL:0B]"
	res3 := ParseAriaProgressLine(line3)
	if res3 == nil {
		t.Fatalf("ParseAriaProgressLine returned nil for %s", line3)
	}
	if res3.DownloadedBytes != 0 || res3.TotalBytes == nil || *res3.TotalBytes != 1503238553 || res3.Connections != 5 || res3.Seeders == nil || *res3.Seeders != 0 || res3.Speed != 0 {
		t.Errorf("Mismatch for line3: %+v", res3)
	}

	line4 := "[#13d9df 0B/0B CN:0 SD:0 DL:0B]"
	res4 := ParseAriaProgressLine(line4)
	if res4 == nil {
		t.Fatalf("ParseAriaProgressLine returned nil for %s", line4)
	}
	if res4.DownloadedBytes != 0 || res4.TotalBytes != nil || res4.Connections != 0 || res4.Seeders == nil || *res4.Seeders != 0 || res4.Speed != 0 {
		t.Errorf("Mismatch for line4: %+v", res4)
	}
}

func TestDirectArgsDoesNotOverwrite(t *testing.T) {
	args := directArgs("/tmp", 0, 1)
	if !slices.Contains(args, "--seed-time=0") {
		t.Errorf("a link that serves a torrent would seed forever: %v", args)
	}
	for _, a := range args {
		if a == "--allow-overwrite=true" || a == "--auto-file-renaming=false" {
			t.Fatalf("directArgs must not force overwriting existing files: %v", args)
		}
	}
}

func TestParseAriaSeedLine(t *testing.T) {
	p := ParseAriaProgressLine("[#5aa77a SEED(0.4) CN:3 SD:0 UL:12KiB(3.4MiB)]")
	if p == nil || !p.Seeding {
		t.Fatalf("seed line should parse as seeding, got %+v", p)
	}
	if p.Connections != 3 || p.Speed != 12*1024 || p.DownloadedBytes != float64(units.ParseBytes("3.4MiB")) {
		t.Errorf("unexpected seed progress %+v", p)
	}

	idle := ParseAriaProgressLine("[#5aa77a SEED(0.0) CN:0 SD:0]")
	if idle == nil || !idle.Seeding || idle.DownloadedBytes != 0 {
		t.Errorf("idle seed line should parse with zero upload, got %+v", idle)
	}

	if dl := ParseAriaProgressLine("[#2089b0 1.2MiB/10MiB(12%) CN:16 DL:3.4MiB ETA:3s]"); dl == nil || dl.Seeding {
		t.Errorf("download line must not be marked as seeding: %+v", dl)
	}
}

func TestBatchRejectsLineBreakInjection(t *testing.T) {
	items := []BatchItem{{URL: "https://x/a.txt", Mirrors: []string{"https://x/a\n  dir=/tmp/evil"}}}
	_, err := BakeBatchDownload(t.Context(), BatchDownloadOptions{Aria2cBin: "aria2c-must-not-run", Items: items, OutputDir: t.TempDir()}, BakeHandlers{})
	if err == nil || !strings.Contains(err.Error(), "line break") {
		t.Fatalf("err = %v, want line break rejection", err)
	}
}

func TestAria2cConnectionsStayWithinLimit(t *testing.T) {
	// aria2c exits with an error for -x above 16.
	if args := directArgs("/tmp", 32, 1); !slices.Contains(args, "16") || slices.Contains(args, "32") {
		t.Errorf("directArgs(32) = %v, want 16 connections", args)
	}
	if args := strings.Join(BuildAria2cArgs("aria2c", 32), " "); !strings.Contains(args, "-x 16 ") {
		t.Errorf("BuildAria2cArgs(32) = %q, want -x 16", args)
	}
	if args := strings.Join(BuildAria2cArgs("aria2c", 8), " "); !strings.Contains(args, "--summary-interval=1") {
		t.Errorf("BuildAria2cArgs = %q, want progress every second", args)
	}
}
