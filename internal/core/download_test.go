package core

import (
	"testing"

	"github.com/KabosuNeko/anpan/internal/engine"
	"github.com/KabosuNeko/anpan/internal/system"
)

func TestPickPortion(t *testing.T) {
	video := []engine.Portion{
		{Kind: engine.PortionKindVideo, Label: "2160p60 · mp4"},
		{Kind: engine.PortionKindVideo, Label: "720p · mp4"},
		{Kind: engine.PortionKindAudio, Label: "audio only · opus"},
	}
	playlist := engine.ExtractPlaylistPortions(PortionOptions(system.DefaultConfig()))
	for _, tc := range []struct {
		portions []engine.Portion
		prefer   string
		want     string
	}{
		{video, "ask", "2160p60 · mp4"},
		{video, "best", "2160p60 · mp4"},
		{video, "1080p", "720p · mp4"},
		{video, "audio", "audio only · opus"},
		{video[2:], "best", "audio only · opus"},
		{playlist, "best", "all videos · mp4 (best quality)"},
		{playlist, "audio", "all tracks · mp3 (audio only)"},
	} {
		if got := pickPortion(tc.portions, tc.prefer).Label; got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.prefer, got, tc.want)
		}
	}
}
