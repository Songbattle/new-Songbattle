package main

import (
	"encoding/json"
	"html/template"
	"image"
	"image/draw"
	"image/jpeg"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Share pages (/s/{id}) give every ranking image a small HTML page with
// Open Graph / Twitter tags. Bluesky, X, WhatsApp etc. build link previews from
// those tags in the initial HTML; a bare PNG link or the SPA (no tags, JS only)
// shows no preview image.

const (
	ogWidth  = 1200
	ogHeight = 630
)

var shareIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,120}$`)

// shareMeta is stored next to the result image as {id}.json.
type shareMeta struct {
	Title   string `json:"title"`
	AlbumID string `json:"albumId"`
	Type    string `json:"type"`
	Tracks  int    `json:"tracks"`
	Top     string `json:"top"`
}

// writeShareAssets stores the share metadata and a landscape JPEG preview
// (the top of the ranking image: cover, title and #1) for link cards.
func writeShareAssets(dir, id string, img image.Image, meta shareMeta) {
	if b, err := json.Marshal(meta); err == nil {
		if err := os.WriteFile(filepath.Join(dir, id+".json"), b, 0644); err != nil {
			log.Printf("share page: cannot write meta: %v", err)
		}
	}

	f, err := os.Create(filepath.Join(dir, id+"_og.jpg"))
	if err != nil {
		log.Printf("share page: cannot create preview: %v", err)
		return
	}
	defer f.Close()
	if err := jpeg.Encode(f, ogPreview(img), &jpeg.Options{Quality: 85}); err != nil {
		log.Printf("share page: cannot encode preview: %v", err)
	}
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
body{margin:0;min-height:100vh;display:flex;flex-direction:column;align-items:center;gap:20px;padding:24px 16px;box-sizing:border-box;background:linear-gradient(#1a1030,#0b0716);color:#eee;font-family:system-ui,-apple-system,Segoe UI,Roboto,sans-serif}
img{max-width:min(540px,100%);height:auto;border-radius:16px;box-shadow:0 12px 40px rgba(0,0,0,.5)}
a.btn{display:inline-block;padding:12px 22px;border-radius:999px;background:#1db954;color:#000;font-weight:700;text-decoration:none}
</style>
</head>
<body>
<img src="{{.FullImageURL}}" alt="{{.PageTitle}}">
<a class="btn" href="{{.AppURL}}">Rank it yourself on Songbattle</a>
</body>
</html>`))

// sharePageHandler serves /s/{id}.
func sharePageHandler(w http.ResponseWriter, r *http.Request) {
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
	title := "My favorite ranking"
	if meta.Title != "" {
		title = "My favorite ranking: " + meta.Title
	}
	desc := "Ranked with Songbattle, battle-style voting for every song."
	if meta.Top != "" {
		desc = "#1: " + meta.Top + ". " + desc
	}
	appURL := base + "/"
	if shareIDPattern.MatchString(meta.AlbumID) && meta.AlbumID != "unknown" {
		typ := "album"
		if meta.Type == "playlist" {
			typ = "playlist"
		}
		appURL = base + "/#" + typ + "=" + meta.AlbumID
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	if r.Method == http.MethodHead {
		return
	}
	err = sharePageTmpl.Execute(w, map[string]string{
		"PageTitle":    title,
		"Description":  desc,
		"PageURL":      base + "/s/" + id,
		"ImageURL":     base + "/results/" + id + "_og.jpg",
		"FullImageURL": "/results/" + id + ".png",
		"AppURL":       appURL,
	})
	if err != nil {
		log.Printf("share page: %v", err)
	}
}
