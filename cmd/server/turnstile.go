package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Cloudflare Turnstile checks in the visitor's browser whether it is a bot and
// gives the page a token, which the server has to verify.
// https://developers.cloudflare.com/turnstile/get-started/server-side-validation/

const (
	turnstileMaxToken = 2048
	turnstileAction   = "imprint" // set by the page when it renders the widget
)

// Overridable in tests.
var turnstileVerifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

// errTurnstileRejected means Cloudflare did not accept the visitor's token.
var errTurnstileRejected = errors.New("turnstile token rejected")

type turnstileConfig struct {
	siteKey, secretKey string
	hostname           string // from PUBLIC_URL, the only host tokens are accepted from
}

func loadTurnstile() turnstileConfig {
	var hostname string
	if u, err := url.Parse(strings.TrimSpace(os.Getenv("PUBLIC_URL"))); err == nil {
		hostname = u.Hostname()
	}
	return turnstileConfig{
		hostname:  hostname,
		siteKey:   strings.TrimSpace(os.Getenv("TURNSTILE_SITE_KEY")),
		secretKey: strings.TrimSpace(os.Getenv("TURNSTILE_SECRET_KEY")),
	}
}

// enabled is also true if only one key is set: the operator wants the check, so
// a missing key must not silently turn it off.
func (c turnstileConfig) enabled() bool { return c.siteKey != "" || c.secretKey != "" }

func (c turnstileConfig) missing() []string {
	var keys []string
	if c.enabled() && c.siteKey == "" {
		keys = append(keys, "TURNSTILE_SITE_KEY")
	}
	if c.enabled() && c.secretKey == "" {
		keys = append(keys, "TURNSTILE_SECRET_KEY")
	}
	if c.enabled() && c.hostname == "" {
		keys = append(keys, "PUBLIC_URL")
	}
	return keys
}

// verify returns nil for a valid token, errTurnstileRejected for a bad one and
// another error if the check itself failed. The visitor's IP address is not sent.
func (c turnstileConfig) verify(ctx context.Context, token string) error {
	if token == "" || len(token) > turnstileMaxToken {
		return errTurnstileRejected
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	form := url.Values{"secret": {c.secretKey}, "response": {token}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, turnstileVerifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var result struct {
		Success    bool     `json:"success"`
		Action     string   `json:"action"`
		Hostname   string   `json:"hostname"`
		ErrorCodes []string `json:"error-codes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return fmt.Errorf("siteverify status %d: %w", resp.StatusCode, err)
	}
	if result.Success {
		// The token must come from this page, not from another use of the widget.
		// Logged, because a wrong PUBLIC_URL would lock everyone out.
		if result.Action != turnstileAction || !strings.EqualFold(result.Hostname, c.hostname) {
			log.Printf("Turnstile token rejected: action %q on host %q, want %q on %q",
				result.Action, result.Hostname, turnstileAction, c.hostname)
			return errTurnstileRejected
		}
		return nil
	}
	for _, code := range result.ErrorCodes {
		// Anything else, such as a wrong secret, is not the visitor's fault.
		if code != "invalid-input-response" && code != "timeout-or-duplicate" {
			return fmt.Errorf("siteverify: %s", strings.Join(result.ErrorCodes, ", "))
		}
	}
	return errTurnstileRejected
}
