package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func getAlbum(path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	albumTracksHandler(rec, httptest.NewRequest(http.MethodGet, "/api/albums/"+path, nil))
	return rec
}

func TestBattleNeedsOneAlbumRequest(t *testing.T) {
	calls := 0
	stubSpotify(t, func(r *http.Request) (int, string) { calls++; return 200, albumPage(r, 12) })
	for range 2 { // two visitors
		for _, path := range []string{"abc", "abc/tracks"} {
			if rec := getAlbum(path); rec.Code != http.StatusOK {
				t.Fatalf("%s: status %d", path, rec.Code)
			}
		}
		src, err := loadRankingSource("abc")
		if err != nil || src.Title != "Album" || len(src.Tracks) != 12 {
			t.Fatalf("ranking source = %+v, %v", src, err)
		}
	}
	if calls != 1 {
		t.Errorf("%d Spotify requests, want 1", calls)
	}
	getAlbum("ABC") // IDs are case-sensitive
	if calls != 2 {
		t.Errorf("%d Spotify requests after another album, want 2", calls)
	}
}

func TestFailedAlbumIsNotCached(t *testing.T) {
	status := http.StatusTooManyRequests
	stubSpotify(t, func(r *http.Request) (int, string) { return status, albumPage(r, 12) })
	if rec := getAlbum("abc/tracks"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", rec.Code)
	}
	status = http.StatusOK
	if rec := getAlbum("abc/tracks"); rec.Code != http.StatusOK {
		t.Errorf("status after recovery = %d, want 200", rec.Code)
	}
}

func TestOnlyAlbumsAreCached(t *testing.T) {
	calls := 0
	stubSpotify(t, func(*http.Request) (int, string) { calls++; return 200, `{}` })
	for range 2 {
		if _, _, err := spotifyGet(context.Background(), "https://api.spotify.com/v1/me"); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 2 || len(albumCache.entries) != 0 {
		t.Errorf("account data was cached: %d requests, %d entries", calls, len(albumCache.entries))
	}
}
