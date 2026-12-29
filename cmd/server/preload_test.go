package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPreloadedAlbumOpensWithoutSpotify(t *testing.T) {
	var calls atomic.Int64
	stubSpotify(t, func(r *http.Request) (int, string) { calls.Add(1); return 200, albumPage(r, 60) })
	var p albumPreloader
	now := time.Now()
	for range 3 { // simultaneous visitors
		p.preload(now, "abc")
	}
	p.running.Wait()
	loaded := calls.Load()
	if loaded != 3 { // the album and two further pages of tracks
		t.Fatalf("%d requests for the preload, want 3", loaded)
	}
	if rec := getAlbum("abc/tracks"); rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	hits := albumCache.stats(now, func(string) bool { return true }).Hits
	p.preload(now.Add(time.Hour), "abc") // still cached
	p.running.Wait()
	if calls.Load() != loaded {
		t.Errorf("%d more requests after the preload", calls.Load()-loaded)
	}
	if got := albumCache.stats(now, func(string) bool { return true }).Hits; got != hits {
		t.Error("checking the cache must not count as a hit")
	}
	if p.loaded.Load() != 1 {
		t.Errorf("loaded = %d, want 1", p.loaded.Load())
	}
}

func TestPreloadStopsWhenSpotifyFails(t *testing.T) {
	var calls atomic.Int64
	stubSpotify(t, func(*http.Request) (int, string) { calls.Add(1); return http.StatusTooManyRequests, `{}` })
	var p albumPreloader
	now := time.Now()
	for _, step := range []struct {
		after time.Duration
		calls int64
	}{{0, 1}, {time.Minute, 1}, {preloadRetryDelay, 2}} {
		p.preload(now.Add(step.after), "a", "b", "c")
		p.running.Wait()
		if calls.Load() != step.calls {
			t.Errorf("after %v: %d requests, want %d", step.after, calls.Load(), step.calls)
		}
	}
}

func TestStartPagePreloadsItsAlbums(t *testing.T) {
	stubSpotify(t, func(r *http.Request) (int, string) {
		if r.URL.Path == "/v1/search" {
			return 200, `{"albums":{"items":[{"id":"feat1","name":"One","album_type":"album","total_tracks":12,"artists":[{"name":"Someone"}]}]}}`
		}
		return 200, albumPage(r, 12)
	})
	oldFeatured, oldBanner, oldDaily := featured, banner, dailySetting
	t.Cleanup(func() {
		featured, banner, dailySetting = oldFeatured, oldBanner, oldDaily
		dailyBattle.clear()
	})
	now := time.Now()
	featured = &featuredList{artists: []featuredArtist{{Name: "Someone"}}}
	banner = &bannerStore{banners: []albumBanner{{ID: "bann1", Expires: now.Add(time.Hour)}}}
	dailySetting = &dailySwitch{}
	dailyBattle.clear()
	dailyBattle.day, dailyBattle.album = dailyNumber(now), &dailyAlbum{ID: "daily1"}

	for _, h := range []http.HandlerFunc{featuredHandler, bannerHandler, dailyHandler} {
		h(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	}
	startPagePreloader.running.Wait()
	for _, id := range []string{"feat1", "bann1", "daily1"} {
		if !albumCache.has(spotifyAlbumURL(id), now) {
			t.Errorf("album %s was not preloaded", id)
		}
	}
	for key := range albumCache.entries {
		if !strings.Contains(key, "/v1/albums/") {
			t.Errorf("unexpected entry %s", key)
		}
	}
}
