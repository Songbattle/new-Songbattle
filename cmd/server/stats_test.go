package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBattleStatsWindows(t *testing.T) {
	now := time.Date(2027, 1, 31, 12, 30, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "data", "stats.json")
	s, err := loadBattleStats(path, now.AddDate(0, 0, -40))
	if err != nil {
		t.Fatal(err)
	}
	for _, ago := range []time.Duration{
		40 * 24 * time.Hour, 20 * 24 * time.Hour, 3 * 24 * time.Hour, 2 * time.Hour, 0,
	} {
		if err := s.record(now.Add(-ago)); err != nil {
			t.Fatal(err)
		}
	}
	want := statsSummary{Total: 5, Last24h: 2, Last7d: 3, Last30d: 4, Since: "2026-12-22"}
	if got := s.summary(now); got != want {
		t.Errorf("summary = %+v, want %+v", got, want)
	}
	if len(s.Hours) != 2 || len(s.Days) != 3 {
		t.Errorf("old counts not dropped: hours %v, days %v", s.Hours, s.Days)
	}

	// Counts survive a restart
	reloaded, err := loadBattleStats(path, now)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.summary(now); got != want {
		t.Errorf("reloaded summary = %+v, want %+v", got, want)
	}
	// and age out without new battles
	later := reloaded.summary(now.AddDate(0, 0, 60))
	if later.Total != 5 || later.Last24h+later.Last7d+later.Last30d != 0 {
		t.Errorf("summary after 60 days = %+v", later)
	}
}

func TestBattleStatsKeepsUnreadableFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stats.json")
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := loadBattleStats(path, time.Now())
	if err == nil {
		t.Fatal("expected an error")
	}
	if err := s.record(time.Now()); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "broken" {
		t.Errorf("file was overwritten: %s", data)
	}
}

func TestGenerateImageRejectsWithoutCounting(t *testing.T) {
	old := stats
	stats = newBattleStats(time.Now())
	defer func() { stats = old }()

	rec := httptest.NewRecorder()
	generateImageHandler(rec, httptest.NewRequest(http.MethodPost, "/api/generate-image", strings.NewReader(`{"id":"../x"}`)))
	if rec.Code == http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	statsHandler(rec, httptest.NewRequest(http.MethodGet, "/api/stats", nil))
	var got statsSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Total != 0 {
		t.Errorf("total = %d, want 0", got.Total)
	}
}
