package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAdminCacheStats(t *testing.T) {
	setupAdminTest(t)
	status := http.StatusOK
	stubSpotify(t, func(r *http.Request) (int, string) { return status, albumPage(r, 60) })
	mux := http.NewServeMux()
	registerAdminRoutes(mux)
	get := func(admin bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/admin/cache", nil)
		if admin {
			r.AddCookie(sessionCookie(t, "111", time.Now().Add(time.Hour)))
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, r)
		return rec
	}
	if rec := get(false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("without login: %d", rec.Code)
	}

	getAlbum("abc") // Spotify
	getAlbum("abc") // memory
	if got := albumCache.stats(time.Now(), func(string) bool { return true }); got.Hits != 1 || got.Requests != 1 {
		t.Errorf("one album opened twice: %+v", got)
	}
	getAlbum("abc/tracks") // loads the further track pages
	for range 2 {          // the second one is served from sourceCache
		if _, err := loadRankingSource("abc"); err != nil {
			t.Fatal(err)
		}
	}
	search("album=red")
	search("album=red")
	status = http.StatusBadGateway
	search("album=blue") // failed requests count, but nothing is stored
	otherBefore := otherSpotifyRequests.Load()
	search("next=https%3A%2F%2Fapi.spotify.com%2Fv1%2Fsearch%3Fq%3Dred%26offset%3D10")

	var body struct {
		Albums, Searches cacheStats
		OtherRequests    int64
		Since            time.Time
	}
	rec := get(true)
	if err := json.Unmarshal(rec.Body.Bytes(), &body); rec.Code != http.StatusOK || err != nil {
		t.Fatalf("%d %s: %v", rec.Code, rec.Body, err)
	}
	pages := len(albumCache.entries) - 1
	if pages < 1 {
		t.Fatal("the test album should have further track pages")
	}
	// Hits: album reopened, then its first page for the tracks, then the album
	// and all pages for the first ranking source, and the second source as one.
	if want := (cacheStats{Hits: 4 + pages, Requests: 1 + pages, Stored: 1, Hours: 6}); body.Albums != want {
		t.Errorf("albums = %+v, want %+v", body.Albums, want)
	}
	if want := (cacheStats{Hits: 1, Requests: 2, Stored: 1, Hours: 1}); body.Searches != want {
		t.Errorf("searches = %+v, want %+v", body.Searches, want)
	}
	if body.OtherRequests != otherBefore+1 {
		t.Errorf("other requests = %d, want %d", body.OtherRequests, otherBefore+1)
	}
	if body.Since.IsZero() {
		t.Error("since is missing")
	}
}
