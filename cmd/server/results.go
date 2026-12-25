package main

import (
	"net/http"
	"strings"
)

// resultsHandler serves single result files below /results/. Directory
// requests get a 404: http.FileServer would list every file, which would make
// all ranking images public instead of only reachable by their link.
func resultsHandler(dir string) http.Handler {
	files := http.StripPrefix("/results/", http.FileServer(http.Dir(dir)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})
}
