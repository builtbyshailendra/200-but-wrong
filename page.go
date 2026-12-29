package main

import (
	"net/http"

	"github.com/builtbyshailendra/200-but-wrong/docs"
)

// page shows the running release.
func page() http.Handler {
	static := http.FileServerFS(docs.Files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.ServeFileFS(w, r, docs.Files, "live.html")
			return
		}
		static.ServeHTTP(w, r)
	})
}
