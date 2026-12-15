package main

// Spotify refresh tokens expire a fixed 180 days after the user authorized the
// app; refreshing the access token does not extend that. Spotify does not
// return this expiry in the token response, so we record the authorization time
// ourselves and derive the expiry from it.
// https://developer.spotify.com/blog/2026-06-18-refresh-token-expiration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"
)

const (
	refreshTokenLifetime = 180 * 24 * time.Hour
	// reconnectWindow: how long before the refresh token expires the admin may
	// reconnect Spotify although the current token still works.
	reconnectWindow = 14 * 24 * time.Hour
)

// Discord warnings are sent once per threshold (per process).
var (
	refreshWarnThresholds = []time.Duration{14 * 24 * time.Hour, 3 * 24 * time.Hour}
	refreshWarnMu         sync.Mutex
	refreshWarnSent       = map[time.Duration]bool{}
)

func authorizedAt() time.Time {
	tokenMu.RLock()
	defer tokenMu.RUnlock()
	return globalAuthorizedAt
}

func setAuthorizedAt(t time.Time) {
	tokenMu.Lock()
	defer tokenMu.Unlock()
	globalAuthorizedAt = t
}

// refreshTokenExpiry returns when the stored refresh token expires, and false
// if that is unknown (no refresh token or no recorded authorization time).
func refreshTokenExpiry() (time.Time, bool) {
	_, refresh, _ := tokenSnapshot()
	at := authorizedAt()
	if refresh == "" || at.IsZero() {
		return time.Time{}, false
	}
	return at.Add(refreshTokenLifetime), true
}

// canReconnect reports whether the admin may replace the Spotify connection:
// when the current token doesn't work, when the refresh token's expiry is
// unknown (reconnecting is the only way to start tracking it), or when it
// expires within reconnectWindow.
func canReconnect() bool {
	if !tokenStillValid() {
		return true
	}
	exp, ok := refreshTokenExpiry()
	if !ok {
		return true
	}
	return time.Until(exp) <= reconnectWindow
}

func resetRefreshTokenWarnings() {
	refreshWarnMu.Lock()
	defer refreshWarnMu.Unlock()
	refreshWarnSent = map[time.Duration]bool{}
}

// checkRefreshTokenExpiryWarning sends a Discord message when the refresh token
// gets close to expiring. Called from the background refresh routine.
func checkRefreshTokenExpiryWarning() {
	exp, ok := refreshTokenExpiry()
	if !ok {
		return
	}
	left := time.Until(exp)
	refreshWarnMu.Lock()
	var hit time.Duration
	for _, th := range refreshWarnThresholds {
		if left <= th && !refreshWarnSent[th] {
			hit = th
		}
	}
	if hit == 0 {
		refreshWarnMu.Unlock()
		return
	}
	// Mark this and all larger thresholds as sent so a restart close to expiry
	// sends only one message.
	for _, th := range refreshWarnThresholds {
		if th >= hit {
			refreshWarnSent[th] = true
		}
	}
	refreshWarnMu.Unlock()

	days := int(left.Hours() / 24)
	msg := fmt.Sprintf("⏳ Spotify refresh token expires in %d day(s) (%s). Reconnect Spotify at /admin before then.", days, exp.Format("2006-01-02"))
	if left <= 0 {
		msg = "⚠️ Spotify refresh token has expired. Reconnect Spotify at /admin."
	}
	log.Println(msg)
	go notifyDiscord(msg)
}

// notifyDiscord posts a plain text message to the configured webhook.
func notifyDiscord(content string) {
	if discordWebhookURL == "" {
		return
	}
	body, _ := json.Marshal(map[string]string{"content": content})
	resp, err := httpClient.Post(discordWebhookURL, "application/json", bytes.NewReader(body))
	if err != nil {
		log.Printf("Failed to send Discord notification: %v", err)
		return
	}
	resp.Body.Close()
	if resp.StatusCode >= 400 {
		log.Printf("Discord webhook returned error: %d", resp.StatusCode)
	}
}
