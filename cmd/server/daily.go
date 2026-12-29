package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // the day changes at midnight in Berlin, also without system time zones
)

// The battle of the day suggests the same album to every visitor. Which album
// it is follows from the date and dailyAlbums alone, so it isn't saved: the
// answer from Spotify is only kept in memory until the day is over.

const (
	// dailyAttempts is how many albums are tried if Spotify doesn't have one.
	dailyAttempts = 3
	// dailyRetryDelay keeps visitors from triggering a Spotify request each
	// while Spotify can't be reached.
	dailyRetryDelay = time.Minute
)

var (
	dailyLocation = mustLoadLocation("Europe/Berlin")

	errDailyNotFound = errors.New("no album of the day found")
)

func mustLoadLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// dailyAlbum has the fields of a Spotify album that the frontend needs.
type dailyAlbum struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Artists []struct {
		Name string `json:"name"`
	} `json:"artists"`
	Images []struct {
		URL    string `json:"url"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	} `json:"images"`
	TotalTracks int `json:"total_tracks"`
}

// dailyCache holds the album of one day, or the error of the last attempt.
type dailyCache struct {
	mu      sync.Mutex
	day     int
	album   *dailyAlbum
	err     error
	retryAt time.Time
}

var dailyBattle dailyCache

// get returns the album for the day of now. Concurrent callers wait for one
// lookup instead of each starting their own.
func (c *dailyCache) get(now time.Time) (*dailyAlbum, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	day := dailyNumber(now)
	if c.day == day && (c.album != nil || now.Before(c.retryAt)) {
		return c.album, c.err
	}
	c.day = day
	c.album, c.err = findDailyAlbum(day)
	if c.err != nil {
		log.Printf("Battle of the day: %v", c.err)
		c.retryAt = now.Add(dailyRetryDelay)
	}
	return c.album, c.err
}

func (c *dailyCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.day, c.album, c.err, c.retryAt = 0, nil, nil, time.Time{}
}

// dailyNumber counts calendar days in Berlin.
func dailyNumber(now time.Time) int {
	y, m, d := now.In(dailyLocation).Date()
	return int(time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() / (24 * 60 * 60))
}

// nextDaily returns when the next battle of the day starts.
func nextDaily(now time.Time) time.Time {
	y, m, d := now.In(dailyLocation).Date()
	return time.Date(y, m, d+1, 0, 0, 0, 0, dailyLocation)
}

// dailyPick returns the album for a day. A higher attempt gives the
// replacement for an album that Spotify doesn't have. Replacements come from
// far down the list, so they don't show up again on the following day.
func dailyPick(day, attempt int) albumPick {
	return dailyAlbums[(day+attempt*(len(dailyAlbums)/dailyAttempts))%len(dailyAlbums)]
}

func findDailyAlbum(day int) (*dailyAlbum, error) {
	if spotifyClientID == "" || spotifyClientSecret == "" {
		return mockDailyAlbum(day), nil
	}
	for attempt := 0; attempt < dailyAttempts; attempt++ {
		pick := dailyPick(day, attempt)
		q := url.Values{"q": {pick.Name + " " + pick.Artist}, "type": {"album"}, "limit": {"10"}}
		var res struct {
			Albums struct {
				Items []*dailyAlbum `json:"items"`
			} `json:"albums"`
		}
		if err := spotifyGetJSON("https://api.spotify.com/v1/search?"+q.Encode(), "/api/daily", &res); err != nil {
			return nil, err
		}
		if album := matchAlbum(pick, res.Albums.Items); album != nil {
			return album, nil
		}
		log.Printf("Battle of the day: %q by %s not found on Spotify, trying another album", pick.Name, pick.Artist)
	}
	return nil, errDailyNotFound
}

// matchAlbum finds the picked album in search results. The plain edition wins;
// otherwise the shortest one with an addition like "(Remastered)" is used, to
// avoid deluxe editions with many extra tracks.
func matchAlbum(pick albumPick, items []*dailyAlbum) *dailyAlbum {
	want := normalizeTitle(pick.Name)
	var best *dailyAlbum
	for _, a := range items {
		// A battle needs at least 2 tracks
		if a == nil || !spotifyIDPattern.MatchString(a.ID) || a.TotalTracks < 2 || !hasArtist(a, pick.Artist) {
			continue
		}
		name := normalizeTitle(a.Name)
		if name == want {
			return a
		}
		if !strings.HasPrefix(name, want+" (") && !strings.HasPrefix(name, want+" [") && !strings.HasPrefix(name, want+" - ") {
			continue
		}
		if best == nil || a.TotalTracks < best.TotalTracks {
			best = a
		}
	}
	return best
}

func hasArtist(a *dailyAlbum, artist string) bool {
	for _, x := range a.Artists {
		if normalizeTitle(x.Name) == normalizeTitle(artist) {
			return true
		}
	}
	return false
}

func normalizeTitle(s string) string {
	return strings.ToLower(strings.TrimSpace(strings.ReplaceAll(s, "’", "'")))
}

// mockDailyAlbum is used in mock mode (no Spotify credentials).
func mockDailyAlbum(day int) *dailyAlbum {
	pick := dailyPick(day, 0)
	a := &dailyAlbum{ID: fmt.Sprintf("daily%d", day%len(dailyAlbums)), Name: pick.Name, TotalTracks: 6}
	a.Artists = append(a.Artists, struct {
		Name string `json:"name"`
	}{pick.Artist})
	return a
}

// dailyHandler returns the album of the day and when the next one starts. The
// album is null while the battle of the day is turned off.
func dailyHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !dailySetting.enabled() {
		writeJSON(w, http.StatusOK, map[string]interface{}{"album": nil})
		return
	}
	now := time.Now()
	album, err := dailyBattle.get(now)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "battle of the day not available"})
		return
	}
	startPagePreloader.preload(now, album.ID)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"album": album,
		"next":  nextDaily(now).UTC().Format(time.RFC3339),
	})
}
