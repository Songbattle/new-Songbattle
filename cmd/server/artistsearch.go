package main

import (
	"net/http"
	"strings"
	"unicode/utf8"
)

// foundArtist is a suggestion while an admin types an artist's name.
type foundArtist struct {
	Name  string `json:"name"`
	Image string `json:"image"` // may be empty
}

type spotifyArtist struct {
	Name   string `json:"name"`
	Images []struct {
		URL   string `json:"url"`
		Width int    `json:"width"`
	} `json:"images"`
}

// adminArtistSearchHandler searches Spotify for artists (GET with q).
func adminArtistSearchHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	q := strings.Join(strings.Fields(r.URL.Query().Get("q")), " ")
	if q == "" || utf8.RuneCountInString(q) > featuredMaxName {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid artist name."})
		return
	}
	var items []*spotifyArtist
	if spotifyClientID == "" || spotifyClientSecret == "" {
		items = []*spotifyArtist{{Name: q}, {Name: q + " Band"}, {Name: q + " Orchestra"}}
	} else {
		var body struct {
			Artists struct {
				Items []*spotifyArtist `json:"items"`
			} `json:"artists"`
		}
		apiURL := "https://api.spotify.com/v1/search?type=artist&limit=8&q=" + urlEncode(q)
		if err := spotifyGetJSON(apiURL, "/api/admin/artists", &body); err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Spotify could not be searched."})
			return
		}
		items = body.Artists.Items
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"artists": pickFoundArtists(items)})
}

// pickFoundArtists drops artists with the same name as an earlier one, because
// featured artists are only told apart by their name.
func pickFoundArtists(items []*spotifyArtist) []foundArtist {
	found := []foundArtist{}
	seen := map[string]bool{}
	for _, it := range items {
		if it == nil || it.Name == "" || seen[strings.ToLower(it.Name)] {
			continue
		}
		seen[strings.ToLower(it.Name)] = true
		// Smallest picture that is still sharp on high-resolution screens
		image, width := "", 0
		for _, img := range it.Images {
			if isSpotifyImageURL(img.URL) && (image == "" || img.Width >= 80 && (img.Width < width || width < 80)) {
				image, width = img.URL, img.Width
			}
		}
		found = append(found, foundArtist{Name: it.Name, Image: image})
	}
	return found
}
