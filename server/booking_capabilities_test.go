package main

import (
	"encoding/json"
	"maps"
	"testing"

	"github.com/reve-llc/reve/server/integration"
)

func TestBookingCatalogRequiresAdmin(t *testing.T) {
	db := workspaceTestDatabase(t)
	if err := migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	pass := token()
	if err := seed(t.Context(), db, pass); err != nil {
		t.Fatal(err)
	}
	do := workspaceTestRequester(t, (&app{db: db}).handler())
	login := workspaceTestSignIn(t, do, pass)
	const path = "/api/v1/booking/capabilities"
	do("GET", path, nil, "", nil, 401)
	do("GET", path, nil, login("ines@example.test"), nil, 404)
	res := do("GET", path, nil, login("manager@example.test"), nil, 200)
	var catalog struct {
		Operations map[integration.Operation]string
		Methods    []struct {
			Method    integration.ConnectionMethod
			Available bool
			Requires  string
		}
	}
	if err := json.Unmarshal(res.Body.Bytes(), &catalog); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(catalog.Operations, integration.BookingOperations()) || len(catalog.Methods) != 8 {
		t.Fatal(catalog)
	}
	for _, m := range catalog.Methods {
		if m.Available || m.Requires == "" || m.Method == "" {
			t.Fatal(m)
		}
	}
}
