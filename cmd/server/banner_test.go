package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAlbumBanner(t *testing.T) {
	setupAdminTest(t)
	stubSpotify(t, func(r *http.Request) (int, string) {
		switch r.URL.Path {
		case "/v1/albums/bannerAlbum":
			return 200, `{"name":"Midnights","artists":[{"name":"Taylor Swift"}],"images":[{"url":"https://i.scdn.co/image/x"}],"tracks":{"items":[{"id":"1","name":"A"},{"id":"2","name":"B"}]}}`
		case "/v1/albums/bannerSingle":
			return 200, `{"name":"Single","tracks":{"items":[{"id":"1","name":"A"}]}}`
		}
		return 404, `{}`
	})
	old := banner
	t.Cleanup(func() { banner = old })
	path := filepath.Join(t.TempDir(), "data", "banner.json")
	var err error
	if banner, err = loadBannerStore(path); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerAdminRoutes(mux)
	send := func(method, body string, admin bool) int {
		r := httptest.NewRequest(method, "/api/admin/banner", strings.NewReader(body))
		if admin {
			r.AddCookie(sessionCookie(t, "111", time.Now().Add(time.Hour)))
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, r)
		return rec.Code
	}
	public := func() string {
		rec := httptest.NewRecorder()
		bannerHandler(rec, httptest.NewRequest(http.MethodGet, "/api/banner", nil))
		return strings.TrimSpace(rec.Body.String())
	}

	if code := send(http.MethodPost, `{"id":"bannerAlbum"}`, false); code != http.StatusUnauthorized {
		t.Errorf("without login: %d", code)
	}
	for _, body := range []string{
		`{"id":"bannerMissing"}`, `{"id":"../me"}`, `{"id":"bannerSingle"}`,
		`{"id":"bannerAlbum","label":"` + strings.Repeat("x", 61) + `"}`,
	} {
		if code := send(http.MethodPost, body, true); code != http.StatusBadRequest {
			t.Errorf("%s: %d", body, code)
		}
	}
	if got := public(); got != `{"banner":null}` {
		t.Errorf("banner without a choice: %s", got)
	}

	if code := send(http.MethodPost, `{"id":"bannerAlbum"}`, true); code != http.StatusOK {
		t.Fatalf("set: %d", code)
	}
	expires := banner.get(time.Now()).Expires
	if left := time.Until(expires); left < bannerLifetime-time.Minute || left > bannerLifetime {
		t.Errorf("banner expires in %v", left)
	}
	want := `{"banner":{"id":"bannerAlbum","label":"New album","name":"Midnights","artist":"Taylor Swift","cover":"https://i.scdn.co/image/x","expires":"` + expires.Format(time.RFC3339) + `"}}`
	if got := public(); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if banner, err = loadBannerStore(path); err != nil || public() != want {
		t.Errorf("after a restart: %s, %v", public(), err)
	}
	if banner.get(expires.Add(-time.Second)) == nil || banner.get(expires) != nil {
		t.Error("banner doesn't disappear at its expiry")
	}

	if code := send(http.MethodDelete, "", true); code != http.StatusOK || public() != `{"banner":null}` {
		t.Errorf("remove: %d, %s", code, public())
	}
	if banner, err = loadBannerStore(path); err != nil || banner.get(time.Now()) != nil {
		t.Errorf("banner is back after a restart: %v", err)
	}
}
