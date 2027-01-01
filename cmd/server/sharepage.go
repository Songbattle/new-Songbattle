package main

import (
	"encoding/json"
	"html/template"
	"image"
	"image/draw"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Share pages give every ranking a small HTML page with
// Open Graph / Twitter tags. Bluesky, X, WhatsApp etc. build link previews from
// those tags in the initial HTML; a bare PNG link or the SPA (no tags, JS only)
// shows no preview image.
//
// New links are /r/{albumID}/{code} (see rankinglink.go). /s/{id} serves the
// older links, whose image and metadata are stored in web/results.

const (
	ogWidth  = 1200
	ogHeight = 630
)

var shareIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,120}$`)

// shareMeta was stored next to the result image as {id}.json.
type shareMeta struct {
	Title   string `json:"title"`
	AlbumID string `json:"albumId"`
	Type    string `json:"type"`
	Tracks  int    `json:"tracks"`
	Top     string `json:"top"`
}

// ogPreview scales the ranking image to 1200px width and crops the top
// 1200x630 (1.91:1), the size link cards display without further cropping.
func ogPreview(src image.Image) image.Image {
	b := src.Bounds()
	scale := float64(ogWidth) / float64(b.Dx())
	h := int(float64(b.Dy()) * scale)
	if h > ogHeight {
		h = ogHeight
	}
	dst := image.NewRGBA(image.Rect(0, 0, ogWidth, ogHeight))
	// Fill with the image's top-left color so short images have no black band.
	draw.Draw(dst, dst.Bounds(), &image.Uniform{src.At(b.Min.X, b.Min.Y)}, image.Point{}, draw.Src)
	for y := 0; y < h; y++ {
		sy := b.Min.Y + int(float64(y)/scale)
		for x := 0; x < ogWidth; x++ {
			sx := b.Min.X + int(float64(x)/scale)
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	return dst
}

// sharePage is the data of a share page. Pages without Items show FullImageURL.
type sharePage struct {
	PageTitle    string
	Description  string
	PageURL      string
	ImageURL     string
	FullImageURL string
	AppURL       string
	Album        string
	Artist       string
	CoverURL     string
	Items        []resultItem
}

func sharePageTitle(album string) string {
	if album == "" {
		return "My favorite ranking"
	}
	return "My favorite ranking: " + album
}

func sharePageDescription(top string) string {
	desc := "Ranked with Songbattle, battle-style voting for every song."
	if top != "" {
		desc = "#1: " + top + ". " + desc
	}
	return desc
}

func writeSharePage(w http.ResponseWriter, r *http.Request, page sharePage) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	if r.Method == http.MethodHead {
		return
	}
	if err := sharePageTmpl.Execute(w, page); err != nil {
		log.Printf("share page: %v", err)
	}
}

var sharePageTmpl = template.Must(template.New("share").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.PageTitle}}</title>
<meta name="description" content="{{.Description}}">
<link rel="canonical" href="{{.PageURL}}">
<meta property="og:type" content="website">
<meta property="og:site_name" content="Songbattle">
<meta property="og:title" content="{{.PageTitle}}">
<meta property="og:description" content="{{.Description}}">
<meta property="og:url" content="{{.PageURL}}">
<meta property="og:image" content="{{.ImageURL}}">
<meta property="og:image:type" content="image/jpeg">
<meta property="og:image:width" content="1200">
<meta property="og:image:height" content="630">
<meta property="og:image:alt" content="{{.PageTitle}}">
<meta name="twitter:card" content="summary_large_image">
<meta name="twitter:title" content="{{.PageTitle}}">
<meta name="twitter:description" content="{{.Description}}">
<meta name="twitter:image" content="{{.ImageURL}}">
<link rel="icon" href="/favicon.ico">
<style>
body{margin:0;background:linear-gradient(#1a1030,#0b0716);color:#eee;font-family:system-ui,-apple-system,Segoe UI,Roboto,sans-serif}
main{min-height:100vh;display:flex;flex-direction:column;align-items:center;gap:20px;padding:24px 16px;box-sizing:border-box}
img.full{max-width:min(540px,100%);height:auto;border-radius:16px;box-shadow:0 12px 40px rgba(0,0,0,.5)}
a.btn{display:inline-block;padding:12px 22px;border-radius:999px;background:#1db954;color:#000;font-weight:700;text-decoration:none}
section{width:min(540px,100%)}
header{display:flex;align-items:center;gap:16px;margin-bottom:20px}
header img{width:112px;height:112px;object-fit:contain;border-radius:4px}
h1{margin:4px 0;font-size:1.5rem;overflow-wrap:anywhere}
header p{margin:0;color:#9aa4b2}
header .label{color:#1db954;font-size:.8rem;font-weight:700;letter-spacing:.1em;text-transform:uppercase}
ol{list-style:none;margin:0;padding:0;display:grid;gap:8px}
li{display:flex;gap:14px;padding:12px 16px;border-radius:12px;background:rgba(255,255,255,.06);overflow-wrap:anywhere}
li b{min-width:1.6em;text-align:right;color:#9aa4b2}
li:first-child{background:rgba(247,201,72,.14);font-weight:700}
li:first-child b{color:#f7c948}
</style>
</head>
<body>
<main>
{{if .Items}}<section>
<header>
{{if .CoverURL}}<img src="{{.CoverURL}}" alt="">
{{end}}<div><p class="label">My favorite ranking</p><h1>{{.Album}}</h1><p>{{.Artist}}</p></div>
</header>
<ol>
{{range .Items}}<li><b>{{.Rank}}</b><span>{{.Name}}</span></li>
{{end}}</ol>
</section>{{else}}<img class="full" src="{{.FullImageURL}}" alt="{{.PageTitle}}">{{end}}
<a class="btn" href="{{.AppURL}}">Rank it yourself on Songbattle</a>
</main>
</body>
</html>`))

// sharePageHandler serves /s/{id}.
func sharePageHandler(w http.ResponseWriter, r *http.Request) {
	setNoIndex(w)
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/s/")
	if !shareIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	dir := "./web/results"
	raw, err := os.ReadFile(filepath.Join(dir, id+".json"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	var meta shareMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		http.NotFound(w, r)
		return
	}

	base := baseURL(r)
	appURL := base + "/"
	if shareIDPattern.MatchString(meta.AlbumID) && meta.AlbumID != "unknown" {
		appURL = base + "/#album=" + meta.AlbumID
	}

	writeSharePage(w, r, sharePage{
		PageTitle:    sharePageTitle(meta.Title),
		Description:  sharePageDescription(meta.Top),
		PageURL:      base + "/s/" + id,
		ImageURL:     base + "/results/" + id + "_og.jpg",
		FullImageURL: "/results/" + id + ".png",
		AppURL:       appURL,
	})
}
