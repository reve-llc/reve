package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// Read Vite's route hints once per server. An older web build without hints
// still serves the SPA and lets the browser discover assets normally.
func (a *app) webHandler() http.Handler {
	var hints map[string][]string
	data, err := os.ReadFile(filepath.Join(a.webDir, "preloads.json"))
	if err != nil || json.Unmarshal(data, &hints) != nil {
		return http.HandlerFunc(a.serveWeb)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			path := r.URL.Path
			// Sorting or filtering can remove the featured photo.
			filtered := (path == "/" || path == "/properties") && r.URL.RawQuery != ""
			for _, link := range hints[path] {
				if !filtered || !strings.Contains(link, "as=image") {
					w.Header().Add("Link", link)
				}
			}
		}
		a.serveWeb(w, r)
	})
}
