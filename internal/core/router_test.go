package core

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/KabosuNeko/anpan/internal/engine"
)

func TestParseMagnetName(t *testing.T) {
	m1 := "magnet:?xt=urn:btih:d540fc48eb12f2833163eed6421d449dd8f1ce1f&dn=NixOS+24.11+Minimal"
	if got := ParseMagnetName(m1); got != "NixOS 24.11 Minimal" {
		t.Errorf("ParseMagnetName(m1) = %q, want 'NixOS 24.11 Minimal'", got)
	}

	if got := ParseMagnetName("magnet:?xt=urn:btih:1234567890abcdef&dn=C%2B%2B+Primer"); got != "C++ Primer" {
		t.Errorf("a real plus sign was lost: %q", got)
	}

	m2 := "magnet:?xt=urn:btih:1234567890abcdef"
	got2 := ParseMagnetName(m2)
	re := regexp.MustCompile(`(?i)Torrent \([0-9a-f]+\)`)
	if !re.MatchString(got2) {
		t.Errorf("ParseMagnetName(m2) = %q, want Torrent (hash)", got2)
	}
}

func TestInspectTarget(t *testing.T) {
	ctx := context.Background()

	res1, err := InspectTarget(ctx, "magnet:?xt=urn:btih:1234567890abcdef&dn=NixOS")
	if err != nil || res1.Type != TargetTorrent || res1.Name != "NixOS" {
		t.Errorf("InspectTarget magnet failed: %+v, err: %v", res1, err)
	}

	res2, err := InspectTarget(ctx, "https://releases.nixos.org/nixos/24.11/nixos-24.11.torrent")
	if err != nil || res2.Type != TargetTorrent || res2.Name != "nixos-24.11" {
		t.Errorf("InspectTarget torrent failed: %+v, err: %v", res2, err)
	}

	res3, err := InspectTarget(ctx, "https://music.youtube.com/watch?v=123")
	if err != nil || res3.Type != TargetVideo || res3.CleanURL != "https://music.youtube.com/watch?v=123" {
		t.Errorf("InspectTarget video failed: %+v, err: %v", res3, err)
	}

	res4, err := InspectTarget(ctx, "https://channels.nixos.org/nixos-24.11/latest-nixos-minimal-x86_64-linux.iso")
	if err != nil || res4.Type != TargetDirect || res4.Filename != "latest-nixos-minimal-x86_64-linux.iso" {
		t.Errorf("InspectTarget direct failed: %+v, err: %v", res4, err)
	}

	if !testing.Short() {
		resKemono, err := InspectTarget(ctx, "https://kemono.cr/patreon/user/49965584/post/142699525")
		if err != nil || resKemono.Type != TargetArchive || resKemono.ArchivePost == nil {
			t.Errorf("InspectTarget kemono failed: %+v, err: %v", resKemono, err)
		}

		resCoomer, err := InspectTarget(ctx, "https://coomer.st/onlyfans/user/anaimiya/post/1942401985")
		if err != nil || resCoomer.Type != TargetArchive || resCoomer.ArchivePost == nil {
			t.Errorf("InspectTarget coomer failed: %+v, err: %v", resCoomer, err)
		}
	}
}

func TestInspectTargetTorlinkFeatures(t *testing.T) {
	ctx := context.Background()

	// 1. Bare infohash
	ih := "4a3f5e08bcef825718eda30637230585e3330599"
	resIH, err := InspectTarget(ctx, ih)
	if err != nil || resIH.Type != TargetTorrent {
		t.Fatalf("expected TargetTorrent for bare infohash: %+v, err: %v", resIH, err)
	}

	// 2. Search query with '?'
	resSearch, err := InspectTarget(ctx, "?frieren beyond")
	if err != nil || resSearch.Type != TargetSearch || resSearch.SearchQuery != "frieren beyond" {
		t.Fatalf("expected TargetSearch for ? query: %+v, err: %v", resSearch, err)
	}

	// 3. Multi-word search query
	resMulti, err := InspectTarget(ctx, "one piece 1100")
	if err != nil || resMulti.Type != TargetSearch || resMulti.SearchQuery != "one piece 1100" {
		t.Fatalf("expected TargetSearch for multi-word query: %+v, err: %v", resMulti, err)
	}

	// 4. Dragged file path with quotes and spaces
	clean := CleanLocalPath("'/home/user/My Videos/sample.mp4'")
	if clean != "/home/user/My Videos/sample.mp4" {
		t.Errorf("CleanLocalPath failed: got %q", clean)
	}
}

