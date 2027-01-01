package main

import (
	"strings"
	"sync"
	"testing"
	"unicode"
)

// riSamples has text in every script the ranking image supports.
var riSamples = []struct{ name, text string }{
	{"German", "Größe ẞ „Ärger“ – süß…"},
	{"Vietnamese", "Muộn rồi mà sao còn Nơi này có anh"},
	{"Azerbaijani", "Əzizim sevgilim"},
	{"Yoruba", "Ẹ̀kọ́ Ṣé Ọlọ́run"},
	{"Hausa", "Ƙauna ɗaya ɓoye ƴanci"},
	{"Ewe", "Ɛyɛ ɔdɔ ŋutɔ"},
	{"Sanskrit in Latin letters", "Kṛṣṇa Rāmāyaṇa Śrī ṭḍṅ"},
	{"combining accent", "Beyonce\u0301"},
	{"Kazakh", "Қазақстан әнұраны Өмір Һ"},
	{"Mongolian in Cyrillic", "Үүлэн бор"},
	{"Ukrainian", "Їжак Ґанок Є"},
	{"Greek", "Ἀθῆναι ᾳ Καλημέρα"},
	{"Georgian", "საქართველო ᲡᲐᲥ"},
	{"Armenian", "Հայաստան և"},
	{"Arabic", "حبيبي، أنت؟ ١٢٣"},
	{"Persian", "می‌خواهم پچژگ"},
	{"Urdu", "ٹوٹے دل کی کہانی ڈھول"},
	{"Hebrew", "שָׁלוֹם עולם"},
	{"Syriac", "ܫܠܡܐ"},
	{"Dhivehi", "ދިވެހި"},
	{"Thai", "น้ำตา ที่รัก"},
	{"Lao", "ຮັກເຈົ້າ"},
	{"Khmer", "ស្រលាញ់អូន"},
	{"Burmese", "ချစ်သူ မြန်မာ"},
	{"Tibetan", "བོད་སྐད་"},
	{"Amharic", "ሰላም ፍቅር"},
	{"Hindi", "तुम ही हो। क्षत्रिय"},
	{"Bengali", "আমার সোনার বাংলা"},
	{"Punjabi", "ਪੰਜਾਬੀ ਗੀਤ"},
	{"Gujarati", "ગુજરાતી"},
	{"Odia", "ଓଡ଼ିଆ"},
	{"Tamil", "தமிழ் காதல்"},
	{"Telugu", "తెలుగు ప్రేమ"},
	{"Kannada", "ಕನ್ನಡ ಪ್ರೀತಿ"},
	{"Malayalam", "മലയാളം പ്രണയം"},
	{"Sinhala", "ශ්‍රී ලංකා ආදරය"},
	{"Cherokee", "ᏣᎳᎩ"},
	{"Inuktitut", "ᐃᓄᒃᑎᑐᑦ"},
	{"Tifinagh", "ⵜⴰⵎⴰⵣⵉⵖⵜ"},
	{"N'Ko", "ߒߞߏ"},
	{"Adlam", "𞤆𞤵𞤤𞤢𞤪"},
	{"Mongolian script", "ᠮᠣᠩᠭᠣᠯ"},
	{"Javanese", "ꦗꦮ"},
	{"Meitei", "ꯃꯩꯇꯩ"},
	{"Santali", "ᱥᱟᱱᱛᱟᱲᱤ"},
	{"Yi", "ꆈꌠꉙ"},
	// 不妙 is the track that was drawn as two empty boxes.
	{"Chinese", "不妙 爱你"},
	{"traditional Chinese", "愛與夢 聽說 嘅咗"},
	{"Japanese", "夜に駆ける カタカナ 「！」"},
	{"Korean", "봄날 사랑"},
	{"emoji", "Love 🔥 ❤️ 💔 👩‍❤️‍👨 👍🏽 🇩🇪 1️⃣"},
	{"symbols", "♪ ♥ ❤ ★ ✝ ✨ ☾ ∞ → 𝓛𝓸𝓿𝓮"},
	{"invisible characters", "a\u200bb\u200ec\ufeff"},
}

// riHasBox reports whether any glyph of s is drawn as an empty box.
func riHasBox(f *riFace, s string) bool {
	for _, run := range f.layout(s) {
		for _, g := range run.Glyphs {
			if g.GlyphID == 0 {
				return true
			}
		}
	}
	return false
}

func TestNoEmptyBoxes(t *testing.T) {
	for _, tt := range riSamples {
		for _, weight := range []string{"regular", "medium", "bold"} {
			if riHasBox(newRiFonts(tt.text).face(weight, 32), tt.text) {
				t.Errorf("%s (%s): %q has empty boxes", tt.name, weight, tt.text)
			}
		}
	}
	if !riHasBox(newRiFonts().face("regular", 32), "\U0010FFFD") {
		t.Error("a character without a font should be a box, or this test can't find any")
	}
}

