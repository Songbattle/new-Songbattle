package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// serveAlbumTracks writes all tracks of an album as {"items": [...], "total": n}.
// Spotify returns at most 50 tracks per page (20 by default), so it follows the
// next links. If any page fails, the whole request fails: a partial track list
// would silently leave songs out of the battle.
func serveAlbumTracks(w http.ResponseWriter, id string) {
	token, err := getValidToken()
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "no valid token available"})
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	items := []json.RawMessage{}
	next := fmt.Sprintf("https://api.spotify.com/v1/albums/%s/tracks?limit=50", id)
	for page := 0; next != "" && page < maxSourcePages; page++ {
		if !isSpotifyAPIURL(next) {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "unexpected response from spotify"})
			return
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, next, nil)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
		resp.Body.Close()
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}

		if resp.StatusCode >= 400 {
			if resp.StatusCode == http.StatusTooManyRequests {
				notifyDiscordRateLimit()
			} else {
				notifyDiscordError("/api/albums/tracks", resp.StatusCode, string(body))
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(resp.StatusCode)
			_, _ = w.Write(body)
			return
		}

		var p struct {
			Items []json.RawMessage `json:"items"`
			Next  string            `json:"next"`
		}
		if err := json.Unmarshal(body, &p); err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "unexpected response from spotify"})
			return
		}
		items = append(items, p.Items...)
		next = p.Next
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"items": items, "total": len(items)})
}
