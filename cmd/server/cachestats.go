package main

import (
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

var (
	// The counts live in memory like the caches themselves, so both start
	// empty with the server.
	cacheStatsSince = time.Now()

	// otherSpotifyRequests counts API requests that these caches don't cover,
	// such as start page suggestions and further search pages.
	otherSpotifyRequests atomic.Int64
)

type cacheStats struct {
	Hits     int `json:"hits"`
	Requests int `json:"requests"`
	Stored   int `json:"stored"`
	Hours    int `json:"hours"` // how long an entry is kept
}

// stats returns the counts and how many fresh entries match keep.
func (c *responseCache) stats(now time.Time, keep func(key string) bool) cacheStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := cacheStats{Hits: c.hits, Requests: c.requests, Hours: int(c.ttl.Hours())}
	for k, e := range c.entries {
		if !now.After(e.expires) && keep(k) {
			s.Stored++
		}
	}
	return s
}

// adminCacheHandler returns how well the Spotify caches work. These are only
// counts: nothing about visitors or what they looked for.
func adminCacheHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	now := time.Now()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"since": cacheStatsSince.UTC().Format(time.RFC3339),
		// Long albums have extra entries for further track pages: count albums only
		"albums":   albumCache.stats(now, func(key string) bool { return !strings.Contains(key, "/tracks") }),
		"searches": albumSearchCache.stats(now, func(string) bool { return true }),
		// Albums loaded before anyone opened them; their requests are in "albums"
		"preloaded":     startPagePreloader.loaded.Load(),
		"otherRequests": otherSpotifyRequests.Load(),
	})
}
