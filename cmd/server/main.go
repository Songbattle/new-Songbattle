package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Version info set by build flags
var (
	GitCommit = "dev"
	BuildDate = "unknown"
	GitTag    = "" // Set when building from a release tag
)

func main() {
	// load .env file if present so local environment variables are available
	if _, err := os.Stat(".env"); err == nil {
		if err := loadDotEnv(".env"); err != nil {
			log.Printf("warning: could not load .env: %v", err)
		}
	}

	// assign globals from environment after possible .env load
	spotifyClientID = os.Getenv("SPOTIFY_CLIENT_ID")
	spotifyClientSecret = os.Getenv("SPOTIFY_CLIENT_SECRET")
	discordWebhookURL = os.Getenv("DISCORD_WEBHOOK_URL")
	initAdminConfig()
	logImprintStatus()
	logAdsenseStatus()
	// Load persisted token if available
	if err := loadTokenFromFile(); err != nil {
		log.Printf("Warning: could not load token from file: %v", err)
	} else if access, _, expiry := tokenSnapshot(); access != "" {
		log.Println("Token loaded successfully from persistent storage")
		// If token is already expired or about to expire, try to refresh it immediately
		if time.Now().Add(5 * time.Minute).After(expiry) {
			log.Println("Loaded token is expired or about to expire, refreshing...")
			if err := refreshGlobalToken(); err != nil {
				log.Printf("Failed to refresh token on startup: %v", err)
			} else {
				if err := saveTokenToFile(); err != nil {
					log.Printf("Failed to save refreshed token: %v", err)
				}
			}
		}
	}

	// Load the album banner for the start page
	loadedBanner, err := loadBannerStore(bannerFilePath)
	if err != nil {
		log.Printf("Warning: could not load the album banner: %v", err)
	}
	banner = loadedBanner

	// Load whether the battle of the day is on
	loadedDaily, err := loadDailySwitch(dailyFilePath)
	if err != nil {
		log.Printf("Warning: could not load the battle of the day setting: %v", err)
	}
	dailySetting = loadedDaily

	// Load the battle counts
	loadedStats, err := loadBattleStats(statsFilePath, time.Now())
	if err != nil {
		log.Printf("Warning: could not load battle stats, new counts won't be saved: %v", err)
	}
	stats = loadedStats

	// Load the featured artists for the start page
	loadedFeatured, err := loadFeaturedList(featuredFilePath)
	if err != nil {
		log.Printf("Warning: could not load featured artists, using the default list: %v", err)
	}
	featured = loadedFeatured

	// Start background token refresh routine
	startTokenRefreshRoutine()
	startSpotifyCacheSweeper()
	startRateLimitSweeper()

	// start results cleanup: remove files older than configured TTL every configured interval
	resultsDir := "./web/results"
	// defaults
	ttlDays := 30
	intervalHours := 24
	if v := os.Getenv("UPLOAD_TTL_DAYS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			ttlDays = n
		}
	}
	if v := os.Getenv("UPLOAD_CLEANUP_INTERVAL_HOURS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			intervalHours = n
		}
	}
	go startUploadsCleanup(resultsDir, time.Duration(ttlDays)*24*time.Hour, time.Duration(intervalHours)*time.Hour)

	addr := ":8080"
	// Admin area (Discord login) and admin-only Spotify connect (/login, /admin-callback)
	registerAdminRoutes(http.DefaultServeMux)
	proxies := loadTrustedProxies()
	http.HandleFunc("/api/config", cors(configHandler))
	http.HandleFunc("/api/generate-image", cors(imageLimit.limit(proxies, generateImageHandler)))
	http.HandleFunc("/api/version", cors(versionHandler))
	http.HandleFunc("/api/search", cors(searchLimit.limit(proxies, searchHandler)))
	http.HandleFunc("/api/featured", cors(featuredHandler))
	http.HandleFunc("/api/albums/", cors(albumLimit.limit(proxies, albumTracksHandler)))
	http.HandleFunc("/api/token-status", cors(tokenStatusHandler))
	http.HandleFunc("/api/stats", cors(statsHandler))
	http.HandleFunc("/api/banner", cors(bannerHandler))
	http.HandleFunc("/api/daily", cors(dailyHandler))
	http.HandleFunc("/api/imprint", imprintLimit.limit(proxies, imprintHandler))

	// serve result images (single files only, no listing)
	http.Handle("/results/", resultsHandler("./web/results"))

	// share pages with link preview tags for result images
	http.HandleFunc("/s/", sharePageHandler)

	// Chrome Private Prefetch Proxy traffic advice
	http.HandleFunc("/.well-known/traffic-advice", trafficAdviceHandler)

	http.HandleFunc("/imprint", imprintPageHandler)

	http.HandleFunc("/ads.txt", adsTxtHandler)

	// static files - serve built React app from web/dist with SPA fallback
	http.HandleFunc("/", spaHandler)

	log.Printf("Server starting on %s", addr)
	if err := http.ListenAndServe(addr, nil); err != nil {
		log.Fatal(err)
	}
}

