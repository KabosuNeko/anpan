package cmd

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"unicode"

	"github.com/KabosuNeko/anpan/internal/engine"
)

func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = old }()
	f()
	w.Close()
	out, _ := io.ReadAll(r)
	return string(out)
}

const evilText = "Tiếng Việt 日本 👨‍👩‍👧\x1b]52;c;ZXZpbA==\x07\u009b2J\x7f\u202e"

func TestPrintfDropsControlCharacters(t *testing.T) {
	want := "Tiếng Việt 日本 👨‍👩‍👧]52;c;ZXZpbA==2J|Tiếng Việt 日本 👨‍👩‍👧]52;c;ZXZpbA==2J|3\n"
	if got := captureStdout(t, func() { printf("%s|%v|%d\n", evilText, errors.New(evilText), 3) }); got != want {
		t.Errorf("got %q", got)
	}
	var sb strings.Builder
	if n, err := (printableWriter{&sb}).Write([]byte("Error: " + evilText + "\nUsage\n")); err != nil || n != len("Error: "+evilText+"\nUsage\n") {
		t.Errorf("wrote %d, %v", n, err)
	}
	if got := sb.String(); got != "Error: Tiếng Việt 日本 👨‍👩‍👧]52;c;ZXZpbA==2J\nUsage\n" {
		t.Errorf("error output %q", got)
	}
}

func TestSearchJSONIsSafeAndUnchanged(t *testing.T) {
	in := []engine.TorrentSearchResult{{Title: evilText}}
	data, err := searchResultsJSON(in)
	if err != nil {
		t.Fatal(err)
	}
	if i := strings.IndexFunc(string(data), func(r rune) bool {
		return r < ' ' && r != '\n' || r >= 0x7f && r < 0xa0 || unicode.Is(unicode.Bidi_Control, r)
	}); i >= 0 {
		t.Errorf("raw control character in %q", data)
	}
	var out []engine.TorrentSearchResult
	if err := json.Unmarshal(data, &out); err != nil || len(out) != 1 || out[0] != in[0] {
		t.Errorf("the data changed: %v in %s", err, data)
	}
}
