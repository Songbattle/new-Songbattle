package main

// Admin area protected by Discord OAuth2.
//
// Only Discord users whose ID is listed in ADMIN_DISCORD_IDS can sign in. A
// signed-in admin gets an HMAC-signed session cookie and can then
//   - reconnect Spotify (GET /login -> /admin-callback),
//   - refresh the Spotify access token on demand,
//   - choose the album banner on the start page,
//   - see when the token expires,
//   - edit the featured artists on the start page,
//   - see the 10 most recently generated result images.
//
// Required environment variables:
//   DISCORD_CLIENT_ID, DISCORD_CLIENT_SECRET  Discord application credentials
//   ADMIN_DISCORD_IDS                         comma-separated Discord user IDs
// Optional:
//   SESSION_SECRET  secret for signing admin sessions (random per start if unset)
//   PUBLIC_URL      external base URL, e.g. https://songbattle.example.com

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	adminSessionCookie   = "sb_admin_session"
	discordStateCookie   = "sb_discord_state"
	spotifyStateCookie   = "sb_spotify_state"
	adminSessionLifetime = 12 * time.Hour
	oauthStateLifetime   = 10 * time.Minute
	recentImagesLimit    = 10
)

var (
	discordClientID     string
	discordClientSecret string
	adminDiscordIDs     map[string]bool
	sessionSecret       []byte
	publicURL           string

	// Overridable in tests.
	discordAPIBase = "https://discord.com/api"
	resultsDirPath = "./web/results"

	httpClient = &http.Client{Timeout: 15 * time.Second}
)

// adminUser is what we store in the signed session cookie.
type adminUser struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Avatar   string `json:"avatar,omitempty"`
	Expires  int64  `json:"exp"`
}

func initAdminConfig() {
	discordClientID = strings.TrimSpace(os.Getenv("DISCORD_CLIENT_ID"))
	discordClientSecret = strings.TrimSpace(os.Getenv("DISCORD_CLIENT_SECRET"))
	adminDiscordIDs = parseIDList(os.Getenv("ADMIN_DISCORD_IDS"))
	publicURL = strings.TrimRight(strings.TrimSpace(os.Getenv("PUBLIC_URL")), "/")

	if s := os.Getenv("SESSION_SECRET"); len(s) >= 32 {
		sessionSecret = []byte(s)
	} else {
		if s != "" {
			log.Println("Warning: SESSION_SECRET is shorter than 32 characters, using a random secret instead")
		}
		sessionSecret = make([]byte, 32)
		if _, err := rand.Read(sessionSecret); err != nil {
			log.Fatalf("cannot generate session secret: %v", err)
		}
		log.Println("SESSION_SECRET not set: admin sessions will be invalidated on restart")
	}

	if adminConfigured() {
		log.Printf("Admin login via Discord enabled for %d user(s)", len(adminDiscordIDs))
	} else {
		log.Println("Admin login disabled: set DISCORD_CLIENT_ID, DISCORD_CLIENT_SECRET and ADMIN_DISCORD_IDS to enable /admin and Spotify login")
	}
}

func parseIDList(s string) map[string]bool {
	ids := map[string]bool{}
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			ids[p] = true
		}
	}
	return ids
}

func adminConfigured() bool {
	return discordClientID != "" && discordClientSecret != "" && len(adminDiscordIDs) > 0
}

func registerAdminRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/auth/discord/login", discordLoginHandler)
	mux.HandleFunc("/auth/discord/callback", discordCallbackHandler)
	mux.HandleFunc("/auth/logout", logoutHandler)
	mux.HandleFunc("/api/admin/me", adminMeHandler)
	mux.HandleFunc("/api/admin/banner", requireAdmin(adminBannerHandler))
	mux.HandleFunc("/api/admin/status", requireAdmin(adminStatusHandler))
	mux.HandleFunc("/api/admin/refresh-token", requireAdmin(adminRefreshTokenHandler))
	mux.HandleFunc("/api/admin/featured", requireAdmin(adminFeaturedHandler))
	// Spotify (re)connect is admin-only now.
	mux.HandleFunc("/login", requireAdminPage(adminLoginHandler))
	mux.HandleFunc("/admin-callback", requireAdminPage(adminCallbackHandler))
}

// --- request helpers ---

func requestScheme(r *http.Request) string {
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		return "https"
	}
	return "http"
}

// baseURL returns the external base URL used for OAuth redirects.
func baseURL(r *http.Request) string {
	if publicURL != "" {
		return publicURL
	}
	return fmt.Sprintf("%s://%s", requestScheme(r), r.Host)
}

func secureCookies(r *http.Request) bool {
	if publicURL != "" {
		return strings.HasPrefix(publicURL, "https://")
	}
	return requestScheme(r) == "https"
}

func setCookie(w http.ResponseWriter, r *http.Request, name, value, path string, maxAge time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     path,
		MaxAge:   int(maxAge.Seconds()),
		HttpOnly: true,
		Secure:   secureCookies(r),
		SameSite: http.SameSiteLaxMode,
	})
}

