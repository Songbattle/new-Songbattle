package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
)

// Google AdSense shows one ad below the search on the start page, and only to
// visitors who accept it. It stays off until both variables are set.

var (
	adsenseClientPattern = regexp.MustCompile(`^ca-pub-[0-9]{10,20}$`)
	adsenseSlotPattern   = regexp.MustCompile(`^[0-9]{5,20}$`)
)

type adsenseConfig struct {
	Client string `json:"client"` // the AdSense account, public
	Slot   string `json:"slot"`   // the ad unit, public
}

// loadAdsense returns the settings and the names of the invalid variables.
func loadAdsense() (cfg adsenseConfig, invalid []string) {
	cfg = adsenseConfig{
		Client: strings.TrimSpace(os.Getenv("ADSENSE_CLIENT")),
		Slot:   strings.TrimSpace(os.Getenv("ADSENSE_SLOT")),
	}
	if !adsenseClientPattern.MatchString(cfg.Client) {
		invalid = append(invalid, "ADSENSE_CLIENT")
	}
	if !adsenseSlotPattern.MatchString(cfg.Slot) {
		invalid = append(invalid, "ADSENSE_SLOT")
	}
	return cfg, invalid
}

// adsenseForPage returns what the page needs to show ads, or nil if they are off.
func adsenseForPage() *adsenseConfig {
	cfg, invalid := loadAdsense()
	if len(invalid) > 0 {
		return nil
	}
	return &cfg
}

// logAdsenseStatus tells the operator at startup why no ads are shown.
func logAdsenseStatus() {
	if _, invalid := loadAdsense(); len(invalid) > 0 {
		log.Printf("Ads are off, not set or invalid: %s", strings.Join(invalid, ", "))
	}
}

// adsTxtHandler names Google as the only seller of ads on this site. It needs
// just the account, because Google checks this file before there is an ad unit.
func adsTxtHandler(w http.ResponseWriter, r *http.Request) {
	cfg, _ := loadAdsense()
	if !adsenseClientPattern.MatchString(cfg.Client) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	// f08c47fec0942fa0 is Google's own ID, the same in every ads.txt
	fmt.Fprintf(w, "google.com, %s, DIRECT, f08c47fec0942fa0\n", strings.TrimPrefix(cfg.Client, "ca-"))
}