// --- Helpers ---
func writeJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func cors(h func(http.ResponseWriter, *http.Request)) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin == "" {
			origin = "*"
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		w.Header().Set("Access-Control-Allow-Methods", "GET,POST,OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		h(w, r)
	}
}

// --- Mock / Partial Spotify integration ---
var (
	spotifyClientID     string
	spotifyClientSecret string
	spotifyRedirect     string
	globalAccessToken   string
	globalRefreshToken  string
	globalTokenExpiry   time.Time
	// globalAuthorizedAt is when the admin last authorized Spotify. Spotify
	// refresh tokens expire a fixed time after authorization (see
	// refresh_lifetime.go). Zero means unknown (token from before tracking).
	globalAuthorizedAt time.Time
	discordWebhookURL  string

	// tokenMu guards the global* token fields above.
	tokenMu sync.RWMutex
	// refreshMu serializes refresh requests so concurrent callers don't race.
	refreshMu sync.Mutex
	// refreshFailureNotified is set once the admin was warned about a failing
	// token refresh, and cleared by setToken.
	refreshFailureNotified atomic.Bool
)

// tokenStillValid reports whether the current access token has not expired yet.
func tokenStillValid() bool {
	access, _, expiry := tokenSnapshot()
	return access != "" && time.Now().Before(expiry)
}

// tokenSnapshot returns a consistent copy of the current token state.
func tokenSnapshot() (access, refresh string, expiry time.Time) {
	tokenMu.RLock()
	defer tokenMu.RUnlock()
	return globalAccessToken, globalRefreshToken, globalTokenExpiry
}

// setToken updates the token state. An empty refresh token keeps the old one.
func setToken(access, refresh string, expiry time.Time) {
	tokenMu.Lock()
	defer tokenMu.Unlock()
	globalAccessToken = access
	if refresh != "" {
		globalRefreshToken = refresh
	}
	globalTokenExpiry = expiry
	refreshFailureNotified.Store(false)
}

// TokenData represents the structure for persisting tokens
type TokenData struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	Expiry       time.Time `json:"expiry"`
	// AuthorizedAt is when Spotify was (re)connected; omitted if unknown.
	AuthorizedAt *time.Time `json:"authorized_at,omitempty"`
}

const tokenFilePath = "./data/spotify_token.json"

// loadTokenFromFile loads the stored token from disk
func loadTokenFromFile() error {
	data, err := os.ReadFile(tokenFilePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // No token file yet, that's ok
		}
		return err
	}

	var tokenData TokenData
	if err := json.Unmarshal(data, &tokenData); err != nil {
		return err
	}

	// Only load if token is still valid or can be refreshed
	if tokenData.RefreshToken != "" {
		setToken(tokenData.AccessToken, tokenData.RefreshToken, tokenData.Expiry)
		if tokenData.AuthorizedAt != nil {
			setAuthorizedAt(*tokenData.AuthorizedAt)
		}
		log.Printf("Token loaded from file. Expiry: %s", tokenData.Expiry.Format(time.RFC3339))
		return nil
	}

	return nil
}

// saveTokenToFile saves the current token to disk
func saveTokenToFile() error {
	access, refresh, expiry := tokenSnapshot()
	if access == "" || refresh == "" {
		return nil // Nothing to save
	}

	tokenData := TokenData{
		AccessToken:  access,
		RefreshToken: refresh,
		Expiry:       expiry,
	}
	if at := authorizedAt(); !at.IsZero() {
		tokenData.AuthorizedAt = &at
	}

	data, err := json.MarshalIndent(tokenData, "", "  ")
	if err != nil {
		return err
	}

	// Create directory if it doesn't exist
	if err := os.MkdirAll(filepath.Dir(tokenFilePath), 0755); err != nil {
		return err
	}

	if err := os.WriteFile(tokenFilePath, data, 0600); err != nil {
		return err
	}

	log.Printf("Token saved to file")
	return nil
}

