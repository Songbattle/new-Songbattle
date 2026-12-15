package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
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
	"time"

	"golang.org/x/image/font"
	"golang.org/x/image/font/inconsolata"
	"golang.org/x/image/math/fixed"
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

	// Start background token refresh routine
	startTokenRefreshRoutine()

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
	http.HandleFunc("/api/config", cors(configHandler))
	http.HandleFunc("/api/generate-image", cors(generateImageHandler))
	http.HandleFunc("/api/version", cors(versionHandler))
	http.HandleFunc("/api/search", cors(searchHandler))
	http.HandleFunc("/api/albums/", cors(albumTracksHandler))
	http.HandleFunc("/api/playlists/", cors(playlistTracksHandler))
	http.HandleFunc("/api/token-status", cors(tokenStatusHandler))

	// serve result images
	http.Handle("/results/", http.StripPrefix("/results/", http.FileServer(http.Dir("./web/results"))))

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
	scopes := "user-read-private user-read-email playlist-read-private playlist-read-collaborative user-library-read"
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
		// Token refresh failed - notify Discord
		notifyDiscordTokenExpired()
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
		if !isSpotifyAPIURL(nxt) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid next url"})
			return
		}
		token, err := getValidToken()
		if err == nil {
			req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, nxt, nil)
			req.Header.Set("Authorization", "Bearer "+token)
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
		if !isSpotifyAPIURL(prev) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid previous url"})
			return
		}
		token, err := getValidToken()
		if err == nil {
			req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, prev, nil)
			req.Header.Set("Authorization", "Bearer "+token)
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
	// support album or playlist search
	q := r.URL.Query().Get("album")
	searchType := "album"
	if q == "" {
		q = r.URL.Query().Get("playlist")
		if q != "" {
			searchType = "playlist"
		}
	}
	if q == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing album or playlist query"})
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
		// return mock albums or playlists with paging and images
		total := 50
		items := []map[string]interface{}{}
		start := offset + 1
		end := offset + limit
		if end > total {
			end = total
		}
		for i := start; i <= end; i++ {
			id := fmt.Sprintf("%s%d", searchType[:3], i)
			if searchType == "album" {
				// mock total_tracks between 8 and 15
				tt := 8 + ((i - start) % 8)
				items = append(items, map[string]interface{}{"id": id, "name": fmt.Sprintf("%s — Album %d", q, i), "artists": []map[string]string{{"name": "Mock Artist"}}, "images": []map[string]string{{"url": fmt.Sprintf("https://picsum.photos/seed/%s-%d/80", q, i)}}, "total_tracks": tt})
			} else {
				// playlist mock: include owner and images
				items = append(items, map[string]interface{}{"id": id, "name": fmt.Sprintf("%s — Playlist %d", q, i), "owner": map[string]string{"display_name": "Mock User"}, "images": []map[string]string{{"url": fmt.Sprintf("https://picsum.photos/seed/%s-pl-%d/80", q, i)}}, "tracks": map[string]int{"total": 15}})
			}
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
	token, err := getValidToken()
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "no valid token available"})
		return
	}
	
	apiURL := fmt.Sprintf("https://api.spotify.com/v1/search?q=%s&type=%s&limit=%d&offset=%d", urlEncode(q), searchType, limit, offset)
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, apiURL, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	
	// Check for rate limit or errors
	if resp.StatusCode == 429 {
		notifyDiscordRateLimit()
	} else if resp.StatusCode >= 400 {
		notifyDiscordError("/api/search", resp.StatusCode, string(body))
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
	if metaOnly {
		// /api/albums/{id}: metadata only, used for shared deep links
		if spotifyClientID == "" || spotifyClientSecret == "" {
			writeJSON(w, http.StatusOK, map[string]interface{}{"id": id, "name": "Mock Album " + id, "images": []interface{}{}})
			return
		}
		proxySpotify(w, fmt.Sprintf("https://api.spotify.com/v1/albums/%s", id), "/api/albums")
		return
	}
	if spotifyClientID == "" || spotifyClientSecret == "" {
		// Mock tracks
		tracks := []map[string]interface{}{}
		for i := 1; i <= 6; i++ {
			tracks = append(tracks, map[string]interface{}{"id": fmt.Sprintf("%s-tr%d", id, i), "name": fmt.Sprintf("Track %d", i), "duration_ms": 180000 + i*1000})
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"items": tracks})
		return
	}
	
	token, err := getValidToken()
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "no valid token available"})
		return
	}
	
	apiURL := fmt.Sprintf("https://api.spotify.com/v1/albums/%s/tracks", id)
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, apiURL, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	
	// Check for rate limit or errors
	if resp.StatusCode == 429 {
		notifyDiscordRateLimit()
	} else if resp.StatusCode >= 400 {
		notifyDiscordError("/api/albums/tracks", resp.StatusCode, string(body))
	}
	
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	w.Write(body)
}

