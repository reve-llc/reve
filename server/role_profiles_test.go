package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestSwitchWorkspaceRole(t *testing.T) {
	db := workspaceTestDatabase(t)
	ctx := t.Context()
	password := token()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := seed(ctx, db, password); err != nil {
		t.Fatal(err)
	}
	do := workspaceTestRequester(t, (&app{db: db}).handler())
	session := func(w *httptest.ResponseRecorder, role string, roles ...string) sessionResult {
		t.Helper()
		var result sessionResult
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.User.Role != role || !reflect.DeepEqual(result.User.Roles, roles) {
			t.Fatalf("workspace got %q %v; want %q %v", result.User.Role, result.User.Roles, role, roles)
		}
		return result
	}
	native := "/api/v1/native/session"
	web := "/api/v1/session"
	credentials := map[string]string{"email": "ines@example.test", "password": password}
	owner := session(do("POST", native, credentials, "", nil, 201), "owner", "owner")
	managerRole := map[string]string{"role": "manager"}
	do("POST", native+"/role", managerRole, owner.Token, nil, 403)

	invite, err := issueInvitation(ctx, db, credentials["email"], "manager", villaID, nil)
	if err != nil {
		t.Fatal(err)
	}
	accept := map[string]string{"token": invite.Token, "password": token()}
	do("POST", "/api/v1/invitations/accept", accept, "", nil, 400)
	accept["password"] = password
	do("POST", "/api/v1/invitations/accept", accept, "", nil, 204)
	session(do("GET", web, nil, owner.Token, nil, 200), "owner", "manager", "owner")

	membership := func(token string, headers map[string]string, property string) {
		t.Helper()
		w := do("GET", "/api/v1/properties", nil, token, headers, 200)
		var properties []struct{ ID string }
		if err := json.Unmarshal(w.Body.Bytes(), &properties); err != nil {
			t.Fatal(err)
		}
		if len(properties) != 1 || properties[0].ID != property {
			t.Fatalf("expected access only to %s, got %s", property, w.Body.String())
		}
	}
	var expiryBefore, expiryAfter string
	if err := db.QueryRow(ctx, `SELECT expires_at::text FROM sessions WHERE token_hash = $1`, tokenHash(owner.Token)).Scan(&expiryBefore); err != nil {
		t.Fatal(err)
	}
	membership(owner.Token, nil, casaID)
	manager := session(do("POST", native+"/role", managerRole, owner.Token, nil, 200), "manager", "manager", "owner")
	if !validToken(manager.Token) || manager.User.ID == owner.User.ID || manager.User.Email != owner.User.Email {
		t.Fatal("switch did not return a fresh session for the same login's manager profile")
	}
	if err := db.QueryRow(ctx, `SELECT expires_at::text FROM sessions WHERE token_hash = $1`, tokenHash(manager.Token)).Scan(&expiryAfter); err != nil {
		t.Fatal(err)
	}
	if expiryAfter != expiryBefore {
		t.Fatal("switch extended the session lifetime")
	}
	do("GET", web, nil, owner.Token, nil, 401)
	membership(manager.Token, nil, villaID)

	login := do("POST", web, credentials, "", nil, 201)
	session(login, "owner", "manager", "owner")
	cookie := func(w *httptest.ResponseRecorder) string {
		t.Helper()
		for _, cookie := range w.Result().Cookies() {
			if cookie.Name == sessionCookie && validToken(cookie.Value) && cookie.HttpOnly {
				return cookie.Name + "=" + cookie.Value
			}
		}
		t.Fatal("missing authenticated browser cookie")
		return ""
	}
	headers := map[string]string{"Cookie": cookie(login), "X-Reve-Profile": owner.User.ID}
	membership("", headers, casaID)
	switched := do("POST", web+"/role", managerRole, "", headers, 200)
	if result := session(switched, "manager", "manager", "owner"); result.Token != "" {
		t.Fatal("web switch returned a bearer token")
	}
	do("GET", "/api/v1/properties", nil, "", headers, 401)
	headers["Cookie"] = cookie(switched)
	do("GET", "/api/v1/properties", nil, "", headers, http.StatusConflict)
	headers["X-Reve-Profile"] = manager.User.ID
	membership("", headers, villaID)
	membership(manager.Token, nil, villaID)
}
