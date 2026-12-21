package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTrafficAdviceHandler(t *testing.T) {
	rec := httptest.NewRecorder()
	trafficAdviceHandler(rec, httptest.NewRequest(http.MethodGet, "/.well-known/traffic-advice", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/trafficadvice+json" {
		t.Fatalf("Content-Type = %q", ct)
	}
	var advice []struct {
		UserAgent string  `json:"user_agent"`
		Fraction  float64 `json:"fraction"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &advice); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if len(advice) != 1 || advice[0].UserAgent != "prefetch-proxy" || advice[0].Fraction != 1.0 {
		t.Fatalf("unexpected advice: %+v", advice)
	}
}

func TestTrafficAdviceHandlerRejectsPost(t *testing.T) {
	rec := httptest.NewRecorder()
	trafficAdviceHandler(rec, httptest.NewRequest(http.MethodPost, "/.well-known/traffic-advice", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}
