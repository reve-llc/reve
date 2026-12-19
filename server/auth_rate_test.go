package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestPasswordBudgetSharedByWebAndAndroid(t *testing.T) {
	const password = "fixture-password"
	const browserPath = "/api/v1/session"
	const androidPath = "/api/v1/native/session"
	db := workspaceTestDatabase(t)
	if err := migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if err := seed(t.Context(), db, password); err != nil {
		t.Fatal(err)
	}
	first := workspaceTestRequester(t, (&app{db: db}).handler())
	second := workspaceTestRequester(t, (&app{db: db}).handler())
	bad := map[string]string{"email": "  MANAGER@EXAMPLE.TEST ", "password": "incorrect-password"}
	for range 11 {
		first(http.MethodPost, browserPath, bad, "", nil, http.StatusUnauthorized)
	}
	bad["email"] = "manager@example.test"
	second(http.MethodPost, androidPath, bad, "", nil, http.StatusUnauthorized)
	bad["password"] = password
	blocked := first(http.MethodPost, browserPath, bad, "", nil, http.StatusTooManyRequests)
	if blocked.Header().Get("Retry-After") == "" || strings.Contains(blocked.Body.String(), bad["email"]) {
		t.Fatalf("throttled response includes no retry time or exposes an identifier")
	}
	other := map[string]string{"email": "ines@example.test", "password": password}
	second(http.MethodPost, androidPath, other, "", nil, http.StatusCreated)

	if _, err := db.Exec(t.Context(), `UPDATE auth_rate_limits SET expires_at = now() WHERE bucket LIKE 'email:%'`); err != nil {
		t.Fatal(err)
	}
	first(http.MethodPost, browserPath, bad, "", nil, http.StatusCreated)
}
