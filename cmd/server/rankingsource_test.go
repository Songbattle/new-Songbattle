package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBuildRankingItems(t *testing.T) {
	src := &rankingSource{Tracks: map[string]string{"a": "Song A", "b": "Song B", "c": "Song C"}}

	items, err := buildRankingItems(src, []string{"c", "a", "b"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 || items[0].Name != "Song C" || items[0].Rank != 1 || items[2].Name != "Song B" || items[2].Rank != 3 {
		t.Fatalf("unexpected items: %+v", items)
	}

	for name, ids := range map[string][]string{
		"empty":     {},
		"unknown":   {"a", "x"},
		"duplicate": {"a", "a"},
	} {
		if _, err := buildRankingItems(src, ids); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestIsSpotifyImageURL(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://i.scdn.co/image/ab67616d0000b273":      true,
		"https://mosaic.scdn.co/640/abc":                true,
		"https://image-cdn-ak.spotifycdn.com/image/abc": true,
		"http://i.scdn.co/image/abc":                    false,
		"https://evil.example.com/i.scdn.co.png":        false,
		"https://i.scdn.co.evil.com/x":                  false,
		"https://user@i.scdn.co/x":                      false,
		"http://127.0.0.1:8080/admin":                   false,
		"https://scdn.co.attacker.net/":                 false,
	} {
		if got := isSpotifyImageURL(raw); got != want {
			t.Errorf("isSpotifyImageURL(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestGenerateImageHandlerRejectsMadeUpContent(t *testing.T) {
	t.Chdir(t.TempDir())
	post := func(body interface{}) *httptest.ResponseRecorder {
		b, _ := json.Marshal(body)
		rec := httptest.NewRecorder()
		generateImageHandler(rec, httptest.NewRequest(http.MethodPost, "/api/generate-image", bytes.NewReader(b)))
		return rec
	}

	// Mock mode: album "alb1" has tracks alb1-tr1 .. alb1-tr6.
	if rec := post(map[string]interface{}{"type": "album", "id": "alb1", "trackIds": []string{"alb1-tr3", "alb1-tr1", "alb1-tr2", "alb1-tr6", "alb1-tr5", "alb1-tr4"}}); rec.Code != http.StatusOK {
		t.Fatalf("valid ranking: got %d %s", rec.Code, rec.Body)
	}

	bad := map[string]map[string]interface{}{
		"made-up track":   {"type": "album", "id": "alb1", "trackIds": []string{"alb1-tr1", "Never Gonna Give You Up"}},
		"missing tracks":  {"type": "album", "id": "alb1", "trackIds": []string{"alb1-tr3", "alb1-tr1"}},
		"duplicate track": {"type": "album", "id": "alb1", "trackIds": []string{"alb1-tr1", "alb1-tr1"}},
		"invalid id":      {"type": "album", "id": "../etc", "trackIds": []string{"x"}},
		"invalid type":    {"type": "artist", "id": "abc", "trackIds": []string{"x"}},
		"no tracks":       {"type": "album", "id": "alb1", "trackIds": []string{}},
	}
	for name, body := range bad {
		if rec := post(body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: got %d, want 400", name, rec.Code)
		}
	}
}
