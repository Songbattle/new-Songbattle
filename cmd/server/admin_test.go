package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setupAdminTest(t *testing.T) {
	t.Helper()
	discordClientID = "client"
	discordClientSecret = "secret"
	adminDiscordIDs = map[string]bool{"111": true}
	sessionSecret = []byte(strings.Repeat("k", 32))
	publicURL = ""
	t.Cleanup(func() {
		discordClientID, discordClientSecret = "", ""
		adminDiscordIDs = nil
		discordAPIBase = "https://discord.com/api"
	})
}

func sessionCookie(t *testing.T, id string, exp time.Time) *http.Cookie {
	t.Helper()
	v, err := signSession(adminUser{ID: id, Username: "u", Expires: exp.Unix()})
	if err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: adminSessionCookie, Value: v}
}

func TestSessionRoundTripAndTamper(t *testing.T) {
	setupAdminTest(t)
	c := sessionCookie(t, "111", time.Now().Add(time.Hour))
	u, err := verifySession(c.Value)
	if err != nil || u.ID != "111" {
		t.Fatalf("valid session rejected: %v", err)
	}

	// Swap the payload for another user ID but keep the old signature.
	_, sig, _ := strings.Cut(c.Value, ".")
	other := sessionCookie(t, "222", time.Now().Add(time.Hour))
	p2, _, _ := strings.Cut(other.Value, ".")
	if _, err := verifySession(p2 + "." + sig); err == nil {
		t.Fatal("tampered session accepted")
	}

	expired := sessionCookie(t, "111", time.Now().Add(-time.Minute))
	if _, err := verifySession(expired.Value); err == nil {
		t.Fatal("expired session accepted")
	}
}

func TestRequireAdmin(t *testing.T) {
	setupAdminTest(t)
	h := requireAdmin(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) })

	cases := []struct {
		name   string
		cookie *http.Cookie
		method string
		origin string
		want   int
	}{
		{"no cookie", nil, http.MethodGet, "", http.StatusUnauthorized},
		{"not in allowlist", sessionCookie(t, "222", time.Now().Add(time.Hour)), http.MethodGet, "", http.StatusUnauthorized},
		{"admin", sessionCookie(t, "111", time.Now().Add(time.Hour)), http.MethodGet, "", http.StatusTeapot},
		{"admin post same origin", sessionCookie(t, "111", time.Now().Add(time.Hour)), http.MethodPost, "http://example.com", http.StatusTeapot},
		{"admin post cross origin", sessionCookie(t, "111", time.Now().Add(time.Hour)), http.MethodPost, "http://evil.test", http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, "http://example.com/api/admin/status", nil)
			if tc.cookie != nil {
				r.AddCookie(tc.cookie)
			}
			if tc.origin != "" {
				r.Header.Set("Origin", tc.origin)
			}
			w := httptest.NewRecorder()
			h(w, r)
			if w.Code != tc.want {
				t.Fatalf("got %d, want %d", w.Code, tc.want)
			}
		})
	}
}

func TestSpotifyLoginRequiresAdmin(t *testing.T) {
	setupAdminTest(t)
	mux := http.NewServeMux()
	registerAdminRoutes(mux)

	for _, path := range []string{"/login", "/admin-callback?code=x"} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusFound || !strings.HasPrefix(w.Header().Get("Location"), "/admin?error=login_required") {
			t.Fatalf("%s: anonymous user not redirected to admin login (code %d, location %q)", path, w.Code, w.Header().Get("Location"))
		}
	}
}

func TestSpotifyReconnectLockedWhileTokenValid(t *testing.T) {
	setupAdminTest(t)
	spotifyClientID = "spotify"
	t.Cleanup(func() { spotifyClientID = ""; setToken("", "", time.Time{}); setAuthorizedAt(time.Time{}) })
	mux := http.NewServeMux()
	registerAdminRoutes(mux)
	get := func() string {
		r := httptest.NewRequest(http.MethodGet, "/login", nil)
		r.AddCookie(sessionCookie(t, "111", time.Now().Add(time.Hour)))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Header().Get("Location")
	}

	setToken("valid", "rt", time.Now().Add(30*time.Minute))
	setAuthorizedAt(time.Now())
	if loc := get(); loc != "/admin?error=token_valid" {
		t.Fatalf("reconnect allowed with valid token: %q", loc)
	}
	setToken("old", "rt", time.Now().Add(-time.Minute))
	if loc := get(); !strings.HasPrefix(loc, "https://accounts.spotify.com/authorize?") {
		t.Fatalf("reconnect blocked with expired token: %q", loc)
	}
}

func TestAdminDisabledWhenNotConfigured(t *testing.T) {
	setupAdminTest(t)
	adminDiscordIDs = map[string]bool{}
	r := httptest.NewRequest(http.MethodGet, "/api/admin/status", nil)
	r.AddCookie(sessionCookie(t, "111", time.Now().Add(time.Hour)))
	if currentAdmin(r) != nil {
		t.Fatal("admin accepted although no admin IDs are configured")
	}
}

