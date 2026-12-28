package main

import (
	"net/http"
	"net/http/httptest"
	"os"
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
		`{"id":"bannerAlbum","language":"german"}`,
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
	expires := banner.get(time.Now(), "en").Expires
	if left := time.Until(expires); left < bannerLifetime-time.Minute || left > bannerLifetime {
		t.Errorf("banner expires in %v", left)
	}
	want := `{"banner":{"id":"bannerAlbum","label":"New album","name":"Midnights","artist":"Taylor Swift","cover":"https://i.scdn.co/image/x","language":"","expires":"` + expires.Format(time.RFC3339) + `"}}`
	if got := public(); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if banner, err = loadBannerStore(path); err != nil || public() != want {
		t.Errorf("after a restart: %s, %v", public(), err)
	}
	if banner.get(expires.Add(-time.Second), "") == nil || banner.get(expires, "") != nil {
		t.Error("banner doesn't disappear at its expiry")
	}

	if code := send(http.MethodDelete, "", true); code != http.StatusOK || public() != `{"banner":null}` {
		t.Errorf("remove: %d, %s", code, public())
	}
	if banner, err = loadBannerStore(path); err != nil || banner.get(time.Now(), "") != nil {
		t.Errorf("banner is back after a restart: %v", err)
	}
}

func TestBannerPerLanguage(t *testing.T) {
	now := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "banner.json")
	// A banner from before there were languages stays, for everyone
	if err := os.WriteFile(path, []byte(`{"id":"old","label":"New album","name":"Old","expires":"2027-02-01T00:00:00Z"}`), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := loadBannerStore(path)
	if err != nil {
		t.Fatal(err)
	}
	check := func(now time.Time, want map[string]string) {
		t.Helper()
		for language, id := range want {
			got := ""
			if b := s.get(now, language); b != nil {
				got = b.ID
			}
			if got != id {
				t.Errorf("%q: got banner %q, want %q", language, got, id)
			}
		}
	}
	check(now, map[string]string{"de": "old", "en": "old", "": "old"})

	set := func(language string, b *albumBanner) {
		t.Helper()
		if _, err := s.set(now, language, b); err != nil {
			t.Fatal(err)
		}
	}
	set("de", &albumBanner{ID: "german", Language: "de", Expires: now.Add(time.Hour)})
	set("fr", &albumBanner{ID: "french", Language: "fr", Expires: now.Add(time.Hour)})
	if s, err = loadBannerStore(path); err != nil {
		t.Fatal(err)
	}
	check(now, map[string]string{"de": "german", "fr": "french", "en": "old"})
	// Each banner expires on its own, then the one for everyone is shown
	check(now.Add(time.Hour), map[string]string{"de": "old", "en": "old"})

	set("de", &albumBanner{ID: "german2", Language: "de", Expires: now.Add(time.Hour)})
	set("", nil)
	check(now, map[string]string{"de": "german2", "fr": "french", "en": ""})
	if n := len(s.list(now)); n != 2 {
		t.Errorf("%d banners, want 2", n)
	}
}
