package main

import (
	"fmt"
	"image"
	"sync"
	"testing"
)

func TestRenderResultImage(t *testing.T) {
	cover := image.NewRGBA(image.Rect(0, 0, 64, 48))
	for i := range cover.Pix {
		cover.Pix[i] = 200
	}

	for _, n := range []int{0, 1, 10, 30} {
		items := make([]resultItem, n)
		for i := range items {
			items[i] = resultItem{Rank: i + 1, Name: fmt.Sprintf("Track %d with a rather long name that needs to be shortened somewhere", i+1)}
		}
		for _, c := range []image.Image{nil, cover} {
			for _, artist := range []string{"", "Some Artist, Another Artist feat. A Third One With A Long Name"} {
				img := renderResultImage("A very long album title (Deluxe Edition) that wraps over multiple lines for sure", artist, items, c, "https://example.com/")
				if img.Bounds().Dx() != riWidth || img.Bounds().Dy() < 400 {
					t.Fatalf("n=%d: unexpected size %v", n, img.Bounds())
				}
			}
		}
	}
}

func TestRiEllipsize(t *testing.T) {
	f := riFace("regular", 20)
	if got := riEllipsize(f, "short", 500); got != "short" {
		t.Fatalf("got %q", got)
	}
	got := riEllipsize(f, "a really long track name that will not fit", 120)
	if []rune(got)[len([]rune(got))-1] != '…' {
		t.Fatalf("expected ellipsis, got %q", got)
	}
}

// Drawing in parallel used to crash in the shared font faces.
func TestRenderResultImageParallel(t *testing.T) {
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			items := []resultItem{{Rank: 1, Name: fmt.Sprintf("Track %d äöü ABC xyz", i)}, {Rank: 2, Name: "Another one"}}
			renderResultImage(fmt.Sprintf("Album %d", i), "Artist", items, nil, "")
		})
	}
	wg.Wait()
}
