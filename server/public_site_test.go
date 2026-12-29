package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPublicSiteLegacyLinks(t *testing.T) {
	a := &app{webDir: t.TempDir()}
	for path, want := range map[string]string{
		"/propiedades?listing_type=1&currency=USD&page=1":        "/properties",
		"/propiedad/monte-buena-vista-1011":                      "/properties/property/1011",
		"/propiedad/villa-moderna-en-venta-en-las-terrenas-1007": "/properties/property/1007",
		"/nosotros":             "/contacto",
		"/agentes":              "/contacto",
		"/agente/andrea-soto":   "/contacto",
		"/agente/reve-tropical": "/contacto",
	} {
		w := httptest.NewRecorder()
		a.serveWeb(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != want {
			t.Errorf("%s: got %d %q, want 301 %q", path, w.Code, w.Header().Get("Location"), want)
		}
	}
}
