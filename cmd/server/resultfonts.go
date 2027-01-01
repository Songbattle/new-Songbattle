package main

import (
	_ "embed"
	"fmt"
	"image"
	"log"
	"sync"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// The Go fonts have no Chinese, Japanese or Korean characters and would draw
// empty boxes instead. Noto Sans fills in for them, in regular weight only to
// keep the server binary small.
var (
	//go:embed fonts/NotoSansSC-Regular.otf
	notoSansSC []byte
	//go:embed fonts/NotoSansJP-Regular.otf
	notoSansJP []byte
	//go:embed fonts/NotoSansKR-Regular.otf
	notoSansKR []byte
)

// Each font is parsed once, when it is first needed.
var (
	riFontReg  = riParseOnce("Go Regular", goregular.TTF)
	riFontMed  = riParseOnce("Go Medium", gomedium.TTF)
	riFontBold = riParseOnce("Go Bold", gobold.TTF)
	riFontSC   = riParseOnce("Noto Sans SC", notoSansSC)
	riFontJP   = riParseOnce("Noto Sans JP", notoSansJP)
	riFontKR   = riParseOnce("Noto Sans KR", notoSansKR)
)

func riParseOnce(name string, data []byte) func() *sfnt.Font {
	return sync.OnceValue(func() *sfnt.Font {
		f, err := opentype.Parse(data)
		if err != nil {
			log.Printf("Failed to parse font %s: %v", name, err)
			return nil
		}
		return f
	})
}

// riFonts hands out the font faces for one image. Faces are not safe for
// concurrent use, so every image needs its own riFonts.
type riFonts struct {
	fallbacks []func() *sfnt.Font
	faces     map[string]font.Face
}

// newRiFonts picks the order of the fallback fonts from the texts on the image.
// Chinese and Japanese share characters that are drawn differently, so an album
// with Japanese kana gets the Japanese shapes, also in titles without kana.
func newRiFonts(texts ...string) *riFonts {
	var kana, hangul bool
	for _, s := range texts {
		for _, r := range s {
			kana = kana || unicode.In(r, unicode.Hiragana, unicode.Katakana)
			hangul = hangul || unicode.Is(unicode.Hangul, r)
		}
	}
	order := []func() *sfnt.Font{riFontSC, riFontJP, riFontKR}
	if kana {
		order = []func() *sfnt.Font{riFontJP, riFontSC, riFontKR}
	} else if hangul {
		order = []func() *sfnt.Font{riFontKR, riFontSC, riFontJP}
	}
	return &riFonts{fallbacks: order, faces: map[string]font.Face{}}
}

// face returns the font face for the given weight and size.
func (fs *riFonts) face(weight string, size float64) font.Face {
	key := fmt.Sprintf("%s-%.1f", weight, size)
	if f, ok := fs.faces[key]; ok {
		return f
	}
	primary := riFontReg
	switch weight {
	case "bold":
		primary = riFontBold
	case "medium":
		primary = riFontMed
	}
	f := &riFallbackFace{size: size, sources: append([]func() *sfnt.Font{primary}, fs.fallbacks...)}
	f.faces = make([]font.Face, len(f.sources))
	fs.faces[key] = f
	return f
}

// riFallbackFace draws each character with the first font that has it. A
// character that no font has is drawn by the first font, as an empty box.
type riFallbackFace struct {
	size    float64
	sources []func() *sfnt.Font
	faces   []font.Face // created when first used, same order as sources
	buf     sfnt.Buffer
}

// index returns the position of the font that draws r.
func (f *riFallbackFace) index(r rune) int {
	for i, source := range f.sources {
		src := source()
		if src == nil {
			continue
		}
		if g, err := src.GlyphIndex(&f.buf, r); err == nil && g != 0 && f.at(i) != nil {
			return i
		}
	}
	return 0
}

func (f *riFallbackFace) at(i int) font.Face {
	if f.faces[i] == nil {
		face, err := opentype.NewFace(f.sources[i](), &opentype.FaceOptions{Size: f.size, DPI: 72, Hinting: font.HintingFull})
		if err != nil {
			return nil
		}
		f.faces[i] = face
	}
	return f.faces[i]
}

func (f *riFallbackFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	return f.at(f.index(r)).Glyph(dot, r)
}

func (f *riFallbackFace) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	return f.at(f.index(r)).GlyphBounds(r)
}

func (f *riFallbackFace) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	return f.at(f.index(r)).GlyphAdvance(r)
}

func (f *riFallbackFace) Kern(r0, r1 rune) fixed.Int26_6 {
	i := f.index(r0)
	if i != f.index(r1) {
		return 0
	}
	return f.at(i).Kern(r0, r1)
}

func (f *riFallbackFace) Metrics() font.Metrics { return f.at(0).Metrics() }

func (f *riFallbackFace) Close() error { return nil }
