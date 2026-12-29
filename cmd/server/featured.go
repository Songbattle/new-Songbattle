package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"log"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Featured artists are the album suggestions on the start page. Admins edit the
// list on /admin. Every hour a new selection is shown: pinned artists always,
// up to two artists of the current season, one matching the visitor's browser
// language, and random others. The language is only used to answer the request, never stored.

const (
	featuredFilePath   = "./data/featured_artists.json"
	featuredCount      = 5
	featuredSeasonal   = 2 // places for artists of the current season
	featuredMaxArtists = 50
	featuredMaxName    = 100

	featuredAlbumsTTL  = 6 * time.Hour
	featuredRetryAfter = time.Minute // after a failed Spotify request
	featuredTimeout    = 10 * time.Second
)

type featuredArtist struct {
	Name string `json:"name"`
	// Pinned artists are part of every selection.
	Pinned bool `json:"pinned"`
	// Language limits the artist to visitors with this browser language, as an
	// ISO 639 code like "de". Empty: shown to everyone.
	Language string `json:"language"`
	// Season limits the artist to a time of the year, see featuredSeasons.
	// Empty: all year.
	Season string `json:"season"`
	// Album limits the suggestions to albums with this text in their name.
	// Empty: any album.
	Album string `json:"album"`
}

// key identifies an entry: the same artist can be listed with different albums.
func (a featuredArtist) key() string {
	return strings.ToLower(a.Name + "\n" + a.Album)
}

// featuredSeasons maps a season to its first and last day (UTC) as month*100+day.
var featuredSeasons = map[string][2]int{
	"summer":    {601, 831},
	"halloween": {1015, 1031},
	"christmas": {1201, 1226},
}

func (a featuredArtist) inSeason(now time.Time) bool {
	if a.Season == "" {
		return true
	}
	days, ok := featuredSeasons[a.Season]
	_, month, day := now.UTC().Date()
	today := int(month)*100 + day
	return ok && days[0] <= today && today <= days[1]
}

var defaultFeaturedArtists = []featuredArtist{
	{Name: "Taylor Swift", Pinned: true},
	{Name: "Billie Eilish"},
	{Name: "The Weeknd"},
	{Name: "Dua Lipa"},
	{Name: "Ed Sheeran"},
	{Name: "Harry Styles"},
	{Name: "Queen"},
	{Name: "ABBA"},
	{Name: "Apache 207", Language: "de"},
	{Name: "Peter Fox", Language: "de"},
	{Name: "Mariah Carey", Album: "Merry Christmas", Season: "christmas"},
	{Name: "Michael Bublé", Album: "Christmas", Season: "christmas"},
	{Name: "Frank Sinatra", Album: "Christmas", Season: "christmas"},
	{Name: "Michael Jackson", Album: "Thriller", Season: "halloween"},
	{Name: "Rob Zombie", Album: "Hellbilly Deluxe", Season: "halloween"},
	{Name: "The Beach Boys", Album: "Summer", Season: "summer"},
	{Name: "Calvin Harris", Album: "Funk Wav Bounces", Season: "summer"},
}

var (
	languagePattern = regexp.MustCompile(`^[a-z]{2,3}$`)

	errNoAlbums = errors.New("no albums found")
)

// featuredAlbum holds the fields of a Spotify album that the start page needs.
type featuredAlbum struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	AlbumType   string `json:"album_type,omitempty"`
	TotalTracks int    `json:"total_tracks"`
	Artists     []struct {
		Name string `json:"name"`
	} `json:"artists"`
	Images []struct {
		URL    string `json:"url"`
		Width  int    `json:"width,omitempty"`
		Height int    `json:"height,omitempty"`
	} `json:"images"`
}

type cachedAlbums struct {
	albums  []featuredAlbum
	err     error
	expires time.Time
}

type featuredList struct {
	mu      sync.Mutex
	path    string // empty: keep the list in memory only
	artists []featuredArtist

	// albumsMu also makes simultaneous visitors wait for one Spotify request
	// instead of each sending their own.
	albumsMu sync.Mutex
	albums   map[string]cachedAlbums
}