// startTokenRefreshRoutine starts a background goroutine that periodically checks and refreshes the token
func startTokenRefreshRoutine() {
	go func() {
		for {
			// Check every minute
			time.Sleep(1 * time.Minute)

			access, refresh, expiry := tokenSnapshot()
			if access == "" || refresh == "" {
				continue
			}

			checkRefreshTokenExpiryWarning()

			// Refresh if token expires in less than 5 minutes
			if time.Now().Add(5 * time.Minute).After(expiry) {
				log.Println("Token is about to expire, refreshing...")
				if err := refreshGlobalToken(); err != nil {
					log.Printf("Failed to refresh token in background: %v", err)
				} else {
					// Save the refreshed token
					if err := saveTokenToFile(); err != nil {
						log.Printf("Failed to save refreshed token: %v", err)
					}
				}
			}
		}
	}()
	log.Println("Token refresh routine started")
}

// adminLoginHandler initiates Spotify OAuth for server-side token management
// Only reachable for signed-in admins (see registerAdminRoutes). Refuses while
// the current token still works and the refresh token isn't close to expiring
// (see canReconnect), so a working connection isn't replaced by accident.
func adminLoginHandler(w http.ResponseWriter, r *http.Request) {
	if !canReconnect() {
		http.Redirect(w, r, "/admin?error=token_valid", http.StatusFound)
		return
	}

	if spotifyClientID == "" {
		writeJSON(w, http.StatusOK, map[string]interface{}{"mock": true, "message": "No Spotify creds set; using mock mode"})
		return
	}

	state := randomToken()
	setCookie(w, r, spotifyStateCookie, state, "/admin-callback", oauthStateLifetime)

	redirectURL := baseURL(r) + "/admin-callback"
	scopes := "user-read-private user-read-email user-library-read"
	q := url.Values{
		"response_type": {"code"},
		"client_id":     {spotifyClientID},
		"scope":         {scopes},
		"redirect_uri":  {redirectURL},
		"state":         {state},
		"show_dialog":   {"true"},
	}
	http.Redirect(w, r, "https://accounts.spotify.com/authorize?"+q.Encode(), http.StatusFound)
}

// tokenStatusHandler returns whether the server has a valid token
func tokenStatusHandler(w http.ResponseWriter, r *http.Request) {
	access, _, expiry := tokenSnapshot()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"hasToken": access != "" && time.Now().Before(expiry),
		"expiry":   expiry.Format(time.RFC3339),
	})
}

// refreshGlobalToken refreshes the global Spotify access token
func refreshGlobalToken() error {
	refreshMu.Lock()
	defer refreshMu.Unlock()

	_, refreshToken, _ := tokenSnapshot()
	if refreshToken == "" {
		return fmt.Errorf("no refresh token available")
	}

	form := urlEncodeForm(map[string]string{
		"grant_type":    "refresh_token",
		"refresh_token": refreshToken,
	})
	
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, "https://accounts.spotify.com/api/token", strings.NewReader(form))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(spotifyClientID, spotifyClientSecret)
	
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		// The background routine retries every minute, so only warn once until
		// a token works again.
		if refreshFailureNotified.CompareAndSwap(false, true) {
			notifyDiscordTokenExpired()
		}
		return fmt.Errorf("token refresh failed: %s", string(body))
	}
	
	var data map[string]interface{}
	if err := json.Unmarshal(body, &data); err != nil {
		return err
	}
	
	accessToken, _ := data["access_token"].(string)
	expiresIn, _ := data["expires_in"].(float64)
	// Spotify may rotate the refresh token; setToken keeps the old one if empty.
	newRefreshToken, _ := data["refresh_token"].(string)

	if accessToken == "" {
		return fmt.Errorf("token refresh failed: no access token in response")
	}
	expiry := time.Now().Add(time.Duration(expiresIn) * time.Second)
	setToken(accessToken, newRefreshToken, expiry)
	log.Printf("Token refreshed successfully, expires at %s", expiry.Format(time.RFC3339))

	// Save refreshed token to file
	if err := saveTokenToFile(); err != nil {
		log.Printf("Failed to save refreshed token to file: %v", err)
	}

	return nil
}

// getValidToken returns a valid access token, refreshing if necessary
func getValidToken() (string, error) {
	access, _, expiry := tokenSnapshot()
	if access == "" {
		return "", fmt.Errorf("no token available")
	}

	// Refresh if token expires in less than 5 minutes
	if time.Now().Add(5 * time.Minute).After(expiry) {
		if err := refreshGlobalToken(); err != nil {
			return "", err
		}
		access, _, _ = tokenSnapshot()
	}

	return access, nil
}

