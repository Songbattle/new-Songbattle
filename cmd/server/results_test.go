package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResultsHandler(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"abc_1234.png", "abc_1234_og.jpg", "sub/hidden.png"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("data"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	mux.Handle("/results/", resultsHandler(dir))

	tests := []struct {
		path string
		want int
	}{
		{"/results/abc_1234.png", http.StatusOK},
		{"/results/abc_1234_og.jpg", http.StatusOK},
		{"/results/missing.png", http.StatusNotFound},
		{"/results/", http.StatusNotFound},
		{"/results/sub/", http.StatusNotFound},
	}
	for _, tt := range tests {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))
		if rec.Code != tt.want {
			t.Errorf("%s: status = %d, want %d", tt.path, rec.Code, tt.want)
		}
		if got := rec.Header().Get("X-Robots-Tag"); got != "noindex" {
			t.Errorf("%s: X-Robots-Tag = %q, want noindex", tt.path, got)
		}
	}

	// These redirect; the response must not reveal any file name.
	for _, path := range []string{"/results", "/results/sub", "/results/index.html"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code == http.StatusOK || strings.Contains(rec.Body.String(), ".png") {
			t.Errorf("%s: status = %d, body = %q", path, rec.Code, rec.Body.String())
		}
	}
}
