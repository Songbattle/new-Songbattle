package main

import (
	"fmt"
	"image"
	"image/color"
	"strings"
	"sync"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// resultItem is one ranked track on the result image.
type resultItem struct {
	Rank  int    `json:"rank"`
	Name  string `json:"name"`
	Score int    `json:"score"`
}

// Palette, matching the web app (see frontend/src/index.css).
var (
	riBgTop    = color.RGBA{7, 16, 37, 255}
	riBgBottom = color.RGBA{11, 19, 32, 255}
	riWhite    = color.RGBA{230, 238, 246, 255}
	riMuted    = color.RGBA{154, 164, 178, 255}
	riAccent   = color.RGBA{29, 185, 84, 255}
	riGold     = color.RGBA{247, 201, 72, 255}
	riSilver   = color.RGBA{203, 213, 225, 255}
	riBronze   = color.RGBA{214, 140, 84, 255}
	riRankDark = color.RGBA{11, 19, 32, 255}
)

const (
	riWidth     = 1080
	riPad       = 64
	riCoverSize = 300
)

var (
	riFontsOnce sync.Once
	riFontReg   *opentype.Font
	riFontMed   *opentype.Font
	riFontBold  *opentype.Font
	riFaceCache = map[string]font.Face{}
	riFaceMu    sync.Mutex

	// riDrawMu is held while drawing: the cached font faces are not safe for
	// concurrent use, and two images drawn at once could crash.
	riDrawMu sync.Mutex
)

func riLoadFonts() {
	riFontsOnce.Do(func() {
		riFontReg, _ = opentype.Parse(goregular.TTF)
		riFontMed, _ = opentype.Parse(gomedium.TTF)
		riFontBold, _ = opentype.Parse(gobold.TTF)
	})
}

// riFace returns a cached font face for the given weight and size.
func riFace(weight string, size float64) font.Face {
	riLoadFonts()
	key := fmt.Sprintf("%s-%.1f", weight, size)
	riFaceMu.Lock()
	defer riFaceMu.Unlock()
	if f, ok := riFaceCache[key]; ok {
		return f
	}
	src := riFontReg
	switch weight {
	case "bold":
		src = riFontBold
	case "medium":
		src = riFontMed
	}
	f, err := opentype.NewFace(src, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return nil
	}
	riFaceCache[key] = f
	return f
}

// renderResultImage draws the "My Favorite Ranking" share image.
// cover may be nil when the album art could not be fetched.
// artist is optional and shown below the title.
func renderResultImage(title, artist string, items []resultItem, cover image.Image, shareURL string) *image.RGBA {
	return renderResultRows(title, artist, items, len(items), cover, shareURL)
}

// previewRows is how many ranked tracks reach into the link preview.
const previewRows = 2

// renderResultPreview draws the link preview: the top of the result image. Only
// the visible rows are drawn, so long albums cost no more than short ones.
func renderResultPreview(title, artist string, items []resultItem, cover image.Image, shareURL string) image.Image {
	return ogPreview(renderResultRows(title, artist, items, previewRows, cover, shareURL))
}

// renderResultRows draws the result image with only the first maxRows tracks.
func renderResultRows(title, artist string, items []resultItem, maxRows int, cover image.Image, shareURL string) *image.RGBA {
	riDrawMu.Lock()
	defer riDrawMu.Unlock()
	riLoadFonts()

	// Row layout gets more compact for long albums so the image stays shareable.
	rowH, rowGap, nameSize := 84, 14, 32.0
	if len(items) > 15 {
		rowH, rowGap, nameSize = 64, 10, 27.0
	}
	topRowH := rowH + 20

	titleFace := riFace("bold", 54)
	textW := riWidth - riPad*2 - riCoverSize - 48
	artist = strings.TrimSpace(artist)
	maxTitleLines := 3
	if artist != "" {
		maxTitleLines = 2
	}
	titleLines := riWrap(titleFace, title, textW, maxTitleLines)

	total := len(items)
	items = items[:min(maxRows, total)]

	headerH := riPad + riCoverSize + 56
	listH := 0
	for i := range items {
		if i == 0 {
			listH += topRowH
		} else {
			listH += rowH
		}
		if i < len(items)-1 {
			listH += rowGap
		}
	}
	footerH := 120
	height := headerH + listH + footerH

	img := image.NewRGBA(image.Rect(0, 0, riWidth, height))

	// Background: vertical gradient in the app's colors.
	for y := 0; y < height; y++ {
		t := float64(y) / float64(height)
		c := riMix(riBgTop, riBgBottom, t)
		for x := 0; x < riWidth; x++ {
			i := img.PixOffset(x, y)
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, 255
		}
	}

	// Blurred album art behind the header, fading into the background.
	if cover != nil {
		riDrawBackdrop(img, cover, headerH+160)
	} else {
		riGlow(img, 160, -80, 620, riAccent, 0.22)
		riGlow(img, riWidth, 0, 520, color.RGBA{99, 102, 241, 255}, 0.18)
	}

	// Cover art (or placeholder) with rounded corners and a soft shadow.
	coverRect := image.Rect(riPad, riPad, riPad+riCoverSize, riPad+riCoverSize)
	riShadow(img, coverRect.Add(image.Pt(0, 14)), 24, 28, 0.55)
	if cover != nil {
		scaled := image.NewRGBA(image.Rect(0, 0, riCoverSize, riCoverSize))
		draw.CatmullRom.Scale(scaled, scaled.Bounds(), cover, riSquare(cover.Bounds()), draw.Src, nil)
		mask := riRoundedMask(riCoverSize, riCoverSize, 24)
		draw.DrawMask(img, coverRect, scaled, image.Point{}, mask, image.Point{}, draw.Over)
	} else {
		riFillRoundRect(img, coverRect, 24, color.RGBA{29, 185, 84, 60})
		f := riFace("bold", 140)
		riDrawTextCentered(img, f, "♪", coverRect.Min.X+riCoverSize/2, coverRect.Min.Y+riCoverSize/2+48, riWhite)
	}

	// Header text, vertically centered next to the cover.
	textX := riPad + riCoverSize + 48
	labelFace := riFace("bold", 22)
	metaFace := riFace("regular", 26)
	titleLineH := 64
	artistFace := riFace("medium", 32)
	artistH := 0
	if artist != "" {
		artistH = 46
	}
	blockH := 30 + 22 + len(titleLines)*titleLineH + artistH + 16 + 30
	ty := riPad + (riCoverSize-blockH)/2 + 22
	riDrawSpaced(img, labelFace, "MY FAVORITE RANKING", textX, ty, riAccent, 3)
	ty += 30
	for _, line := range titleLines {
		ty += titleLineH - 10
		riDrawText(img, titleFace, line, textX, ty, riWhite)
		ty += 10
	}
	if artist != "" {
		ty += artistH - 4
		riDrawText(img, artistFace, riEllipsize(artistFace, artist, textW), textX, ty, color.RGBA{200, 210, 222, 255})
		ty += 4
	}
	ty += 16 + 26
	meta := fmt.Sprintf("%d tracks ranked", total)
	if total == 1 {
		meta = "1 track ranked"
	}
	riDrawText(img, metaFace, meta, textX, ty, riMuted)

	// Ranking list.
	y := headerH
	for i, it := range items {
		h := rowH
		if i == 0 {
			h = topRowH
		}
		row := image.Rect(riPad, y, riWidth-riPad, y+h)
		riDrawRow(img, row, it, i, nameSize)
		y += h + rowGap
	}

	// Footer: brand on the left, share URL on the right.
	fy := height - footerH + 72
	brandFace := riFace("bold", 28)
	riFillCircle(img, float32(riPad+9), float32(fy-10), 9, riAccent)
	riDrawText(img, brandFace, "Songbattle", riPad+30, fy, riWhite)
	if shareURL != "" {
		urlFace := riFace("regular", 24)
		u := strings.TrimPrefix(strings.TrimPrefix(shareURL, "https://"), "http://")
		u = strings.TrimSuffix(u, "/")
		u = riEllipsize(urlFace, u, riWidth-riPad*2-260)
		w := font.MeasureString(urlFace, u).Ceil()
		riDrawText(img, urlFace, u, riWidth-riPad-w, fy, riMuted)
	}

	return img
}

// riDrawRow draws one ranked track: a rounded card, a rank badge and the name.
func riDrawRow(img *image.RGBA, row image.Rectangle, it resultItem, idx int, nameSize float64) {
	h := row.Dy()
	medal := []color.RGBA{riGold, riSilver, riBronze}

	bg := color.RGBA{255, 255, 255, 13}
	if idx == 0 {
		bg = color.RGBA{247, 201, 72, 30}
	} else if idx < 3 {
		bg = color.RGBA{255, 255, 255, 20}
	}
	riFillRoundRect(img, row, 18, bg)
	if idx == 0 {
		// Accent bar on the winner's card.
		riFillRoundRect(img, image.Rect(row.Min.X, row.Min.Y+16, row.Min.X+6, row.Max.Y-16), 3, riGold)
	}

	// Rank badge.
	r := float32(h) * 0.30
	if idx == 0 {
		r = float32(h) * 0.33
	}
	cx := float32(row.Min.X) + 28 + r
	cy := float32(row.Min.Y) + float32(h)/2
	rankStr := fmt.Sprintf("%d", it.Rank)
	if it.Rank <= 0 {
		rankStr = fmt.Sprintf("%d", idx+1)
	}
	badgeSize := float64(r) * 0.95
	if len(rankStr) > 1 {
		badgeSize = float64(r) * 0.8
	}
	badgeFace := riFace("bold", badgeSize)
	if idx < 3 {
		riFillCircle(img, cx, cy, r, medal[idx])
		riDrawTextCentered(img, badgeFace, rankStr, int(cx), int(cy)+int(badgeSize*0.36), riRankDark)
	} else {
		riFillCircle(img, cx, cy, r, color.RGBA{255, 255, 255, 18})
		riDrawTextCentered(img, badgeFace, rankStr, int(cx), int(cy)+int(badgeSize*0.36), riMuted)
	}

	// Track name.
	size := nameSize
	weight := "medium"
	col := riWhite
	if idx == 0 {
		size = nameSize + 6
		weight = "bold"
	} else if idx >= 3 {
		weight = "regular"
		col = color.RGBA{214, 222, 232, 255}
	}
	f := riFace(weight, size)
	nx := int(cx+r) + 26
	maxW := row.Max.X - 32 - nx
	name := riEllipsize(f, it.Name, maxW)
	riDrawText(img, f, name, nx, row.Min.Y+h/2+int(size*0.36), col)
}

// --- drawing helpers ---

func riMix(a, b color.RGBA, t float64) color.RGBA {
	l := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*t) }
	return color.RGBA{l(a.R, b.R), l(a.G, b.G), l(a.B, b.B), 255}
}

