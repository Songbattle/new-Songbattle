package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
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
// it on /admin; name, artist and cover come from Spotify.
type albumBanner struct {
	ID     string `json:"id"`
	Label  string `json:"label"` // small text above the album name
	Name   string `json:"name"`
	Artist string `json:"artist"`
	Cover  string `json:"cover"`
	// Expires is when the banner disappears.
	Expires time.Time `json:"expires"`
}

// bannerStore holds the current banner; nil means that none is shown.
type bannerStore struct {
	mu     sync.Mutex
	path   string // empty: keep the banner in memory only
	banner *albumBanner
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
	var b albumBanner
	if err := json.Unmarshal(data, &b); err != nil {
		return s, err
	}
	if !spotifyIDPattern.MatchString(b.ID) {
		return s, errors.New("invalid album id")
	}
	s.banner = &b
	return s, nil
}

// get returns the banner, or nil if there is none or it has expired.
func (s *bannerStore) get(now time.Time) *albumBanner {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.banner != nil && !now.Before(s.banner.Expires) {
		return nil
	}
	return s.banner
}

// set saves the banner; nil removes it.
func (s *bannerStore) set(b *albumBanner) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path != "" {
		if b == nil {
			if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		} else {
			data, err := json.Marshal(b)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(s.path), 0755); err != nil {
				return err
			}
			// Write to a temporary file first, so a crash can't leave half a file
			tmp := s.path + ".tmp"
			if err := os.WriteFile(tmp, data, 0600); err != nil {
				return err
			}
			if err := os.Rename(tmp, s.path); err != nil {
				return err
			}
		}
	}
	s.banner = b
	return nil
}

// bannerHandler returns the banner for the start page, or null.
func bannerHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]*albumBanner{"banner": banner.get(time.Now())})
}

// adminBannerHandler sets the banner (POST with id and label) or removes it (DELETE).
func adminBannerHandler(w http.ResponseWriter, r *http.Request) {
	var b *albumBanner
	switch r.Method {
	case http.MethodPost:
		var req struct {
			ID    string `json:"id"`
			Label string `json:"label"`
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
			ID:      req.ID,
			Label:   label,
			Name:    src.Title,
			Artist:  src.Artist,
			Cover:   src.CoverURL,
			Expires: time.Now().Add(bannerLifetime).UTC().Truncate(time.Second),
		}
	case http.MethodDelete:
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if err := banner.set(b); err != nil {
		log.Printf("Failed to save the banner: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "The banner could not be saved."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]*albumBanner{"banner": b})
}
