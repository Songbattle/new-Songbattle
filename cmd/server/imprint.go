package main

import (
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

// complete reports whether the page can be shown. An incomplete imprint is not
// shown at all, so a typo in a variable name can't publish half of it.
func (i imprint) complete() bool { return len(i.missing()) == 0 }

// logImprintStatus tells the operator at startup why the page is not shown.
func logImprintStatus() {
	if missing := loadImprint().missing(); len(missing) > 0 {
		log.Printf("Impressum page is off, not set: %s", strings.Join(missing, ", "))
	}
}

// imprintHeader must be sent by the page that shows the details.
const imprintHeader = "X-Imprint-Request"

// imprintHandler returns the operator's details, or 404 if they are incomplete.
// To make harvesting harder, the HTML of the page doesn't contain them, and this
// endpoint only answers requests with imprintHeader, so a crawler that follows
// the URL gets nothing. This stops simple bots only, not ones that run the page
// in a browser. It must never become a hurdle for people: an Impressum has to be
// easy to reach. It is not wrapped in cors, so other websites can't read it.
func imprintHandler(w http.ResponseWriter, r *http.Request) {
	setNoIndex(w)
	w.Header().Set("Cache-Control", "no-store")
	i := loadImprint()
	if r.Header.Get(imprintHeader) == "" || !i.complete() {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	writeJSON(w, http.StatusOK, i)
}

// imprintPageHandler serves the app for /impressum, but keeps the page with the
// operator's home address out of search results.
func imprintPageHandler(w http.ResponseWriter, r *http.Request) {
	setNoIndex(w)
	spaHandler(w, r)
}