// notifyDiscordTokenExpired sends a notification to Discord when token expires
func notifyDiscordTokenExpired() {
	if discordWebhookURL == "" {
		return
	}
	
	message := map[string]interface{}{
		"content": "⚠️ Spotify token has expired and could not be refreshed. Please re-authenticate at /admin",
	}
	
	jsonData, _ := json.Marshal(message)
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, discordWebhookURL, strings.NewReader(string(jsonData)))
	req.Header.Set("Content-Type", "application/json")
	
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Printf("Failed to send Discord notification: %v", err)
		return
	}
	defer resp.Body.Close()
	
	if resp.StatusCode >= 400 {
		log.Printf("Discord webhook returned error: %d", resp.StatusCode)
	} else {
		log.Println("Discord notification sent successfully")
	}
}

// notifyDiscordTokenSuccess sends a notification to Discord when new token is acquired
func notifyDiscordTokenSuccess(expiryTime time.Time) {
	if discordWebhookURL == "" {
		return
	}
	
	message := map[string]interface{}{
		"content": fmt.Sprintf("✅ New Spotify token acquired successfully. Expires at %s", expiryTime.Format(time.RFC3339)),
	}
	
	jsonData, _ := json.Marshal(message)
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, discordWebhookURL, strings.NewReader(string(jsonData)))
	req.Header.Set("Content-Type", "application/json")
	
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Printf("Failed to send Discord notification: %v", err)
		return
	}
	defer resp.Body.Close()
	
	if resp.StatusCode >= 400 {
		log.Printf("Discord webhook returned error: %d", resp.StatusCode)
	} else {
		log.Println("Discord notification sent successfully")
	}
}

// notifyDiscordRateLimit sends a notification to Discord when Spotify rate limit is hit
func notifyDiscordRateLimit() {
	if discordWebhookURL == "" {
		return
	}
	
	message := map[string]interface{}{
		"content": "🚨 Spotify API rate limit (429) encountered. Please wait before making more requests.",
	}
	
	jsonData, _ := json.Marshal(message)
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, discordWebhookURL, strings.NewReader(string(jsonData)))
	req.Header.Set("Content-Type", "application/json")
	
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Printf("Failed to send Discord notification: %v", err)
		return
	}
	defer resp.Body.Close()
	
	if resp.StatusCode >= 400 {
		log.Printf("Discord webhook returned error: %d", resp.StatusCode)
	} else {
		log.Println("Discord notification sent successfully")
	}
}

// notifyDiscordError sends a notification to Discord for general API errors
func notifyDiscordError(endpoint string, statusCode int, errorMsg string) {
	if discordWebhookURL == "" {
		return
	}
	
	message := map[string]interface{}{
		"content": fmt.Sprintf("❌ Spotify API error at %s: HTTP %d - %s", endpoint, statusCode, errorMsg),
	}
	
	jsonData, _ := json.Marshal(message)
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, discordWebhookURL, strings.NewReader(string(jsonData)))
	req.Header.Set("Content-Type", "application/json")
	
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Printf("Failed to send Discord notification: %v", err)
		return
	}
	defer resp.Body.Close()
	
	if resp.StatusCode >= 400 {
		log.Printf("Discord webhook returned error: %d", resp.StatusCode)
	} else {
		log.Println("Discord notification sent successfully")
	}
}

// notifyDiscordImageGenerated sends a notification to Discord when an image is generated
func notifyDiscordImageGenerated(title string, itemCount int, imageURL string, r *http.Request) {
	if discordWebhookURL == "" {
		return
	}
	
	// Build full URL
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	fullURL := fmt.Sprintf("%s://%s%s", scheme, r.Host, imageURL)
	
	message := map[string]interface{}{
		"content": fmt.Sprintf("🎨 New ranking image generated!\n**Title:** %s\n**Items:** %d\n**URL:** %s", title, itemCount, fullURL),
		"embeds": []map[string]interface{}{
			{
				"title":       title,
				"description": fmt.Sprintf("Ranking with %d items", itemCount),
				"color":       3447003, // Blue color
				"image": map[string]string{
					"url": fullURL,
				},
				"timestamp": time.Now().Format(time.RFC3339),
			},
		},
	}
	
	jsonData, _ := json.Marshal(message)
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, discordWebhookURL, strings.NewReader(string(jsonData)))
	req.Header.Set("Content-Type", "application/json")
	
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Printf("Failed to send Discord notification: %v", err)
		return
	}
	defer resp.Body.Close()
	
	if resp.StatusCode >= 400 {
		log.Printf("Discord webhook returned error: %d", resp.StatusCode)
	} else {
		log.Println("Discord notification sent successfully for image generation")
	}
}

