package system

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestToastTextIsNotRun(t *testing.T) {
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", toastText+"Write-Output $template")
	cmd.Env = append(os.Environ(), "ANPAN_TITLE=$(6*7)", "ANPAN_MESSAGE=`$env:USERNAME '@ x")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if !strings.Contains(string(out), "<text>$(6*7)</text><text>`$env:USERNAME '@ x</text>") {
		t.Errorf("the title must stay plain text, got %s", out)
	}
}
