package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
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
	bannerMaxAlbums    = 3 // per language
	// Banners disappear on their own, in case the admin forgets to remove them
	bannerLifetime = 30 * 24 * time.Hour
)

var (
	errTooManyBanners = errors.New("too many banners")
	errBannerNotFound = errors.New("banner not found")
	errBannerExists   = errors.New("banner exists")
)

// albumBanner highlights an album at the top of the start page. Admins choose
// up to three on /admin, if they like different ones per browser language;
// name, artist and cover come from Spotify.
type albumBanner struct {
	ID     string `json:"id"`
	Label  string `json:"label"` // small text above the album name
	Name   string `json:"name"`
	Artist string `json:"artist"`
	Cover  string `json:"cover"`
	// Language is an ISO 639 code like "de". Empty: shown to everyone whose
	// language has no banners of its own.
	Language string `json:"language"`
	// Expires is when the banner disappears.
	Expires time.Time `json:"expires"`
}

// bannerStore holds the banners of all languages. An album can appear once per
// language.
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

// forLanguage returns the banners for a browser language, or else the ones for
// all other languages.
func (s *bannerStore) forLanguage(now time.Time, language string) []albumBanner {
	own, others := []albumBanner{}, []albumBanner{}
	for _, b := range s.list(now) {
		switch b.Language {
		case language:
			own = append(own, b)
		case "":
			others = append(others, b)
		}
	}
	if len(own) > 0 {
		return own
	}
	return others
}

// add puts a banner above the others of its language. If the album is already
// there, it is replaced and its time starts again.
func (s *bannerStore) add(now time.Time, b albumBanner) ([]albumBanner, error) {
	return s.update(now, func(banners []albumBanner) ([]albumBanner, error) {
		if i := findBanner(banners, b.ID, b.Language); i >= 0 {
			banners[i] = b
			return banners, nil
		}
		return insertBanner(banners, b)
	})
}

// edit changes the text and language of a banner, but not when it expires. In
// a new language it is put above the others.
func (s *bannerStore) edit(now time.Time, id, language, newLabel, newLanguage string) ([]albumBanner, error) {
	return s.update(now, func(banners []albumBanner) ([]albumBanner, error) {
		i := findBanner(banners, id, language)
		if i < 0 {
			return nil, errBannerNotFound
		}
		banners[i].Label = newLabel
		if newLanguage == language {
			return banners, nil
		}
		if findBanner(banners, id, newLanguage) >= 0 {
			return nil, errBannerExists
		}
		b := banners[i]
		b.Language = newLanguage
		return insertBanner(slices.Delete(banners, i, i+1), b)
	})
}

func (s *bannerStore) remove(now time.Time, id, language string) ([]albumBanner, error) {
	return s.update(now, func(banners []albumBanner) ([]albumBanner, error) {
		if i := findBanner(banners, id, language); i >= 0 {
			banners = slices.Delete(banners, i, i+1)
		}
		return banners, nil
	})
}

// insertBanner puts b above the others of its language.
func insertBanner(banners []albumBanner, b albumBanner) ([]albumBanner, error) {
	count := 0
	for _, other := range banners {
		if other.Language == b.Language {
			count++
		}
	}
	if count >= bannerMaxAlbums {
		return nil, errTooManyBanners
	}
	banners = slices.Insert(banners, 0, b)
	slices.SortStableFunc(banners, func(x, y albumBanner) int { return strings.Compare(x.Language, y.Language) })
	return banners, nil
}

func findBanner(banners []albumBanner, id, language string) int {
	return slices.IndexFunc(banners, func(b albumBanner) bool { return b.ID == id && b.Language == language })
}

// update saves what change makes of the banners and returns them. Expired
// banners are dropped.
func (s *bannerStore) update(now time.Time, change func([]albumBanner) ([]albumBanner, error)) ([]albumBanner, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	banners, err := change(s.current(now))
	if err != nil {
		return nil, err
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
	return slices.Clone(banners), nil
}

// bannerHandler returns the banners for the visitor's browser language.
func bannerHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	now := time.Now()
	banners := banner.forLanguage(now, browserLanguage(r))
	ids := make([]string, len(banners))
	for i, b := range banners {
		ids[i] = b.ID
	}
	startPagePreloader.preload(now, ids...)
	writeJSON(w, http.StatusOK, map[string]interface{}{"banners": banners})
}

// adminBannerHandler lists all banners (GET), adds one (POST), changes the text
// and language of one (PATCH) or removes one (DELETE). Album ID and language identify a banner.
func adminBannerHandler(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, message string) {
		writeJSON(w, status, map[string]string{"error": message})
	}
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, map[string]interface{}{"banners": banner.list(time.Now())})
		return
	}
	if r.Method != http.MethodPost && r.Method != http.MethodPatch && r.Method != http.MethodDelete {
		fail(http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req struct {
		ID       string `json:"id"`
		Language string `json:"language"`
		Label    string `json:"label"`
		// Only for PATCH; missing: keep the language
		NewLanguage *string `json:"newLanguage"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
		fail(http.StatusBadRequest, "Invalid request.")
		return
	}
	label := strings.Join(strings.Fields(req.Label), " ")
	if label == "" {
		label = bannerDefaultLabel
	}
	if utf8.RuneCountInString(label) > bannerMaxLabel {
		fail(http.StatusBadRequest, "The text is too long.")
		return
	}

	newLanguage := req.Language
	if req.NewLanguage != nil {
		newLanguage = *req.NewLanguage
	}
	if r.Method != http.MethodDelete && newLanguage != "" && !languagePattern.MatchString(newLanguage) {
		fail(http.StatusBadRequest, "Invalid language.")
		return
	}

	now := time.Now()
	var banners []albumBanner
	var err error
	switch r.Method {
	case http.MethodPost:
		src, srcErr := loadRankingSource(req.ID)
		if errors.Is(srcErr, errSourceNotFound) || !spotifyIDPattern.MatchString(req.ID) {
			fail(http.StatusBadRequest, "This album was not found on Spotify.")
			return
		}
		if srcErr != nil {
			fail(http.StatusBadGateway, "The album could not be loaded from Spotify.")
			return
		}
		if len(src.Tracks) < 2 {
			fail(http.StatusBadRequest, "A battle needs at least 2 tracks.")
			return
		}
		banners, err = banner.add(now, albumBanner{
			ID:       req.ID,
			Label:    label,
			Name:     src.Title,
			Artist:   src.Artist,
			Cover:    src.CoverURL,
			Language: newLanguage,
			Expires:  now.Add(bannerLifetime).UTC().Truncate(time.Second),
		})
	case http.MethodPatch:
		banners, err = banner.edit(now, req.ID, req.Language, label, newLanguage)
	case http.MethodDelete:
		banners, err = banner.remove(now, req.ID, req.Language)
	}
	switch {
	case errors.Is(err, errTooManyBanners):
		fail(http.StatusBadRequest, fmt.Sprintf("At most %d albums per language are possible. Remove one first.", bannerMaxAlbums))
	case errors.Is(err, errBannerExists):
		fail(http.StatusBadRequest, "This album is already shown for that language.")
	case errors.Is(err, errBannerNotFound):
		fail(http.StatusNotFound, "This banner is not shown anymore.")
	case err != nil:
		log.Printf("Failed to save the banners: %v", err)
		fail(http.StatusInternalServerError, "The banner could not be saved.")
	default:
		writeJSON(w, http.StatusOK, map[string]interface{}{"banners": banners})
	}
}
