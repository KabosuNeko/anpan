//go:build !windows

package core

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata/inspect.txt")

type fakeServer func(*http.Request) (*http.Response, error)

func (f fakeServer) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// TestInspectTargetGolden records what every kind of input is taken for, and which servers are asked
// about it. After an intended change run: go test ./internal/core -run Golden -update
func TestInspectTargetGolden(t *testing.T) {
	golden, err := filepath.Abs(filepath.Join("testdata", "inspect.txt"))
	if err != nil {
		t.Fatal(err)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	for _, name := range []string{"movie.mkv", "My Film.mkv", "local.torrent", "UPPER.TORRENT", "search me", "s x"} {
		if err := os.WriteFile(name, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	var out strings.Builder
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = fakeServer(func(r *http.Request) (*http.Response, error) {
		deadline, _ := r.Context().Deadline()
		fmt.Fprintf(&out, "   %s %s as %q within %v\n", r.Method, r.URL, r.Header.Get("User-Agent"), time.Until(deadline).Round(500*time.Millisecond))
		resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: http.NoBody, Request: r}
		// The query of the test links is the answer: status, type, length and disposition.
		q := r.URL.Query()
		for key, name := range map[string]string{"type": "Content-Type", "length": "Content-Length", "disposition": "Content-Disposition"} {
			if q.Has(key) {
				resp.Header.Set(name, q.Get(key))
			}
		}
		if q.Has("status") {
			fmt.Sscan(q.Get("status"), &resp.StatusCode)
		}
		switch {
		case q.Has("offline"):
			return nil, errors.New("no network")
		case r.URL.Host == "yande.re" && strings.HasSuffix(r.URL.RawQuery, ":1"):
			resp.Body = io.NopCloser(strings.NewReader(`[{"file_url":"https://y/1.png"}]`))
		case strings.HasSuffix(r.URL.Path, "/post/empty"):
			resp.Body = io.NopCloser(strings.NewReader(`{"title":"empty"}`))
		case r.URL.Host == "yande.re":
			resp.StatusCode = http.StatusNotFound
		}
		return resp, nil
	})

	hash := strings.Repeat("ab", 20)
	for _, input := range []string{
		hash, " " + strings.ToUpper(hash) + " ", hash + "0", strings.Repeat("A2", 16),
		"seed movie.mkv", "SEED  'My Film.mkv' ", "/seed movie.mkv", "/Seed gone.mkv", "seed gone.mkv", "seed ", "seed",
		"? linux", "?linux iso", "?", "? ", "/search linux", "/SEARCH Linux ISO", "search linux", "s linux", "S  linux", "? search linux", "?search linux", "?s x", "search me", "s x", "/search ", "search",
		"movie.mkv", "'movie.mkv'", `My\ Film.mkv`, "\"My Film.mkv\"", "file://" + dir + "/movie.mkv", "local.torrent", "UPPER.TORRENT", ".",
		"magnet:?xt=urn:btih:" + hash + "&dn=A+B", "MAGNET:?xt=urn:btih:" + hash, "magnet:?dn=", "magnet:x",
		"linux iso", "linux", "", "gone.torrent",
		"https://x.test/a.torrent", "https://x.test/a.torrent?k=1&x=.torrent", "https://x.test/A.TORRENT",
		"https://x.test/a.zip", "https://x.test/A.ISO?k=1", "https://x.test/a%2Fb.zip", "https://x.test/a.zip 1:00-2:00", "x.test/a.zip",
		"https://www.youtube.com/watch?v=a", "https://www.youtube.com/watch?v=a&list=RDa&index=2", "https://youtu.be/a 0:10 - 0:20", "https://www.youtube.com/a.zip",
		"https://yande.re/post/show/1", "https://yande.re/post/show/2", "https://yande.re/post/show/1 1-2", "https://kemono.cr/fanbox/user/1/post/empty",
		"https://pixeldrain.com/u/ab", "https://files.catbox.moe/a.zip", "https://catbox.moe/a.zip", "https://www.mediafire.com/file/ab/a.zip", "https://drive.google.com/file/d/ab/view",
		"https://x.test/v", "https://x.test/v?offline", "https://x.test/v?status=404&length=2000000&type=video/mp4", "https://x.test/v?status=204&length=2000000",
		"https://x.test/v?length=2000000&type=video/mp4", "https://x.test/v?length=1000000&type=video/mp4", "https://x.test/v?length=many&type=video/mp4",
		"https://x.test/v?length=2000000&type=text/html", "https://x.test/v?length=2000000&type=Text/HTML&disposition=attachment", "https://x.test/v?length=2000000&type=application/xhtml%2Bxml", "https://x.test/v?length=2000000&type=application/x-tar", "https://x.test/?length=2000000",
		"https://x.test/v?disposition=attachment%3B+filename%3D%22a/b.mp4%22&type=text/html", "https://x.test/v?disposition=inline%3B+filename%3Da.mp4&type=text/html", "https://x.test/v?disposition=inline%3B+filename%3Da.mp4", "https://x.test/v?disposition=attachment%3B+%3D&length=2000000",
		"https://x.test/a.jpg?type=image/jpeg", "https://x.test/a.JPG?type=text/html", "https://x.test/a.jpg?type=application/octet-stream", "https://i.imgur.com/a.png?type=image/png", "https://x.test/a.jpg?offline",
		"https://", "http://[::1", "ftp://x.test/v",
	} {
		fmt.Fprintf(&out, "%q\n", input)
		res, err := InspectTarget(t.Context(), input)
		if err != nil {
			fmt.Fprintf(&out, "   error: %v\n", err)
			continue
		}
		data, _ := json.Marshal(res)
		var fields map[string]any
		_ = json.Unmarshal(data, &fields)
		for name, value := range fields {
			if value == nil || value == "" {
				delete(fields, name)
			}
		}
		data, _ = json.Marshal(fields)
		fmt.Fprintf(&out, "   %s\n", data)
	}

	got := strings.ReplaceAll(out.String(), dir, "DIR")
	if *updateGolden {
		if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	data, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	input := ""
	want := strings.Split(string(data), "\n")
	for i, line := range strings.Split(got, "\n") {
		if strings.HasPrefix(line, `"`) {
			input = line
		}
		if i >= len(want) || line != want[i] {
			t.Fatalf("line %d, input %s: got %s", i+1, input, line)
		}
	}
	if got != string(data) {
		t.Error("the end is missing")
	}
}
