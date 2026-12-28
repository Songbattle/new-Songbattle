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
	if got := public(); got != `{"banners":[]}` {
		t.Errorf("banner without a choice: %s", got)
	}

	if code := send(http.MethodPost, `{"id":"bannerAlbum"}`, true); code != http.StatusOK {
		t.Fatalf("set: %d", code)
	}
	expires := banner.list(time.Now())[0].Expires
	if left := time.Until(expires); left < bannerLifetime-time.Minute || left > bannerLifetime {
		t.Errorf("banner expires in %v", left)
	}
	want := `{"banners":[{"id":"bannerAlbum","label":"New album","name":"Midnights","artist":"Taylor Swift","cover":"https://i.scdn.co/image/x","language":"","expires":"` + expires.Format(time.RFC3339) + `"}]}`
	if got := public(); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if banner, err = loadBannerStore(path); err != nil || public() != want {
		t.Errorf("after a restart: %s, %v", public(), err)
	}
	if len(banner.list(expires.Add(-time.Second))) != 1 || len(banner.list(expires)) != 0 {
		t.Error("banner doesn't disappear at its expiry")
	}

	if code := send(http.MethodPatch, `{"id":"bannerAlbum","label":" Out  now "}`, true); code != http.StatusOK {
		t.Errorf("change text: %d", code)
	}
	if got := public(); got != strings.Replace(want, "New album", "Out now", 1) {
		t.Errorf("after changing the text: %s", got)
	}
	if code := send(http.MethodPatch, `{"id":"bannerAlbum","language":"de","label":"x"}`, true); code != http.StatusNotFound {
		t.Errorf("change text of a missing banner: %d", code)
	}

	if code := send(http.MethodPatch, `{"id":"bannerAlbum","label":"x","newLanguage":"german"}`, true); code != http.StatusBadRequest {
		t.Errorf("invalid new language: %d", code)
	}
	for _, body := range []string{
		`{"id":"bannerAlbum","label":"Neu","newLanguage":"de"}`,
		`{"id":"bannerAlbum","label":"Neu","language":"de","newLanguage":""}`,
	} {
		if code := send(http.MethodPatch, body, true); code != http.StatusOK {
			t.Errorf("%s: %d", body, code)
		}
	}
	if got := public(); got != strings.Replace(want, "New album", "Neu", 1) {
		t.Errorf("after changing the language twice: %s", got)
	}

	if code := send(http.MethodDelete, `{"id":"bannerAlbum"}`, true); code != http.StatusOK || public() != `{"banners":[]}` {
		t.Errorf("remove: %d, %s", code, public())
	}
	if banner, err = loadBannerStore(path); err != nil || len(banner.list(time.Now())) != 0 {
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
		for language, ids := range want {
			got := []string{}
			for _, b := range s.forLanguage(now, language) {
				got = append(got, b.ID)
			}
			if strings.Join(got, " ") != ids {
				t.Errorf("%q: got banners %q, want %q", language, got, ids)
			}
		}
	}
	add := func(id, language string, lifetime time.Duration) {
		t.Helper()
		if _, err := s.add(now, albumBanner{ID: id, Language: language, Expires: now.Add(lifetime)}); err != nil {
			t.Fatal(err)
		}
	}
	check(now, map[string]string{"de": "old", "en": "old", "": "old"})

	add("de1", "de", time.Hour)
	add("fr1", "fr", time.Hour)
	add("de2", "de", 2*time.Hour)
	add("de3", "de", time.Hour)
	if s, err = loadBannerStore(path); err != nil {
		t.Fatal(err)
	}
	check(now, map[string]string{"de": "de3 de2 de1", "fr": "fr1", "en": "old"})
	if _, err := s.add(now, albumBanner{ID: "de4", Language: "de", Expires: now.Add(time.Hour)}); err != errTooManyBanners {
		t.Errorf("fourth banner: %v", err)
	}
	// Each banner expires on its own, then the ones for all others are shown
	check(now.Add(time.Hour), map[string]string{"de": "de2", "fr": "old"})
	check(now.Add(2*time.Hour), map[string]string{"de": "old"})

	// Choosing an album again only renews it
	add("de1", "de", 3*time.Hour)
	check(now, map[string]string{"de": "de3 de2 de1"})
	check(now.Add(2*time.Hour), map[string]string{"de": "de1"})

	// Changing the language keeps the expiry; full languages and duplicates are refused
	if _, err := s.edit(now, "fr1", "fr", "x", "de"); err != errTooManyBanners {
		t.Errorf("move to a full language: %v", err)
	}
	if _, err := s.edit(now, "de2", "de", "x", "fr"); err != nil {
		t.Fatal(err)
	}
	check(now, map[string]string{"de": "de3 de1", "fr": "de2 fr1"})
	check(now.Add(time.Hour), map[string]string{"fr": "de2"})
	add("de2", "de", 2*time.Hour)
	if _, err := s.edit(now, "de2", "fr", "x", "de"); err != errBannerExists {
		t.Errorf("move an album to a language that has it: %v", err)
	}
	check(now, map[string]string{"de": "de2 de3 de1", "fr": "de2 fr1"})

	if _, err := s.remove(now, "old", ""); err != nil {
		t.Fatal(err)
	}
	check(now, map[string]string{"de": "de2 de3 de1", "fr": "de2 fr1", "en": ""})
}