var featured = &featuredList{artists: defaultFeaturedArtists}

// loadFeaturedList reads the list from path. If an existing file can't be
// read, the defaults are used until an admin saves a new list.
func loadFeaturedList(path string) (*featuredList, error) {
	f := &featuredList{path: path, artists: defaultFeaturedArtists}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	var artists []featuredArtist
	if err := json.Unmarshal(data, &artists); err != nil {
		return f, err
	}
	if artists, err = cleanFeaturedArtists(artists); err != nil {
		return f, err
	}
	f.artists = artists
	return f, nil
}

func (f *featuredList) list() []featuredArtist {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]featuredArtist{}, f.artists...)
}

func (f *featuredList) save(artists []featuredArtist) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.path != "" {
		data, err := json.MarshalIndent(artists, "", "  ")
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(f.path), 0755); err != nil {
			return err
		}
		// Write to a temporary file first, so a crash can't leave half a file
		tmp := f.path + ".tmp"
		if err := os.WriteFile(tmp, data, 0600); err != nil {
			return err
		}
		if err := os.Rename(tmp, f.path); err != nil {
			return err
		}
	}
	f.artists = artists
	return nil
}

// cleanSearchTerm trims a name and removes quotes, which would end the filter
// in the Spotify search.
func cleanSearchTerm(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, `"`, " ")), " ")
}

// cleanFeaturedArtists normalizes a submitted list. Its errors are shown to the admin.
func cleanFeaturedArtists(in []featuredArtist) ([]featuredArtist, error) {
	if len(in) > featuredMaxArtists {
		return nil, fmt.Errorf("At most %d artists are possible.", featuredMaxArtists)
	}
	out := []featuredArtist{}
	seen := map[string]bool{}
	global := false
	for _, a := range in {
		a.Name = cleanSearchTerm(a.Name)
		a.Album = cleanSearchTerm(a.Album)
		a.Language = strings.ToLower(strings.TrimSpace(a.Language))
		if a.Name == "" {
			return nil, errors.New("The artist name is missing.")
		}
		if utf8.RuneCountInString(a.Name) > featuredMaxName {
			return nil, errors.New("The artist name is too long.")
		}
		if utf8.RuneCountInString(a.Album) > featuredMaxName {
			return nil, errors.New("The album name is too long.")
		}
		if _, ok := featuredSeasons[a.Season]; a.Season != "" && !ok {
			return nil, errors.New("Invalid season.")
		}
		if a.Language != "" && !languagePattern.MatchString(a.Language) {
			return nil, errors.New("Invalid language.")
		}
		if seen[a.key()] {
			return nil, fmt.Errorf("%s is already in the list.", a.Name)
		}
		seen[a.key()] = true
		global = global || a.Language == "" && a.Season == ""
		out = append(out, a)
	}
	if !global {
		return nil, errors.New("At least one artist must be shown to everyone all year.")
	}
	return out, nil
}

// browserLanguage returns the preferred language of the visitor's browser
// without its region, e.g. "de" for "de-AT,de;q=0.9,en;q=0.8".
func browserLanguage(r *http.Request) string {
	first, _, _ := strings.Cut(r.Header.Get("Accept-Language"), ",")
	first, _, _ = strings.Cut(first, ";")
	first, _, _ = strings.Cut(first, "-")
	return strings.ToLower(strings.TrimSpace(first))
}

