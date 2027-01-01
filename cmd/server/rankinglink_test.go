package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func testSource(n int) (*rankingSource, []string) {
	src := &rankingSource{Title: "Album", Tracks: map[string]string{}}
	ids := []string{}
	for i := range n {
		id := fmt.Sprintf("track%04d", i)
		src.addTrack(id, "Song "+id)
		ids = append(ids, id)
	}
	return src, ids
}

func getRanking(path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	rankingLinkHandler(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestRankingCodeRoundTrip(t *testing.T) {
	for _, n := range []int{1, 12, 64, 65, 500} {
		src, ids := testSource(n)
		slices.Reverse(ids)
		code, err := encodeRanking(src, ids)
		if err != nil {
			t.Fatal(err)
		}
		if !rankingCodePattern.MatchString(code) {
			t.Fatalf("n=%d: code %q", n, code)
		}
		items, err := decodeRanking(src, code)
		if err != nil {
			t.Fatalf("n=%d: %v", n, err)
		}
		if len(items) != n {
			t.Fatalf("n=%d: got %d items", n, len(items))
		}
		for i, it := range items {
			if it.Name != src.Tracks[ids[i]] || it.Rank != i+1 {
				t.Fatalf("n=%d: item %d = %+v", n, i, it)
			}
		}
	}
}

// The frontend builds and reads the same codes, so the format must not change.
func TestRankingCodeFormat(t *testing.T) {
	src, ids := testSource(4)
	if code, err := encodeRanking(src, []string{ids[2], ids[0], ids[3], ids[1]}); err != nil || code != "CADB" {
		t.Errorf("got %q, %v", code, err)
	}
	src, ids = testSource(65)
	slices.Reverse(ids)
	if code, err := encodeRanking(src, ids); err != nil || !strings.HasPrefix(code, "BAA_A-") {
		t.Errorf("65 tracks: got %q, %v", code, err)
	}
}

func TestRankingCodeRejects(t *testing.T) {
	src, ids := testSource(4)
	for name, code := range map[string]string{
		"duplicate": "CADC", "out of range": "CADE", "too short": "CAD", "too long": "CADBA", "bad character": "CAD*",
	} {
		if _, err := decodeRanking(src, code); !errors.Is(err, errInvalidRankingCode) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	for name, order := range map[string][]string{
		"missing": ids[:3], "duplicate": {ids[0], ids[0], ids[1], ids[2]}, "unknown": {ids[0], ids[1], ids[2], "x"},
	} {
		if _, err := encodeRanking(src, order); err == nil {
			t.Errorf("encode %s: expected an error", name)
		}
	}
}

func TestRankingLinkStoresNothing(t *testing.T) {
	t.Chdir(t.TempDir())
	body := `{"type":"album","id":"alb1","trackIds":["alb1-tr3","alb1-tr1","alb1-tr2","alb1-tr6","alb1-tr5","alb1-tr4"]}`
	rec := httptest.NewRecorder()
	generateImageHandler(rec, httptest.NewRequest(http.MethodPost, "/api/generate-image", strings.NewReader(body)))
	var links struct{ URL, Page string }
	if err := json.Unmarshal(rec.Body.Bytes(), &links); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("status %d, %v", rec.Code, err)
	}

	page := getRanking(links.Page)
	if page.Code != http.StatusOK {
		t.Fatalf("page: status %d", page.Code)
	}
	for _, path := range []string{links.Page, links.Page + ".jpg", links.URL} {
		if got := getRanking(path).Header().Get("X-Robots-Tag"); got != "noindex" {
			t.Errorf("%s: X-Robots-Tag = %q, want noindex", path, got)
		}
	}
	html := page.Body.String()
	for _, want := range []string{
		`<meta property="og:image" content="http://example.com` + links.Page + `.jpg">`,
		`<li><b>1</b><span>Track 3</span></li>`,
		`<li><b>3</b><span>Track 2</span></li>`,
		`#1: Track 3.`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("page misses %s", want)
		}
	}

	for path, format := range map[string]string{links.URL: "png", links.Page + ".jpg": "jpeg"} {
		rec := getRanking(path)
		if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != rankingImageCache {
			t.Fatalf("%s: status %d, cache %q", path, rec.Code, rec.Header().Get("Cache-Control"))
		}
		cfg, got, err := image.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
		if err != nil || got != format {
			t.Fatalf("%s: format %q, %v", path, got, err)
		}
		if format == "jpeg" && (cfg.Width != ogWidth || cfg.Height != ogHeight) {
			t.Errorf("preview is %dx%d", cfg.Width, cfg.Height)
		}
	}

	// Query strings would bypass Cloudflare's cache
	if rec := getRanking(links.URL + "?x=1"); rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != links.URL {
		t.Errorf("query: status %d, location %q", rec.Code, rec.Header().Get("Location"))
	}

	if files, _ := os.ReadDir("."); len(files) != 0 {
		t.Errorf("files were written: %v", files)
	}
}

func TestRankingLinkInvalid(t *testing.T) {
	for _, p := range []string{
		"/r/", "/r/alb1", "/r/alb1/", "/r/alb1/ABC", "/r/alb1/AAAAAA", "/r/al.b/ABCDEF", "/r/alb1/ABCDE*",
		"/r/alb1/ABCDEF%0A", "/r/alb1/ABCDEF.gif", "/r/alb1/ABCDEF/x", "/r/alb1/" + strings.Repeat("A", 5000),
	} {
		if rec := getRanking(p); rec.Code != http.StatusNotFound {
			t.Errorf("%.40s: status %d", p, rec.Code)
		}
	}
}

func TestRankingLinkBusy(t *testing.T) {
	old := linkLookups
	linkLookups = &minuteLimiter{max: 0}
	defer func() { linkLookups = old }()
	rec := getRanking("/r/notcached/ABCDEF")
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("status %d, cache %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
}

func TestAcquireRenderSlot(t *testing.T) {
	for range maxParallelRenders {
		release, err := acquireRenderSlot(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer release()
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := acquireRenderSlot(ctx); !errors.Is(err, errTooBusy) {
		t.Errorf("got %v, want errTooBusy", err)
	}
}

func TestMinuteLimiter(t *testing.T) {
	l := &minuteLimiter{max: 2}
	now := time.Unix(1200, 0)
	if !l.allow(now) || !l.allow(now) || l.allow(now) {
		t.Error("want exactly two in a minute")
	}
	if !l.allow(now.Add(time.Minute)) {
		t.Error("want a new allowance in the next minute")
	}
}
