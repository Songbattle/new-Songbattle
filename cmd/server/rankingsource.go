package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// rankingSource is the server-side truth about an album that a ranking image
// is generated for. Title, artist, cover and track names come from Spotify (or
// mock data), never from the client, so a ranking image can only show real
// tracks of a real album.
type rankingSource struct {
	Title    string
	Artist   string
	CoverURL string
	Tracks   map[string]string // track ID -> track name
	Order    []string          // track IDs in album order
}

// addTrack appends a track. Like the frontend, it skips tracks without ID or
// name, so both count the same positions.
func (s *rankingSource) addTrack(id, name string) {
	if _, ok := s.Tracks[id]; ok || id == "" || name == "" {
		return
	}
	s.Tracks[id] = name
	s.Order = append(s.Order, id)
}

var (
	errSourceNotFound = errors.New("album not found")
	spotifyIDPattern  = regexp.MustCompile(`^[A-Za-z0-9]{1,64}$`)

	sourceCacheMu sync.Mutex
	sourceCache   = map[string]sourceCacheEntry{}
)

type sourceCacheEntry struct {
	src     *rankingSource
	expires time.Time
}

const (
	sourceCacheTTL       = 10 * time.Minute
	sourceCacheMax       = 500
	maxSourcePages       = 20 // 20 pages x 50 tracks is plenty for any album
	maxRankingImageItems = 500
)

// cachedRankingSource returns an album that was loaded recently.
func cachedRankingSource(id string) (*rankingSource, bool) {
	sourceCacheMu.Lock()
	defer sourceCacheMu.Unlock()
	e, ok := sourceCache[id]
	if !ok || time.Now().After(e.expires) {
		return nil, false
	}
	return e.src, true
}

// loadRankingSource returns the title, artist, cover and tracks of an album.
// Results are cached briefly to save Spotify API calls.
func loadRankingSource(id string) (*rankingSource, error) {
	if !spotifyIDPattern.MatchString(id) {
		return nil, fmt.Errorf("invalid id")
	}
	if src, ok := cachedRankingSource(id); ok {
		return src, nil
	}

	var src *rankingSource
	var err error
	if spotifyClientID == "" || spotifyClientSecret == "" {
		src = mockRankingSource(id)
	} else {
		src, err = fetchAlbumSource(id)
	}
	if err != nil {
		return nil, err
	}

	now := time.Now()
	sourceCacheMu.Lock()
	if len(sourceCache) >= sourceCacheMax {
		for k, e := range sourceCache {
			if now.After(e.expires) || len(sourceCache) >= sourceCacheMax {
				delete(sourceCache, k)
			}
		}
	}
	sourceCache[id] = sourceCacheEntry{src: src, expires: now.Add(sourceCacheTTL)}
	sourceCacheMu.Unlock()
	return src, nil
}

// mockTracks returns the tracks served in mock mode (no Spotify credentials).
func mockTracks(id string, n int) []map[string]interface{} {
	tracks := []map[string]interface{}{}
	for i := 1; i <= n; i++ {
		tracks = append(tracks, map[string]interface{}{"id": fmt.Sprintf("%s-tr%d", id, i), "name": fmt.Sprintf("Track %d", i), "duration_ms": 180000 + i*1000})
	}
	return tracks
}

func mockRankingSource(id string) *rankingSource {
	src := &rankingSource{Title: "Mock Album " + id, Artist: "Mock Artist", Tracks: map[string]string{}}
	for _, t := range mockTracks(id, 6) {
		src.addTrack(t["id"].(string), t["name"].(string))
	}
	return src
}

type spotifyImage struct {
	URL string `json:"url"`
}

type spotifyTrack struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func fetchAlbumSource(id string) (*rankingSource, error) {
	var album struct {
		Name    string         `json:"name"`
		Images  []spotifyImage `json:"images"`
		Artists []struct {
			Name string `json:"name"`
		} `json:"artists"`
		Tracks struct {
			Items []spotifyTrack `json:"items"`
			Next  string         `json:"next"`
		} `json:"tracks"`
	}
	if err := spotifyGetJSON("https://api.spotify.com/v1/albums/"+id, "/api/generate-image (album)", &album); err != nil {
		return nil, err
	}

	src := &rankingSource{Title: album.Name, Tracks: map[string]string{}}
	names := []string{}
	for _, a := range album.Artists {
		if a.Name != "" {
			names = append(names, a.Name)
		}
	}
	src.Artist = strings.Join(names, ", ")
	if len(album.Images) > 0 {
		src.CoverURL = album.Images[0].URL
	}
	for _, t := range album.Tracks.Items {
		src.addTrack(t.ID, t.Name)
	}

	next := album.Tracks.Next
	for page := 0; next != "" && page < maxSourcePages; page++ {
		if !isSpotifyAPIURL(next) {
			break
		}
		var p struct {
			Items []spotifyTrack `json:"items"`
			Next  string         `json:"next"`
		}
		if err := spotifyGetJSON(next, "/api/generate-image (album tracks)", &p); err != nil {
			return nil, err
		}
		for _, t := range p.Items {
			src.addTrack(t.ID, t.Name)
		}
		next = p.Next
	}
	return src, nil
}

// spotifyGetJSON GETs a Spotify API URL with the server token and decodes the
// JSON response into v.
func spotifyGetJSON(apiURL, label string, v interface{}) error {
	token, err := getValidToken()
	if err != nil {
		return fmt.Errorf("no valid token available")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusBadRequest:
		return errSourceNotFound
	case resp.StatusCode == http.StatusTooManyRequests:
		notifyDiscordRateLimit()
		return fmt.Errorf("spotify rate limit")
	case resp.StatusCode >= 400:
		notifyDiscordError(label, resp.StatusCode, string(body))
		return fmt.Errorf("spotify returned %d", resp.StatusCode)
	}
	return json.Unmarshal(body, v)
}

// buildRankingItems turns the client's ordered track IDs into ranking items,
// using only track names from src. Every ID must belong to src and appear once.
func buildRankingItems(src *rankingSource, trackIDs []string) ([]resultItem, error) {
	if len(trackIDs) == 0 {
		return nil, fmt.Errorf("no tracks")
	}
	if len(trackIDs) > maxRankingImageItems {
		return nil, fmt.Errorf("too many tracks")
	}
	seen := make(map[string]bool, len(trackIDs))
	items := make([]resultItem, 0, len(trackIDs))
	for i, id := range trackIDs {
		name, ok := src.Tracks[id]
		if !ok {
			return nil, fmt.Errorf("track %q is not part of this album", id)
		}
		if seen[id] {
			return nil, fmt.Errorf("track %q appears twice", id)
		}
		seen[id] = true
		items = append(items, resultItem{Rank: i + 1, Name: name})
	}
	return items, nil
}

// isSpotifyImageURL reports whether raw points to Spotify's image CDN. Only
// such URLs are fetched for the cover, so the server can't be made to request
// arbitrary hosts.
func isSpotifyImageURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return strings.HasSuffix(h, ".scdn.co") || strings.HasSuffix(h, ".spotifycdn.com")
}