// riSquare returns the centered square crop of r.
func riSquare(r image.Rectangle) image.Rectangle {
	if r.Dx() > r.Dy() {
		d := (r.Dx() - r.Dy()) / 2
		return image.Rect(r.Min.X+d, r.Min.Y, r.Min.X+d+r.Dy(), r.Max.Y)
	}
	d := (r.Dy() - r.Dx()) / 2
	return image.Rect(r.Min.X, r.Min.Y+d, r.Max.X, r.Min.Y+d+r.Dx())
}

// riDrawBackdrop paints a heavily blurred, darkened version of the cover over
// the top `height` pixels, fading out towards the bottom.
func riDrawBackdrop(img *image.RGBA, cover image.Image, height int) {
	// Downscale to a few pixels and scale back up: a cheap, smooth blur.
	tiny := image.NewRGBA(image.Rect(0, 0, 12, 12))
	draw.ApproxBiLinear.Scale(tiny, tiny.Bounds(), cover, riSquare(cover.Bounds()), draw.Src, nil)
	blur := image.NewRGBA(image.Rect(0, 0, riWidth, height))
	draw.BiLinear.Scale(blur, blur.Bounds(), tiny, tiny.Bounds(), draw.Src, nil)

	for y := 0; y < height && y < img.Bounds().Dy(); y++ {
		// Strength fades from 0.55 at the top to 0 at the bottom (ease-out).
		t := float64(y) / float64(height)
		a := 0.55 * (1 - t) * (1 - t)
		for x := 0; x < riWidth; x++ {
			si := blur.PixOffset(x, y)
			di := img.PixOffset(x, y)
			for c := 0; c < 3; c++ {
				src := float64(blur.Pix[si+c]) * 0.75
				dst := float64(img.Pix[di+c])
				img.Pix[di+c] = uint8(dst + (src-dst)*a)
			}
		}
	}
}

