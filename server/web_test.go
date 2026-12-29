package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestWebCachePolicy(t *testing.T) {
	a := &app{webDir: t.TempDir()}
	if err := os.Mkdir(filepath.Join(a.webDir, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"index.html", "assets/index-CgUG4ZdP.js", "assets/1021-24-D-qCG_Xb.webp", "assets/license.txt"} {
		if err := os.WriteFile(filepath.Join(a.webDir, file), []byte("asset"), 0600); err != nil {
			t.Fatal(err)
		}
	}

	const immutable = "public, max-age=31536000, immutable"
	for _, tc := range []struct {
		path   string
		status int
		cache  string
	}{
		{"/", 200, "no-cache"},
		{"/properties/property/1021", 200, "no-cache"},
		{"/assets/index-CgUG4ZdP.js", 200, immutable},
		{"/assets/1021-24-D-qCG_Xb.webp", 200, immutable},
		{"/assets/license.txt", 200, ""},
		{"/assets/missing-abcdefgh.js", 404, ""},
		{"/api/v1/missing", 404, "no-store"},
	} {
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		if got := w.Header().Get("Cache-Control"); w.Code != tc.status || got != tc.cache {
			t.Errorf("%s: got %d and Cache-Control %q, want %d and %q", tc.path, w.Code, got, tc.status, tc.cache)
		}
	}
}