// selectFeatured picks up to featuredCount artists for the hour of now and a language.
func selectFeatured(artists []featuredArtist, now time.Time, language string) []featuredArtist {
	rng := rand.New(rand.NewPCG(uint64(hourKey(now)), 0))
	var pinned, seasonal, local, global []featuredArtist
	for _, i := range rng.Perm(len(artists)) {
		a := artists[i]
		switch {
		case a.Language != "" && a.Language != language, !a.inSeason(now):
		case a.Pinned:
			pinned = append(pinned, a)
		case a.Season != "":
			seasonal = append(seasonal, a)
		case a.Language != "":
			local = append(local, a)
		default:
			global = append(global, a)
		}
	}
	n := min(len(seasonal), featuredSeasonal)
	selected := append(pinned, seasonal[:n]...)
	if len(local) > 0 {
		selected = append(selected, local[0])
		local = local[1:]
	}
	selected = append(selected, global...)
	selected = append(selected, local...)
	selected = append(selected, seasonal[n:]...)
	if len(selected) > featuredCount {
		selected = selected[:featuredCount]
	}
	return selected
}

// suggestions returns the albums for the start page.
func (f *featuredList) suggestions(now time.Time, language string) ([]featuredAlbum, error) {
	hour := hourKey(now)
	artists := selectFeatured(f.list(), now, language)
	perArtist, err := f.albumsOf(artists, now)

	// The same album order for the whole hour
	for i, albums := range perArtist {
		h := fnv.New64a()
		h.Write([]byte(artists[i].key()))
		rng := rand.New(rand.NewPCG(uint64(hour), h.Sum64()))
		shuffled := make([]featuredAlbum, len(albums))
		for to, from := range rng.Perm(len(albums)) {
			shuffled[to] = albums[from]
		}
		perArtist[i] = shuffled
	}

	// One album per artist, then more of them if there are too few artists
	result := []featuredAlbum{}
	seen := map[string]bool{}
	for round, more := 0, true; more && len(result) < featuredCount; round++ {
		more = false
		for _, albums := range perArtist {
			if round >= len(albums) || len(result) >= featuredCount {
				continue
			}
			more = true
			if a := albums[round]; !seen[a.ID] {
				seen[a.ID] = true
				result = append(result, a)
			}
		}
	}
	if len(result) == 0 {
		return nil, err
	}
	// Mix, so that the position doesn't give away who is pinned
	rng := rand.New(rand.NewPCG(uint64(hour), 1))
	rng.Shuffle(len(result), func(i, j int) { result[i], result[j] = result[j], result[i] })
	return result, nil
}

// albumsOf returns the albums of each artist, from memory or from Spotify. An
// artist whose albums can't be loaded gets none; err is one of these failures.
func (f *featuredList) albumsOf(artists []featuredArtist, now time.Time) (perArtist [][]featuredAlbum, err error) {
	f.albumsMu.Lock()
	defer f.albumsMu.Unlock()
	if f.albums == nil || len(f.albums) > 2*featuredMaxArtists {
		f.albums = map[string]cachedAlbums{}
	}

	entries := make([]cachedAlbums, len(artists))
	var wg sync.WaitGroup
	for i, a := range artists {
		old := f.albums[a.key()]
		entries[i] = old
		if now.Before(old.expires) {
			continue
		}
		wg.Go(func() {
			albums, err := fetchArtistAlbums(a)
			switch {
			case err == nil, errors.Is(err, errNoAlbums):
				entries[i] = cachedAlbums{albums, err, now.Add(featuredAlbumsTTL)}
			default:
				log.Printf("Failed to load albums of featured artist %q: %v", a.Name, err)
				// Keep showing the albums from the last successful request
				entries[i] = cachedAlbums{old.albums, err, now.Add(featuredRetryAfter)}
			}
		})
	}
	wg.Wait()

	for i, a := range artists {
		f.albums[a.key()] = entries[i]
		perArtist = append(perArtist, entries[i].albums)
		if entries[i].err != nil {
			err = entries[i].err
		}
	}
	return perArtist, err
}

