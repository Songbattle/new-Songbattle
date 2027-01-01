package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/go-text/typesetting/bidi"
	"github.com/go-text/typesetting/di"
	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/language"
	"github.com/go-text/typesetting/segmenter"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/draw"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
	ubidi "golang.org/x/text/unicode/bidi"
)

// riRun is a piece of text in one font, script and direction.
type riRun struct {
	start, end int
	level      bidi.Level
	script     language.Script
	face       *font.Face
}

// riClusters splits text into what readers see as one character, such as a
// letter with its accents or an emoji made of several code points.
func riClusters(text []rune) []segmenter.Grapheme {
	var seg segmenter.Segmenter
	seg.Init(text)
	var out []segmenter.Grapheme
	for it := seg.GraphemeIterator(); it.Next(); {
		out = append(out, it.Grapheme())
	}
	return out
}

// riLevels returns the embedding level of each character: even levels are read
// from left to right, odd ones from right to left.
func riLevels(text []rune) []bidi.Level {
	class := func(i int) ubidi.Class {
		p, _ := ubidi.LookupRune(text[i])
		return p.Class()
	}
	// The first letter decides the direction of the whole text.
	rtl := false
	for i := range text {
		c := class(i)
		if c == ubidi.L {
			break
		}
		if c == ubidi.R || c == ubidi.AL {
			rtl = true
			break
		}
	}

	levels := make([]bidi.Level, len(text))
	var par bidi.Paragraph
	dirs := par.Segment(text, bidi.Neutral)
	for i := 0; i < dirs.NumRuns(); i++ {
		r := dirs.Run(i)
		for j := r.Start; j < r.End; j++ {
			levels[j] = r.Level
		}
		if rtl || r.Level%2 == 1 {
			continue
		}
		// The package reports a number next to right-to-left text and the
		// left-to-right text beside it as one run. Only the number belongs to
		// the right-to-left text (level 2), the rest has level 0.
		isNumber := func(j int) bool {
			switch class(j) {
			case ubidi.EN, ubidi.AN, ubidi.ET, ubidi.NSM:
				return true
			case ubidi.ES, ubidi.CS: // only between two digits
				return j > r.Start && j < r.End-1 && unicode.IsDigit(text[j-1]) && unicode.IsDigit(text[j+1])
			}
			return false
		}
		start, end := r.Start, r.End
		if i > 0 {
			for start < end && isNumber(start) {
				start++
			}
		}
		if i < dirs.NumRuns()-1 {
			// European digits after left-to-right text belong to that text.
			for end > start && class(end-1) == ubidi.AN {
				end--
			}
		}
		for j := r.Start; j < r.End; j++ {
			levels[j] = 2
			if j >= start && j < end {
				levels[j] = 0
			}
		}
	}
	return levels
}

// runs splits text into runs, in the order they are read.
func (f *riFace) runs(text []rune) []riRun {
	if len(text) == 0 {
		return nil
	}
	levels := riLevels(text)

	// Punctuation, digits and spaces belong to the script before them, or at
	// the start of the text to the one after them.
	clusters := riClusters(text)
	scripts := make([]language.Script, len(clusters))
	last, first := language.Common, language.Common
	for i, c := range clusters {
		for _, r := range c.Text {
			if s := language.LookupScript(r); s.Strong() {
				last = s
				break
			}
		}
		scripts[i] = last
		if first == language.Common {
			first = last
		}
	}
	for i := 0; i < len(scripts) && scripts[i] == language.Common; i++ {
		scripts[i] = first
	}

	// A word with single letters from another font looks uneven. If the Go font
	// lacks any letter that Noto Sans has, Noto Sans draws the whole text.
	preferNoto := false
	for _, c := range clusters {
		if !f.fonts.has(f.main, c.Text) && f.fonts.has(f.noto, c.Text) {
			preferNoto = true
			break
		}
	}

	var out []riRun
	for i, c := range clusters {
		start, end := c.Offset, c.Offset+len(c.Text)
		face := f.fonts.load(f.pick(c.Text, scripts[i], preferNoto))
		if face == nil {
			continue
		}
		if n := len(out); n > 0 {
			prev := &out[n-1]
			if prev.face == face && prev.script == scripts[i] && prev.level == levels[start] && prev.end == start {
				prev.end = end
				continue
			}
		}
		out = append(out, riRun{start: start, end: end, level: levels[start], script: scripts[i], face: face})
	}
	return out
}

// riVisualOrder sorts runs from left to right (rule L2 of the Unicode
// Bidirectional Algorithm).
func riVisualOrder(runs []riRun) {
	var highest bidi.Level
	for _, r := range runs {
		highest = max(highest, r.level)
	}
	for level := highest; level > 0; level-- {
		for i := 0; i < len(runs); i++ {
			j := i
			for j < len(runs) && runs[j].level >= level {
				j++
			}
			slices.Reverse(runs[i:j])
			i = max(i, j-1)
		}
	}
}

