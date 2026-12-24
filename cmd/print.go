package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/KabosuNeko/anpan/internal/engine"
	"github.com/KabosuNeko/anpan/internal/units"
)

// printf prints to stdout, with text and errors made safe to show: titles, file
// names and messages come from sites and other programs.
func printf(format string, args ...any) {
	for i, arg := range args {
		switch v := arg.(type) {
		case string:
			args[i] = units.Printable(v)
		case error:
			args[i] = units.Printable(v.Error())
		}
	}
	fmt.Printf(format, args...)
}

// printableWriter does the same for the errors that cobra prints.
type printableWriter struct{ w io.Writer }

func (p printableWriter) Write(b []byte) (int, error) {
	if _, err := io.WriteString(p.w, units.PrintableLines(string(b))); err != nil {
		return 0, err
	}
	return len(b), nil
}

// searchResultsJSON also escapes what units.Printable drops and encoding/json leaves as it is.
func searchResultsJSON(results []engine.TorrentSearchResult) ([]byte, error) {
	data, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return nil, err
	}
	var sb strings.Builder
	for _, r := range string(data) {
		if r >= 0x7f && r < 0xa0 || unicode.Is(unicode.Bidi_Control, r) {
			fmt.Fprintf(&sb, `\u%04x`, r)
		} else {
			sb.WriteRune(r)
		}
	}
	return []byte(sb.String()), nil
}