func TestInspectTargetDirectFilename(t *testing.T) {
	res, err := InspectTarget(context.Background(), "https://example.com/Ubuntu-24.04.ISO")
	if err != nil || res.Type != TargetDirect || res.Filename != "Ubuntu-24.04.ISO" {
		t.Errorf("direct filename should keep case: %+v, err: %v", res, err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="../../.bashrc"`)
	}))
	defer srv.Close()

	res, err = InspectTarget(context.Background(), srv.URL+"/get")
	if err != nil || res.Type != TargetDirect || strings.Contains(res.Filename, "/") {
		t.Errorf("server filename must not contain path separators: %+v, err: %v", res, err)
	}
}

type fakeWeb string // the content type it answers with

func (f fakeWeb) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {string(f)}}, Body: http.NoBody, Request: r}, nil
}

func TestDirectLinksOnKnownSites(t *testing.T) {
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	for _, tc := range []struct {
		url, contentType string
		want             TargetType
	}{
		{"https://archive.org/download/item/x.zip", "", TargetDirect},
		{"https://i.imgur.com/AbCdE.png", "image/png", TargetDirect},
		{"https://i.imgur.com/AbCdE.png", "text/html", TargetVideo},
		{"https://en.wikipedia.org/wiki/File:Cat.jpg", "text/html", TargetVideo},
		{"https://www.youtube.com/watch?v=abc", "video/mp4", TargetVideo},
	} {
		http.DefaultTransport = fakeWeb(tc.contentType)
		got, err := InspectTarget(context.Background(), tc.url)
		if err != nil || got.Type != tc.want {
			t.Errorf("%s (%s): got %+v, %v; want %s", tc.url, tc.contentType, got, err, tc.want)
		}
	}
}

func TestRedirectedLinkUsesFinalName(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/r/abc" {
			http.Redirect(w, r, "/files/real-name.dat", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", "3000000")
	}))
	defer srv.Close()
	res, err := InspectTarget(t.Context(), srv.URL+"/r/abc")
	if err != nil || res.Type != TargetDirect || res.Filename != "real-name.dat" {
		t.Errorf("got %+v, %v; want real-name.dat", res, err)
	}
}

func TestMediafireErrorIsShown(t *testing.T) {
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	http.DefaultTransport = fakeWeb("text/html")
	res, err := InspectTarget(t.Context(), "https://www.mediafire.com/file/abc123/a.zip/file")
	if err == nil || !strings.Contains(err.Error(), "no download link") {
		t.Errorf("got %+v, %v; want the reason instead of a yt-dlp attempt", res, err)
	}
}

func TestTorrentExtensionInAnyCase(t *testing.T) {
	t.Chdir(t.TempDir())
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"lower.torrent", "UPPER.TORRENT", "Mixed.Torrent"} {
		if err := os.WriteFile(name, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for input, want := range map[string]TargetInspection{
		"lower.torrent":                    {Target: filepath.Join(cwd, "lower.torrent"), Name: "lower"},
		"UPPER.TORRENT":                    {Target: filepath.Join(cwd, "UPPER.TORRENT"), Name: "UPPER"},
		"Mixed.Torrent":                    {Target: filepath.Join(cwd, "Mixed.Torrent"), Name: "Mixed"},
		"https://x.test/Dir/a.torrent":     {Target: "https://x.test/Dir/a.torrent", Name: "a"},
		"https://x.test/Dir/A.TORRENT":     {Target: "https://x.test/Dir/A.TORRENT", Name: "A"},
		"https://x.test/A.Torrent?Key=Ab":  {Target: "https://x.test/A.Torrent?Key=Ab", Name: "A"},
		"https://x.test/A.TORRENT?k=v.zip": {Target: "https://x.test/A.TORRENT?k=v.zip", Name: "A"},
	} {
		// No server may be asked about these.
		got, err := inspectText(input)
		if err != nil || got == nil || got.Type != TargetTorrent || got.Target != want.Target || got.Name != want.Name {
			t.Errorf("%s: got %+v, %v; want torrent %+v", input, got, err, want)
		}
		if !IsLikelyTarget(input) {
			t.Errorf("%s: not a likely target", input)
		}
	}
	for _, input := range []string{"https://x.test/a.torrents", "https://x.test/TORRENT", "torrent"} {
		if got, err := inspectText(input); got != nil || err != nil {
			t.Errorf("%s: got %+v, %v; want nothing", input, got, err)
		}
	}
}

func TestMissingDriveFileIsShown(t *testing.T) {
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	for status, missing := range map[int]bool{404: true, 410: true, 200: false, 403: false} {
		http.DefaultTransport = statusWeb(status)
		res, err := InspectTarget(t.Context(), "https://drive.google.com/file/d/abc/view")
		if missing && !errors.Is(err, engine.ErrDriveMissing) {
			t.Errorf("HTTP %d: got %+v, %v; want the error of google drive", status, res, err)
		}
		// A page can ask for a login, and yt-dlp may have the cookies for it.
		if !missing && (err != nil || res.Type != TargetVideo) {
			t.Errorf("HTTP %d: got %+v, %v; want to leave the page to yt-dlp", status, res, err)
		}
	}
}

// statusWeb answers every request with this status and a page.
type statusWeb int

func (s statusWeb) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: int(s), Header: http.Header{"Content-Type": {"text/html"}}, Body: http.NoBody}, nil
}
