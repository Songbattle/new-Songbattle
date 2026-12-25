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
	albumSearchCache.clear()
	t.Cleanup(albumSearchCache.clear)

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
	albumSearchCache.clear()
	t.Cleanup(albumSearchCache.clear)

	if rec := search("album=red"); rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
	status = http.StatusOK
	if rec := search("album=red"); rec.Code != http.StatusOK {
		t.Errorf("status after recovery = %d, want 200", rec.Code)
	}
}

func TestSearchCacheExpiresAndStaysBounded(t *testing.T) {
	var c searchCache
	c.put("old", []byte("x"))
	c.entries["old"] = cachedSearch{body: []byte("x"), expires: time.Now().Add(-time.Second)}
	if _, ok := c.get("old"); ok {
		t.Error("expired entry was served")
	}
	for i := 0; i < searchCacheMax*2+10; i++ {
		c.put(fmt.Sprint(i), nil)
		if len(c.entries) > searchCacheMax {
			t.Fatalf("cache grew to %d entries", len(c.entries))
		}
	}
}
