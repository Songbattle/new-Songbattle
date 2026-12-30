package main

import (
	"sync"
	"time"
)

// Spotify's Developer Terms (IV.3) only allow temporary copies of metadata, as
// far as the app needs them to work well. So these caches live in memory, are
// small, and sweepSpotifyCaches drops what has expired. They hold catalog data
// only, nothing about who asked for it.
const (
	albumCacheTTL  = 6 * time.Hour
	albumCacheMax  = 300
	searchCacheTTL = time.Hour
	searchCacheMax = 500

	cacheSweepInterval = 5 * time.Minute
)

type cachedResponse struct {
	body    []byte
	expires time.Time
}

// responseCache keeps recent Spotify responses in memory for ttl, at most max.
type responseCache struct {
	ttl time.Duration
	max int

	mu      sync.Mutex
	entries map[string]cachedResponse

	// Counted since the server started, for the admin page
	hits     int // answered from memory
	requests int // sent to Spotify because nothing fresh was stored
}

var (
	// albumSearchCache: live search repeats common queries.
	albumSearchCache = responseCache{ttl: searchCacheTTL, max: searchCacheMax}
	// albumCache holds albums and further pages of their tracks by API URL.
	albumCache = responseCache{ttl: albumCacheTTL, max: albumCacheMax}
)

func (c *responseCache) get(key string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok || time.Now().After(e.expires) {
		return nil, false
	}
	c.hits++
	return e.body, true
}

// has reports whether key is fresh, without counting it as an answer.
func (c *responseCache) has(key string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	return ok && !now.After(e.expires)
}

// countHit counts an answer that was built from data of this cache.
func (c *responseCache) countHit() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.hits++
}

// countRequest counts a request to Spotify, whether or not it succeeds.
func (c *responseCache) countRequest() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.requests++
}

func (c *responseCache) put(key string, body []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]cachedResponse)
	}
	if _, ok := c.entries[key]; !ok && len(c.entries) >= c.max {
		// Full: make room by dropping the oldest entry
		oldest := ""
		for k, e := range c.entries {
			if oldest == "" || e.expires.Before(c.entries[oldest].expires) {
				oldest = k
			}
		}
		delete(c.entries, oldest)
	}
	c.entries[key] = cachedResponse{body: body, expires: time.Now().Add(c.ttl)}
}

// sweep deletes expired entries.
func (c *responseCache) sweep(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, e := range c.entries {
		if now.After(e.expires) {
			delete(c.entries, k)
		}
	}
}

func (c *responseCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = nil
	c.hits, c.requests = 0, 0
}

// sweepSpotifyCaches deletes expired Spotify data, which would otherwise stay
// in memory until the same album or search is requested again.
func sweepSpotifyCaches(now time.Time) {
	albumSearchCache.sweep(now)
	albumCache.sweep(now)

	sourceCacheMu.Lock()
	defer sourceCacheMu.Unlock()
	for k, e := range sourceCache {
		if now.After(e.expires) {
			delete(sourceCache, k)
		}
	}
}

func startSpotifyCacheSweeper() {
	go func() {
		for now := range time.Tick(cacheSweepInterval) {
			sweepSpotifyCaches(now)
		}
	}()
}
