package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func search(query string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	searchHandler(rec, httptest.NewRequest(http.MethodGet, "/api/search?"+query, nil))
	return rec
}

func TestSearchIsCachedPerQueryAndPage(t *testing.T) {
	calls := 0
	stubSpotify(t, func(*http.Request) (int, string) { calls++; return 200, fmt.Sprintf(`{"n":%d}`, calls) })

	for _, step := range []struct {
		query string
		body  string
	}{
		{"album=red&limit=10", `{"n":1}`},
		{"album=red&limit=10", `{"n":1}`},
		{"album=RED&limit=10", `{"n":1}`},
		{"album=red&limit=10&offset=10", `{"n":2}`},
		{"album=red&limit=5", `{"n":3}`},
		{"album=blue&limit=10", `{"n":4}`},
	} {
		rec := search(step.query)
		if rec.Code != http.StatusOK || rec.Body.String() != step.body {
			t.Errorf("%s: got %d %s, want %s", step.query, rec.Code, rec.Body, step.body)
		}
	}
}

func TestFailedSearchIsNotCached(t *testing.T) {
	status := http.StatusBadGateway
	stubSpotify(t, func(*http.Request) (int, string) { return status, `{}` })

	if rec := search("album=red"); rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
	status = http.StatusOK
	if rec := search("album=red"); rec.Code != http.StatusOK {
		t.Errorf("status after recovery = %d, want 200", rec.Code)
	}
}

func TestResponseCacheExpiresAndStaysBounded(t *testing.T) {
	c := responseCache{ttl: time.Hour, max: 3}
	c.put("old", []byte("x"))
	c.entries["old"] = cachedResponse{body: []byte("x"), expires: time.Now().Add(-time.Second)}
	if _, ok := c.get("old"); ok {
		t.Error("expired entry was served")
	}
	c.put("fresh", nil)
	c.sweep(time.Now())
	if _, ok := c.entries["old"]; ok || len(c.entries) != 1 {
		t.Errorf("after sweep: %d entries, want only the fresh one", len(c.entries))
	}
	for i := range 10 {
		c.put(fmt.Sprint(i), nil)
		if len(c.entries) > c.max {
			t.Fatalf("cache grew to %d entries", len(c.entries))
		}
	}
	if _, ok := c.get("9"); !ok {
		t.Error("newest entry was dropped")
	}
}

func TestSweepDropsExpiredSpotifyData(t *testing.T) {
	stubSpotify(t, func(r *http.Request) (int, string) { return 200, albumPage(r, 12) })
	search("album=red")
	if _, err := loadRankingSource("abc"); err != nil {
		t.Fatal(err)
	}
	sweepSpotifyCaches(time.Now())
	if len(albumSearchCache.entries) != 1 || len(albumCache.entries) != 1 || len(sourceCache) != 1 {
		t.Error("fresh entries were dropped")
	}
	sweepSpotifyCaches(time.Now().Add(albumCacheTTL + time.Minute))
	if len(albumSearchCache.entries)+len(albumCache.entries)+len(sourceCache) != 0 {
		t.Error("expired entries were kept")
	}
}
