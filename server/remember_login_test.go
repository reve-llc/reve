package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRememberLogin(t *testing.T) {
	ctx := t.Context()
	db := workspaceTestDatabase(t)
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	password := token()
	if err := seed(ctx, db, password); err != nil {
		t.Fatal(err)
	}
	a := &app{db: db}
	handler := a.handler()
	credentials := map[string]string{"email": "mateo@example.test", "password": password}
	const path = "/api/v1/session"
	const year = 365 * 24 * time.Hour
	cookie := func(t *testing.T, w *httptest.ResponseRecorder) *http.Cookie {
		t.Helper()
		cookies := w.Result().Cookies()
		if len(cookies) != 1 {
			t.Fatal("expected one persistent cookie")
		}
		c := cookies[0]
		if c.Name != sessionCookie || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode ||
			c.Path != "/api/v1" || c.MaxAge != int(year.Seconds()) || !validToken(c.Value) {
			t.Fatal("unexpected session cookie settings")
		}
		return c
	}
	for _, client := range []string{"browser", "android"} {
		t.Run(client, func(t *testing.T) {
			do := workspaceTestRequester(t, handler)
			var key, bearer string
			headers := map[string]string{}
			if client == "browser" {
				key = cookie(t, do("POST", path, credentials, "", nil, 201)).Value
				headers["Cookie"] = sessionCookie + "=" + key
			} else {
				login := do("POST", "/api/v1/native/session", credentials, "", nil, 201)
				var result sessionResult
				if err := json.Unmarshal(login.Body.Bytes(), &result); err != nil || !validToken(result.Token) || len(login.Result().Cookies()) != 0 {
					t.Fatal("invalid native sign-in")
				}
				key, bearer = result.Token, result.Token
			}
			expiry := func() time.Time {
				t.Helper()
				var at time.Time
				if err := db.QueryRow(ctx, "SELECT expires_at FROM sessions WHERE token_hash=$1", tokenHash(key)).Scan(&at); err != nil {
					t.Fatal(err)
				}
				return at
			}
			setExpiry := func(at time.Time) {
				t.Helper()
				if _, err := db.Exec(ctx, "UPDATE sessions SET expires_at=$1 WHERE token_hash=$2", at, tokenHash(key)); err != nil {
					t.Fatal(err)
				}
			}
			if time.Until(expiry()) < year-time.Minute {
				t.Fatal("new session still expires early")
			}
			// Simulate a still-valid session from the previous 12-hour policy.
			setExpiry(time.Now().Add(time.Hour))
			before := expiry()
			headers["X-Reve-Profile"] = "another-profile"
			do("GET", path, nil, bearer, headers, 409)
			if !expiry().Equal(before) {
				t.Fatal("wrong profile extended the session")
			}
			delete(headers, "X-Reve-Profile")
			restored := do("GET", path, nil, bearer, headers, 200)
			if client == "browser" {
				if cookie(t, restored).Value != key {
					t.Fatal("restore changed the browser credential")
				}
			} else if len(restored.Result().Cookies()) != 0 {
				t.Fatal("native credential exposed in a cookie")
			}
			renewed := expiry()
			if time.Until(renewed) < year-time.Minute {
				t.Fatal("restore did not renew the session")
			}
			fresh := do("GET", "/api/v1/jobs", nil, bearer, headers, 200)
			if !expiry().Equal(renewed) || len(fresh.Result().Cookies()) != 0 {
				t.Fatal("fresh session renewed unnecessarily")
			}
			setExpiry(time.Now().Add(14 * 24 * time.Hour))
			do("GET", "/api/v1/jobs", nil, bearer, headers, 200)
			if time.Until(expiry()) < year-time.Minute {
				t.Fatal("workspace use did not renew the session")
			}
			setExpiry(time.Now().Add(-time.Minute))
			rejected := do("GET", path, nil, bearer, headers, 401)
			if expiry().After(time.Now()) || len(rejected.Result().Cookies()) != 0 {
				t.Fatal("expired session renewed")
			}
			// A signed-out session cannot be restored by a late renewal.
			setExpiry(before)
			do("DELETE", path, nil, bearer, headers, 204)
			request := httptest.NewRequest("GET", path, nil)
			if client == "browser" {
				request.Header.Set("Cookie", headers["Cookie"])
			} else {
				request.Header.Set("Authorization", "Bearer "+bearer)
			}
			late := httptest.NewRecorder()
			if err := a.renewSession(late, request, before); err != nil || len(late.Result().Cookies()) != 0 {
				t.Fatal("late renewal after sign-out", err)
			}
			do("GET", path, nil, bearer, headers, 401)
		})
	}
}
