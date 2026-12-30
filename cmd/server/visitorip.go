package main

import (
	"context"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"
)

// Behind Cloudflare Tunnel every connection comes from the cloudflared
// container, and Cloudflare puts the visitor's address into this header.
// https://developers.cloudflare.com/fundamentals/reference/http-headers/#cf-connecting-ip
//
// Anyone who can reach the server directly can send the header too, so it only
// counts on connections from a trusted proxy.
const visitorIPHeader = "CF-Connecting-IP"

const (
	defaultTrustedProxies = "cloudflared" // service name in compose.yml
	proxyLookupInterval   = 30 * time.Second
	proxyLookupTimeout    = 2 * time.Second
)

// trustedProxies are the hosts whose visitorIPHeader is believed.
type trustedProxies struct {
	prefixes []netip.Prefix
	hosts    []string // looked up again now and then: a restarted container can get a new address
	lookup   func(ctx context.Context, host string) ([]netip.Addr, error)

	mu       sync.Mutex
	resolved map[netip.Addr]bool
	lookedUp time.Time

	warnOnce sync.Once
}

// newTrustedProxies parses a comma-separated list of host names, IP addresses
// and CIDR ranges.
func newTrustedProxies(list string) *trustedProxies {
	p := &trustedProxies{
		lookup: func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		},
	}
	for _, s := range strings.Split(list, ",") {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		if prefix, err := netip.ParsePrefix(s); err == nil {
			p.prefixes = append(p.prefixes, prefix.Masked())
		} else if addr, err := netip.ParseAddr(s); err == nil {
			addr = addr.Unmap()
			p.prefixes = append(p.prefixes, netip.PrefixFrom(addr, addr.BitLen()))
		} else if strings.Contains(s, "/") {
			log.Printf("TRUSTED_PROXIES: ignoring invalid range %q", s)
		} else {
			p.hosts = append(p.hosts, s)
		}
	}
	return p
}

func loadTrustedProxies() *trustedProxies {
	list := os.Getenv("TRUSTED_PROXIES")
	if strings.TrimSpace(list) == "" {
		list = defaultTrustedProxies
	}
	return newTrustedProxies(list)
}

func (p *trustedProxies) contains(addr netip.Addr, now time.Time) bool {
	for _, prefix := range p.prefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	if len(p.hosts) == 0 {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.lookedUp.IsZero() || now.Sub(p.lookedUp) >= proxyLookupInterval {
		p.lookedUp = now
		p.resolved = map[netip.Addr]bool{}
		ctx, cancel := context.WithTimeout(context.Background(), proxyLookupTimeout)
		defer cancel()
		for _, host := range p.hosts {
			addrs, err := p.lookup(ctx, host)
			if err != nil {
				continue // e.g. the server runs without a tunnel
			}
			for _, a := range addrs {
				p.resolved[a.Unmap()] = true
			}
		}
	}
	return p.resolved[addr]
}

// visitorIP returns the address of the visitor who sent r. ok is false if only
// the address of some proxy is known, which all of its visitors share.
func (p *trustedProxies) visitorIP(r *http.Request, now time.Time) (addr netip.Addr, ok bool) {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}, false
	}
	addr = peer.Addr().Unmap().WithZone("")
	if p.contains(addr, now) {
		visitor, err := netip.ParseAddr(r.Header.Get(visitorIPHeader))
		if err != nil {
			return netip.Addr{}, false
		}
		return visitor.Unmap().WithZone(""), true
	}
	// A private address is not a visitor from the internet, but most likely a
	// proxy that is missing in TRUSTED_PROXIES.
	if addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() {
		p.warnOnce.Do(func() {
			log.Printf("Rate limit is off for requests from %s: if this is your proxy or tunnel, add it to TRUSTED_PROXIES", addr)
		})
		return netip.Addr{}, false
	}
	return addr, true
}
