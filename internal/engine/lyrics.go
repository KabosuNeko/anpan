package engine

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type LyricsResult struct {
	TrackName    string  `json:"trackName"`
	PlainLyrics  string  `json:"plainLyrics"`
	SyncedLyrics string  `json:"syncedLyrics"`
	Duration     float64 `json:"duration"`
}

// FetchLyrics searches LRCLIB for synced or plain lyrics.
func FetchLyrics(ctx context.Context, title, artist string, duration float64) (*LyricsResult, error) {
	cleanTitle := strings.TrimSpace(title)
	cleanArtist := strings.TrimSpace(artist)

	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	if cleanArtist != "" && cleanTitle != "" {
		params := url.Values{"track_name": {cleanTitle}, "artist_name": {cleanArtist}}
		if duration > 0 {
			params.Set("duration", fmt.Sprintf("%.0f", duration))
		}
		var res LyricsResult
		err := getJSON(ctx, "https://lrclib.net/api/get?"+params.Encode(), agentHeader(), "lrclib", &res)
		if err == nil && (res.SyncedLyrics != "" || res.PlainLyrics != "") {
			return &res, nil
		}
	}

	q := cleanTitle
	if cleanArtist != "" && !strings.Contains(strings.ToLower(cleanTitle), strings.ToLower(cleanArtist)) {
		q = cleanArtist + " " + cleanTitle
	}
	resp, err := getOK(ctx, "https://lrclib.net/api/search?q="+url.QueryEscape(q), agentHeader(), "lrclib search error")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var results []LyricsResult
	if err := decodeJSON(resp.Body, &results); err != nil || len(results) == 0 {
		return nil, fmt.Errorf("no lyrics found")
	}

	if duration > 0 {
		// The search is loose; a track of another length is another song or version.
		results = slices.DeleteFunc(results, func(r LyricsResult) bool { return math.Abs(r.Duration-duration) > 5 })
		if len(results) == 0 {
			return nil, fmt.Errorf("no lyrics found")
		}
	}
	for _, r := range results {
		if r.SyncedLyrics != "" {
			return &r, nil
		}
	}
	return &results[0], nil
}

// SaveLrcFile writes synced or plain lyrics as a .lrc file alongside the audio file.
func SaveLrcFile(audioPath string, lyrics *LyricsResult) (string, error) {
	if lyrics == nil {
		return "", fmt.Errorf("no lyrics")
	}
	content := lyrics.SyncedLyrics
	if content == "" {
		content = lyrics.PlainLyrics
	}
	if content == "" {
		return "", fmt.Errorf("empty lyrics")
	}

	ext := filepath.Ext(audioPath)
	lrcPath := strings.TrimSuffix(audioPath, ext) + ".lrc"
	if err := os.WriteFile(lrcPath, []byte(content), 0o644); err != nil {
		return "", err
	}
	return lrcPath, nil
}
