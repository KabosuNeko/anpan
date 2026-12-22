package engine

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// AnimationFrame is one picture of a zipped animation and how long it is shown.
type AnimationFrame struct {
	File    string `json:"file"`
	DelayMs int    `json:"delay"`
}

// maxFrameBytes bounds one unpacked frame, so a crafted zip cannot fill the disk.
const maxFrameBytes = 100 << 20

// renderAnimation joins the frames in zipPath into an MP4 next to it and returns its path.
func renderAnimation(ctx context.Context, zipPath string, frames []AnimationFrame) (string, error) {
	ffmpegDir := FindFfmpeg()
	if ffmpegDir == "" {
		return "", errors.New("ffmpeg not found")
	}
	dir, err := os.MkdirTemp("", "anpan-frames-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)

	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", err
	}
	defer zr.Close()

	// The frames get our own names: those in the zip and in the frame list are untrusted.
	var list strings.Builder
	list.WriteString("ffconcat version 1.0\n")
	entry := ""
	for i, f := range frames {
		name := fmt.Sprintf("%06d%s", i, imageExt(f.File))
		if err := unzipFrame(&zr.Reader, f.File, filepath.Join(dir, name)); err != nil {
			return "", err
		}
		entry = "file " + name + "\n"
		fmt.Fprintf(&list, "%sduration %.3f\n", entry, float64(f.DelayMs)/1000)
	}
	list.WriteString(entry) // the demuxer ignores the duration of the last entry
	listPath := filepath.Join(dir, "list.txt")
	if err := os.WriteFile(listPath, []byte(list.String()), 0o644); err != nil {
		return "", err
	}

	out, err := filepath.Abs(strings.TrimSuffix(zipPath, filepath.Ext(zipPath)) + ".mp4") // absolute, so never an option
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(out); err == nil {
		return "", fmt.Errorf("%s already exists", out)
	}
	cmd := exec.CommandContext(ctx, filepath.Join(ffmpegDir, "ffmpeg"), "-v", "error", "-nostdin", "-n",
		"-f", "concat", "-i", listPath,
		"-vf", "scale=trunc(iw/2)*2:trunc(ih/2)*2", "-fps_mode", "vfr", // H.264 needs even sides
		"-c:v", "libx264", "-crf", "17", "-pix_fmt", "yuv420p", "-movflags", "+faststart", out)
	if msg, err := cmd.CombinedOutput(); err != nil {
		_ = os.Remove(out)
		return "", fmt.Errorf("ffmpeg: %w: %s", err, msg)
	}
	return out, nil
}

func imageExt(name string) string {
	if strings.EqualFold(filepath.Ext(name), ".png") {
		return ".png"
	}
	return ".jpg"
}

func unzipFrame(zr *zip.Reader, name, dest string) error {
	src, err := zr.Open(name)
	if err != nil {
		return err
	}
	defer src.Close()
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer out.Close()
	n, err := io.Copy(out, io.LimitReader(src, maxFrameBytes+1))
	if err == nil && n > maxFrameBytes {
		err = fmt.Errorf("frame %q is too large", name)
	}
	return err
}