// adminCallbackHandler handles OAuth callback and stores token server-side
func adminCallbackHandler(w http.ResponseWriter, r *http.Request) {
	if spotifyClientID == "" || spotifyClientSecret == "" {
		setToken("mock-token", "", time.Now().Add(24*time.Hour))
		http.Redirect(w, r, "/admin?spotify=success", http.StatusFound)
		return
	}

	stateOK := checkState(r, spotifyStateCookie)
	clearCookie(w, r, spotifyStateCookie, "/admin-callback")
	if !stateOK {
		http.Redirect(w, r, "/admin?error=invalid_state", http.StatusFound)
		return
	}

	code := r.URL.Query().Get("code")
	if code == "" {
		http.Redirect(w, r, "/admin?error=spotify_cancelled", http.StatusFound)
		return
	}

	redirectURL := baseURL(r) + "/admin-callback"
	
	// Exchange code for token
	form := urlEncodeForm(map[string]string{
		"grant_type":   "authorization_code",
		"code":         code,
		"redirect_uri": redirectURL,
	})
	
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, "https://accounts.spotify.com/api/token", strings.NewReader(form))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(spotifyClientID, spotifyClientSecret)
	
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer resp.Body.Close()
	
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		log.Printf("Spotify token exchange failed: HTTP %d: %s", resp.StatusCode, body)
		http.Redirect(w, r, "/admin?error=spotify_failed", http.StatusFound)
		return
	}

	var data map[string]interface{}
	if err := json.Unmarshal(body, &data); err != nil {
		http.Redirect(w, r, "/admin?error=spotify_failed", http.StatusFound)
		return
	}

	accessToken, _ := data["access_token"].(string)
	refreshToken, _ := data["refresh_token"].(string)
	expiresIn, _ := data["expires_in"].(float64)

	if accessToken == "" {
		http.Redirect(w, r, "/admin?error=spotify_failed", http.StatusFound)
		return
	}
	expiry := time.Now().Add(time.Duration(expiresIn) * time.Second)
	setToken(accessToken, refreshToken, expiry)
	setAuthorizedAt(time.Now())
	resetRefreshTokenWarnings()
	log.Printf("Server token acquired successfully, expires at %s", expiry.Format(time.RFC3339))
	go notifyDiscordTokenSuccess(expiry)

	// Save token to file for persistence
	if err := saveTokenToFile(); err != nil {
		log.Printf("Failed to save token to file: %v", err)
	}

	http.Redirect(w, r, "/admin?spotify=success", http.StatusFound)
}

