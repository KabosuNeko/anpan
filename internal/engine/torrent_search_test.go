package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSearchTorrentsOptions(t *testing.T) {
	skipIfShort(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	opts := &SearchOptions{
		Category: "anime",
		Limit:    10,
		SortBy:   "seeds",
	}

	// Just ensure it executes and respects context cancellation without panic
	res, err := SearchTorrents(ctx, "ubuntu", opts)
	t.Logf("SearchTorrents ubuntu anime: %d results, err: %v", len(res), err)
}

func TestSearchNyaaDirect(t *testing.T) {
	skipIfShort(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	res, err := searchNyaa(ctx, "one", "anime", 1)
	t.Logf("searchNyaa: %d results, err: %v", len(res), err)
	if err != nil {
		t.Skipf("searchNyaa failed: %v", err)
	}
	if len(res) == 0 {
		t.Skip("searchNyaa returned no results")
	}
}

func TestAnimePagination(t *testing.T) {
	skipIfShort(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	// Page 1
	res1, err := SearchTorrents(ctx, "one", &SearchOptions{Category: "anime", Page: 1, Limit: 50})
	if err != nil {
		t.Skipf("page 1 failed: %v", err)
	}
	if len(res1) == 0 {
		t.Skip("page 1 returned no results")
	}

	// Page 2
	res2, err := SearchTorrents(ctx, "one", &SearchOptions{Category: "anime", Page: 2, Limit: 50})
	if err != nil {
		t.Skipf("page 2 failed: %v", err)
	}
	if len(res2) == 0 {
		t.Skip("page 2 returned no results")
	}

	t.Logf("Anime Page 1 results: %d, Page 2 results: %d", len(res1), len(res2))
}

func TestAnimeBrowsePagination(t *testing.T) {
	skipIfShort(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	// Page 1
	subRes, subErr := searchSubsPlease(ctx, "", "anime", 1)
	nyaaRes, nyaaErr := searchNyaa(ctx, "", "anime", 1)
	tpbRes, tpbErr := searchPirateBay(ctx, "", "anime", 1)
	t.Logf("Page 1: subs=%d (err %v), nyaa=%d (err %v), tpb=%d (err %v)", len(subRes), subErr, len(nyaaRes), nyaaErr, len(tpbRes), tpbErr)

	res1, err := SearchTorrents(ctx, "", &SearchOptions{Category: "anime", Page: 1, Limit: 50})
	if err != nil {
		t.Skipf("page 1 failed: %v", err)
	}
	if len(res1) == 0 {
		t.Skip("page 1 returned no results")
	}

	// Page 2
	res2, err := SearchTorrents(ctx, "", &SearchOptions{Category: "anime", Page: 2, Limit: 50})
	if err != nil {
		t.Skipf("page 2 failed: %v", err)
	}
	if len(res2) == 0 {
		t.Skip("page 2 returned no results")
	}

	t.Logf("Anime Browse Page 1: %d, Page 2: %d", len(res1), len(res2))
}

func TestSearchTorrentsKeepsTheBestSeededCopy(t *testing.T) {
	useFakeSites(t, func(r *http.Request) (*http.Response, error) {
		body := ""
		if r.URL.Host == "apibay.org" {
			body = `[{"id":"1","name":"Few","info_hash":"AA","seeders":"10"},
				{"id":"2","name":"Many","info_hash":"aa","seeders":"50"},
				{"id":"3","name":"Other","info_hash":"bb","seeders":"30"}]`
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	res, err := SearchTorrents(t.Context(), "x", &SearchOptions{Category: "tv"})
	if err != nil || len(res) != 2 || res[0].Title != "Many" || res[1].Title != "Other" {
		t.Errorf("got %+v, %v; want Many and Other", res, err)
	}
}

func TestSortSearchResults(t *testing.T) {
	for mode, want := range map[string]string{
		"seeds":    "Apple Cherry banana Nosize",
		"size":     "Apple banana Cherry Nosize",
		"size-asc": "Cherry banana Apple Nosize", // an unknown size is not the smallest
		"peers":    "Apple Cherry banana Nosize",
		"name":     "Apple banana Cherry Nosize",
		"source":   "Cherry Apple Nosize banana",
		"unknown":  "Apple Cherry banana Nosize",
	} {
		results := []TorrentSearchResult{
			{Title: "banana", Source: "YTS", Seeders: 10, Leechers: 5, SizeBytes: 500},
			{Title: "Nosize", Source: "nyaa", Seeders: 1},
			{Title: "Apple", Source: "Nyaa", Seeders: 50, Leechers: 100, SizeBytes: 2000},
			{Title: "Cherry", Source: "EZTV", Seeders: 30, Leechers: 10, SizeBytes: 100},
		}
		SortSearchResults(results, mode)
		var got []string
		for _, r := range results {
			got = append(got, r.Title)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s: got %v, want %s", mode, got, want)
		}
	}
}

func TestGamesSearch(t *testing.T) {
	skipIfShort(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	// 1. Search games query
	res, err := SearchTorrents(ctx, "cyberpunk", &SearchOptions{Category: "games", Page: 1, Limit: 20})
	if err != nil {
		t.Skipf("games search failed: %v", err)
	}
	t.Logf("Games query search returned %d results", len(res))
	if len(res) == 0 {
		t.Skip("games search returned no results")
	}

	// 2. Browse games (empty query)
	browseRes, browseErr := SearchTorrents(ctx, "", &SearchOptions{Category: "games", Page: 1, Limit: 20})
	if browseErr != nil {
		t.Skipf("games browse failed: %v", browseErr)
	}
	t.Logf("Games browse returned %d results", len(browseRes))
	if len(browseRes) == 0 {
		t.Skip("games browse returned no results")
	}
}

func TestParseFitGirlRSS(t *testing.T) {
	sampleXML := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0">
<channel>
	<item>
		<title>Updates Digest for August 30, 2026</title>
		<content:encoded><![CDATA[Some updates]]></content:encoded>
	</item>
	<item>
		<title>ELDEN RING: Shadow of the Erdtree Edition</title>
		<content:encoded><![CDATA[
			<p>Download here: <a href="magnet:?xt=urn:btih:6601d0dc9ae9fea8582ac703f92553b717747c42&amp;dn=EldenRing">Magnet</a></p>
		]]></content:encoded>
	</item>
</channel>
</rss>`

	results := parseFitGirlRSS(sampleXML, "elden")
	if len(results) != 1 {
		t.Fatalf("expected 1 result from sample FitGirl RSS, got %d", len(results))
	}
	r := results[0]
	if r.Source != "FitGirl" {
		t.Errorf("expected Source 'FitGirl', got %s", r.Source)
	}
	if r.Category != "games" {
		t.Errorf("expected Category 'games', got %s", r.Category)
	}
	if r.InfoHash != "6601d0dc9ae9fea8582ac703f92553b717747c42" {
		t.Errorf("expected infohash 6601d0dc9ae9fea8582ac703f92553b717747c42, got %s", r.InfoHash)
	}
}

type fakeSite func(*http.Request) (*http.Response, error)

func (f fakeSite) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func useFakeSites(t *testing.T, site fakeSite) {
	old := searchHTTPClient
	searchHTTPClient = &http.Client{Transport: site}
	t.Cleanup(func() { searchHTTPClient = old })
}

type endless struct{ read int }

// For JSON it is a string that never ends.
var endlessText = `"` + strings.Repeat("x", 1<<16)

func (e *endless) Read(p []byte) (int, error) {
	if e.read > 2*maxPageSize {
		return 0, errors.New("the reader never stopped")
	}
	n := copy(p, endlessText[min(e.read, 1):])
	e.read += n
	return n, nil
}

func TestResponsesAreLimited(t *testing.T) {
	defer func(old int64) { maxJSONSize = old }(maxJSONSize)
	maxJSONSize = 1 << 20
	useFakeSites(t, func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(&endless{})}, nil
	})
	if body, err := fetchHTML(t.Context(), "https://example.com", ""); err != nil || len(body) != maxPageSize {
		t.Errorf("read %d bytes, %v; want %d", len(body), err, maxPageSize)
	}
	var v any
	if err := decodeJSON(&endless{}, &v); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("got %v, want a cut body", err)
	}
}

func TestSearchTorrentsReportsSourceErrors(t *testing.T) {
	useFakeSites(t, func(*http.Request) (*http.Response, error) { return nil, errors.New("no network") })
	for _, cat := range []string{"all", "anime", "movies", "tv", "games"} {
		if _, err := SearchTorrents(context.Background(), "anything", &SearchOptions{Category: cat}); err == nil {
			t.Errorf("%s: expected an error when every source fails", cat)
		}
	}
}

func TestSearchRequests(t *testing.T) {
	var mu sync.Mutex
	var urls []string
	useFakeSites(t, func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		urls = append(urls, r.URL.String())
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("[]"))}, nil
	})
	for _, tc := range []struct{ cat, query, want, not string }{
		{"anime", "", "subsplease.org/api/?f=latest&tz=Asia/Tokyo&p=0", "apibay.org"},
		{"tv", "x", "apibay.org/q.php?q=x&cat=205,208", "eztvx.to"},
		{"tv", "", "data_top100_208.json", "205"},
		{"all", "", "data_top100_all.json", "cat="},
	} {
		urls = nil
		_, _ = SearchTorrents(context.Background(), tc.query, &SearchOptions{Category: tc.cat, Page: 1})
		all := strings.Join(urls, "\n")
		if !strings.Contains(all, tc.want) || strings.Contains(all, tc.not) {
			t.Errorf("%s %q: want %q and not %q in:\n%s", tc.cat, tc.query, tc.want, tc.not, all)
		}
	}
}

func TestParse1337xRowsKeepsOnlyMatchingTitles(t *testing.T) {
	row := func(id, title string, seeds int) string {
		return fmt.Sprintf(`<tr><td><a href="/torrent/%s/x/">%s</a></td><td class="coll-2 seeds">%d</td><td class="coll-3 leeches">9</td><td class="coll-4 size">1.5 GB</td></tr>`, id, title, seeds)
	}
	page := `<table class="table-list">` +
		row("1", "The Big Bang Theory S12E01", 3978) +
		row("2", "Big.Buck.Bunny.1080p.Surround", 1) +
		row("3", "Dust Bunny 2025", 3278) +
		row("4", "Big Buck Bunny (2008) 720p", 5) + `</table>`

	rows := parse1337xRows(page, "big buck bunny")
	if len(rows) != 2 || rows[0].path != "/torrent/4/x/" || rows[1].path != "/torrent/2/x/" {
		t.Errorf("rows = %+v, want the two Big Buck Bunny rows, most seeded first", rows)
	} else if want := (leetxRow{"Big Buck Bunny (2008) 720p", "/torrent/4/x/", 3 << 29, 5, 9}); rows[0] != want {
		t.Errorf("row = %+v, want %+v", rows[0], want)
	}
	if rows := parse1337xRows(page, ""); len(rows) != 4 {
		t.Errorf("browsing without a query must keep every row, got %d", len(rows))
	}
}

var allSortModes = []string{"seeds", "size", "size-asc", "peers", "source", "name"}

func TestSortSearchResultsIgnoresInputOrder(t *testing.T) {
	var results []TorrentSearchResult
	for i := range 32 {
		r := TorrentSearchResult{Title: "same", Source: "Nyaa", InfoHash: "aa", Magnet: "m", Seeders: 5, Leechers: 5, SizeBytes: 100, Category: "tv"}
		switch i % 8 {
		case 1:
			r.Title = "SAME"
		case 2:
			r.Source = "nyaa"
		case 3:
			r.InfoHash = "bb"
		case 4:
			r.Magnet = "n"
		case 5:
			r.Leechers = 6
		case 6:
			r.SizeBytes = 0
		case 7:
			r.Category = "anime"
		}
		results = append(results, r)
	}
	for _, mode := range allSortModes {
		SortSearchResults(results, mode)
		want := slices.Clone(results)
		for range 20 {
			rand.Shuffle(len(results), func(i, j int) { results[i], results[j] = results[j], results[i] })
			SortSearchResults(results, mode)
			if !slices.Equal(results, want) {
				t.Errorf("%s: equal results changed places", mode)
				break
			}
		}
	}
}

func TestSearchTorrentsOrderIsStable(t *testing.T) {
	useFakeSites(t, func(r *http.Request) (*http.Response, error) {
		body := ""
		switch r.URL.Host {
		case "subsplease.org":
			var shows []string
			for i := range 20 {
				shows = append(shows, fmt.Sprintf(`"%d":{"show":"Show %d","episode":"1","downloads":[{"res":"720","magnet":"magnet:?xt=urn:btih:%040d"}]}`, i, i, i))
			}
			body = "{" + strings.Join(shows, ",") + "}"
		case "nyaa.net": // the same torrents under other names, as well seeded
			for i := range 20 {
				body += fmt.Sprintf("<item><title>Copy %d</title><infoHash>%040d</infoHash></item>", i, i)
			}
			body = "<rss><channel>" + body + "</channel></rss>"
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	for _, mode := range allSortModes {
		var want []TorrentSearchResult
		for i := range 30 {
			got, err := SearchTorrents(t.Context(), "x", &SearchOptions{Category: "anime", SortBy: mode, Limit: 10})
			if err != nil || len(got) != 10 {
				t.Fatalf("%s: %d results, %v", mode, len(got), err)
			}
			if i == 0 {
				want = got
			} else if !slices.Equal(got, want) {
				t.Errorf("%s: run %d gave another order", mode, i)
				break
			}
		}
	}
}
