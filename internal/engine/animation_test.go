package engine

import (
	"archive/zip"
	"image"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestRenderAnimation(t *testing.T) {
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " not installed")
		}
	}
	zipPath := filepath.Join(t.TempDir(), "-work_ugoira.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	frames := []AnimationFrame{{"0.png", 500}, {"1.png", 200}, {"2.png", 300}}
	for _, fr := range frames {
		w, _ := zw.Create(fr.File)
		_ = png.Encode(w, image.NewRGBA(image.Rect(0, 0, 33, 21))) // odd sides
	}
	_ = zw.Close()
	_ = f.Close()

	out, err := renderAnimation(t.Context(), zipPath, frames)
	if err != nil {
		t.Fatal(err)
	}
	probe, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", out).Output()
	if err != nil {
		t.Fatal(err)
	}
	if d, _ := strconv.ParseFloat(strings.TrimSpace(string(probe)), 64); math.Abs(d-1.0) > 0.1 {
		t.Errorf("the video lasts %v s, want 1 s", d)
	}

	if _, err := renderAnimation(t.Context(), zipPath, []AnimationFrame{{"../../etc/passwd", 10}}); err == nil {
		t.Error("a frame outside the zip must be refused")
	}
}