func playlistTracksHandler(w http.ResponseWriter, r *http.Request) {
	// Expect path /api/playlists/{id}/tracks
	p := strings.TrimPrefix(r.URL.Path, "/api/playlists/")
	metaOnly := !strings.HasSuffix(strings.Trim(p, "/"), "/tracks")
	id := strings.TrimSuffix(p, "/tracks")
	id = strings.Trim(id, "/")
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing playlist id"})
		return
	}
	if metaOnly {
		// /api/playlists/{id}: metadata only, used for shared deep links
		if spotifyClientID == "" || spotifyClientSecret == "" {
			writeJSON(w, http.StatusOK, map[string]interface{}{"id": id, "name": "Mock Playlist " + id, "images": []interface{}{}})
			return
		}
		proxySpotify(w, fmt.Sprintf("https://api.spotify.com/v1/playlists/%s", id), "/api/playlists")
		return
	}
	if spotifyClientID == "" || spotifyClientSecret == "" {
		// Mock tracks
		tracks := []map[string]interface{}{}
		for i := 1; i <= 8; i++ {
			tracks = append(tracks, map[string]interface{}{"id": fmt.Sprintf("%s-tr%d", id, i), "name": fmt.Sprintf("Track %d", i), "duration_ms": 180000 + i*1000})
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"items": tracks})
		return
	}
	
	token, err := getValidToken()
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "no valid token available"})
		return
	}
	
	apiURL := fmt.Sprintf("https://api.spotify.com/v1/playlists/%s/tracks", id)
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, apiURL, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	
	// Check for rate limit or errors
	if resp.StatusCode == 429 {
		notifyDiscordRateLimit()
	} else if resp.StatusCode >= 400 {
		notifyDiscordError("/api/playlists/tracks", resp.StatusCode, string(body))
	}
	
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	w.Write(body)
}

