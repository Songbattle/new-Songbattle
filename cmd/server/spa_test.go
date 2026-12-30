package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSPAHandler(t *testing.T) {
	llms, err := os.ReadFile("../../frontend/public/llms.txt")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	dist := filepath.Join("web", "dist")
	if err := os.MkdirAll(dist, 0o755); err != nil {
		t.Fatal(err)
	}
	const index = "<!doctype html><title>Songbattle</title>"
	for name, content := range map[string]string{"index.html": index, "llms.txt": string(llms)} {
		if err := os.WriteFile(filepath.Join(dist, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	tests := []struct {
		path        string
		status      int
		contentType string
		body        string // empty: only check that it isn't the start page
	}{
		{"/", http.StatusOK, "text/html", index},
		{"/stats", http.StatusOK, "text/html", index},
		{"/privacy", http.StatusOK, "text/html", index},
		{"/admin", http.StatusOK, "text/html", index},
		{"/llms.txt", http.StatusOK, "text/plain", string(llms)},
		{"/missing.txt", http.StatusNotFound, "text/plain", ""},
		{"/assets/index-old.js", http.StatusNotFound, "text/plain", ""},
		{"/.well-known/ard.json", http.StatusNotFound, "text/plain", ""},
		{"/.well-known/ai-catalog.json", http.StatusNotFound, "text/plain", ""},
		{"/.well-known/unknown", http.StatusNotFound, "text/plain", ""},
	}
	for _, tt := range tests {
		rec := httptest.NewRecorder()
		spaHandler(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))
		if rec.Code != tt.status {
			t.Errorf("%s: status = %d, want %d", tt.path, rec.Code, tt.status)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, tt.contentType) {
			t.Errorf("%s: Content-Type = %q, want %s", tt.path, ct, tt.contentType)
		}
		body := rec.Body.String()
		if tt.body != "" && body != tt.body {
			t.Errorf("%s: unexpected body %q", tt.path, body)
		}
		if tt.body == "" && strings.Contains(body, "<!doctype") {
			t.Errorf("%s: got the start page", tt.path)
		}
	}
}