func searchHandler(w http.ResponseWriter, r *http.Request) {
	// If client supplies a full `next` or `previous` URL (Spotify absolute URL), proxy it server-side
	if nxt := r.URL.Query().Get("next"); nxt != "" {
		if !isSpotifySearchURL(nxt) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid next url"})
			return
		}
		token, err := getValidToken()
		if err == nil {
			req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, nxt, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			otherSpotifyRequests.Add(1)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)
			w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
			w.WriteHeader(resp.StatusCode)
			w.Write(body)
		}
		return
	}
	if prev := r.URL.Query().Get("previous"); prev != "" {
		if !isSpotifySearchURL(prev) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid previous url"})
			return
		}
		token, err := getValidToken()
		if err == nil {
			req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, prev, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			otherSpotifyRequests.Add(1)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)
			w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
			w.WriteHeader(resp.StatusCode)
			w.Write(body)
		}
		return
	}
	// album search
	q := r.URL.Query().Get("album")
	searchType := "album"
	if q == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing album query"})
		return
	}
	// support pagination params
	offset := 0
	limit := 10
	if of := r.URL.Query().Get("offset"); of != "" {
		fmt.Sscanf(of, "%d", &offset)
	}
	if lm := r.URL.Query().Get("limit"); lm != "" {
		fmt.Sscanf(lm, "%d", &limit)
	}

	if spotifyClientID == "" || spotifyClientSecret == "" {
		// return mock albums with paging and images
		total := 50
		items := []map[string]interface{}{}
		start := offset + 1
		end := offset + limit
		if end > total {
			end = total
		}
		for i := start; i <= end; i++ {
			id := fmt.Sprintf("%s%d", searchType[:3], i)
			// mock total_tracks between 8 and 15
			tt := 8 + ((i - start) % 8)
			items = append(items, map[string]interface{}{"id": id, "name": fmt.Sprintf("%s — Album %d", q, i), "artists": []map[string]string{{"name": "Mock Artist"}}, "images": []map[string]string{{"url": fmt.Sprintf("https://picsum.photos/seed/%s-%d/80", q, i)}}, "total_tracks": tt})
		}
		// compute next/previous as relative API URLs
		var nextURL *string = nil
		var prevURL *string = nil
		if offset+limit < total {
			n := fmt.Sprintf("/api/search?%s=%s&offset=%d&limit=%d", searchType, urlEncode(q), offset+limit, limit)
			nextURL = &n
		}
		if offset-limit >= 0 {
			p := fmt.Sprintf("/api/search?%s=%s&offset=%d&limit=%d", searchType, urlEncode(q), offset-limit, limit)
			prevURL = &p
		}
		albums := map[string]interface{}{"items": items, "total": total, "limit": limit, "offset": offset}
		if nextURL != nil {
			albums["next"] = *nextURL
		} else {
			albums["next"] = nil
		}
		if prevURL != nil {
			albums["previous"] = *prevURL
		} else {
			albums["previous"] = nil
		}
		// return under albums key for compatibility; frontend filters fields
		resp := map[string]interface{}{"albums": albums}
		writeJSON(w, http.StatusOK, resp)
		return
	}
	// Real Spotify search
	cacheKey := fmt.Sprintf("%d|%d|%s", offset, limit, strings.ToLower(strings.TrimSpace(q)))
	if body, ok := albumSearchCache.get(cacheKey); ok {
		w.Header().Set("Content-Type", "application/json")
		w.Write(body)
		return
	}
	token, err := getValidToken()
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "no valid token available"})
		return
	}
	
	apiURL := fmt.Sprintf("https://api.spotify.com/v1/search?q=%s&type=%s&limit=%d&offset=%d", urlEncode(q), searchType, limit, offset)
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, apiURL, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	albumSearchCache.countRequest()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(resp.Body)
	
	// Check for rate limit or errors
	if resp.StatusCode == 429 {
		notifyDiscordRateLimit()
	} else if resp.StatusCode >= 400 {
		notifyDiscordError("/api/search", resp.StatusCode, string(body))
	} else if resp.StatusCode == http.StatusOK && readErr == nil {
		albumSearchCache.put(cacheKey, body)
	}
	
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	w.Write(body)
}

func albumTracksHandler(w http.ResponseWriter, r *http.Request) {
	// Expect path /api/albums/{id}/tracks
	p := strings.TrimPrefix(r.URL.Path, "/api/albums/")
	metaOnly := !strings.HasSuffix(strings.Trim(p, "/"), "/tracks")
	id := strings.TrimSuffix(p, "/tracks")
	id = strings.Trim(id, "/")
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing album id"})
		return
	}
	// The ID becomes part of a Spotify URL requested with the server's token, so
	// it must not contain anything that could point to another endpoint.
	if !spotifyIDPattern.MatchString(id) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid album id"})
		return
	}
	if metaOnly {
		// /api/albums/{id}: metadata only, used for shared deep links
		if spotifyClientID == "" || spotifyClientSecret == "" {
			writeJSON(w, http.StatusOK, map[string]interface{}{"id": id, "name": "Mock Album " + id, "images": []interface{}{}})
			return
		}
		proxySpotify(w, spotifyAlbumURL(id), "/api/albums")
		return
	}
	if spotifyClientID == "" || spotifyClientSecret == "" {
		writeJSON(w, http.StatusOK, map[string]interface{}{"items": mockTracks(id, 6)})
		return
	}

	serveAlbumTracks(w, id)
}

// configHandler exposes small runtime config values from env: the share link,
// whether there is an imprint to link to and the public Turnstile key for it
func configHandler(w http.ResponseWriter, r *http.Request) {
	share := os.Getenv("SHARE_URL")
	if share == "" {
		// provide empty string instead of null for JS friendliness
		share = ""
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"share_url":          share,
		"imprint":            len(imprintMissing()) == 0,
		"turnstile_site_key": loadTurnstile().siteKey,
		"adsense":            adsenseForPage(),
	})
}

