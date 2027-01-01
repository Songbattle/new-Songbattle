package main

import (
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOgPreviewSize(t *testing.T) {
	for _, h := range []int{300, 2400} {
		src := image.NewRGBA(image.Rect(0, 0, 1080, h))
		src.Set(0, 0, color.RGBA{10, 20, 30, 255})
		got := ogPreview(src).Bounds()
		if got.Dx() != ogWidth || got.Dy() != ogHeight {
			t.Fatalf("height %d: got %v", h, got)
		}
	}
}

func TestSharePage(t *testing.T) {
	dir := t.TempDir()
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	os.Chdir(dir)
	os.MkdirAll("web/results", 0755)
	publicURL = "https://songbattle.example"
	defer func() { publicURL = "" }()

	// Links from before /r/ existed must work until their files are cleaned up.
	meta := `{"title":"Album <\"x\">","albumId":"abc","type":"album","tracks":1,"top":"Song"}`
	if err := os.WriteFile(filepath.Join("web/results", "abc_1234.json"), []byte(meta), 0644); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	sharePageHandler(rec, httptest.NewRequest(http.MethodGet, "/s/abc_1234", nil))
	body := rec.Body.String()
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	if got := rec.Header().Get("X-Robots-Tag"); got != "noindex" {
		t.Errorf("X-Robots-Tag = %q, want noindex", got)
	}
	for _, want := range []string{
		`<meta property="og:image" content="https://songbattle.example/results/abc_1234_og.jpg">`,
		`<meta name="twitter:card" content="summary_large_image">`,
		`href="https://songbattle.example/#album=abc"`,
		`Album &lt;&#34;x&#34;&gt;`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s in\n%s", want, body)
		}
	}

	for _, p := range []string{"/s/missing", "/s/../etc", "/s/a.b"} {
		rec := httptest.NewRecorder()
		sharePageHandler(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != 404 {
			t.Errorf("%s: status %d", p, rec.Code)
		}
	}
}
