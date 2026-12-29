package main

import (
	"errors"
	"log"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// preloadRetryDelay is how long an album is left alone after an attempt to
// preload it, so that visitors don't repeat failing requests.
const preloadRetryDelay = 10 * time.Minute

// albumPreloader loads the albums shown on the start page into albumCache, so
// that their battles start without waiting for Spotify. It only runs when
// somebody opens the start page: without visitors there are no requests.
type albumPreloader struct {
	mu    sync.Mutex
	tried map[string]time.Time // album ID -> last attempt

	running sync.WaitGroup
	loaded  atomic.Int64 // albums since the server started, for the admin page
}

var startPagePreloader albumPreloader

// preload loads the albums that aren't cached in the background, one after another.
func (p *albumPreloader) preload(now time.Time, ids ...string) {
	if spotifyClientID == "" || spotifyClientSecret == "" {
		return
	}
	if ids = p.claim(now, ids); len(ids) == 0 {
		return
	}
	p.running.Go(func() {
		for _, id := range ids {
			_, err := fetchAlbumSource(id, "start page preload")
			if errors.Is(err, errSourceNotFound) {
				continue
			}
			if err != nil {
				// Spotify has a problem or limits us: don't bother it with the rest
				log.Printf("Failed to preload album %s: %v", id, err)
				return
			}
			p.loaded.Add(1)
		}
	})
}

// claim returns the albums that need loading and marks them as tried, so that
// simultaneous visitors don't load them twice.
func (p *albumPreloader) claim(now time.Time, ids []string) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, at := range p.tried {
		if now.Sub(at) >= preloadRetryDelay {
			delete(p.tried, id)
		}
	}
	return slices.DeleteFunc(slices.Clone(ids), func(id string) bool {
		if _, tried := p.tried[id]; tried || !spotifyIDPattern.MatchString(id) || albumCache.has(spotifyAlbumURL(id), now) {
			return true
		}
		if p.tried == nil {
			p.tried = map[string]time.Time{}
		}
		p.tried[id] = now
		return false
	})
}