// versionHandler returns build version information
func versionHandler(w http.ResponseWriter, r *http.Request) {
	response := map[string]string{
		"commit": GitCommit,
		"date":   BuildDate,
	}
	if GitTag != "" {
		response["tag"] = GitTag
	}
	writeJSON(w, http.StatusOK, response)
}

// generateImageHandler generates a results image server-side
func generateImageHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	
	// The client only sends which album and the order of its track
	// IDs. Everything shown on the image (title, artist, cover, track names,
	// share URL) is looked up server-side, so nobody can generate an image
	// with made-up content.
	var req struct {
		Type     string   `json:"type"`
		ID       string   `json:"id"`
		TrackIDs []string `json:"trackIds"`
	}

	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	if req.Type == "" {
		req.Type = "album"
	}
	if req.Type != "album" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid type"})
		return
	}

	src, err := loadRankingSource(req.ID)
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, errSourceNotFound) {
			status = http.StatusNotFound
		} else if strings.HasPrefix(err.Error(), "invalid") {
			status = http.StatusBadRequest
		}
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	items, err := buildRankingItems(src, req.TrackIDs)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	// The frontend requests the image once, when a battle is finished.
	recordBattle()

	resultsDir := "./web/results"
	if err := os.MkdirAll(resultsDir, 0755); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot create results dir"})
		return
	}
	
	// Fetch the album cover (optional) and render the image
	var cover image.Image
	if src.CoverURL != "" && isSpotifyImageURL(src.CoverURL) {
		cover = fetchCoverImage(src.CoverURL)
	}
	img := renderResultImage(src.Title, src.Artist, items, cover, os.Getenv("SHARE_URL"))
	
	// Save to file
	// Generate filename: albumId_randomstring.png
	albumIDSafe := sanitizeFilename(req.ID)
	if albumIDSafe == "" {
		albumIDSafe = "unknown"
	}
	randomStr := generateRandomString(8)
	fn := fmt.Sprintf("%s_%s.png", albumIDSafe, randomStr)
	full := filepath.Join(resultsDir, fn)
	
	f, err := os.Create(full)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot create file"})
		return
	}
	defer f.Close()
	
	if err := png.Encode(f, img); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot encode image"})
		return
	}
	
	// Share page with Open Graph tags so link previews (Bluesky, X, ...) show the image
	id := strings.TrimSuffix(fn, ".png")
	top := ""
	if len(items) > 0 {
		top = items[0].Name
	}
	writeShareAssets(resultsDir, id, img, shareMeta{
		Title: src.Title, AlbumID: req.ID, Type: req.Type, Tracks: len(items), Top: top,
	})

	// Return relative URL (browser will use correct base)
	url := "/results/" + fn
	
	// Send Discord notification
	go notifyDiscordImageGenerated(src.Title, len(items), url, r)
	
	writeJSON(w, http.StatusOK, map[string]string{"url": url, "page": "/s/" + id})
}

// fetchCoverImage downloads and decodes the album cover. Returns nil on error.
func fetchCoverImage(coverURL string) image.Image {
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(coverURL)
	if err != nil {
		log.Printf("Failed to fetch cover image: %v", err)
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		log.Printf("Failed to fetch cover: HTTP %d", resp.StatusCode)
		return nil
	}
	img, _, err := image.Decode(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		log.Printf("Failed to decode cover image: %v", err)
		return nil
	}
	return img
}

// generateRandomString generates a cryptographically secure random hex string
func generateRandomString(length int) string {
	bytes := make([]byte, length/2+1)
	if _, err := rand.Read(bytes); err != nil {
		// Fallback to timestamp if crypto/rand fails
		return fmt.Sprintf("%x", time.Now().UnixNano())[:length]
	}
	return hex.EncodeToString(bytes)[:length]
}

// sanitizeFilename removes/replaces characters that are unsafe for filenames
func sanitizeFilename(s string) string {
	// Replace common unsafe characters with underscore
	replacer := strings.NewReplacer(
		"/", "_",
		"\\", "_",
		":", "_",
		"*", "_",
		"?", "_",
		"\"", "_",
		"<", "_",
		">", "_",
		"|", "_",
		" ", "_",
	)
	clean := replacer.Replace(s)
	// Limit length
	if len(clean) > 50 {
		clean = clean[:50]
	}
	return clean
}

