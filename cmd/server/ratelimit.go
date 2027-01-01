package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"math"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"
)

// Limits per visitor for the endpoints that cost Spotify requests, computing
// time or disk space. A visitor can use up burst requests at once and gets one
// back every interval. The limits follow what normal use of the site sends, with
// some room for people behind the same router, who share an address.
var (
	// The live search sends one request per pause in typing. For slow typists
	// that is every letter, about 3 a second.
	searchLimit = rateLimiter{burst: 40, interval: time.Second}
	// Opening an album takes one request, a shared album link two.
	albumLimit = rateLimiter{burst: 20, interval: 10 * time.Second}
	// One per finished battle
	imageLimit = rateLimiter{burst: 5, interval: time.Minute}
	// Opening a ranking link takes one request, its images one each. Cloudflare
	// answers repeated image requests itself.
	linkLimit = rateLimiter{burst: 30, interval: 2 * time.Second}
	// One per visit of the page
	imprintLimit = rateLimiter{burst: 5, interval: time.Minute}

	rateLimiters = []*rateLimiter{&searchLimit, &albumLimit, &imageLimit, &linkLimit, &imprintLimit}
)

const (
	rateLimitSweepInterval = time.Minute
	// Bounds the memory if requests come from very many addresses
	rateLimitMaxVisitors = 20000
	// The frontend tells our own limit from Spotify's by this value
	rateLimitError = "too many requests"
)

// rateLimiter allows every visitor a number of requests. Visitors are only kept
// in memory, by visitorKey, and only until they have all requests back.
type rateLimiter struct {
	burst    int
	interval time.Duration

	mu sync.Mutex
	// fullAt is when a visitor has all requests back. Every request moves it
	// back by one interval, which is all there is to count.
	fullAt map[visitorHash]time.Time
}

// visitorHash stands for a visitor's address, so that the address itself is not
// stored.
type visitorHash [sha256.Size]byte

// visitorHashKey is new on every start and never leaves the memory. Without a
// secret key, hashing would hide nothing: all IPv4 addresses can be tried out.
var visitorHashKey = func() []byte {
	key := make([]byte, 32)
	rand.Read(key) // never fails, see its documentation
	return key
}()

// visitorKey is what a limit applies to. An IPv6 connection usually gets a
// whole /64 network, so single addresses would be no limit at all.
func visitorKey(addr netip.Addr) visitorHash {
	bits := 32
	if addr.Is6() {
		bits = 64
	}
	prefix, _ := addr.Prefix(bits)
	mac := hmac.New(sha256.New, visitorHashKey)
	mac.Write([]byte(prefix.String()))
	return visitorHash(mac.Sum(nil))
}

// allow counts a request. If it is over the limit, wait is the time until the
// next one is allowed.
func (l *rateLimiter) allow(key visitorHash, now time.Time) (wait time.Duration, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	fullAt, known := l.fullAt[key]
	if fullAt.Before(now) {
		fullAt = now
	}
	fullAt = fullAt.Add(l.interval)
	if wait := fullAt.Sub(now) - time.Duration(l.burst)*l.interval; wait > 0 {
		return wait, false
	}
	if l.fullAt == nil {
		l.fullAt = make(map[visitorHash]time.Time)
	}
	if !known && len(l.fullAt) >= rateLimitMaxVisitors {
		for k := range l.fullAt { // any one: map order is random
			delete(l.fullAt, k)
			break
		}
	}
	l.fullAt[key] = fullAt
	return 0, true
}

// sweep forgets visitors who have all their requests back.
func (l *rateLimiter) sweep(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, fullAt := range l.fullAt {
		if !fullAt.After(now) {
			delete(l.fullAt, k)
		}
	}
}

// limit answers requests over the limit with 429 instead of calling h.
// Requests whose visitor is unknown pass: they would all share one limit, and a
// few visitors could lock out everyone else.
func (l *rateLimiter) limit(proxies *trustedProxies, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		now := time.Now()
		if addr, ok := proxies.visitorIP(r, now); ok {
			if wait, ok := l.allow(visitorKey(addr), now); !ok {
				w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
				w.Header().Set("Cache-Control", "no-store")
				writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": rateLimitError})
				return
			}
		}
		h(w, r)
	}
}

func startRateLimitSweeper() {
	go func() {
		for now := range time.Tick(rateLimitSweepInterval) {
			for _, l := range rateLimiters {
				l.sweep(now)
			}
		}
	}()
}
