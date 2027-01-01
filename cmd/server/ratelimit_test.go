package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

// testProxies trusts a host named cloudflared that currently has address *ip.
func testProxies(ip *string) *trustedProxies {
	p := newTrustedProxies("cloudflared, 10.9.0.0/16, 192.0.2.7")
	p.lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
		if host != "cloudflared" || *ip == "" {
			return nil, errors.New("no such host")
		}
		return []netip.Addr{netip.MustParseAddr(*ip)}, nil
	}
	return p
}

func TestVisitorIP(t *testing.T) {
	tunnel := "172.18.0.3"
	for _, tc := range []struct {
		name, remote, header, want string
	}{
		{"tunnel", "172.18.0.3:5000", "203.0.113.5", "203.0.113.5"},
		{"tunnel, IPv4-mapped peer", "[::ffff:172.18.0.3]:5000", "203.0.113.5", "203.0.113.5"},
		{"tunnel, IPv6 visitor", "172.18.0.3:5000", "2001:db8::5", "2001:db8::5"},
		{"tunnel without header", "172.18.0.3:5000", "", ""},
		{"tunnel with broken header", "172.18.0.3:5000", "1.2.3.4, 5.6.7.8", ""},
		{"trusted range", "10.9.1.1:5000", "203.0.113.5", "203.0.113.5"},
		{"trusted address", "192.0.2.7:5000", "203.0.113.5", "203.0.113.5"},
		{"forged header, direct visitor", "198.51.100.9:5000", "203.0.113.5", "198.51.100.9"},
		{"unknown proxy", "172.18.0.1:5000", "203.0.113.5", ""},
		{"host itself", "127.0.0.1:5000", "", ""},
	} {
		r := httptest.NewRequest(http.MethodGet, "/api/search", nil)
		r.RemoteAddr = tc.remote
		if tc.header != "" {
			r.Header.Set(visitorIPHeader, tc.header)
		}
		got := ""
		if addr, ok := testProxies(&tunnel).visitorIP(r, time.Now()); ok {
			got = addr.String()
		}
		if got != tc.want {
			t.Errorf("%s: visitor = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestTrustedProxyGetsNewAddress(t *testing.T) {
	ip := "172.18.0.3"
	p := testProxies(&ip)
	now := time.Now()
	oldAddr, newAddr := netip.MustParseAddr("172.18.0.3"), netip.MustParseAddr("172.18.0.4")
	if !p.contains(oldAddr, now) {
		t.Fatal("tunnel is not trusted")
	}
	ip = "172.18.0.4"
	now = now.Add(proxyLookupInterval)
	if !p.contains(newAddr, now) || p.contains(oldAddr, now) {
		t.Error("restarted tunnel was not looked up again")
	}
}

func TestRateLimiterRefills(t *testing.T) {
	l := rateLimiter{burst: 3, interval: 10 * time.Second}
	a, b := visitorKey(netip.MustParseAddr("203.0.113.5")), visitorKey(netip.MustParseAddr("203.0.113.6"))
	now := time.Now()
	for i := range 3 {
		if _, ok := l.allow(a, now); !ok {
			t.Fatalf("request %d refused", i+1)
		}
	}
	for range 2 { // refused requests must not make the wait longer
		if wait, ok := l.allow(a, now); ok || wait != 10*time.Second {
			t.Fatalf("over the limit: ok = %v, wait = %v", ok, wait)
		}
	}
	if _, ok := l.allow(b, now); !ok {
		t.Error("another visitor is refused")
	}
	now = now.Add(10 * time.Second)
	if _, ok := l.allow(a, now); !ok {
		t.Error("no request came back after the interval")
	}
	if _, ok := l.allow(a, now); ok {
		t.Error("more than one request came back")
	}

	l.sweep(now.Add(29 * time.Second))
	if len(l.fullAt) != 1 {
		t.Errorf("%d visitors stored, want only the one still waiting", len(l.fullAt))
	}
	l.sweep(now.Add(30 * time.Second))
	if len(l.fullAt) != 0 {
		t.Error("visitor is kept after all requests are back")
	}
}

// Normal use of the site must never reach a limit.
func TestLimitsFitNormalUse(t *testing.T) {
	for _, tc := range []struct {
		name     string
		limit    *rateLimiter
		requests int
		every    time.Duration
	}{
		// Counted in a browser: three long titles, 320 ms per letter, are 49 requests
		{"slow typist searches three long titles", &searchLimit, 49, 320 * time.Millisecond},
		{"opens an album every 5 seconds for 3 minutes", &albumLimit, 36, 5 * time.Second},
		{"two people finish a short battle every 2 minutes for 2 hours", &imageLimit, 120, time.Minute},
		{"finishes five two-song battles in a row", &imageLimit, 5, 5 * time.Second},
		{"reloads the imprint a few times", &imprintLimit, 5, 2 * time.Second},
	} {
		l := rateLimiter{burst: tc.limit.burst, interval: tc.limit.interval}
		key, now := visitorKey(netip.MustParseAddr("203.0.113.5")), time.Now()
		for i := range tc.requests {
			if _, ok := l.allow(key, now); !ok {
				t.Errorf("%s: request %d of %d refused", tc.name, i+1, tc.requests)
				break
			}
			now = now.Add(tc.every)
		}
	}
}

func TestVisitorKeyGroupsIPv6(t *testing.T) {
	key := func(s string) visitorHash { return visitorKey(netip.MustParseAddr(s)) }
	if key("2001:db8:1:2::1") != key("2001:db8:1:2:ffff::9") {
		t.Error("addresses of one IPv6 network count separately")
	}
	if key("2001:db8:1:2::1") == key("2001:db8:1:3::1") || key("203.0.113.5") == key("203.0.113.6") {
		t.Error("different visitors share a limit")
	}
}

func TestVisitorKeyDependsOnSecret(t *testing.T) {
	addr := netip.MustParseAddr("203.0.113.5")
	before := visitorKey(addr)
	old := visitorHashKey
	defer func() { visitorHashKey = old }()
	visitorHashKey = []byte("another start of the server")
	if visitorKey(addr) == before {
		t.Error("the hash can be computed without the secret key")
	}
}

func TestRateLimiterMemoryIsBounded(t *testing.T) {
	l := rateLimiter{burst: 1, interval: time.Hour}
	addr, now := netip.MustParseAddr("10.0.0.0"), time.Now()
	for range rateLimitMaxVisitors + 100 {
		l.allow(visitorKey(addr), now)
		addr = addr.Next()
	}
	if len(l.fullAt) != rateLimitMaxVisitors {
		t.Errorf("%d visitors stored, want %d", len(l.fullAt), rateLimitMaxVisitors)
	}
}

func TestLimitHandler(t *testing.T) {
	tunnel := "172.18.0.3"
	l := rateLimiter{burst: 1, interval: time.Minute}
	calls := 0
	h := cors(l.limit(testProxies(&tunnel), func(w http.ResponseWriter, r *http.Request) { calls++ }))
	send := func(method, remote, visitor string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/generate-image", nil)
		r.RemoteAddr = remote
		r.Header.Set(visitorIPHeader, visitor)
		rec := httptest.NewRecorder()
		h(rec, r)
		return rec
	}
	const viaTunnel, direct, unknownProxy = "172.18.0.3:1", "198.51.100.9:1", "172.18.0.1:1"

	send(http.MethodOptions, viaTunnel, "203.0.113.5") // preflight doesn't count
	if rec := send(http.MethodPost, viaTunnel, "203.0.113.5"); rec.Code != http.StatusOK {
		t.Fatalf("first request: status = %d", rec.Code)
	}
	rec := send(http.MethodPost, viaTunnel, "203.0.113.5")
	if rec.Code != http.StatusTooManyRequests || calls != 1 {
		t.Fatalf("second request: status = %d, handler calls = %d", rec.Code, calls)
	}
	if got := rec.Header().Get("Retry-After"); got != "60" {
		t.Errorf("Retry-After = %q, want 60", got)
	}
	if rec := send(http.MethodPost, viaTunnel, "203.0.113.6"); rec.Code != http.StatusOK {
		t.Errorf("another visitor: status = %d", rec.Code)
	}
	send(http.MethodPost, direct, "203.0.113.7")
	if rec := send(http.MethodPost, direct, "203.0.113.8"); rec.Code != http.StatusTooManyRequests {
		t.Errorf("a forged header gets around the limit: status = %d", rec.Code)
	}
	for range 3 {
		if rec := send(http.MethodPost, unknownProxy, "203.0.113.9"); rec.Code != http.StatusOK {
			t.Errorf("visitors behind an unknown proxy are locked out: status = %d", rec.Code)
		}
	}
}
