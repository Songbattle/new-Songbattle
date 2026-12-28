package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

// serveAlbumTracks writes all tracks of an album as {"items": [...], "total": n}.
// The first page comes with the album itself, which is also what the result
// image and shared links need, so they share the cached response. Longer albums
// have next links. If any page fails, the whole request fails: a partial track
// list would silently leave songs out of the battle.
func serveAlbumTracks(w http.ResponseWriter, id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	type trackPage struct {
		Items []json.RawMessage `json:"items"`
		Next  string            `json:"next"`
	}
	items := []json.RawMessage{}
	next := spotifyAlbumURL(id)
	for page := 0; next != "" && page < maxSourcePages; page++ {
		if !isSpotifyAPIURL(next) {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "unexpected response from spotify"})
			return
		}
		status, body, err := spotifyGet(ctx, next)
		if errors.Is(err, errNoToken) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		if status >= 400 {
			if status == http.StatusTooManyRequests {
				notifyDiscordRateLimit()
			} else {
				notifyDiscordError("/api/albums/tracks", status, string(body))
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write(body)
			return
		}

		var p trackPage
		if page == 0 {
			var album struct {
				Tracks *trackPage `json:"tracks"`
			}
			if err = json.Unmarshal(body, &album); err == nil && album.Tracks == nil {
				err = errors.New("album without tracks")
			} else if err == nil {
				p = *album.Tracks
			}
		} else {
			err = json.Unmarshal(body, &p)
		}
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "unexpected response from spotify"})
			return
		}
		items = append(items, p.Items...)
		next = p.Next
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"items": items, "total": len(items)})
}
