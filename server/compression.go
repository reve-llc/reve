package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Prefer Brotli on a tie. An explicit quality overrides the wildcard, including q=0.
func assetEncoding(header http.Header) string {
	quality := make(map[string]float64)
	for _, line := range header.Values("Accept-Encoding") {
		for item := range strings.SplitSeq(line, ",") {
			name, param, weighted := strings.Cut(strings.TrimSpace(item), ";")
			q := 1.0
			if weighted {
				key, value, ok := strings.Cut(strings.TrimSpace(param), "=")
				weight, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
				if !ok || !strings.EqualFold(strings.TrimSpace(key), "q") || err != nil || weight < 0 || weight > 1 {
					continue
				}
				q = weight
			}
			quality[strings.ToLower(strings.TrimSpace(name))] = q
		}
	}
	best, encoding := quality["identity"], ""
	for _, name := range []string{"gzip", "br"} {
		q, ok := quality[name]
		if !ok {
			q = quality["*"]
		}
		if q > 0 && q >= best {
			best, encoding = q, name
		}
	}
	return encoding
}

func (a *app) serveCompressed(w http.ResponseWriter, r *http.Request) bool {
	name := strings.TrimPrefix(r.URL.Path, "/")
	switch filepath.Ext(name) {
	case ".js", ".css":
		w.Header().Add("Vary", "Accept-Encoding")
	default:
		return false
	}

	encoding := assetEncoding(r.Header)
	if encoding == "" {
		return false
	}
	suffix := ".br"
	if encoding == "gzip" {
		suffix = ".gz"
	}
	file, err := os.OpenInRoot(a.webDir, name+suffix)
	if err != nil {
		return false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	w.Header().Set("Content-Encoding", encoding)
	// Derive the MIME type from the original filename, not the sidecar.
	http.ServeContent(w, r, name, info.ModTime(), file)
	return true
}