func clearCookie(w http.ResponseWriter, r *http.Request, name, path string) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     path,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   secureCookies(r),
		SameSite: http.SameSiteLaxMode,
	})
}

func randomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// checkState compares the OAuth state query param with the state cookie.
func checkState(r *http.Request, cookieName string) bool {
	c, err := r.Cookie(cookieName)
	if err != nil || c.Value == "" {
		return false
	}
	q := r.URL.Query().Get("state")
	return q != "" && subtle.ConstantTimeCompare([]byte(c.Value), []byte(q)) == 1
}

// sameOrigin rejects cross-site state-changing requests. Browsers always send
// Origin on POST, so a missing header means a non-browser client, which also
// needs a valid session cookie to get anywhere.
func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if publicURL != "" {
		if p, err := url.Parse(publicURL); err == nil && strings.EqualFold(u.Host, p.Host) {
			return true
		}
	}
	return strings.EqualFold(u.Host, r.Host)
}

// --- session handling ---

func signSession(u adminUser) (string, error) {
	payload, err := json.Marshal(u)
	if err != nil {
		return "", err
	}
	p := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, sessionSecret)
	mac.Write([]byte(p))
	return p + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

func verifySession(value string) (*adminUser, error) {
	p, sig, ok := strings.Cut(value, ".")
	if !ok {
		return nil, errors.New("malformed session")
	}
	gotSig, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil {
		return nil, errors.New("malformed session")
	}
	mac := hmac.New(sha256.New, sessionSecret)
	mac.Write([]byte(p))
	if !hmac.Equal(gotSig, mac.Sum(nil)) {
		return nil, errors.New("invalid signature")
	}
	payload, err := base64.RawURLEncoding.DecodeString(p)
	if err != nil {
		return nil, errors.New("malformed session")
	}
	var u adminUser
	if err := json.Unmarshal(payload, &u); err != nil {
		return nil, errors.New("malformed session")
	}
	if time.Now().Unix() > u.Expires {
		return nil, errors.New("session expired")
	}
	return &u, nil
}

// currentAdmin returns the signed-in admin, or nil. The allowlist is checked on
// every request so removing an ID from ADMIN_DISCORD_IDS revokes access
// immediately after a restart.
func currentAdmin(r *http.Request) *adminUser {
	if !adminConfigured() {
		return nil
	}
	c, err := r.Cookie(adminSessionCookie)
	if err != nil {
		return nil
	}
	u, err := verifySession(c.Value)
	if err != nil || !adminDiscordIDs[u.ID] {
		return nil
	}
	return u
}

// requireAdmin protects JSON API endpoints.
func requireAdmin(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if currentAdmin(r) == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "admin login required"})
			return
		}
		if r.Method != http.MethodGet && !sameOrigin(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "cross-origin request rejected"})
			return
		}
		h(w, r)
	}
}

// requireAdminPage protects browser-navigated endpoints by sending
// unauthenticated visitors to the admin page.
func requireAdminPage(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if currentAdmin(r) == nil {
			http.Redirect(w, r, "/admin?error=login_required", http.StatusFound)
			return
		}
		h(w, r)
	}
}

// --- Discord OAuth ---

func discordLoginHandler(w http.ResponseWriter, r *http.Request) {
	if !adminConfigured() {
		http.Redirect(w, r, "/admin?error=not_configured", http.StatusFound)
		return
	}
	state := randomToken()
	setCookie(w, r, discordStateCookie, state, "/auth/discord", oauthStateLifetime)
	q := url.Values{
		"response_type": {"code"},
		"client_id":     {discordClientID},
		"scope":         {"identify"},
		"redirect_uri":  {baseURL(r) + "/auth/discord/callback"},
		"state":         {state},
		"prompt":        {"none"},
	}
	http.Redirect(w, r, "https://discord.com/oauth2/authorize?"+q.Encode(), http.StatusFound)
}

func discordCallbackHandler(w http.ResponseWriter, r *http.Request) {
	if !adminConfigured() {
		http.Redirect(w, r, "/admin?error=not_configured", http.StatusFound)
		return
	}
	stateOK := checkState(r, discordStateCookie)
	clearCookie(w, r, discordStateCookie, "/auth/discord")
	if !stateOK {
		http.Redirect(w, r, "/admin?error=invalid_state", http.StatusFound)
		return
	}
	code := r.URL.Query().Get("code")
	if code == "" {
		// User cancelled on Discord's consent screen.
		http.Redirect(w, r, "/admin?error=cancelled", http.StatusFound)
		return
	}

	user, err := fetchDiscordUser(code, baseURL(r)+"/auth/discord/callback")
	if err != nil {
		log.Printf("Discord login failed: %v", err)
		http.Redirect(w, r, "/admin?error=discord_failed", http.StatusFound)
		return
	}
	if !adminDiscordIDs[user.ID] {
		log.Printf("Discord login rejected for non-admin user %s (%s)", user.Username, user.ID)
		http.Redirect(w, r, "/admin?error=forbidden", http.StatusFound)
		return
	}

	user.Expires = time.Now().Add(adminSessionLifetime).Unix()
	value, err := signSession(*user)
	if err != nil {
		http.Redirect(w, r, "/admin?error=discord_failed", http.StatusFound)
		return
	}
	setCookie(w, r, adminSessionCookie, value, "/", adminSessionLifetime)
	log.Printf("Admin %s (%s) signed in via Discord", user.Username, user.ID)
	http.Redirect(w, r, "/admin", http.StatusFound)
}

