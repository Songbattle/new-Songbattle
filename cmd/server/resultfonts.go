package main

import (
	"bytes"
	"embed"
	"fmt"
	"io"
	"log"
	"sync"
	"unicode"

	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/language"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/gofont/goregular"
)

// The Go fonts only have the most common Latin, Cyrillic and Greek characters
// and would draw empty boxes for the rest. Noto fonts fill in for them, other
// scripts in regular weight only to keep the server binary small.
//
//go:embed fonts/*.ttf fonts/*.otf
var riFontFiles embed.FS

// riFont is a font that is parsed once, when it is first needed.
type riFont func() *font.Font

func riParseOnce(name string, open func() (font.Resource, error)) riFont {
	return sync.OnceValue(func() *font.Font {
		r, err := open()
		if err != nil {
			log.Printf("Failed to open font %s: %v", name, err)
			return nil
		}
		f, err := font.ParseTTF(r)
		if err != nil {
			log.Printf("Failed to parse font %s: %v", name, err)
			return nil
		}
		return f.Font
	})
}

func riGoFont(name string, ttf []byte) riFont {
	return riParseOnce(name, func() (font.Resource, error) { return bytes.NewReader(ttf), nil })
}

func riNotoFont(file string) riFont {
	return riParseOnce(file, func() (font.Resource, error) {
		f, err := riFontFiles.Open("fonts/" + file)
		if err != nil {
			return nil, err
		}
		r, ok := f.(interface {
			io.ReadSeeker
			io.ReaderAt
		})
		if !ok {
			return nil, fmt.Errorf("embedded file is not seekable")
		}
		return r, nil
	})
}

var (
	riFontReg  = riGoFont("Go Regular", goregular.TTF)
	riFontMed  = riGoFont("Go Medium", gomedium.TTF)
	riFontBold = riGoFont("Go Bold", gobold.TTF)

	// All Latin, Cyrillic and Greek characters, such as Vietnamese or Kazakh.
	riNotoReg  = riNotoFont("NotoSans-Regular.ttf")
	riNotoMed  = riNotoFont("NotoSans-Medium.ttf")
	riNotoBold = riNotoFont("NotoSans-Bold.ttf")

	riFontSC = riNotoFont("NotoSansSC-Regular.otf")
	riFontJP = riNotoFont("NotoSansJP-Regular.otf")
	riFontKR = riNotoFont("NotoSansKR-Regular.otf")

	riFontEmoji = riNotoFont("NotoColorEmoji.ttf")
	riSymbols   = []riFont{
		riNotoFont("NotoSansSymbols-Regular.ttf"),
		riNotoFont("NotoSansSymbols2-Regular.ttf"),
		riNotoFont("NotoSansMath-Regular.ttf"),
	}

	riScriptFonts = map[language.Script]riFont{
		language.Adlam:               riNotoFont("NotoSansAdlam-Regular.ttf"),
		language.Arabic:              riNotoFont("NotoSansArabic-Regular.ttf"),
		language.Armenian:            riNotoFont("NotoSansArmenian-Regular.ttf"),
		language.Bengali:             riNotoFont("NotoSansBengali-Regular.ttf"),
		language.Canadian_Aboriginal: riNotoFont("NotoSansCanadianAboriginal-Regular.ttf"),
		language.Cherokee:            riNotoFont("NotoSansCherokee-Regular.ttf"),
		language.Devanagari:          riNotoFont("NotoSansDevanagari-Regular.ttf"),
		language.Ethiopic:            riNotoFont("NotoSansEthiopic-Regular.ttf"),
		language.Georgian:            riNotoFont("NotoSansGeorgian-Regular.ttf"),
		language.Gujarati:            riNotoFont("NotoSansGujarati-Regular.ttf"),
		language.Gurmukhi:            riNotoFont("NotoSansGurmukhi-Regular.ttf"),
		language.Hebrew:              riNotoFont("NotoSansHebrew-Regular.ttf"),
		language.Javanese:            riNotoFont("NotoSansJavanese-Regular.ttf"),
		language.Kannada:             riNotoFont("NotoSansKannada-Regular.ttf"),
		language.Khmer:               riNotoFont("NotoSansKhmer-Regular.ttf"),
		language.Lao:                 riNotoFont("NotoSansLao-Regular.ttf"),
		language.Malayalam:           riNotoFont("NotoSansMalayalam-Regular.ttf"),
		language.Meetei_Mayek:        riNotoFont("NotoSansMeeteiMayek-Regular.ttf"),
		language.Mongolian:           riNotoFont("NotoSansMongolian-Regular.ttf"),
		language.Myanmar:             riNotoFont("NotoSansMyanmar-Regular.ttf"),
		language.Nko:                 riNotoFont("NotoSansNKo-Regular.ttf"),
		language.Ol_Chiki:            riNotoFont("NotoSansOlChiki-Regular.ttf"),
		language.Oriya:               riNotoFont("NotoSansOriya-Regular.ttf"),
		language.Sinhala:             riNotoFont("NotoSansSinhala-Regular.ttf"),
		language.Syriac:              riNotoFont("NotoSansSyriac-Regular.ttf"),
		language.Tamil:               riNotoFont("NotoSansTamil-Regular.ttf"),
		language.Telugu:              riNotoFont("NotoSansTelugu-Regular.ttf"),
		language.Thaana:              riNotoFont("NotoSansThaana-Regular.ttf"),
		language.Thai:                riNotoFont("NotoSansThai-Regular.ttf"),
		language.Tibetan:             riNotoFont("NotoSerifTibetan-Regular.ttf"),
		language.Tifinagh:            riNotoFont("NotoSansTifinagh-Regular.ttf"),
		language.Yi:                  riNotoFont("NotoSansYi-Regular.ttf"),
	}
)

