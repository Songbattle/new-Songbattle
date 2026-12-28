package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

var january = time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)

func names(artists []featuredArtist) map[string]bool {
	m := map[string]bool{}
	for _, a := range artists {
		m[a.Name] = true
	}
	return m
}

func TestSelectFeatured(t *testing.T) {
	shown := map[string]bool{}
	for h := range 200 {
		now := january.Add(time.Duration(h) * time.Hour / 2)
		en := names(selectFeatured(defaultFeaturedArtists, now, "en"))
		de := names(selectFeatured(defaultFeaturedArtists, now, "de"))
		if len(en) != featuredCount || !en["Taylor Swift"] || en["Apache 207"] || en["Peter Fox"] {
			t.Fatalf("en selection: %v", en)
		}
		if len(de) != featuredCount || !de["Taylor Swift"] || de["Apache 207"] == de["Peter Fox"] {
			t.Fatalf("de selection: %v", de)
		}
		for n := range en {
			shown[n] = true
		}
	}
	if len(shown) != 8 { // everyone without language
		t.Errorf("artists shown in 100 hours: %v", shown)
	}
}

func TestBrowserLanguage(t *testing.T) {
	for header, want := range map[string]string{
		"de-AT,de;q=0.9,en;q=0.8": "de", "EN": "en", "fr;q=1": "fr", "": "", "*": "*",
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Accept-Language", header)
		if got := browserLanguage(r); got != want {
			t.Errorf("%q: got %q, want %q", header, got, want)
		}
	}
}

// featuredSpotify answers artist searches with an album, a single and an album by someone else.
func featuredSpotify(r *http.Request) (int, string) {
	_, artist, _ := strings.Cut(r.URL.Query().Get("q"), `"`)
	artist, _, _ = strings.Cut(artist, `"`)
	if artist == "Nobody" {
		return 200, `{"albums":{"items":[]}}`
	}
	return 200, fmt.Sprintf(`{"albums":{"items":[null,
		{"id":"%[1]s1","name":"First","album_type":"album","total_tracks":10,"artists":[{"name":"%[1]s"}]},
		{"id":"%[1]s2","name":"Single","album_type":"single","total_tracks":2,"artists":[{"name":"%[1]s"}]},
		{"id":"%[1]s3","name":"Tribute","album_type":"album","total_tracks":10,"artists":[{"name":"Cover Band"}]}]}}`, artist)
}

func TestSuggestions(t *testing.T) {
	var calls atomic.Int32
	status := 200
	stubSpotify(t, func(r *http.Request) (int, string) {
		calls.Add(1)
		if status != 200 {
			return status, "{}"
		}
		return featuredSpotify(r)
	})
	f := &featuredList{artists: defaultFeaturedArtists}
	load := func(now time.Time) string {
		t.Helper()
		albums, err := f.suggestions(now, "en")
		if err != nil || len(albums) != featuredCount {
			t.Fatalf("got %d albums, %v", len(albums), err)
		}
		ids := ""
		for _, a := range albums {
			if !strings.HasSuffix(a.ID, "1") {
				t.Errorf("unexpected album %s", a.ID)
			}
			ids += a.ID + " "
		}
		return ids
	}
	first := load(january)
	if again := load(january.Add(time.Minute)); again != first || calls.Load() != featuredCount {
		t.Errorf("not stable within an hour: %q, %q, %d calls", first, again, calls.Load())
	}
	// An outage after the cache expired keeps the old albums and isn't retried at once
	status = 500
	later := january.Add(featuredAlbumsTTL)
	f.artists = selectFeatured(f.artists, january, "en")
	load(later)
	n := calls.Load()
	load(later.Add(time.Second))
	if calls.Load() != n {
		t.Error("failed requests are retried immediately")
	}
	if _, err := (&featuredList{artists: defaultFeaturedArtists}).suggestions(january, "en"); err == nil {
		t.Error("expected an error without any albums")
	}
}

func TestAdminFeatured(t *testing.T) {
	setupAdminTest(t)
	stubSpotify(t, featuredSpotify)
	old := featured
	t.Cleanup(func() { featured = old })
	path := filepath.Join(t.TempDir(), "data", "featured.json")
	var err error
	if featured, err = loadFeaturedList(path); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerAdminRoutes(mux)
	post := func(body string, admin bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/admin/featured", strings.NewReader(body))
		if admin {
			r.AddCookie(sessionCookie(t, "111", time.Now().Add(time.Hour)))
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, r)
		return rec
	}

	if rec := post(`{"artists":[{"name":"Queen"}]}`, false); rec.Code != http.StatusUnauthorized {
		t.Errorf("without login: %d", rec.Code)
	}
	for _, body := range []string{
		`{"artists":[]}`,
		`{"artists":[{"name":" "}]}`,
		`{"artists":[{"name":"Queen"},{"name":"queen"}]}`,
		`{"artists":[{"name":"Queen","language":"german"}]}`,
		`{"artists":[{"name":"Queen"},{"name":"Nobody"}]}`,
	} {
		if rec := post(body, true); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
	if len(featured.list()) != len(defaultFeaturedArtists) {
		t.Error("a rejected list was saved")
	}
	if rec := post(`{"artists":[{"name":" Muse ","pinned":true},{"name":"Queen"}]}`, true); rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	reloaded, err := loadFeaturedList(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.list(); len(got) != 2 || got[0] != (featuredArtist{Name: "Muse", Pinned: true}) {
		t.Errorf("reloaded list: %+v", got)
	}
}
