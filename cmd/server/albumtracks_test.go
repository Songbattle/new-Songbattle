package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// stubSpotify answers all outgoing requests with handler and sets a valid token.
func stubSpotify(t *testing.T, handler func(*http.Request) (int, string)) {
	t.Helper()
	oldTransport, oldID, oldSecret, oldHook := http.DefaultTransport, spotifyClientID, spotifyClientSecret, discordWebhookURL
	access, refresh, expiry := tokenSnapshot()
	clearCaches := func() {
		albumSearchCache.clear()
		albumCache.clear()
		sourceCacheMu.Lock()
		clear(sourceCache)
		sourceCacheMu.Unlock()
	}
	clearCaches()
	t.Cleanup(func() {
		startPagePreloader.running.Wait() // may still use the stub
		clearCaches()
		http.DefaultTransport = oldTransport
		spotifyClientID, spotifyClientSecret, discordWebhookURL = oldID, oldSecret, oldHook
		tokenMu.Lock()
		globalAccessToken, globalRefreshToken, globalTokenExpiry = access, refresh, expiry
		tokenMu.Unlock()
	})
	spotifyClientID, spotifyClientSecret, discordWebhookURL = "id", "secret", ""
	setToken("token", "refresh", time.Now().Add(time.Hour))
	http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		code, body := handler(r)
		return &http.Response{
			StatusCode: code,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       io.NopCloser(strings.NewReader(body)),
			Request:    r,
		}, nil
	})
}

// albumPage mimics Spotify: an album with its first tracks, or a page of the
// tracks alone. Pages have 20 tracks by default, 50 at most.
func albumPage(r *http.Request, total int) string {
	q := r.URL.Query()
	limit, offset := 20, 0
	if v, err := strconv.Atoi(q.Get("limit")); err == nil {
		limit = min(v, 50)
	}
	if v, err := strconv.Atoi(q.Get("offset")); err == nil {
		offset = v
	}
	items := []map[string]string{}
	for i := offset; i < min(offset+limit, total); i++ {
		items = append(items, map[string]string{"id": fmt.Sprintf("t%d", i), "name": fmt.Sprintf("Track %d", i)})
	}
	var next interface{}
	if offset+limit < total {
		next = fmt.Sprintf("https://api.spotify.com/v1/albums/abc/tracks?offset=%d&limit=%d", offset+limit, limit)
	}
	page := map[string]interface{}{"items": items, "next": next, "total": total}
	if !strings.HasSuffix(r.URL.Path, "/tracks") {
		page = map[string]interface{}{"id": "abc", "name": "Album", "tracks": page}
	}
	b, _ := json.Marshal(page)
	return string(b)
}

func TestAlbumTracksReturnsAllPages(t *testing.T) {
	for _, total := range []int{12, 30, 50, 120} {
		stubSpotify(t, func(r *http.Request) (int, string) { return 200, albumPage(r, total) })
		rec := httptest.NewRecorder()
		albumTracksHandler(rec, httptest.NewRequest(http.MethodGet, "/api/albums/abc/tracks", nil))
		var got struct {
			Items []struct{ ID string }
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if rec.Code != http.StatusOK || len(got.Items) != total {
			t.Fatalf("album with %d tracks: status %d, got %d tracks", total, rec.Code, len(got.Items))
		}
		for i, it := range got.Items {
			if it.ID != fmt.Sprintf("t%d", i) {
				t.Fatalf("album with %d tracks: item %d is %q", total, i, it.ID)
			}
		}
	}
}

func TestAlbumTracksFailsWhenLaterPageFails(t *testing.T) {
	stubSpotify(t, func(r *http.Request) (int, string) {
		if r.URL.Query().Get("offset") != "" {
			return http.StatusTooManyRequests, `{"error":"rate limit"}`
		}
		return 200, albumPage(r, 120)
	})
	rec := httptest.NewRecorder()
	albumTracksHandler(rec, httptest.NewRequest(http.MethodGet, "/api/albums/abc/tracks", nil))
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", rec.Code)
	}
}
