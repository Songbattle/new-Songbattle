package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAdsense(t *testing.T) {
	const client, slot = "ca-pub-1234567890123456", "1234567890"
	const adsTxt = "google.com, pub-1234567890123456, DIRECT, f08c47fec0942fa0\n"
	tests := []struct {
		name, client, slot string
		on                 bool
		adsTxt             string // empty: 404
	}{
		{"not set", "", "", false, ""},
		{"complete", " " + client + " ", slot, true, adsTxt},
		{"only the account", client, "", false, adsTxt},
		{"only the ad unit", "", slot, false, ""},
		{"account without ca-", "pub-1234567890123456", slot, false, ""},
		{"line break in the account", client + "\nevil.com", slot, false, ""},
		{"ad unit is not a number", client, "abc", false, adsTxt},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("ADSENSE_CLIENT", tt.client)
			t.Setenv("ADSENSE_SLOT", tt.slot)

			rec := httptest.NewRecorder()
			configHandler(rec, httptest.NewRequest(http.MethodGet, "/api/config", nil))
			var cfg struct {
				Adsense *adsenseConfig `json:"adsense"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &cfg); err != nil {
				t.Fatal(err)
			}
			if (cfg.Adsense != nil) != tt.on {
				t.Errorf("adsense = %+v, want on = %v", cfg.Adsense, tt.on)
			}
			if tt.on && *cfg.Adsense != (adsenseConfig{client, slot}) {
				t.Errorf("adsense = %+v", *cfg.Adsense)
			}

			rec = httptest.NewRecorder()
			adsTxtHandler(rec, httptest.NewRequest(http.MethodGet, "/ads.txt", nil))
			if tt.adsTxt == "" {
				if rec.Code != http.StatusNotFound {
					t.Errorf("ads.txt status = %d, want 404", rec.Code)
				}
			} else if rec.Code != http.StatusOK || rec.Body.String() != tt.adsTxt {
				t.Errorf("ads.txt = %d %q", rec.Code, rec.Body.String())
			}
		})
	}
}
