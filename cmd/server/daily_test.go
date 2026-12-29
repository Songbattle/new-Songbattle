package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// searchResult is a Spotify search response with the given albums, each as
// {id, name, artist, total tracks}.
func searchResult(albums ...[4]string) string {
	items := []string{}
	for _, a := range albums {
		items = append(items, fmt.Sprintf(`{"id":%q,"name":%q,"artists":[{"name":%q}],"total_tracks":%s}`, a[0], a[1], a[2], a[3]))
	}
	return `{"albums":{"items":[` + strings.Join(items, ",") + `]}}`
}

func TestDailyAlbumsHaveNoDuplicateArtists(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range dailyAlbums {
		if p.Artist == "" || p.Name == "" || seen[p.Artist] {
			t.Errorf("empty or repeated entry: %+v", p)
		}
		seen[p.Artist] = true
	}
}

func TestDailyChangesAtMidnightInBerlin(t *testing.T) {
	for _, tc := range []struct{ now, next string }{
		{"2026-12-28T22:59:59Z", "2026-12-28T23:00:00Z"}, // winter, UTC+1
		{"2026-07-01T21:59:59Z", "2026-07-01T22:00:00Z"}, // summer, UTC+2
		{"2027-03-27T23:30:00Z", "2027-03-28T22:00:00Z"}, // 23 hour day
	} {
		now, _ := time.Parse(time.RFC3339, tc.now)
		next := nextDaily(now)
		if got := next.UTC().Format(time.RFC3339); got != tc.next {
			t.Errorf("next after %s = %s, want %s", tc.now, got, tc.next)
		}
		if a, b := dailyNumber(next.Add(-time.Second)), dailyNumber(next); a != dailyNumber(now) || b != a+1 {
			t.Errorf("%s: day %d before and %d after the change", tc.now, a, b)
		}
	}
}

func TestMatchAlbum(t *testing.T) {
	pick := albumPick{"Queen", "Jazz"}
	for _, tc := range []struct {
		name, want string
		items      [][4]string
	}{
		{"plain edition wins", "b", [][4]string{{"a", "Jazz (Remastered)", "Queen", "5"}, {"b", "JAZZ", "Queen", "13"}}},
		{"shortest edition otherwise", "b", [][4]string{{"a", "Jazz (Deluxe Edition)", "Queen", "18"}, {"b", "Jazz (2011 Remaster)", "Queen", "13"}}},
		{"other artist", "", [][4]string{{"a", "Jazz", "Queen Tribute Band", "13"}}},
		{"other title", "", [][4]string{{"a", "Jazz Classics", "Queen", "13"}}},
		{"single", "", [][4]string{{"a", "Jazz", "Queen", "1"}}},
	} {
		var res struct{ Albums struct{ Items []*dailyAlbum } }
		if err := json.Unmarshal([]byte(searchResult(tc.items...)), &res); err != nil {
			t.Fatal(err)
		}
		got := ""
		if a := matchAlbum(pick, res.Albums.Items); a != nil {
			got = a.ID
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestDailyIsLookedUpOncePerDay(t *testing.T) {
	calls := 0
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	pick := dailyPick(dailyNumber(now), 0)
	tomorrow := dailyPick(dailyNumber(now)+1, 0)
	stubSpotify(t, func(*http.Request) (int, string) {
		calls++
		return 200, searchResult([4]string{"a", pick.Name, pick.Artist, "10"}, [4]string{"b", tomorrow.Name, tomorrow.Artist, "10"})
	})
	var c dailyCache
	for _, step := range []struct {
		now   time.Time
		id    string
		calls int
	}{{now, "a", 1}, {now.Add(10 * time.Hour), "a", 1}, {now.Add(24 * time.Hour), "b", 2}} {
		album, err := c.get(step.now)
		if err != nil || album.ID != step.id || calls != step.calls {
			t.Fatalf("%s: album %+v, err %v, %d calls; want %s, %d calls", step.now, album, err, calls, step.id, step.calls)
		}
	}
}

func TestDailyUsesReplacementForMissingAlbum(t *testing.T) {
	const day = 5
	pick := dailyPick(day, 1)
	stubSpotify(t, func(*http.Request) (int, string) {
		return 200, searchResult([4]string{"r", pick.Name, pick.Artist, "10"})
	})
	album, err := findDailyAlbum(day)
	if err != nil || album.ID != "r" {
		t.Fatalf("album %+v, err %v", album, err)
	}
}

func TestDailyRetriesFailuresOnlyAfterDelay(t *testing.T) {
	calls, status := 0, http.StatusBadGateway
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	pick := dailyPick(dailyNumber(now), 0)
	stubSpotify(t, func(*http.Request) (int, string) {
		calls++
		return status, searchResult([4]string{"a", pick.Name, pick.Artist, "10"})
	})
	var c dailyCache
	for i := 0; i < 3; i++ {
		if _, err := c.get(now); err == nil {
			t.Fatal("expected an error")
		}
	}
	if calls != 1 {
		t.Errorf("%d Spotify requests during the delay, want 1", calls)
	}
	status = http.StatusOK
	if album, err := c.get(now.Add(dailyRetryDelay)); err != nil || album.ID != "a" {
		t.Errorf("after the delay: album %+v, err %v", album, err)
	}
}

func TestDailyHandler(t *testing.T) {
	stubSpotify(t, func(*http.Request) (int, string) { return http.StatusBadGateway, `{}` })
	dailyBattle.clear()
	t.Cleanup(dailyBattle.clear)
	get := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		dailyHandler(rec, httptest.NewRequest(http.MethodGet, "/api/daily", nil))
		return rec
	}
	if rec := get(); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status without Spotify = %d, want 503", rec.Code)
	}

	spotifyClientID = "" // mock mode
	dailyBattle.clear()
	rec := get()
	var got struct {
		Album dailyAlbum
		Next  time.Time
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || got.Album.ID == "" || len(got.Album.Artists) != 1 || !got.Next.After(time.Now()) {
		t.Errorf("got %d %s", rec.Code, rec.Body)
	}
}
