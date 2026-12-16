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

// rankingSource is the server-side truth about an album or playlist that a
// ranking image is generated for. Title, artist, cover and track names come
// from Spotify (or mock data), never from the client, so a ranking image can
// only show real tracks of a real album/playlist.
type rankingSource struct {
	Title    string
	Artist   string
	CoverURL string
	Tracks   map[string]string // track ID -> track name
}

var (
	errSourceNotFound = errors.New("album or playlist not found")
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
	maxSourcePages       = 20 // 20 pages x 50/100 tracks is plenty for any album/playlist
	maxRankingImageItems = 500
)

// loadRankingSource returns the title, artist, cover and tracks of an album or
// playlist. Results are cached briefly to save Spotify API calls.
func loadRankingSource(kind, id string) (*rankingSource, error) {
	if kind != "album" && kind != "playlist" {
		return nil, fmt.Errorf("invalid type %q", kind)
	}
	if !spotifyIDPattern.MatchString(id) {
		return nil, fmt.Errorf("invalid id")
	}
	key := kind + ":" + id
	now := time.Now()

	sourceCacheMu.Lock()
	if e, ok := sourceCache[key]; ok && now.Before(e.expires) {
		sourceCacheMu.Unlock()
		return e.src, nil
	}
	sourceCacheMu.Unlock()

	var src *rankingSource
	var err error
	if spotifyClientID == "" || spotifyClientSecret == "" {
		src = mockRankingSource(kind, id)
	} else if kind == "album" {
		src, err = fetchAlbumSource(id)
	} else {
		src, err = fetchPlaylistSource(id)
	}
	if err != nil {
		return nil, err
	}

	sourceCacheMu.Lock()
	if len(sourceCache) >= sourceCacheMax {
		for k, e := range sourceCache {
			if now.After(e.expires) || len(sourceCache) >= sourceCacheMax {
				delete(sourceCache, k)
			}
		}
	}
	sourceCache[key] = sourceCacheEntry{src: src, expires: now.Add(sourceCacheTTL)}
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

func mockRankingSource(kind, id string) *rankingSource {
	src := &rankingSource{Tracks: map[string]string{}}
	n := 6
	if kind == "album" {
		src.Title = "Mock Album " + id
		src.Artist = "Mock Artist"
	} else {
		n = 8
		src.Title = "Mock Playlist " + id
		src.Artist = "Playlist by Mock User"
	}
	for _, t := range mockTracks(id, n) {
		src.Tracks[t["id"].(string)] = t["name"].(string)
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
		if t.ID != "" {
			src.Tracks[t.ID] = t.Name
		}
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
			if t.ID != "" {
				src.Tracks[t.ID] = t.Name
			}
		}
		next = p.Next
	}
	return src, nil
}

// playlistItemsPage is one page of playlist entries. Spotify renamed
// "track" to "item" (and /tracks to /items) in February 2026, so both are read.
type playlistItemsPage struct {
	Items []struct {
		Track *spotifyTrack `json:"track"`
		Item  *spotifyTrack `json:"item"`
	} `json:"items"`
	Next string `json:"next"`
}

func fetchPlaylistSource(id string) (*rankingSource, error) {
	var pl struct {
		Name   string         `json:"name"`
		Images []spotifyImage `json:"images"`
		Owner  struct {
			DisplayName string `json:"display_name"`
		} `json:"owner"`
	}
	if err := spotifyGetJSON("https://api.spotify.com/v1/playlists/"+id, "/api/generate-image (playlist)", &pl); err != nil {
		return nil, err
	}

	src := &rankingSource{Title: pl.Name, Tracks: map[string]string{}}
	if pl.Owner.DisplayName != "" {
		src.Artist = "Playlist by " + pl.Owner.DisplayName
	}
	if len(pl.Images) > 0 {
		src.CoverURL = pl.Images[0].URL
	}

	// Same endpoint the app uses to load the tracks (/api/playlists/{id}/tracks),
	// falling back to the newer /items endpoint.
	var first playlistItemsPage
	err := spotifyGetJSON("https://api.spotify.com/v1/playlists/"+id+"/tracks?limit=100", "/api/generate-image (playlist tracks)", &first)
	if err != nil {
		if err2 := spotifyGetJSON("https://api.spotify.com/v1/playlists/"+id+"/items?limit=100", "/api/generate-image (playlist items)", &first); err2 != nil {
			return nil, err
		}
	}
	page := first
	for i := 0; ; i++ {
		for _, it := range page.Items {
			t := it.Track
			if t == nil {
				t = it.Item
			}
			if t != nil && t.ID != "" {
				src.Tracks[t.ID] = t.Name
			}
		}
		if page.Next == "" || i >= maxSourcePages || !isSpotifyAPIURL(page.Next) {
			break
		}
		next := page.Next
		page = playlistItemsPage{}
		if err := spotifyGetJSON(next, "/api/generate-image (playlist tracks)", &page); err != nil {
			return nil, err
		}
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
			return nil, fmt.Errorf("track %q is not part of this album or playlist", id)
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
