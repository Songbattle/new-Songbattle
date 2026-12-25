package main

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestRefreshFailureWarnsOncePerOutage(t *testing.T) {
	warnings, failing := 0, true
	stubSpotify(t, func(r *http.Request) (int, string) {
		if strings.Contains(r.URL.Host, "discord") {
			warnings++
			return http.StatusNoContent, ""
		}
		if failing {
			return http.StatusBadRequest, `{"error":"invalid_grant"}`
		}
		return http.StatusOK, `{"access_token":"new","expires_in":3600}`
	})
	discordWebhookURL = "https://discord.example/hook"
	t.Chdir(t.TempDir()) // a successful refresh writes the token file

	fail := func() {
		for range 3 {
			if err := refreshGlobalToken(); err == nil {
				t.Fatal("refresh should fail")
			}
		}
	}
	setToken("old", "refresh", time.Now().Add(-time.Minute))
	fail()
	if warnings != 1 {
		t.Fatalf("warnings during first outage = %d, want 1", warnings)
	}
	failing = false
	if err := refreshGlobalToken(); err != nil {
		t.Fatal(err)
	}
	failing = true
	fail()
	if warnings != 2 {
		t.Fatalf("warnings after a second outage = %d, want 2", warnings)
	}
}
