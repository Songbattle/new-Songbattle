package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
)

const dailyFilePath = "./data/daily.json"

// dailySwitch lets admins turn the battle of the day off. It is on until
// someone does.
type dailySwitch struct {
	mu   sync.Mutex
	path string // empty: keep the setting in memory only
	off  bool
}

var dailySetting = &dailySwitch{}

type dailySettingData struct {
	Enabled *bool `json:"enabled"`
}

func loadDailySwitch(path string) (*dailySwitch, error) {
	s := &dailySwitch{path: path}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	var saved dailySettingData
	if err := json.Unmarshal(data, &saved); err != nil {
		return s, err
	}
	s.off = saved.Enabled != nil && !*saved.Enabled
	return s, nil
}

func (s *dailySwitch) enabled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.off
}

func (s *dailySwitch) set(enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path != "" {
		data, err := json.Marshal(dailySettingData{Enabled: &enabled})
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
	s.off = !enabled
	return nil
}

// adminDailyHandler returns whether the battle of the day is on (GET) or turns
// it on or off (PUT).
func adminDailyHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
	case http.MethodPut:
		var req dailySettingData
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req); err != nil || req.Enabled == nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid request."})
			return
		}
		if err := dailySetting.set(*req.Enabled); err != nil {
			log.Printf("Failed to save the battle of the day setting: %v", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "The setting could not be saved."})
			return
		}
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"enabled": dailySetting.enabled()})
}