func TestFontChoice(t *testing.T) {
	tests := []struct {
		name, text string
		other      string // another text on the same image
		want       []riFont
	}{
		{"common letters keep the Go font", "Größe é", "", []riFont{riFontReg}},
		{"no mix of fonts within Latin text", "Muộn rồi", "", []riFont{riNotoReg}},
		{"chinese", "直", "", []riFont{riFontSC}},
		{"japanese, kana in another title", "直", "カタカナ", []riFont{riFontJP}},
		{"korean", "봄", "", []riFont{riFontKR}},
		{"emoji stay out of the text font", "Love 🔥", "", []riFont{riFontReg, riFontEmoji}},
		{"heart as emoji", "♥\ufe0f", "", []riFont{riFontEmoji}},
		{"heart as text", "♥", "", []riFont{riFontReg}},
	}
	for _, tt := range tests {
		f := newRiFonts(tt.text, tt.other).face("regular", 32)
		runs := f.runs([]rune(tt.text))
		if len(runs) != len(tt.want) {
			t.Errorf("%s: got %d runs, want %d", tt.name, len(runs), len(tt.want))
			continue
		}
		for i, r := range runs {
			if r.face.Font != tt.want[i]() {
				t.Errorf("%s: wrong font for run %d", tt.name, i)
			}
		}
	}
}

// The texts are in reading order. want has the visual order from left to right,
// with right-to-left words still spelled in reading order.
func TestVisualOrder(t *testing.T) {
	tests := []struct{ text, want string }{
		{"Abc 2024", "Abc 2024"},
		{"אב Album 2024", "Album 2024| |אב"},
		{"The אב 2024 remix", "The |2024| |אב| remix"},
		{"The אב remix 2024", "The |אב| remix 2024"},
		{"אב (Live 2024)", ")|Live 2024| (|אב"},
		{"The حب 1,5% mix", "The |1,5%| |حب| mix"},
		{"Top ١٢ حب", "Top | حب|١٢"},
	}
	for _, tt := range tests {
		text := []rune(tt.text)
		// One run per level, whatever the fonts are.
		var runs []riRun
		for i, l := range riLevels(text) {
			space := l == 1 && !unicode.IsLetter(text[i])
			if n := len(runs); n > 0 && runs[n-1].level == l && !(space && unicode.IsLetter(text[i-1])) {
				runs[n-1].end = i + 1
				continue
			}
			runs = append(runs, riRun{start: i, end: i + 1, level: l})
		}
		riVisualOrder(runs)
		var got []string
		for _, r := range runs {
			got = append(got, string(text[r.start:r.end]))
		}
		if s := strings.Join(got, "|"); s != tt.want {
			t.Errorf("%q: got %q, want %q", tt.text, s, tt.want)
		}
	}
}

func TestShaping(t *testing.T) {
	f := newRiFonts().face("regular", 32)
	glyphs := func(s string) int {
		n := 0
		for _, run := range f.layout(s) {
			n += len(run.Glyphs)
		}
		return n
	}
	// Joined Arabic letters are narrower than the same letters on their own.
	if joined, single := f.measure("ببب"), 3*f.measure("ب"); joined >= single {
		t.Errorf("Arabic letters are not joined: %d >= %d", joined, single)
	}
	// The middle letters of حبيبي take their joined shape. typesetting v0.3.5 drew
	// them as if they stood at the end of a word.
	if middle, single := f.measure("ييي")-f.measure("يي"), f.measure("ي"); middle*2 > single {
		t.Errorf("middle yeh is %d pixels wide, single one %d", middle, single)
	}
	if n := glyphs("क्ष"); n != 1 {
		t.Errorf("Hindi conjunct has %d glyphs, want 1", n)
	}
	if n := glyphs("👩‍❤️‍👨"); n != 1 {
		t.Errorf("couple emoji has %d glyphs, want 1", n)
	}
}

func TestEllipsizeKeepsClusters(t *testing.T) {
	f := newRiFonts().face("regular", 32)
	for _, s := range []string{strings.Repeat("👩‍❤️‍👨", 30), strings.Repeat("น้ำ", 60), strings.Repeat("حبيبي ", 30)} {
		got := riEllipsize(f, s, 400)
		if w := f.measure(got); w > 400 || w < 300 {
			t.Errorf("%q is %d pixels wide", got, w)
		}
		// The cut must be where a character of the full text starts.
		end, ok := len([]rune(strings.TrimSuffix(got, "…"))), false
		for _, c := range riClusters([]rune(s)) {
			ok = ok || c.Offset == end
		}
		if !ok {
			t.Errorf("%q ends within a character", got)
		}
	}
}

// Run with -race: images are rendered in parallel requests.
func TestRenderResultImageParallel(t *testing.T) {
	var items []resultItem
	for i, s := range riSamples {
		items = append(items, resultItem{Rank: i + 1, Name: s.text})
	}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			renderResultImage("不妙 Album", "ヨルシカ", items, nil, "")
		}()
	}
	wg.Wait()
}