// riGlow adds a soft radial glow, used when there is no cover art.
func riGlow(img *image.RGBA, cx, cy, radius int, col color.RGBA, strength float64) {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y && y < cy+radius; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			dx, dy := float64(x-cx), float64(y-cy)
			d := (dx*dx + dy*dy) / float64(radius*radius)
			if d >= 1 {
				continue
			}
			a := strength * (1 - d) * (1 - d)
			i := img.PixOffset(x, y)
			img.Pix[i] = uint8(float64(img.Pix[i]) + (float64(col.R)-float64(img.Pix[i]))*a)
			img.Pix[i+1] = uint8(float64(img.Pix[i+1]) + (float64(col.G)-float64(img.Pix[i+1]))*a)
			img.Pix[i+2] = uint8(float64(img.Pix[i+2]) + (float64(col.B)-float64(img.Pix[i+2]))*a)
		}
	}
}

// riShadow draws a soft drop shadow by layering translucent rounded rects.
func riShadow(img *image.RGBA, r image.Rectangle, radius, spread int, strength float64) {
	steps := 8
	for s := steps; s >= 1; s-- {
		grow := spread * s / steps
		a := uint8(strength * 255 / float64(steps) * 0.6)
		riFillRoundRect(img, r.Inset(-grow), float32(radius+grow), color.RGBA{0, 0, 0, a})
	}
}

