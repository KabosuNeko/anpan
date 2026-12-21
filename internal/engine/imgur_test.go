package engine

import (
	"testing"
)

func TestIsImgurURL(t *testing.T) {
	tests := []struct {
		url   string
		valid bool
	}{
		{"https://imgur.com/a/7eeLGLM", true},
		{"https://imgur.com/gallery/7eeLGLM", true},
		{"https://imgur.com/a/funny-cats-7eeLGLM", true},
		{"https://i.imgur.com/abcde.jpg", false},
		{"https://evil.com/?u=https://imgur.com/a/7eeLGLM", false},
		{"https://youtube.com/watch?v=123", false},
	}

	for _, tt := range tests {
		if got := IsImgurURL(tt.url); got != tt.valid {
			t.Errorf("IsImgurURL(%s) = %v, want %v", tt.url, got, tt.valid)
		}
	}
}

func TestIsImgurAlbumURL(t *testing.T) {
	if !isImgurAlbumURL("https://imgur.com/a/abc123") {
		t.Error("expected /a/ to be an album")
	}
	if !isImgurAlbumURL("https://imgur.com/gallery/abc123") {
		t.Error("expected /gallery/ to be an album")
	}
	if isImgurAlbumURL("https://imgur.com/abc123") {
		t.Error("expected a plain image URL not to be an album")
	}
}