// riFonts hands out the fonts for one image. Faces and the shaper are not safe
// for concurrent use, so every image needs its own riFonts.
type riFonts struct {
	cjk    []riFont
	faces  map[*font.Font]*font.Face
	shaper shaping.HarfbuzzShaper
}

// newRiFonts picks the order of the Chinese, Japanese and Korean fonts from the
// texts on the image. Chinese and Japanese share characters that are drawn
// differently, so an album with Japanese kana gets the Japanese shapes, also in
// titles without kana.
func newRiFonts(texts ...string) *riFonts {
	var kana, hangul bool
	for _, s := range texts {
		for _, r := range s {
			kana = kana || unicode.In(r, unicode.Hiragana, unicode.Katakana)
			hangul = hangul || unicode.Is(unicode.Hangul, r)
		}
	}
	order := []riFont{riFontSC, riFontJP, riFontKR}
	if kana {
		order = []riFont{riFontJP, riFontSC, riFontKR}
	} else if hangul {
		order = []riFont{riFontKR, riFontSC, riFontJP}
	}
	return &riFonts{cjk: order, faces: map[*font.Font]*font.Face{}}
}

// riFace draws text in one weight and size.
type riFace struct {
	fonts *riFonts
	size  float64
	main  riFont // the Go font
	noto  riFont // replaces the Go font in texts it can't draw completely
}

// face returns the font face for the given weight and size.
func (fs *riFonts) face(weight string, size float64) *riFace {
	f := &riFace{fonts: fs, size: size, main: riFontReg, noto: riNotoReg}
	switch weight {
	case "bold":
		f.main, f.noto = riFontBold, riNotoBold
	case "medium":
		f.main, f.noto = riFontMed, riNotoMed
	}
	return f
}

// load returns this image's face of f, or nil if the font is broken.
func (fs *riFonts) load(f riFont) *font.Face {
	parsed := f()
	if parsed == nil {
		return nil
	}
	face, ok := fs.faces[parsed]
	if !ok {
		face = font.NewFace(parsed)
		fs.faces[parsed] = face
	}
	return face
}

// has reports whether f can draw all characters of a cluster.
func (fs *riFonts) has(f riFont, cluster []rune) bool {
	face := fs.load(f)
	if face == nil {
		return false
	}
	for _, r := range cluster {
		if riInvisible(r) {
			continue
		}
		if g, ok := face.NominalGlyph(r); !ok || g == 0 {
			return false
		}
	}
	return true
}

// pick returns the first font that can draw the cluster. A cluster that no font
// can draw gets the first font, which draws an empty box.
func (f *riFace) pick(cluster []rune, script language.Script, preferNoto bool) riFont {
	fs := f.fonts
	if riIsEmoji(cluster) && fs.has(riFontEmoji, cluster) {
		return riFontEmoji
	}
	order := []riFont{f.main, f.noto}
	if preferNoto {
		order = []riFont{f.noto, f.main}
	}
	if s, ok := riScriptFonts[script]; ok {
		order = append(order, s)
	}
	order = append(order, fs.cjk...)
	order = append(order, riFontEmoji)
	order = append(order, riSymbols...)
	for _, c := range order {
		if fs.has(c, cluster) {
			return c
		}
	}
	return order[0]
}

// riInvisible reports characters that only change how others are drawn.
func riInvisible(r rune) bool {
	return unicode.In(r, unicode.Cf, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point)
}

// riIsEmoji reports whether the cluster explicitly asks for a color emoji, such
// as a flag, a keycap or a symbol followed by the emoji variation selector.
func riIsEmoji(cluster []rune) bool {
	for _, r := range cluster {
		switch {
		case r == 0xFE0F:
			if cluster[0] > 0xFF {
				return true
			}
		case r == 0x20E3, r >= 0x1F1E6 && r <= 0x1F1FF, r >= 0x1F3FB && r <= 0x1F3FF:
			return true
		}
	}
	return false
}
