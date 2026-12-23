package units

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"unicode"

	"github.com/mattn/go-runewidth"
)

func FormatBytes(bytes float64) string {
	if math.IsNaN(bytes) || math.IsInf(bytes, 0) || bytes <= 0 {
		return ""
	}
	tiers := []string{"B", "KB", "MB", "GB"}
	val := bytes
	tier := 0
	for val >= 1024 && tier < len(tiers)-1 {
		val /= 1024
		tier++
	}
	var formatted string
	if val >= 10 || tier == 0 || math.Floor(val) == val {
		formatted = fmt.Sprintf("%.0f", math.Round(val))
	} else {
		formatted = fmt.Sprintf("%.1f", val)
	}
	return fmt.Sprintf("%s %s", formatted, tiers[tier])
}

// ParseBytes parses a human-readable size string (e.g., "503.2 MiB", "1.4 GiB", "200 KB", "1024 B") to bytes.
func ParseBytes(s string) int64 {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return 0
	}
	var numStr strings.Builder
	var unitStr strings.Builder
	for _, r := range s {
		if (r >= '0' && r <= '9') || r == '.' {
			numStr.WriteRune(r)
		} else if r != ' ' && r != ',' {
			unitStr.WriteRune(r)
		}
	}
	val, err := strconv.ParseFloat(numStr.String(), 64)
	if err != nil || val <= 0 {
		return 0
	}
	unit := unitStr.String()
	switch unit {
	case "tb", "tib":
		return int64(val * 1024 * 1024 * 1024 * 1024)
	case "gb", "gib":
		return int64(val * 1024 * 1024 * 1024)
	case "mb", "mib":
		return int64(val * 1024 * 1024)
	case "kb", "kib":
		return int64(val * 1024)
	default: // "b", bytes
		return int64(val)
	}
}

func FormatDuration(totalSeconds float64) string {
	if math.IsNaN(totalSeconds) || math.IsInf(totalSeconds, 0) || totalSeconds <= 0 {
		return ""
	}
	s := int64(math.Round(totalSeconds))
	hrs := s / 3600
	mins := (s % 3600) / 60
	secs := s % 60
	if hrs > 0 {
		return fmt.Sprintf("%d:%02d:%02d", hrs, mins, secs)
	}
	return fmt.Sprintf("%d:%02d", mins, secs)
}

func FormatSpeed(bytesPerSecond float64) string {
	if math.IsNaN(bytesPerSecond) || math.IsInf(bytesPerSecond, 0) || bytesPerSecond <= 0 {
		return ""
	}
	return fmt.Sprintf("%s/s", FormatBytes(bytesPerSecond))
}

// Printable makes text from sites, torrents and other programs safe to show in a
// terminal, as one line: it drops control characters, which could move the
// cursor or change the clipboard, and marks that reverse the reading direction.
func Printable(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			return ' '
		case unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r):
			return -1
		}
		return r
	}, s)
}

// PrintableLines is Printable for text that may have several lines.
func PrintableLines(s string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = Printable(lines[i])
	}
	return strings.Join(lines, "\n")
}

// Truncate shortens text to max columns and makes it printable.
func Truncate(text string, max int) string {
	text = Printable(text)
	if runewidth.StringWidth(text) <= max {
		return text
	}
	target := max - 1
	if target < 1 {
		target = 1
	}
	return truncateWidth(text, target) + "…"
}

func ShortenPath(filePath string, homeDir string, max ...int) string {
	maxLen := 60
	if len(max) > 0 && max[0] > 0 {
		maxLen = max[0]
	}
	normFile := Printable(filepath.Clean(filePath))
	normHome := filepath.Clean(homeDir)

	isUnderHome := false
	if runtime.GOOS == "windows" {
		lowerFile := strings.ToLower(normFile)
		lowerHome := strings.ToLower(normHome)
		isUnderHome = lowerFile == lowerHome ||
			strings.HasPrefix(lowerFile, lowerHome+string(filepath.Separator)) ||
			strings.HasPrefix(lowerFile, lowerHome+"/")
	} else {
		isUnderHome = normFile == normHome || strings.HasPrefix(normFile, normHome+string(filepath.Separator))
	}

	pretty := normFile
	if isUnderHome {
		pretty = "~" + normFile[len(normHome):]
	}

	if runewidth.StringWidth(pretty) <= maxLen {
		return pretty
	}
	ext := filepath.Ext(pretty)
	trimLen := maxLen - runewidth.StringWidth(ext) - 1
	if trimLen < 1 {
		trimLen = 1
	}
	return fmt.Sprintf("%s…%s", truncateWidth(pretty, trimLen), ext)
}

// truncateWidth returns the longest prefix of s whose display width does not exceed max.
func truncateWidth(s string, max int) string {
	var b strings.Builder
	width := 0
	for _, r := range s {
		rw := runewidth.RuneWidth(r)
		if width+rw > max {
			break
		}
		b.WriteRune(r)
		width += rw
	}
	return b.String()
}

func ResolveUserPath(raw string, customHome ...string) string {
	home := ""
	if len(customHome) > 0 && customHome[0] != "" {
		home = customHome[0]
	} else {
		home, _ = os.UserHomeDir()
	}
	cleaned := strings.TrimSpace(raw)
	if strings.HasPrefix(cleaned, "~") {
		rest := strings.TrimLeft(cleaned[1:], "/\\")
		cleaned = filepath.Join(home, rest)
	}
	abs, err := filepath.Abs(cleaned)
	if err != nil {
		return cleaned
	}
	return abs
}

func WrapText(text string, width int) []string {
	var lines []string
	current := ""
	for _, word := range strings.Fields(text) {
		if current == "" {
			current = word
		} else if runewidth.StringWidth(current)+1+runewidth.StringWidth(word) <= width {
			current += " " + word
		} else {
			lines = append(lines, current)
			current = word
		}
	}
	if current != "" {
		lines = append(lines, current)
	}
	return lines
}
