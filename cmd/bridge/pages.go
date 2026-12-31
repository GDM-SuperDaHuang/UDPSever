package main

import (
	"io/fs"
	"net/http"
)

var webFiles = map[string]string{
	"index.html":       "text/html; charset=utf-8",
	"CloudMeadow.js":   "text/javascript; charset=utf-8",
	"CloudMeadow.wasm": "application/wasm",
	"CloudMeadow.data": "application/octet-stream",
}

func pages(root fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Path[1:]
		if name == "" {
			name = "index.html"
		}
		mime, ok := webFiles[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", mime)
		http.ServeFileFS(w, r, root, name)
	})
}
