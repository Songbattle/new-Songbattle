package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestSearchPagingOnlyReachesSpotifySearch(t *testing.T) {
	calls := 0
	stubSpotify(t, func(*http.Request) (int, string) { calls++; return 200, `{}` })

	blocked := []string{
		"https://api.spotify.com/v1/me",
		"https://api.spotify.com/v1/me/tracks",
		"https://api.spotify.com/v1/search/../me",
		"https://api.spotify.com/v1/search%2f..%2fme",
		"https://api.spotify.com/v1/search/",
		"http://api.spotify.com/v1/search?q=a",
		"https://evil.example/v1/search?q=a",
		"https://api.spotify.com@evil.example/v1/search",
	}
	allowed := "https://api.spotify.com/v1/search?offset=10&limit=10&query=red&type=album"
	for _, param := range []string{"next", "previous"} {
		for _, target := range blocked {
			rec := httptest.NewRecorder()
			searchHandler(rec, httptest.NewRequest(http.MethodGet, "/api/search?"+param+"="+url.QueryEscape(target), nil))
			if rec.Code != http.StatusBadRequest || calls != 0 {
				t.Errorf("%s=%s: status = %d, upstream calls = %d", param, target, rec.Code, calls)
			}
			calls = 0
		}
		rec := httptest.NewRecorder()
		searchHandler(rec, httptest.NewRequest(http.MethodGet, "/api/search?"+param+"="+url.QueryEscape(allowed), nil))
		if rec.Code != http.StatusOK || calls != 1 {
			t.Errorf("%s paging: status = %d, upstream calls = %d", param, rec.Code, calls)
		}
		calls = 0
	}
}

func TestAlbumIDCannotReachOtherEndpoints(t *testing.T) {
	calls := 0
	stubSpotify(t, func(*http.Request) (int, string) { calls++; return 200, `{}` })
	mux := http.NewServeMux()
	mux.HandleFunc("/api/albums/", albumTracksHandler)
	for _, path := range []string{
		"/api/albums/%252e%252e%252fme",
		"/api/albums/%252e%252e%252fme/tracks",
		"/api/albums/abc%3Fmarket=US",
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusBadRequest || calls != 0 {
			t.Errorf("%s: status = %d, upstream calls = %d", path, rec.Code, calls)
		}
		calls = 0
	}
}