// configHandler exposes small runtime config values (e.g. share link) from env
func configHandler(w http.ResponseWriter, r *http.Request) {
	share := os.Getenv("SHARE_URL")
	if share == "" {
		// provide empty string instead of null for JS friendliness
		share = ""
	}
	writeJSON(w, http.StatusOK, map[string]string{"share_url": share})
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
	
	var req struct {
		Title      string `json:"title"`
		AlbumID    string `json:"albumId"`
		Items      []struct {
			Rank  int    `json:"rank"`
			Name  string `json:"name"`
			Score int    `json:"score"`
		} `json:"items"`
		ShareURL   string `json:"shareUrl"`
		CoverImage string `json:"coverImage"`
	}
	
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	
	resultsDir := "./web/results"
	if err := os.MkdirAll(resultsDir, 0755); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot create results dir"})
		return
	}
	
	// Create image
	const width = 800
	lineHeight := 35
	titleHeight := 90
	coverSize := 120
	padding := 25
	coverPadding := 10  // Reduced padding between title and cover
	footerHeight := 60
	
	itemsHeight := len(req.Items) * lineHeight
	height := titleHeight + coverSize + itemsHeight + footerHeight + padding*6
	
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	
	// Background color (dark, similar to app)
	bgColor := color.RGBA{26, 29, 41, 255}
	draw.Draw(img, img.Bounds(), &image.Uniform{bgColor}, image.Point{}, draw.Src)
	
	// Fetch and draw cover image if provided
	if req.CoverImage != "" {
		resp, err := http.Get(req.CoverImage)
		if err == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				coverImg, _, err := image.Decode(resp.Body)
				if err == nil {
					// Draw cover image centered and scaled
					srcBounds := coverImg.Bounds()
					for y := 0; y < coverSize; y++ {
						for x := 0; x < coverSize; x++ {
							srcX := srcBounds.Min.X + (x * srcBounds.Dx() / coverSize)
							srcY := srcBounds.Min.Y + (y * srcBounds.Dy() / coverSize)
							img.Set(width/2-coverSize/2+x, titleHeight+coverPadding+y, coverImg.At(srcX, srcY))
						}
					}
				} else {
					log.Printf("Failed to decode cover image: %v", err)
				}
			} else {
				log.Printf("Failed to fetch cover: HTTP %d", resp.StatusCode)
			}
		} else {
			log.Printf("Failed to fetch cover image: %v", err)
		}
	}
	
	// Draw text
	textColor := color.RGBA{255, 255, 255, 255}
	subtitleColor := color.RGBA{180, 180, 180, 255}
	y := titleHeight - 50
	
	// Subtitle first (centered)
	subtitle := "My Favorite Ranking"
	addLabel(img, width/2-len(subtitle)*4, y, subtitle, subtitleColor)
	
	// Title below (centered)
	y += 30
	addLabel(img, width/2-len(req.Title)*4, y, req.Title, textColor)
	
	// Items (centered, without points)
	y = titleHeight + coverSize + coverPadding + padding
	for _, item := range req.Items {
		text := fmt.Sprintf("%d. %s", item.Rank, item.Name)
		if len(text) > 90 {
			text = text[:87] + "..."
		}
		// Center the text
		textWidth := len(text) * 8 // inconsolata.Regular8x16 is ~8px wide per char
		addLabel(img, width/2-textWidth/2, y, text, textColor)
		y += lineHeight
	}
	
	// Footer (share URL, centered)
	if req.ShareURL != "" {
		y += padding
		urlWidth := len(req.ShareURL) * 7
		addLabel(img, width/2-urlWidth/2, y, req.ShareURL, color.RGBA{150, 150, 150, 255})
	}
	
	// Save to file
	// Generate filename: albumId_randomstring.png
	albumIDSafe := sanitizeFilename(req.AlbumID)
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
	
	// Return relative URL (browser will use correct base)
	url := "/results/" + fn
	
	// Send Discord notification
	go notifyDiscordImageGenerated(req.Title, len(req.Items), url, r)
	
	writeJSON(w, http.StatusOK, map[string]string{"url": url})
}

// addLabel draws text on an image at position (x,y)
func addLabel(img *image.RGBA, x, y int, label string, col color.Color) {
	point := fixed.Point26_6{X: fixed.I(x), Y: fixed.I(y)}
	d := &font.Drawer{
		Dst:  img,
		Src:  image.NewUniform(col),
		Face: inconsolata.Regular8x16,
		Dot:  point,
	}
	d.DrawString(label)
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

// proxySpotify forwards a GET to the Spotify API with the stored token.
func proxySpotify(w http.ResponseWriter, apiURL, label string) {
	token, err := getValidToken()
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "no valid token available"})
		return
	}
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, apiURL, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == 429 {
		notifyDiscordRateLimit()
	} else if resp.StatusCode >= 400 {
		notifyDiscordError(label, resp.StatusCode, string(body))
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	w.Write(body)
}

// isSpotifyAPIURL reports whether raw is an https URL on api.spotify.com. The
// search handler forwards the server's Spotify token to next/previous URLs, so
// anything else would leak the token to an arbitrary host.
func isSpotifyAPIURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return u.Scheme == "https" && u.Host == "api.spotify.com" && u.User == nil && strings.HasPrefix(u.Path, "/v1/")
}
