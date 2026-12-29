package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestPublicPreloads(t *testing.T) {
	a := &app{webDir: t.TempDir()}
	for file, data := range map[string]string{
		"index.html": "app",
		"preloads.json": `{
			"/": ["</sales.js>; rel=modulepreload", "</hero.webp>; rel=preload; as=image"],
			"/properties": ["</sales.js>; rel=modulepreload", "</hero.webp>; rel=preload; as=image"],
			"/properties/property/1021": ["</detail.webp>; rel=preload; as=image"]
		}`,
	} {
		if err := os.WriteFile(filepath.Join(a.webDir, file), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	handler := a.handler()
	for path, want := range map[string][]string{
		"/":                                   {"</sales.js>; rel=modulepreload", "</hero.webp>; rel=preload; as=image"},
		"/?sort=low":                          {"</sales.js>; rel=modulepreload"},
		"/properties?code=1021":               {"</sales.js>; rel=modulepreload"},
		"/properties/property/1021?code=1021": {"</detail.webp>; rel=preload; as=image"},
		"/workspace":                          nil,
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if got := w.Header().Values("Link"); !slices.Equal(got, want) || w.Body.String() != "app" {
			t.Errorf("%s: links %q, body %q", path, got, w.Body.String())
		}
	}
}
