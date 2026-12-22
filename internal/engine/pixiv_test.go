package engine

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestIsPixivURL(t *testing.T) {
	tests := []struct {
		url   string
		valid bool
		id    string
	}{
		{"https://www.pixiv.net/artworks/114999991", true, "114999991"},
		{"https://pixiv.net/en/artworks/123456", true, "123456"},
		{"https://pixiv.net/i/789012", true, "789012"},
		{"https://youtube.com/watch?v=123", false, ""},
	}

	for _, tt := range tests {
		if got := IsPixivURL(tt.url); got != tt.valid {
			t.Errorf("IsPixivURL(%s) = %v, want %v", tt.url, got, tt.valid)
		}
		if tt.valid {
			if id := ParsePixivID(tt.url); id != tt.id {
				t.Errorf("ParsePixivID(%s) = %v, want %v", tt.url, id, tt.id)
			}
		}
	}
}

func TestProbePixivPostLive(t *testing.T) {
	skipIfShort(t)
	ctx := context.Background()
	post, err := ProbePixivPost(ctx, "https://www.pixiv.net/artworks/114999991")
	if err != nil {
		t.Logf("Pixiv live probe failed (network): %v", err)
		return
	}
	if len(post.Files) == 0 {
		t.Errorf("expected pixiv files, got 0")
	}
	if post.Service != "pixiv" {
		t.Errorf("expected service pixiv, got %s", post.Service)
	}
}

type fakePixiv map[string]string // path to answer

func (f fakePixiv) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(f[r.URL.Path]))}, nil
}

func TestPixivAnimationGetsAllFrames(t *testing.T) {
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	http.DefaultTransport = fakePixiv{
		"/ajax/illust/7":             `{"body":{"title":"dance","userName":"a","illustType":2,"pageCount":1,"urls":{"original":"https://i.pximg.net/7_ugoira0.jpg"}}}`,
		"/ajax/illust/7/ugoira_meta": `{"body":{"originalSrc":"https://i.pximg.net/7.zip","frames":[{"file":"000000.jpg","delay":125},{"file":"000001.jpg","delay":60}]}}`,
	}
	post, err := ProbePixivPost(t.Context(), "https://www.pixiv.net/artworks/7")
	if err != nil {
		t.Fatal(err)
	}
	if len(post.Files) != 1 || post.Files[0].URL != "https://i.pximg.net/7.zip" || len(post.Files[0].Frames) != 2 || post.Files[0].Frames[1].DelayMs != 60 {
		t.Errorf("files = %+v, want the zip with both frames", post.Files)
	}
}
