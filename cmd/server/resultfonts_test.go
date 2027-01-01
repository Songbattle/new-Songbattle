package main

import (
	"sync"
	"testing"

	"golang.org/x/image/font/sfnt"
)

// fontFor returns the font that draws r on an image with the given texts.
func fontFor(r rune, texts ...string) *sfnt.Font {
	f := newRiFonts(texts...).face("regular", 32).(*riFallbackFace)
	return f.sources[f.index(r)]()
}

func TestFallbackFontsCoverCJK(t *testing.T) {
	// 不妙 is the track that was drawn as two empty boxes.
	for _, s := range []string{"不妙", "愛與夢 聽說", "夜に駆ける カタカナ", "봄날 사랑", "「！？」、。"} {
		for _, weight := range []string{"regular", "medium", "bold"} {
			f := newRiFonts(s).face(weight, 32).(*riFallbackFace)
			for _, r := range s {
				if g, err := f.sources[f.index(r)]().GlyphIndex(nil, r); err != nil || g == 0 {
					t.Errorf("%s: no font has %q", weight, r)
				}
			}
		}
	}
}

func TestFallbackFontOrder(t *testing.T) {
	tests := []struct {
		name  string
		r     rune
		texts []string
		want  *sfnt.Font
	}{
		{"latin keeps the Go font", 'ä', []string{"ä 不妙"}, riFontReg()},
		{"chinese", '直', []string{"直"}, riFontSC()},
		{"japanese, kana in another title", '直', []string{"直", "カタカナ"}, riFontJP()},
		{"korean", '봄', []string{"봄날"}, riFontKR()},
		{"unknown character falls back to the Go font", '\U0010FFFD', nil, riFontReg()},
	}
	for _, tt := range tests {
		if got := fontFor(tt.r, tt.texts...); got != tt.want {
			t.Errorf("%s: wrong font for %q", tt.name, tt.r)
		}
	}
}

// Run with -race: images are rendered in parallel requests.
func TestRenderResultImageParallel(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			renderResultImage("不妙 Album", "ヨルシカ", []resultItem{{Rank: 1, Name: "봄날"}, {Rank: 2, Name: "You!"}}, nil, "")
		}()
	}
	wg.Wait()
}
