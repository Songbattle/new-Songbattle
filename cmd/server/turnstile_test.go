package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestImprintBehindTurnstile(t *testing.T) {
	setImprintEnv(t, map[string]string{
		"IMPRINT_NAME": "Erika Mustermann", "IMPRINT_STREET": "Musterstraße 1",
		"IMPRINT_CITY": "12345 Musterstadt", "IMPRINT_EMAIL": "mail@example.com",
	})
	t.Setenv("TURNSTILE_SITE_KEY", "site")
	t.Setenv("TURNSTILE_SECRET_KEY", "secret")
	t.Setenv("PUBLIC_URL", "https://songbattle.example")

	verify := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("secret") != "secret" {
			t.Errorf("secret = %q", r.FormValue("secret"))
		}
		if r.Form.Has("remoteip") {
			t.Error("visitor's IP address sent")
		}
		switch r.FormValue("response") {
		case "good":
			w.Write([]byte(`{"success":true,"error-codes":[],"action":"imprint","hostname":"songbattle.example"}`))
		case "other action":
			w.Write([]byte(`{"success":true,"error-codes":[],"action":"login","hostname":"songbattle.example"}`))
		case "other host":
			w.Write([]byte(`{"success":true,"error-codes":[],"action":"imprint","hostname":"localhost"}`))
		case "misconfigured":
			w.Write([]byte(`{"success":false,"error-codes":["invalid-input-secret"]}`))
		case "broken":
			w.WriteHeader(http.StatusBadGateway)
		default:
			w.Write([]byte(`{"success":false,"error-codes":["invalid-input-response"]}`))
		}
	}))
	defer verify.Close()
	old := turnstileVerifyURL
	turnstileVerifyURL = verify.URL
	defer func() { turnstileVerifyURL = old }()

	for token, want := range map[string]int{
		"good":                    http.StatusOK,
		"":                        http.StatusForbidden,
		"bad":                     http.StatusForbidden,
		"other action":            http.StatusForbidden,
		"other host":              http.StatusForbidden,
		strings.Repeat("x", 3000): http.StatusForbidden,
		"misconfigured":           http.StatusBadGateway,
		"broken":                  http.StatusBadGateway,
	} {
		r := imprintRequest()
		r.Header.Set(turnstileHeader, token)
		rec := httptest.NewRecorder()
		imprintHandler(rec, r)
		if rec.Code != want {
			t.Errorf("token %.20q: status = %d, want %d", token, rec.Code, want)
		}
		if want != http.StatusOK && strings.Contains(rec.Body.String(), "Muster") {
			t.Errorf("token %.20q: details leaked: %s", token, rec.Body)
		}
	}

	// A forgotten variable must not turn the check off
	for _, key := range []string{"TURNSTILE_SITE_KEY", "TURNSTILE_SECRET_KEY", "PUBLIC_URL"} {
		t.Run("missing "+key, func(t *testing.T) {
			t.Setenv(key, "")
			if configHasImprint(t) {
				t.Error("imprint is announced")
			}
			rec := httptest.NewRecorder()
			imprintHandler(rec, imprintRequest())
			if rec.Code != http.StatusNotFound {
				t.Errorf("status = %d, want 404", rec.Code)
			}
		})
	}
}
