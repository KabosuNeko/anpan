package engine

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var updateGolden = flag.Bool("update", false, "rewrite the files in testdata")

// trackedBody counts what is read of an answer and whether it is closed.
type trackedBody struct {
	io.Reader
	read   int
	closed bool
}

func (b *trackedBody) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	b.read += n
	return n, err
}

func (b *trackedBody) Close() error {
	b.closed = true
	return nil
}

// TestProbesGolden records what every site is asked, how long and how much is read at most, and what
// is made of good and bad answers. After an intended change run: go test ./internal/engine -run Golden -update
func TestProbesGolden(t *testing.T) {
	defer func(old int64) { maxJSONSize = old }(maxJSONSize)
	maxJSONSize = 1 << 20
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })

	post := func(probe func(context.Context, string) (*ArchivePost, error), url string) func(context.Context) (any, error) {
		return func(ctx context.Context) (any, error) { return probe(ctx, url) }
	}
	cloud := func(url string) func(context.Context) (any, error) {
		return func(ctx context.Context) (any, error) { return ProbeCloudHost(ctx, url) }
	}
	lyrics := func(artist string, duration float64) func(context.Context) (any, error) {
		return func(ctx context.Context) (any, error) { return FetchLyrics(ctx, " Song ", artist, duration) }
	}
	instagram := func(media string) string {
		inner, _ := json.Marshal(`{"gql_data":{"shortcode_media":` + media + `}}`)
		return `<script>s.handle("init",[],[{"contextJSON":` + string(inner) + `}]],</script>`
	}

	var out strings.Builder
	for _, site := range []struct {
		name  string
		probe func(context.Context) (any, error)
		// answers are the good ones; an answer may start with "/path-end " to serve only such requests.
		answers [][]string
	}{
		{"kemono", post(ProbeArchivePost, "https://kemono.su/fanbox/user/1/post/2"), [][]string{
			{`{"post":{"title":" A/B ","file":{"name":"a b.jpg","path":"/x/a.jpg"},"attachments":[{"name":"a","path":"/x/a.jpg"},{"path":"/y/c.zip"},{"path":"/"},{"path":"."},{"name":"..","path":"/z"},7,{"name":"none"}]}}`},
			{`{"title":"","file":{}}`},
			{`{"title":"."}`},
		}},
		{"coomer", post(ProbeArchivePost, "coomer.party/onlyfans/user/u/post/3"), [][]string{{`{"title":"t","file":{"name":"a","path":"/x"}}`}}},
		{"pawchive", post(ProbeArchivePost, "https://pawchive.st/api/v1/fanbox/user/u/post/3"), [][]string{{`{"title":"t","file":{"name":"a","path":"/x"}}`}}},
		{"yandere", post(ProbeBooruPost, " https://yande.re/post/show/12 "), [][]string{
			{`[{"file_url":"https://files.yande.re/a.png?x=1","author":"me/you"}]`},
			{`[{"file_url":"//files.yande.re/a"}]`},
			{`[{"file_url":"/data/a.gif","author":5}]`},
			{`[]`},
		}},
		{"konachan", post(ProbeBooruPost, "https://konachan.com/post/show/12/tags"), [][]string{{`[{"file_url":"https://k/a.jpg"}]`}}},
		{"safebooru", post(ProbeBooruPost, "https://safebooru.org/index.php?page=post&s=view&id=12"), [][]string{{`[{"file_url":"https://s/a.jpg"}]`}}},
		{"gelbooru", post(ProbeBooruPost, "https://gelbooru.com/posts/12"), [][]string{{`{"post":[{"file_url":"https://g/a.jpg","owner":"o"}]}`}, {`{"post":[]}`}}},
		{"pixeldrain list", post(ProbePixeldrainList, "https://pixeldrain.com/l/ab"), [][]string{
			{`{"title":"T","files":[{"id":"1","name":"a.zip"},{"id":"2","name":""}]}`},
			{`{"files":[{"id":"1","name":"a"}]}`},
			{`{"files":[]}`},
		}},
		{"pixeldrain", cloud("https://pixeldrain.com/u/ab"), [][]string{{`{"name":"a/b.zip"}`}, {`{}`}}},
		{"google drive", cloud("https://drive.google.com/file/d/ab/view"), [][]string{{``}}},
		{"catbox", cloud("files.catbox.moe/a%20b.png"), [][]string{{``}}},
		{"catbox folder", cloud("https://files.catbox.moe/"), [][]string{{``}}},
		{"mediafire", cloud("https://www.mediafire.com/file/ab/x"), [][]string{
			{`<a href="https://download12.mediafire.com/k/ab/my+file.zip">`},
			{`<a href="https://download12.mediafire.com/k/">`},
			{`<html>captcha</html>`},
		}},
		{"imgur album", post(ProbeImgurAlbum, "https://imgur.com/a/AbCdEfg"), [][]string{
			{`{"success":true,"data":{"title":"T","images":[{"id":"1","link":"https://i.imgur.com/1.png?1","title":"one/1"},{"id":"2","link":"https://i.imgur.com/2"},{"id":"3","link":"https://i.imgur.com/3.gif","title":".."}]}}`},
			{`{"success":true,"data":{"images":[{"id":"1","link":"https://i.imgur.com/1.png"}]}}`},
			{`{"success":false,"data":{"images":[{"id":"1"}]}}`},
			{`{"success":true}`},
		}},
		{"imgur image", post(ProbeImgurAlbum, "https://imgur.com/AbCdEfg"), [][]string{
			{`{"success":true,"data":{"link":"https://i.imgur.com/1.png","title":"T"}}`},
			{`{"success":true,"data":{"link":"https://i.imgur.com/1"}}`},
			{`{"success":true,"data":{}}`},
		}},
		{"archive.org", post(ProbeArchiveOrg, "https://archive.org/details/item-1"), [][]string{
			{`{"metadata":{"title":"T"},"files":[{"name":"a b.mp3"},{"name":"/d/c.txt"},{"name":"item_meta.xml"},{"name":"x","format":"Metadata"},{"name":"/"},{"name":".."}]}`},
			{`{"files":[{"name":"item_files.xml"}]}`},
			{`{"files":[]}`},
		}},
		{"pixiv", post(ProbePixivPost, "https://www.pixiv.net/en/artworks/7"), [][]string{
			{`{"body":{"title":"T","userName":"U","pageCount":1,"urls":{"original":"https://i.pximg.net/7_p0.png"}}}`},
			{`{"body":{"urls":{"original":"https://i.pximg.net/7"}}}`},
			{`{"error":true,"message":"deleted"}`},
			{`{"body":{}}`},
			{`{"body":{"title":"T","pageCount":3,"urls":{"original":"https://i.pximg.net/7_p0.png"}}}`,
				`/pages {"body":[{"urls":{"original":"https://i.pximg.net/7_p0.png"}},{"urls":{}},{"urls":{"original":"https://i.pximg.net/7_p2"}}]}`},
			{`{"body":{"pageCount":3}}`, `/pages oops`},
			{`{"body":{"pageCount":3}}`, `/pages {"body":[]}`},
			{`{"body":{"pageCount":3}}`, `/pages 500`},
			{`{"body":{"title":"T","illustType":2}}`, `/ugoira_meta {"body":{"originalSrc":"https://i.pximg.net/7.zip","frames":[{"file":"0.jpg","delay":9}]}}`},
			{`{"body":{"illustType":2}}`, `/ugoira_meta oops`},
			{`{"body":{"illustType":2}}`, `/ugoira_meta {}`},
			{`{"body":{"illustType":2}}`, `/ugoira_meta 500`},
		}},
		{"instagram", post(ProbeInstagramPost, "https://www.instagram.com/p/Ab_1/"), [][]string{
			{instagram(`{"display_url":"https://ig/1.jpg","edge_media_to_caption":{"edges":[{"node":{"text":"Hi"}}]}}`)},
			{instagram(`{}`)},
			{`<html></html>`},
		}},
		{"lyrics", lyrics("Artist", 100), [][]string{
			{`{"trackName":"found","syncedLyrics":"x"}`},
			{`[{"trackName":"plain","plainLyrics":"p","duration":99},{"trackName":"synced","syncedLyrics":"s","duration":104}]`, `/get {}`},
			{`[{"trackName":"plain","plainLyrics":"p","duration":99}]`, `/get 500`},
			{`[{"trackName":"other","syncedLyrics":"p","duration":9}]`, `/get oops`},
		}},
		{"lyrics without artist", lyrics("", 0), [][]string{{`[{"trackName":"first"}]`}, {`[]`}}},
	} {
		cases := slices.Clone(site.answers)
		cases = append(cases, []string{"404"}, []string{"oops"}, []string{"endless"}, []string{"offline"})
		for _, answers := range cases {
			fmt.Fprintf(&out, "== %s, answer %.300s\n", site.name, strings.Join(answers, " | "))
			var bodies []*trackedBody
			http.DefaultTransport = fakeSite(func(r *http.Request) (*http.Response, error) {
				deadline, _ := r.Context().Deadline()
				fmt.Fprintf(&out, "%s %s within %v\n", r.Method, r.URL, time.Until(deadline).Round(time.Second))
				var names []string
				for name := range r.Header {
					names = append(names, name)
				}
				slices.Sort(names)
				for _, name := range names {
					fmt.Fprintf(&out, "  %s: %s\n", name, strings.Join(r.Header[name], ", "))
				}
				answer := answers[0]
				for _, a := range answers[1:] {
					if end, rest, _ := strings.Cut(a, " "); strings.HasSuffix(r.URL.Path, end) {
						answer = rest
					}
				}
				resp := &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{}}
				body := &trackedBody{Reader: strings.NewReader(answer)}
				switch answer {
				case "404":
					resp.StatusCode, resp.Status = http.StatusNotFound, "404 Not Found"
				case "500":
					resp.StatusCode, resp.Status = http.StatusInternalServerError, "500 Internal Server Error"
					body.Reader = strings.NewReader("oops")
				case "endless":
					body.Reader = &endless{}
				case "offline":
					return nil, errors.New("no network")
				}
				bodies = append(bodies, body)
				resp.Body = body
				return resp, nil
			})
			res, err := site.probe(t.Context())
			if err != nil {
				fmt.Fprintf(&out, "error: %v\n", err)
			} else {
				data, _ := json.Marshal(res)
				fmt.Fprintf(&out, "result: %s\n", data)
			}
			for i, b := range bodies {
				if !b.closed {
					t.Errorf("%s, %v: answer %d is not closed", site.name, answers, i)
				}
				if answers[0] == "endless" {
					fmt.Fprintf(&out, "read %d bytes\n", b.read)
				}
			}
		}
	}

	checkGolden(t, "probes.txt", out.String())
}

// checkGolden compares got with testdata/name, or writes it there with -update.
func checkGolden(t *testing.T, name, out string) {
	t.Helper()
	golden := filepath.Join("testdata", name)
	if *updateGolden {
		if err := os.WriteFile(golden, []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	data, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	// Git may check the file out with other line ends.
	got, want := strings.Split(out, "\n"), strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	section := ""
	for i := range min(len(got), len(want)) {
		if strings.HasPrefix(want[i], "== ") {
			section = want[i]
		}
		if got[i] != want[i] {
			t.Fatalf("%s\n got %s\nwant %s", section, got[i], want[i])
		}
	}
	if len(got) != len(want) {
		t.Errorf("%d lines, want %d", len(got), len(want))
	}
}

func TestDriveNamesTheFileOfTheServer(t *testing.T) {
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = fakeSite(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Disposition": {`attachment; filename="my/file.zip"`}}, Body: http.NoBody}, nil
	})
	if f, err := ProbeCloudHost(t.Context(), "https://drive.google.com/open?id=ab"); err != nil || f.Filename != "my_file.zip" {
		t.Errorf("got %+v, %v", f, err)
	}
}