// fetchDiscordUser exchanges the OAuth code and returns the Discord user.
func fetchDiscordUser(code, redirectURI string) (*adminUser, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"client_id":     {discordClientID},
		"client_secret": {discordClientSecret},
	}
	resp, err := httpClient.PostForm(discordAPIBase+"/oauth2/token", form)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("token exchange: HTTP %d: %s", resp.StatusCode, body)
	}
	var tok struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &tok); err != nil || tok.AccessToken == "" {
		return nil, errors.New("token exchange: invalid response")
	}

	req, _ := http.NewRequest(http.MethodGet, discordAPIBase+"/users/@me", nil)
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	resp2, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp2.Body.Close()
	body, _ = io.ReadAll(io.LimitReader(resp2.Body, 1<<20))
	if resp2.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("users/@me: HTTP %d", resp2.StatusCode)
	}
	var du struct {
		ID         string `json:"id"`
		Username   string `json:"username"`
		GlobalName string `json:"global_name"`
		Avatar     string `json:"avatar"`
	}
	if err := json.Unmarshal(body, &du); err != nil || du.ID == "" {
		return nil, errors.New("users/@me: invalid response")
	}
	name := du.GlobalName
	if name == "" {
		name = du.Username
	}
	return &adminUser{ID: du.ID, Username: name, Avatar: du.Avatar}, nil
}

func logoutHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if !sameOrigin(r) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "cross-origin request rejected"})
		return
	}
	clearCookie(w, r, adminSessionCookie, "/")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- admin API ---

func adminMeHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	u := currentAdmin(r)
	resp := map[string]interface{}{
		"configured":    adminConfigured(),
		"authenticated": u != nil,
	}
	if u != nil {
		user := map[string]string{"id": u.ID, "username": u.Username}
		if u.Avatar != "" {
			user["avatarUrl"] = fmt.Sprintf("https://cdn.discordapp.com/avatars/%s/%s.png?size=64", u.ID, u.Avatar)
		}
		resp["user"] = user
	}
	writeJSON(w, http.StatusOK, resp)
}

type recentImage struct {
	Name      string    `json:"name"`
	URL       string    `json:"url"`
	CreatedAt time.Time `json:"createdAt"`
	Size      int64     `json:"size"`
}

func listRecentImages(dir string, limit int) ([]recentImage, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []recentImage{}, nil
		}
		return nil, err
	}
	images := []recentImage{}
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".png") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		images = append(images, recentImage{
			Name:      e.Name(),
			URL:       "/results/" + url.PathEscape(e.Name()),
			CreatedAt: info.ModTime(),
			Size:      info.Size(),
		})
	}
	sort.Slice(images, func(i, j int) bool { return images[i].CreatedAt.After(images[j].CreatedAt) })
	if len(images) > limit {
		images = images[:limit]
	}
	return images, nil
}

func tokenStatusPayload() map[string]interface{} {
	access, refresh, expiry := tokenSnapshot()
	resp := map[string]interface{}{
		"hasToken":        access != "" && time.Now().Before(expiry),
		"canReconnect":    canReconnect(),
		"hasRefreshToken": refresh != "",
		"mockMode":        spotifyClientID == "" || spotifyClientSecret == "",
	}
	if !expiry.IsZero() {
		resp["expiry"] = expiry.Format(time.RFC3339)
	}
	resp["refreshTokenLifetimeDays"] = int(refreshTokenLifetime.Hours() / 24)
	if at := authorizedAt(); !at.IsZero() && refresh != "" {
		resp["authorizedAt"] = at.Format(time.RFC3339)
		resp["refreshTokenExpiry"] = at.Add(refreshTokenLifetime).Format(time.RFC3339)
	}
	return resp
}

func adminStatusHandler(w http.ResponseWriter, r *http.Request) {
	images, err := listRecentImages(resultsDirPath, recentImagesLimit)
	if err != nil {
		log.Printf("admin status: cannot list images: %v", err)
		images = []recentImage{}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"token":  tokenStatusPayload(),
		"images": images,
	})
}

func adminRefreshTokenHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if err := refreshGlobalToken(); err != nil {
		log.Printf("Manual token refresh failed: %v", err)
		writeJSON(w, http.StatusBadGateway, map[string]interface{}{
			"error": "Token refresh failed. Please reconnect Spotify.",
			"token": tokenStatusPayload(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"token": tokenStatusPayload()})
}
