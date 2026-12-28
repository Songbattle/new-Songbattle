package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	bannerFilePath     = "./data/banner.json"
	bannerDefaultLabel = "New album"
	bannerMaxLabel     = 60
	// Banners disappear on their own, in case the admin forgets to remove them
	bannerLifetime = 30 * 24 * time.Hour
)

// albumBanner highlights one album at the top of the start page. Admins choose
// it on /admin, if they like a different one per browser language; name, artist
// and cover come from Spotify.
type albumBanner struct {
	ID     string `json:"id"`
	Label  string `json:"label"` // small text above the album name
	Name   string `json:"name"`
	Artist string `json:"artist"`
	Cover  string `json:"cover"`
	// Language is an ISO 639 code like "de". Empty: shown to everyone whose
	// language has no banner of its own.
	Language string `json:"language"`
	// Expires is when the banner disappears.
	Expires time.Time `json:"expires"`
}

// bannerStore holds at most one banner per language.
type bannerStore struct {
	mu      sync.Mutex
	path    string // empty: keep the banners in memory only
	banners []albumBanner
}

var banner = &bannerStore{}

func loadBannerStore(path string) (*bannerStore, error) {
	s := &bannerStore{path: path}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	var banners []albumBanner
	if bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		// Written before there were banners per language: a single banner
		banners = make([]albumBanner, 1)
		err = json.Unmarshal(data, &banners[0])
	} else {
		err = json.Unmarshal(data, &banners)
	}
	if err != nil {
		return s, err
	}
	for _, b := range banners {
		if !spotifyIDPattern.MatchString(b.ID) {
			return s, errors.New("invalid album id")
		}
	}
	s.banners = banners
	return s, nil
}

// list returns the banners that have not expired.
func (s *bannerStore) list(now time.Time) []albumBanner {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current(now)
}

// current is list for callers that hold mu.
func (s *bannerStore) current(now time.Time) []albumBanner {
	current := []albumBanner{}
	for _, b := range s.banners {
		if now.Before(b.Expires) {
			current = append(current, b)
		}
	}
	return current
}

// get returns the banner for a browser language, or else the one for all other
// languages, or nil.
func (s *bannerStore) get(now time.Time, language string) *albumBanner {
	var fallback *albumBanner
	for _, b := range s.list(now) {
		if b.Language == language {
			return &b
		}
		if b.Language == "" {
			fallback = &b
		}
	}
	return fallback
}

// set replaces the banner of a language; nil removes it. It returns the
// banners that are shown now.
func (s *bannerStore) set(now time.Time, language string, b *albumBanner) ([]albumBanner, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	banners := slices.DeleteFunc(s.current(now), func(old albumBanner) bool { return old.Language == language })
	if b != nil {
		banners = append(banners, *b)
		slices.SortFunc(banners, func(x, y albumBanner) int { return strings.Compare(x.Language, y.Language) })
	}
	if s.path != "" {
		data, err := json.Marshal(banners)
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(s.path), 0755); err != nil {
			return nil, err
		}
		// Write to a temporary file first, so a crash can't leave half a file
		tmp := s.path + ".tmp"
		if err := os.WriteFile(tmp, data, 0600); err != nil {
			return nil, err
		}
		if err := os.Rename(tmp, s.path); err != nil {
			return nil, err
		}
	}
	s.banners = banners
	return banners, nil
}

// bannerHandler returns the banner for the visitor's browser language, or null.
func bannerHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]*albumBanner{"banner": banner.get(time.Now(), browserLanguage(r))})
}

// adminBannerHandler lists the banners (GET), sets the one of a language (POST
// with id, label and language) or removes it (DELETE with language).
func adminBannerHandler(w http.ResponseWriter, r *http.Request) {
	var b *albumBanner
	language := r.URL.Query().Get("language")
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]interface{}{"banners": banner.list(time.Now())})
		return
	case http.MethodPost:
		var req struct {
			ID       string `json:"id"`
			Label    string `json:"label"`
			Language string `json:"language"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid request."})
			return
		}
		label := strings.Join(strings.Fields(req.Label), " ")
		if label == "" {
			label = bannerDefaultLabel
		}
		if utf8.RuneCountInString(label) > bannerMaxLabel {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "The text is too long."})
			return
		}
		if req.Language != "" && !languagePattern.MatchString(req.Language) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid language."})
			return
		}
		language = req.Language
		src, err := loadRankingSource(req.ID)
		if errors.Is(err, errSourceNotFound) || !spotifyIDPattern.MatchString(req.ID) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "This album was not found on Spotify."})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "The album could not be loaded from Spotify."})
			return
		}
		if len(src.Tracks) < 2 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "A battle needs at least 2 tracks."})
			return
		}
		b = &albumBanner{
			ID:       req.ID,
			Label:    label,
			Name:     src.Title,
			Artist:   src.Artist,
			Cover:    src.CoverURL,
			Language: language,
			Expires:  time.Now().Add(bannerLifetime).UTC().Truncate(time.Second),
		}
	case http.MethodDelete:
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	banners, err := banner.set(time.Now(), language, b)
	if err != nil {
		log.Printf("Failed to save the banner: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "The banner could not be saved."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"banners": banners})
}
