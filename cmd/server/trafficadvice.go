package main

import "net/http"

// trafficAdviceBody tells Chrome's Private Prefetch Proxy that it may prefetch
// this site. See https://developer.chrome.com/blog/private-prefetch-proxy
const trafficAdviceBody = `[{"user_agent": "prefetch-proxy", "fraction": 1.0}]` + "\n"

// trafficAdviceHandler serves /.well-known/traffic-advice with the
// application/trafficadvice+json content type the proxy expects.
func trafficAdviceHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/trafficadvice+json")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write([]byte(trafficAdviceBody))
}
