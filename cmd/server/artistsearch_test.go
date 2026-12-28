package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAdminArtistSearch(t *testing.T) {
	setupAdminTest(t)
	status := 200
	stubSpotify(t, func(r *http.Request) (int, string) {
		if q := r.URL.Query(); q.Get("type") != "artist" || q.Get("q") != "beyonce & co" {
			t.Errorf("unexpected request %s", r.URL)
		}
		return status, `{"artists":{"items":[null,
			{"name":"Beyoncé","images":[{"url":"https://i.scdn.co/640","width":640},{"url":"https://i.scdn.co/160","width":160},{"url":"https://i.scdn.co/64","width":64}]},
			{"name":"BEYONCÉ","images":[]},
			{"name":"Tribute","images":[{"url":"https://example.com/x","width":160}]}]}}`
	})
	mux := http.NewServeMux()
	registerAdminRoutes(mux)
	get := func(query string, admin bool) (int, string) {
		r := httptest.NewRequest(http.MethodGet, "/api/admin/artists?q="+query, nil)
		if admin {
			r.AddCookie(sessionCookie(t, "111", time.Now().Add(time.Hour)))
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, r)
		return rec.Code, strings.TrimSpace(rec.Body.String())
	}

	if code, _ := get("beyonce", false); code != http.StatusUnauthorized {
		t.Errorf("without login: %d", code)
	}
	for _, q := range []string{"", "+", strings.Repeat("x", 101)} {
		if code, _ := get(q, true); code != http.StatusBadRequest {
			t.Errorf("%q: %d", q, code)
		}
	}
	want := `{"artists":[{"name":"Beyoncé","image":"https://i.scdn.co/160"},{"name":"Tribute","image":""}]}`
	if code, body := get("+beyonce+%26+co", true); code != http.StatusOK || body != want {
		t.Errorf("got %d %s, want %s", code, body, want)
	}
	status = 500
	if code, _ := get("beyonce+%26+co", true); code != http.StatusBadGateway {
		t.Errorf("Spotify error: %d", code)
	}
}
