package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDailyCanBeTurnedOff(t *testing.T) {
	setupAdminTest(t)
	calls := 0
	stubSpotify(t, func(*http.Request) (int, string) { calls++; return http.StatusBadGateway, `{}` })
	old := dailySetting
	dailyBattle.clear()
	t.Cleanup(func() {
		dailySetting = old
		dailyBattle.clear()
	})
	path := filepath.Join(t.TempDir(), "data", "daily.json")
	reload := func() {
		t.Helper()
		var err error
		if dailySetting, err = loadDailySwitch(path); err != nil {
			t.Fatal(err)
		}
	}
	reload()
	mux := http.NewServeMux()
	registerAdminRoutes(mux)
	send := func(method, body string, admin bool) (int, string) {
		r := httptest.NewRequest(method, "/api/admin/daily", strings.NewReader(body))
		if admin {
			r.AddCookie(sessionCookie(t, "111", time.Now().Add(time.Hour)))
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, r)
		return rec.Code, strings.TrimSpace(rec.Body.String())
	}

	if code, body := send(http.MethodGet, "", true); code != http.StatusOK || body != `{"enabled":true}` {
		t.Errorf("default: %d %s", code, body)
	}
	if code, _ := send(http.MethodPut, `{"enabled":false}`, false); code != http.StatusUnauthorized || !dailySetting.enabled() {
		t.Errorf("without login: %d", code)
	}
	if code, _ := send(http.MethodPut, `{}`, true); code != http.StatusBadRequest || !dailySetting.enabled() {
		t.Errorf("empty request: %d", code)
	}

	if code, body := send(http.MethodPut, `{"enabled":false}`, true); code != http.StatusOK || body != `{"enabled":false}` {
		t.Fatalf("turn off: %d %s", code, body)
	}
	reload()
	rec := httptest.NewRecorder()
	dailyHandler(rec, httptest.NewRequest(http.MethodGet, "/api/daily", nil))
	if got := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusOK || got != `{"album":null}` || calls != 0 {
		t.Errorf("turned off, after a restart: %d %s, %d Spotify requests", rec.Code, got, calls)
	}

	if code, _ := send(http.MethodPut, `{"enabled":true}`, true); code != http.StatusOK {
		t.Errorf("turn on: %d", code)
	}
	reload()
	if !dailySetting.enabled() {
		t.Error("still off after turning it on and a restart")
	}
}
