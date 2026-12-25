package main

import (
	"sync"
	"time"
)

const (
	searchCacheTTL = 10 * time.Minute
	searchCacheMax = 500
)

type cachedSearch struct {
	body    []byte
	expires time.Time
}

// searchCache keeps recent Spotify search responses in memory. The start page
// runs the same default search for every visitor, and live search repeats
// common queries, so this saves both waiting time and Spotify rate limit.
type searchCache struct {
	mu      sync.Mutex
	entries map[string]cachedSearch
}

var albumSearchCache searchCache

func (c *searchCache) get(key string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok || time.Now().After(e.expires) {
		return nil, false
	}
	return e.body, true
}

func (c *searchCache) put(key string, body []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if len(c.entries) >= searchCacheMax {
		for k, e := range c.entries {
			if now.After(e.expires) {
				delete(c.entries, k)
			}
		}
	}
	// Still full of fresh entries, or first use: start over
	if c.entries == nil || len(c.entries) >= searchCacheMax {
		c.entries = make(map[string]cachedSearch)
	}
	c.entries[key] = cachedSearch{body: body, expires: now.Add(searchCacheTTL)}
}

func (c *searchCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = nil
}