func TestDiscordCallback(t *testing.T) {
	setupAdminTest(t)
	userID := "111"
	discord := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth2/token":
			_ = r.ParseForm()
			if r.Form.Get("code") != "good" || r.Form.Get("client_secret") != "secret" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			json.NewEncoder(w).Encode(map[string]string{"access_token": "at"})
		case "/users/@me":
			if r.Header.Get("Authorization") != "Bearer at" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			json.NewEncoder(w).Encode(map[string]string{"id": userID, "username": "tobi"})
		}
	}))
	defer discord.Close()
	discordAPIBase = discord.URL

	call := func(state, cookieState, code string) *httptest.ResponseRecorder {
		q := url.Values{"state": {state}, "code": {code}}
		r := httptest.NewRequest(http.MethodGet, "/auth/discord/callback?"+q.Encode(), nil)
		r.AddCookie(&http.Cookie{Name: discordStateCookie, Value: cookieState})
		w := httptest.NewRecorder()
		discordCallbackHandler(w, r)
		return w
	}
	hasSession := func(w *httptest.ResponseRecorder) bool {
		for _, c := range w.Result().Cookies() {
			if c.Name == adminSessionCookie && c.Value != "" {
				return true
			}
		}
		return false
	}

	if w := call("a", "b", "good"); hasSession(w) || !strings.Contains(w.Header().Get("Location"), "invalid_state") {
		t.Fatal("state mismatch not rejected")
	}
	if w := call("s", "s", "good"); !hasSession(w) || w.Header().Get("Location") != "/admin" {
		t.Fatalf("admin login failed: %q", w.Header().Get("Location"))
	}
	userID = "999"
	if w := call("s", "s", "good"); hasSession(w) || !strings.Contains(w.Header().Get("Location"), "forbidden") {
		t.Fatal("non-admin Discord user got a session")
	}
}

func TestIsSpotifyAPIURL(t *testing.T) {
	ok := []string{"https://api.spotify.com/v1/search?query=x&offset=10"}
	bad := []string{
		"https://evil.test/v1/search",
		"http://api.spotify.com/v1/search",
		"https://api.spotify.com.evil.test/v1/",
		"https://user@api.spotify.com/v1/",
		"/api/search?album=x",
	}
	for _, u := range ok {
		if !isSpotifyAPIURL(u) {
			t.Errorf("%s should be allowed", u)
		}
	}
	for _, u := range bad {
		if isSpotifyAPIURL(u) {
			t.Errorf("%s should be rejected", u)
		}
	}
}

func TestListRecentImages(t *testing.T) {
	dir := t.TempDir()
	base := time.Now().Add(-time.Hour)
	for i := 0; i < 12; i++ {
		p := filepath.Join(dir, "img"+string(rune('a'+i))+".png")
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		mt := base.Add(time.Duration(i) * time.Minute)
		os.Chtimes(p, mt, mt)
	}
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644)

	imgs, err := listRecentImages(dir, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(imgs) != 10 {
		t.Fatalf("got %d images, want 10", len(imgs))
	}
	if imgs[0].Name != "imgl.png" || imgs[0].URL != "/results/imgl.png" {
		t.Fatalf("newest image not first: %+v", imgs[0])
	}

	if imgs, err := listRecentImages(filepath.Join(dir, "missing"), 10); err != nil || len(imgs) != 0 {
		t.Fatalf("missing dir: %v %v", imgs, err)
	}
}

func TestRefreshTokenLifetime(t *testing.T) {
	setupAdminTest(t)
	t.Cleanup(func() { setToken("", "", time.Time{}); setAuthorizedAt(time.Time{}); resetRefreshTokenWarnings() })
	setToken("valid", "rt", time.Now().Add(30*time.Minute))

	// Unknown authorization time: expiry unknown, reconnect allowed to start tracking.
	setAuthorizedAt(time.Time{})
	if _, ok := refreshTokenExpiry(); ok {
		t.Fatal("expiry should be unknown")
	}
	if !canReconnect() {
		t.Fatal("reconnect should be allowed while refresh token expiry is unknown")
	}

	// Fresh authorization: expiry 180 days out, reconnect locked.
	now := time.Now()
	setAuthorizedAt(now)
	exp, ok := refreshTokenExpiry()
	if !ok || !exp.Equal(now.Add(180*24*time.Hour)) {
		t.Fatalf("unexpected expiry %v %v", exp, ok)
	}
	if canReconnect() {
		t.Fatal("reconnect should be locked with a fresh refresh token")
	}
	p := tokenStatusPayload()
	if p["refreshTokenExpiry"] == nil || p["canReconnect"] != false {
		t.Fatalf("payload missing refresh token info: %v", p)
	}

	// Within 14 days of expiry: reconnect allowed, one warning per threshold.
	setAuthorizedAt(now.Add(-170 * 24 * time.Hour))
	if !canReconnect() {
		t.Fatal("reconnect should be allowed 10 days before refresh token expiry")
	}
	checkRefreshTokenExpiryWarning()
	if !refreshWarnSent[14*24*time.Hour] || refreshWarnSent[3*24*time.Hour] {
		t.Fatalf("unexpected warnings: %v", refreshWarnSent)
	}
	setAuthorizedAt(now.Add(-178 * 24 * time.Hour))
	checkRefreshTokenExpiryWarning()
	if !refreshWarnSent[3*24*time.Hour] {
		t.Fatal("3-day warning not sent")
	}
}

func TestTokenFileKeepsAuthorizedAt(t *testing.T) {
	setupAdminTest(t)
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	b, _ := json.Marshal(TokenData{AccessToken: "a", RefreshToken: "r", Expiry: at, AuthorizedAt: &at})
	var td TokenData
	if err := json.Unmarshal(b, &td); err != nil || td.AuthorizedAt == nil || !td.AuthorizedAt.Equal(at) {
		t.Fatalf("authorized_at not round-tripped: %s", b)
	}
	// Old files without the field still parse.
	var old TokenData
	if err := json.Unmarshal([]byte(`{"access_token":"a","refresh_token":"r","expiry":"2026-12-01T12:00:00Z"}`), &old); err != nil || old.AuthorizedAt != nil {
		t.Fatalf("old token file: %v %v", err, old.AuthorizedAt)
	}
}