func riRoundedPath(z *vector.Rasterizer, x0, y0, x1, y1, r float32) {
	if r*2 > x1-x0 {
		r = (x1 - x0) / 2
	}
	if r*2 > y1-y0 {
		r = (y1 - y0) / 2
	}
	const k = 0.5523 // cubic Bézier approximation of a quarter circle
	z.MoveTo(x0+r, y0)
	z.LineTo(x1-r, y0)
	z.CubeTo(x1-r+r*k, y0, x1, y0+r-r*k, x1, y0+r)
	z.LineTo(x1, y1-r)
	z.CubeTo(x1, y1-r+r*k, x1-r+r*k, y1, x1-r, y1)
	z.LineTo(x0+r, y1)
	z.CubeTo(x0+r-r*k, y1, x0, y1-r+r*k, x0, y1-r)
	z.LineTo(x0, y0+r)
	z.CubeTo(x0, y0+r-r*k, x0+r-r*k, y0, x0+r, y0)
	z.ClosePath()
}

func riRoundedMask(w, h int, r float32) *image.Alpha {
	z := vector.NewRasterizer(w, h)
	riRoundedPath(z, 0, 0, float32(w), float32(h), r)
	mask := image.NewAlpha(image.Rect(0, 0, w, h))
	z.Draw(mask, mask.Bounds(), image.Opaque, image.Point{})
	return mask
}

