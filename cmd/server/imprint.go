package main

import (
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
)

// imprint holds the operator's details for the Impressum page. They come from
// environment variables only, so that no personal data is in the repository.
type imprint struct {
	Name    string `json:"name"`
	Street  string `json:"street"`
	City    string `json:"city"`
	Country string `json:"country,omitempty"`
	Email   string `json:"email"`
	Phone   string `json:"phone,omitempty"`
	VATID   string `json:"vatId,omitempty"`
}

func loadImprint() imprint {
	env := func(key string) string { return strings.TrimSpace(os.Getenv(key)) }
	return imprint{
		Name:    env("IMPRINT_NAME"),
		Street:  env("IMPRINT_STREET"),
		City:    env("IMPRINT_CITY"),
		Country: env("IMPRINT_COUNTRY"),
		Email:   env("IMPRINT_EMAIL"),
		Phone:   env("IMPRINT_PHONE"),
		VATID:   env("IMPRINT_VAT_ID"),
	}
}

// missing lists the required variables that are not set.
func (i imprint) missing() []string {
	var keys []string
	for _, f := range []struct{ key, value string }{
		{"IMPRINT_NAME", i.Name},
		{"IMPRINT_STREET", i.Street},
		{"IMPRINT_CITY", i.City},
		{"IMPRINT_EMAIL", i.Email},
	} {
		if f.value == "" {
			keys = append(keys, f.key)
		}
	}
	return keys
}

// imprintMissing lists the variables that keep the page off. An incomplete
// imprint is not shown at all, so a typo in a name can't publish half of it.
func imprintMissing() []string {
	return append(loadImprint().missing(), loadTurnstile().missing()...)
}

// logImprintStatus tells the operator at startup why the page is not shown.
func logImprintStatus() {
	if missing := imprintMissing(); len(missing) > 0 {
		log.Printf("Imprint page is off, not set: %s", strings.Join(missing, ", "))
	}
}

const (
	imprintHeader   = "X-Imprint-Request" // must be sent by the page that shows the details
	turnstileHeader = "X-Turnstile-Token" // the visitor's Turnstile token
)

// imprintHandler returns the operator's details, or 404 if they are incomplete.
// To make harvesting harder, the HTML of the page doesn't contain them, and this
// endpoint only answers requests with imprintHeader, so a crawler that follows
// the URL gets nothing. With Turnstile keys set, the visitor's browser also has
// to pass that check, against bots that run the page in a browser. It is not
// wrapped in cors, so other websites can't read it.
func imprintHandler(w http.ResponseWriter, r *http.Request) {
	setNoIndex(w)
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get(imprintHeader) == "" || len(imprintMissing()) > 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	if ts := loadTurnstile(); ts.enabled() {
		err := ts.verify(r.Context(), r.Header.Get(turnstileHeader))
		if errors.Is(err, errTurnstileRejected) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "bot check not passed"})
			return
		}
		if err != nil {
			log.Printf("Imprint: Turnstile check failed: %v", err)
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "bot check unavailable"})
			return
		}
	}
	writeJSON(w, http.StatusOK, loadImprint())
}

// imprintPageHandler serves the app for /imprint, but keeps the page with the
// operator's home address out of search results.
func imprintPageHandler(w http.ResponseWriter, r *http.Request) {
	setNoIndex(w)
	spaHandler(w, r)
}
