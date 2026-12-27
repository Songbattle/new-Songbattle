package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const statsFilePath = "./data/stats.json"

const (
	statsHours = 24 // hourly counts kept
	statsDays  = 30 // daily counts kept
)

// battleStats counts finished battles. It only holds plain numbers: a total,
// one count per hour for the last 24 hours and one per day (UTC) for the last
// 30 days. Nothing about the user, the album or the votes is stored.
type battleStats struct {
	mu   sync.Mutex
	path string // empty: keep the counts in memory only

	Since time.Time `json:"since"` // day counting started
	Total int64     `json:"total"`
	// Keys are hours and days since the Unix epoch.
	Hours map[int64]int64 `json:"hours"`
	Days  map[int64]int64 `json:"days"`
}

// statsSummary is what the public statistics page gets.
type statsSummary struct {
	Total   int64  `json:"total"`
	Last24h int64  `json:"last24h"`
	Last7d  int64  `json:"last7d"`
	Last30d int64  `json:"last30d"`
	Since   string `json:"since"`
}

var stats = newBattleStats(time.Now())

func newBattleStats(now time.Time) *battleStats {
	return &battleStats{
		Since: now.UTC().Truncate(24 * time.Hour),
		Hours: map[int64]int64{},
		Days:  map[int64]int64{},
	}
}

// loadBattleStats reads the counts from path. If an existing file can't be
// read, counting continues in memory only so the file isn't overwritten.
func loadBattleStats(path string, now time.Time) (*battleStats, error) {
	s := newBattleStats(now)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		s.path = path
		return s, nil
	}
	if err != nil {
		return s, err
	}
	loaded := newBattleStats(now)
	if err := json.Unmarshal(data, loaded); err != nil {
		return s, err
	}
	// "null" in the file would leave the maps nil
	if loaded.Hours == nil {
		loaded.Hours = map[int64]int64{}
	}
	if loaded.Days == nil {
		loaded.Days = map[int64]int64{}
	}
	loaded.path = path
	return loaded, nil
}

func hourKey(t time.Time) int64 { return t.Unix() / 3600 }
func dayKey(t time.Time) int64  { return t.Unix() / 86400 }

// record counts one finished battle and drops counts that are too old.
func (s *battleStats) record(now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Total++
	s.Hours[hourKey(now)]++
	s.Days[dayKey(now)]++
	for k := range s.Hours {
		if k <= hourKey(now)-statsHours {
			delete(s.Hours, k)
		}
	}
	for k := range s.Days {
		if k <= dayKey(now)-statsDays {
			delete(s.Days, k)
		}
	}
	return s.save()
}

// save writes the counts to a temporary file first, so a crash can't leave a
// half-written file. The caller must hold mu.
func (s *battleStats) save() error {
	if s.path == "" {
		return nil
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0755); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *battleStats) summary(now time.Time) statsSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	return statsSummary{
		Total:   s.Total,
		Last24h: sumLast(s.Hours, hourKey(now), statsHours),
		Last7d:  sumLast(s.Days, dayKey(now), 7),
		Last30d: sumLast(s.Days, dayKey(now), statsDays),
		Since:   s.Since.Format(time.DateOnly),
	}
}

// sumLast adds up the n most recent counts, including the current one.
func sumLast(counts map[int64]int64, current, n int64) int64 {
	var sum int64
	for k := current - n + 1; k <= current; k++ {
		sum += counts[k]
	}
	return sum
}

// recordBattle counts a finished battle; a failed save must not fail the request.
func recordBattle() {
	if err := stats.record(time.Now()); err != nil {
		log.Printf("Failed to save battle stats: %v", err)
	}
}

// statsHandler returns the public battle counts.
func statsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, stats.summary(time.Now()))
}