// startUploadsCleanup starts a background goroutine that periodically
// deletes files in dir older than olderThan. It performs one immediate run
// and then repeats every interval.
func startUploadsCleanup(dir string, olderThan, interval time.Duration) {
	// perform initial cleanup
	cleanupUploadsOnce(dir, olderThan)
	if interval <= 0 {
		return
	}
	ticker := time.NewTicker(interval)
	go func() {
		for range ticker.C {
			cleanupUploadsOnce(dir, olderThan)
		}
	}()
}

func cleanupUploadsOnce(dir string, olderThan time.Duration) {
	// ensure dir exists
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		log.Printf("cleanup: cannot read upload dir: %v", err)
		return
	}
	now := time.Now()
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		p := filepath.Join(dir, e.Name())
		fi, err := os.Stat(p)
		if err != nil {
			continue
		}
		if now.Sub(fi.ModTime()) > olderThan {
			if err := os.Remove(p); err != nil {
				log.Printf("cleanup: failed to remove %s: %v", p, err)
			} else {
				log.Printf("cleanup: removed old upload %s", p)
			}
		}
	}
}

// --- small util functions ---
func urlEncode(s string) string {
	return url.QueryEscape(s)
}

func urlEncodeForm(m map[string]string) string {
	parts := []string{}
	for k, v := range m {
		parts = append(parts, fmt.Sprintf("%s=%s", k, url.QueryEscape(v)))
	}
	return strings.Join(parts, "&")
}

// loadDotEnv is a tiny .env loader: parses KEY=VALUE lines and sets env vars.
func loadDotEnv(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	lines := strings.Split(string(data), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		eq := strings.Index(line, "=")
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		val := strings.TrimSpace(line[eq+1:])
		// strip optional surrounding quotes
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		os.Setenv(key, val)
	}
	return nil
}

// spaHandler serves static files from web/dist and falls back to index.html for client-side routing
func spaHandler(w http.ResponseWriter, r *http.Request) {
	staticDir := "./web/dist"
	path := filepath.Join(staticDir, r.URL.Path)
	
	// Check if file exists
	fileInfo, err := os.Stat(path)
	if err == nil && !fileInfo.IsDir() {
		// File exists, serve it
		http.ServeFile(w, r, path)
		return
	}
	
	// Check if path is a directory with index.html
	if err == nil && fileInfo.IsDir() {
		indexPath := filepath.Join(path, "index.html")
		if _, err := os.Stat(indexPath); err == nil {
			http.ServeFile(w, r, indexPath)
			return
		}
	}
	
	// A missing file is a real 404. Answering with index.html makes crawlers
	// take the start page for e.g. /.well-known/ard.json.
	if isFilePath(r.URL.Path) {
		http.NotFound(w, r)
		return
	}

	// Fallback to index.html for SPA routing (except for /api and /results)
	if !strings.HasPrefix(r.URL.Path, "/api") && !strings.HasPrefix(r.URL.Path, "/results") {
		indexPath := filepath.Join(staticDir, "index.html")
		if _, err := os.Stat(indexPath); err == nil {
			http.ServeFile(w, r, indexPath)
			return
		}
	}
	
	// If nothing worked, return 404
	http.NotFound(w, r)
}

// isFilePath reports whether a URL path asks for a file rather than a page of
// the app: page paths such as /stats have no file extension.
func isFilePath(urlPath string) bool {
	return strings.HasPrefix(urlPath, "/.well-known/") || filepath.Ext(urlPath) != ""
}

// proxySpotify forwards a GET to the Spotify API with the stored token.
func proxySpotify(w http.ResponseWriter, apiURL, label string) {
	status, body, err := spotifyGet(context.Background(), apiURL)
	if errors.Is(err, errNoToken) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if status == 429 {
		notifyDiscordRateLimit()
	} else if status >= 400 {
		notifyDiscordError(label, status, string(body))
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(body)
}

// isSpotifySearchURL reports whether raw is a Spotify search URL. Clients may
// only page through search results: any other endpoint, such as /v1/me, would
// expose data of the Spotify account behind the server's token.
func isSpotifySearchURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && isSpotifyAPIURL(raw) && u.EscapedPath() == "/v1/search"
}

// isSpotifyAPIURL reports whether raw is an https URL on api.spotify.com.
// Requests to it carry the server's Spotify token, so anything else would leak
// the token to an arbitrary host.
func isSpotifyAPIURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return u.Scheme == "https" && u.Host == "api.spotify.com" && u.User == nil && strings.HasPrefix(u.Path, "/v1/")
}
