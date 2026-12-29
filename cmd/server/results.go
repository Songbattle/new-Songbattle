package main

import (
	"net/http"
	"strings"
)

// setNoIndex keeps a user's ranking out of search results. Don't block these
// paths in robots.txt instead: crawlers would never see this header, and link
// previews that respect robots.txt would lose their image.
func setNoIndex(w http.ResponseWriter) {
	w.Header().Set("X-Robots-Tag", "noindex")
}

// resultsHandler serves single result files below /results/. Directory
// requests get a 404: http.FileServer would list every file, which would make
// all ranking images public instead of only reachable by their link.
func resultsHandler(dir string) http.Handler {
	files := http.StripPrefix("/results/", http.FileServer(http.Dir(dir)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setNoIndex(w)
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})
}