// riFillRoundRect fills an anti-aliased rounded rectangle with a
// non-premultiplied color (alpha in col.A).
func riFillRoundRect(img *image.RGBA, r image.Rectangle, radius float32, col color.RGBA) {
	r = r.Intersect(img.Bounds().Inset(-200))
	if r.Empty() {
		return
	}
	mask := riRoundedMask(r.Dx(), r.Dy(), radius)
	draw.DrawMask(img, r, image.NewUniform(riPremul(col)), image.Point{}, mask, image.Point{}, draw.Over)
}

func riFillCircle(img *image.RGBA, cx, cy, r float32, col color.RGBA) {
	b := image.Rect(int(cx-r)-1, int(cy-r)-1, int(cx+r)+2, int(cy+r)+2)
	z := vector.NewRasterizer(b.Dx(), b.Dy())
	ox, oy := cx-float32(b.Min.X), cy-float32(b.Min.Y)
	riRoundedPath(z, ox-r, oy-r, ox+r, oy+r, r)
	mask := image.NewAlpha(image.Rect(0, 0, b.Dx(), b.Dy()))
	z.Draw(mask, mask.Bounds(), image.Opaque, image.Point{})
	draw.DrawMask(img, b, image.NewUniform(riPremul(col)), image.Point{}, mask, image.Point{}, draw.Over)
}

func riPremul(c color.RGBA) color.RGBA {
	a := uint32(c.A)
	return color.RGBA{uint8(uint32(c.R) * a / 255), uint8(uint32(c.G) * a / 255), uint8(uint32(c.B) * a / 255), c.A}
}

func riDrawText(img *image.RGBA, f font.Face, s string, x, baseline int, col color.Color) {
	d := &font.Drawer{Dst: img, Src: image.NewUniform(col), Face: f, Dot: fixed.P(x, baseline)}
	d.DrawString(s)
}

func riDrawTextCentered(img *image.RGBA, f font.Face, s string, cx, baseline int, col color.Color) {
	w := font.MeasureString(f, s).Ceil()
	riDrawText(img, f, s, cx-w/2, baseline, col)
}

// riDrawSpaced draws text with extra letter spacing (for small caps labels).
func riDrawSpaced(img *image.RGBA, f font.Face, s string, x, baseline int, col color.Color, spacing int) {
	d := &font.Drawer{Dst: img, Src: image.NewUniform(col), Face: f, Dot: fixed.P(x, baseline)}
	for _, r := range s {
		d.DrawString(string(r))
		d.Dot.X += fixed.I(spacing)
	}
}

// riEllipsize shortens s with "…" so it fits into maxW pixels.
func riEllipsize(f font.Face, s string, maxW int) string {
	if font.MeasureString(f, s).Ceil() <= maxW {
		return s
	}
	runes := []rune(s)
	for len(runes) > 0 {
		runes = runes[:len(runes)-1]
		c := strings.TrimRight(string(runes), " -–,(") + "…"
		if font.MeasureString(f, c).Ceil() <= maxW {
			return c
		}
	}
	return "…"
}

// riWrap word-wraps s into at most maxLines lines of maxW pixels.
func riWrap(f font.Face, s string, maxW, maxLines int) []string {
	words := strings.Fields(s)
	if len(words) == 0 {
		return []string{""}
	}
	var lines []string
	cur := ""
	for i, w := range words {
		next := w
		if cur != "" {
			next = cur + " " + w
		}
		if font.MeasureString(f, next).Ceil() <= maxW || cur == "" {
			cur = next
			continue
		}
		lines = append(lines, cur)
		cur = w
		if len(lines) == maxLines-1 {
			cur = strings.Join(words[i:], " ")
			break
		}
	}
	lines = append(lines, riEllipsize(f, cur, maxW))
	for i := range lines {
		lines[i] = riEllipsize(f, lines[i], maxW)
	}
	return lines
}