// fetchArtistAlbums searches Spotify for albums of an artist that can be battled.
func fetchArtistAlbums(artist featuredArtist) ([]featuredAlbum, error) {
	if spotifyClientID == "" || spotifyClientSecret == "" {
		return mockArtistAlbums(artist.Name), nil
	}
	token, err := getValidToken()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), featuredTimeout)
	defer cancel()
	// 10 is Spotify's maximum for search in development mode
	query := `artist:"` + artist.Name + `"`
	if artist.Album != "" {
		query += ` album:"` + artist.Album + `"`
	}
	apiURL := "https://api.spotify.com/v1/search?type=album&limit=10&q=" + urlEncode(query)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	otherSpotifyRequests.Add(1)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Spotify search: HTTP %d", resp.StatusCode)
	}
	var body struct {
		Albums struct {
			Items []*featuredAlbum `json:"items"`
		} `json:"albums"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&body); err != nil {
		return nil, err
	}
	return pickArtistAlbums(body.Albums.Items, artist)
}

// pickArtistAlbums keeps albums that really match the artist and album name, and singles or
// EPs only if there is nothing else.
func pickArtistAlbums(items []*featuredAlbum, artist featuredArtist) ([]featuredAlbum, error) {
	var albums, others []featuredAlbum
	for _, it := range items {
		// A battle needs at least 2 tracks
		if it == nil || it.ID == "" || it.TotalTracks < 2 {
			continue
		}
		byArtist := false
		for _, a := range it.Artists {
			byArtist = byArtist || strings.EqualFold(a.Name, artist.Name)
		}
		if !byArtist || !strings.Contains(strings.ToLower(it.Name), strings.ToLower(artist.Album)) {
			continue
		}
		if it.AlbumType == "album" {
			albums = append(albums, *it)
		} else {
			others = append(others, *it)
		}
	}
	if len(albums) == 0 {
		albums = others
	}
	if len(albums) == 0 {
		return nil, errNoAlbums
	}
	return albums, nil
}

func mockArtistAlbums(artist string) []featuredAlbum {
	h := fnv.New32a()
	h.Write([]byte(artist))
	albums := make([]featuredAlbum, 5)
	for i := range albums {
		a := &albums[i]
		a.ID = fmt.Sprintf("alb%d%d", h.Sum32(), i+1)
		a.Name = fmt.Sprintf("%s — Album %d", artist, i+1)
		a.AlbumType = "album"
		a.TotalTracks = 8 + i
		a.Artists = append(a.Artists, struct {
			Name string `json:"name"`
		}{artist})
	}
	return albums
}

// featuredHandler returns the start page suggestions in the format of a search.
func featuredHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	now := time.Now()
	albums, err := featured.suggestions(now, browserLanguage(r))
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "cannot load suggestions"})
		return
	}
	ids := make([]string, len(albums))
	for i, a := range albums {
		ids[i] = a.ID
	}
	startPagePreloader.preload(now, ids...)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"albums": map[string]interface{}{"items": albums, "total": len(albums)},
	})
}

// adminFeaturedHandler returns the featured artists (GET) or replaces them (POST).
func adminFeaturedHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]interface{}{"artists": featured.list()})
	case http.MethodPost:
		var req struct {
			Artists []featuredArtist `json:"artists"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid request."})
			return
		}
		artists, err := cleanFeaturedArtists(req.Artists)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if name := featured.unknownArtist(artists); name != "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error": fmt.Sprintf("Spotify has no albums by %s. Check the spelling.", name),
			})
			return
		}
		if err := featured.save(artists); err != nil {
			log.Printf("Failed to save featured artists: %v", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "The list could not be saved."})
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"artists": artists})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

// unknownArtist returns the first new artist for whom Spotify has no albums. If
// Spotify can't be asked, the artist is accepted.
func (f *featuredList) unknownArtist(artists []featuredArtist) string {
	known := map[string]bool{}
	for _, a := range f.list() {
		known[a.key()] = true
	}
	for _, a := range artists {
		if known[a.key()] {
			continue
		}
		if _, err := f.albumsOf([]featuredArtist{a}, time.Now()); errors.Is(err, errNoAlbums) {
			if a.Album != "" {
				return fmt.Sprintf("%s with “%s” in the name", a.Name, a.Album)
			}
			return a.Name
		}
	}
	return ""
}
