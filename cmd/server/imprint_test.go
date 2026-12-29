package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func setImprintEnv(t *testing.T, values map[string]string) {
	t.Helper()
	for _, key := range []string{
		"IMPRINT_NAME", "IMPRINT_STREET", "IMPRINT_CITY", "IMPRINT_COUNTRY",
		"IMPRINT_EMAIL", "IMPRINT_PHONE", "IMPRINT_VAT_ID",
		"TURNSTILE_SITE_KEY", "TURNSTILE_SECRET_KEY",
	} {
		t.Setenv(key, values[key])
	}
}

func imprintRequest() *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/api/imprint", nil)
	r.Header.Set(imprintHeader, "1")
	return r
}

func configHasImprint(t *testing.T) bool {
	t.Helper()
	rec := httptest.NewRecorder()
	configHandler(rec, httptest.NewRequest(http.MethodGet, "/api/config", nil))
	var cfg struct {
		Imprint bool `json:"imprint"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg.Imprint
}

func TestImprintComplete(t *testing.T) {
	setImprintEnv(t, map[string]string{
		"IMPRINT_NAME": " Erika Mustermann ", "IMPRINT_STREET": "Musterstraße 1",
		"IMPRINT_CITY": "12345 Musterstadt", "IMPRINT_EMAIL": "mail@example.com",
	})
	rec := httptest.NewRecorder()
	imprintHandler(rec, imprintRequest())
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if rec.Header().Get("X-Robots-Tag") != "noindex" {
		t.Error("noindex header missing")
	}
	var got imprint
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := imprint{Name: "Erika Mustermann", Street: "Musterstraße 1", City: "12345 Musterstadt", Email: "mail@example.com"}
	if got != want {
		t.Errorf("imprint = %+v, want %+v", got, want)
	}
	if !configHasImprint(t) {
		t.Error("config does not announce the imprint")
	}
}

func TestImprintNeedsHeader(t *testing.T) {
	setImprintEnv(t, map[string]string{
		"IMPRINT_NAME": "Erika Mustermann", "IMPRINT_STREET": "Musterstraße 1",
		"IMPRINT_CITY": "12345 Musterstadt", "IMPRINT_EMAIL": "mail@example.com",
	})
	rec := httptest.NewRecorder()
	imprintHandler(rec, httptest.NewRequest(http.MethodGet, "/api/imprint", nil))
	if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "Muster") {
		t.Errorf("plain request got %d: %s", rec.Code, rec.Body)
	}
}

func TestImprintIncompleteShowsNothing(t *testing.T) {
	setImprintEnv(t, map[string]string{
		"IMPRINT_NAME": "Erika Mustermann", "IMPRINT_STREET": "  ", "IMPRINT_CITY": "12345 Musterstadt",
	})
	rec := httptest.NewRecorder()
	imprintHandler(rec, imprintRequest())
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "Mustermann") {
		t.Errorf("incomplete imprint leaked: %s", rec.Body)
	}
	if got := strings.Join(loadImprint().missing(), ","); got != "IMPRINT_STREET,IMPRINT_EMAIL" {
		t.Errorf("missing = %s", got)
	}
	if configHasImprint(t) {
		t.Error("config announces an incomplete imprint")
	}
}
