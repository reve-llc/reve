package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWebCompression(t *testing.T) {
	a := &app{webDir: t.TempDir()}
	if err := os.Mkdir(filepath.Join(a.webDir, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	for suffix, data := range map[string]string{"": "original", ".br": "brotli", ".gz": "gzip"} {
		if err := os.WriteFile(filepath.Join(a.webDir, "assets/app-12345678.js"+suffix), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		accept, encoding, body string
	}{
		{"gzip, deflate, br, zstd", "br", "brotli"},
		{"GZip, br;q=0.3", "gzip", "gzip"},
		{"*;q=1, br;q=0", "gzip", "gzip"},
		{"identity, br;q=0.5", "", "original"},
		{"br;q=0, gzip;q=0", "", "original"},
		{"", "", "original"},
	} {
		r := httptest.NewRequest("GET", "/assets/app-12345678.js", nil)
		r.Header.Set("Accept-Encoding", tc.accept)
		w := httptest.NewRecorder()
		a.serveWeb(w, r)
		if w.Code != 200 || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") || w.Body.String() != tc.body || w.Header().Get("Content-Encoding") != tc.encoding ||
			w.Header().Get("Vary") != "Accept-Encoding" || !strings.Contains(w.Header().Get("Content-Type"), "javascript") {
			t.Errorf("%q: got %d %q %v", tc.accept, w.Code, w.Body.String(), w.Header())
		}
	}
}
