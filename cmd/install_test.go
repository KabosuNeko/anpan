package cmd

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// TestInstallersVerifyChecksum runs the install script of this platform with
// its downloads served from a folder.
func TestInstallersVerifyChecksum(t *testing.T) {
	for _, tampered := range []bool{true, false} {
		t.Run(fmt.Sprintf("tampered=%t", tampered), func(t *testing.T) {
			if runtime.GOOS == "windows" && !tampered && os.Getenv("GITHUB_ACTIONS") == "" {
				t.Skip("a successful install changes the PATH of the user")
			}
			dir := t.TempDir()
			asset := fmt.Sprintf("anpan-%s-%s.tar.gz", runtime.GOOS, runtime.GOARCH)
			archive := tarGz(t, "anpan", "#!/bin/sh\necho installed\n")
			if runtime.GOOS == "windows" {
				asset = fmt.Sprintf("anpan-windows-%s.zip", runtime.GOARCH)
				archive = zipOf(t, "anpan.exe", "not a program")
			}
			sum := sha256.Sum256(archive)
			if tampered {
				archive = append(archive, 0)
			}
			write := func(name string, data []byte, mode os.FileMode) {
				if err := os.WriteFile(filepath.Join(dir, name), data, mode); err != nil {
					t.Fatal(err)
				}
			}
			write(asset, archive, 0o644)
			write("sha256sums.txt", fmt.Appendf(nil, "%064d  other\n%x  %s\n", 0, sum, asset), 0o644)

			target := filepath.Join(dir, "to")
			var cmd *exec.Cmd
			if runtime.GOOS == "windows" {
				target = filepath.Join(dir, "Programs", "anpan")
				cmd = exec.Command("powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command",
					"function Invoke-WebRequest { param($Uri, $OutFile, [switch]$UseBasicParsing) Copy-Item (Join-Path $env:FROM ($Uri -split '/')[-1]) $OutFile }; "+
						"Invoke-Expression (Get-Content -Raw -Encoding UTF8 ../install.ps1)")
				// CI starts the tests from PowerShell 7, whose module path hides the modules of this older one.
				env := slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(strings.ToLower(v), "psmodulepath=") })
				cmd.Env = append(env, "FROM="+dir, "LOCALAPPDATA="+dir)
			} else {
				write("curl", []byte("#!/bin/sh\ncp \"$FROM/${2##*/}\" \"$4\"\n"), 0o755)
				cmd = exec.Command("bash", "../install.sh")
				cmd.Env = append(os.Environ(), "FROM="+dir, "HOME="+dir, "ANPAN_INSTALL_DIR="+target, "PATH="+dir+":"+os.Getenv("PATH"))
			}
			out, err := cmd.CombinedOutput()
			installed, _ := os.ReadDir(target)
			if tampered && (err == nil || len(installed) != 0 || !strings.Contains(strings.ToLower(string(out)), "checksum mismatch")) {
				t.Errorf("tampered download: err = %v, installed %v\n%s", err, installed, out)
			}
			// The fake anpan.exe cannot start, so on Windows only the file counts.
			if !tampered && (len(installed) != 1 || (err != nil && runtime.GOOS != "windows")) {
				t.Errorf("good download: err = %v, installed %v\n%s", err, installed, out)
			}
		})
	}
}

func tarGz(t *testing.T, name, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content))}); err != nil {
		t.Fatal(err)
	}
	_, _ = tw.Write([]byte(content))
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes()
}

func zipOf(t *testing.T, name, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte(content))
	_ = zw.Close()
	return buf.Bytes()
}