// layout turns s into positioned glyphs, from left to right.
func (f *riFace) layout(s string) []shaping.Output {
	text := []rune(s)
	runs := f.runs(text)
	riVisualOrder(runs)
	out := make([]shaping.Output, 0, len(runs))
	for _, r := range runs {
		dir := di.DirectionLTR
		if r.level%2 == 1 {
			dir = di.DirectionRTL
		}
		out = append(out, f.fonts.shaper.Shape(shaping.Input{
			Text: text, RunStart: r.start, RunEnd: r.end,
			Direction: dir, Face: r.face, Script: r.script,
			Size: fixed.Int26_6(math.Round(f.size * 64)),
		}))
	}
	return out
}

// measure returns the width of s in pixels.
func (f *riFace) measure(s string) int {
	var w fixed.Int26_6
	for _, run := range f.layout(s) {
		w += run.Advance
	}
	return w.Ceil()
}

// riDrawText draws s and returns its width in pixels.
func riDrawText(img *image.RGBA, f *riFace, s string, x, baseline int, col color.Color) float32 {
	src := image.NewUniform(col)
	dot := float32(x)
	for _, run := range f.layout(s) {
		scale := float32(f.size) / float32(run.Face.Upem())
		for _, g := range run.Glyphs {
			gx, gy := dot+riPx(g.XOffset), float32(baseline)-riPx(g.YOffset)
			switch data := run.Face.GlyphData(g.GlyphID).(type) {
			case font.GlyphOutline:
				riDrawOutline(img, data.Segments, gx, gy, scale, src)
			case font.GlyphBitmap:
				riDrawBitmap(img, data, g, gx, gy)
			}
			dot += riPx(g.Advance)
		}
	}
	return dot - float32(x)
}

func riPx(v fixed.Int26_6) float32 { return float32(v) / 64 }

func riDrawOutline(img *image.RGBA, segs []ot.Segment, x, y, scale float32, src image.Image) {
	if len(segs) == 0 {
		return
	}
	minX, minY := float32(math.Inf(1)), float32(math.Inf(1))
	maxX, maxY := -minX, -minY
	for i := range segs {
		for _, p := range segs[i].ArgsSlice() {
			px, py := x+p.X*scale, y-p.Y*scale
			minX, maxX = min(minX, px), max(maxX, px)
			minY, maxY = min(minY, py), max(maxY, py)
		}
	}
	box := image.Rect(int(math.Floor(float64(minX))), int(math.Floor(float64(minY))), int(maxX)+2, int(maxY)+2)
	if box.Intersect(img.Bounds()).Empty() {
		return
	}
	z := vector.NewRasterizer(box.Dx(), box.Dy())
	at := func(p ot.SegmentPoint) (float32, float32) {
		return x + p.X*scale - float32(box.Min.X), y - p.Y*scale - float32(box.Min.Y)
	}
	for i := range segs {
		ax, ay := at(segs[i].Args[0])
		bx, by := at(segs[i].Args[1])
		cx, cy := at(segs[i].Args[2])
		switch segs[i].Op {
		case ot.SegmentOpMoveTo:
			z.ClosePath()
			z.MoveTo(ax, ay)
		case ot.SegmentOpLineTo:
			z.LineTo(ax, ay)
		case ot.SegmentOpQuadTo:
			z.QuadTo(ax, ay, bx, by)
		case ot.SegmentOpCubeTo:
			z.CubeTo(ax, ay, bx, by, cx, cy)
		}
	}
	z.ClosePath()
	z.Draw(img, box, src, image.Point{})
}

// riDrawBitmap draws a color emoji.
func riDrawBitmap(img *image.RGBA, data font.GlyphBitmap, g shaping.Glyph, x, y float32) {
	if data.Format != font.PNG {
		return
	}
	emoji, err := png.Decode(bytes.NewReader(data.Data))
	if err != nil {
		return
	}
	left, top := x+riPx(g.XBearing), y-riPx(g.YBearing)
	box := image.Rect(int(left+0.5), int(top+0.5), int(left+riPx(g.Width)+0.5), int(top-riPx(g.Height)+0.5))
	draw.CatmullRom.Scale(img, box, emoji, emoji.Bounds(), draw.Over, nil)
}

func riDrawTextCentered(img *image.RGBA, f *riFace, s string, cx, baseline int, col color.Color) {
	riDrawText(img, f, s, cx-f.measure(s)/2, baseline, col)
}

// riDrawSpaced draws text with extra letter spacing (for small caps labels).
func riDrawSpaced(img *image.RGBA, f *riFace, s string, x, baseline int, col color.Color, spacing int) {
	dot := float32(x)
	for _, r := range s {
		dot += riDrawText(img, f, string(r), int(dot+0.5), baseline, col) + float32(spacing)
	}
}

// riEllipsize shortens s with "…" so it fits into maxW pixels.
func riEllipsize(f *riFace, s string, maxW int) string {
	if f.measure(s) <= maxW {
		return s
	}
	text := []rune(s)
	clusters := riClusters(text)
	cut := func(n int) string {
		end := 0
		if n > 0 {
			end = clusters[n-1].Offset + len(clusters[n-1].Text)
		}
		return strings.TrimRight(string(text[:end]), " -–,(") + "…"
	}
	// The smallest number of clusters that no longer fits.
	n := sort.Search(len(clusters), func(n int) bool { return f.measure(cut(n)) > maxW })
	return cut(max(n-1, 0))
}
