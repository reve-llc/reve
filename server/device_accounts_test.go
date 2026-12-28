package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDeviceAccounts(t *testing.T) {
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
	do := workspaceTestRequester(t, handler)
	login := workspaceTestSignIn(t, do, password)
	manager, worker := login("manager@example.test"), login("mateo@example.test")
	const path = "/api/v1/device-accounts"
	const native = "/api/v1/native/session/invitation"
	const web = "/api/v1/session/invitation"
	const session = "/api/v1/session"
	name := strings.Repeat("麗", 158) + "𠮷"
	input := map[string]string{"name": name, "role": "worker", "propertyId": casaID}
	decode := func(w *httptest.ResponseRecorder, out any) {
		t.Helper()
		if err := json.NewDecoder(w.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
	}
	do("POST", path, input, worker, nil, 403)
	do("GET", path, nil, worker, nil, 403)
	input["role"] = "manager"
	do("POST", path, input, manager, nil, 400)
	input["role"] = "owner"
	input["name"] = name + "a"
	do("POST", path, input, manager, nil, 400)
	input["name"] = "  " + name + "  "
	var issued deviceInvitation
	decode(do("POST", path, input, manager, nil, 201), &issued)
	if !validToken(issued.Token) || issued.Account.Name != name || issued.Account.Status != "pending" {
		t.Fatal("invalid invitation")
	}
	id := issued.Account.ID
	replace := path + "/" + id + "/invitation"
	revoke := path + "/" + id + "/access"
	code := func(v string) map[string]string { return map[string]string{"token": v} }
	status := func(want string) {
		t.Helper()
		var list []deviceAccount
		decode(do("GET", path, nil, manager, nil, 200), &list)
		if len(list) != 1 || list[0].ID != id || list[0].Status != want {
			t.Fatalf("expected %s, got %+v", want, list)
		}
	}
	status("pending")
	do("POST", native, code(issued.Token), "", map[string]string{"Sec-Fetch-Site": "cross-site"}, 403)
	do("POST", "/api/v1/invitations/accept", map[string]string{"token": issued.Token, "password": password, "name": "Alex"}, "", nil, 400)
	var loginResult sessionResult
	response := do("POST", native, code(issued.Token), "", nil, 201)
	decode(response, &loginResult)
	key := loginResult.Token
	if !validToken(key) || key == issued.Token || len(response.Result().Cookies()) != 0 || loginResult.User.ID != id || loginResult.User.Email != "" {
		t.Fatal("unexpected native session")
	}
	do("POST", web, code(issued.Token), "", nil, 400)
	do("GET", session, nil, key, nil, 200)
	do("GET", "/api/v1/properties/"+casaID, nil, key, nil, 200)
	do("GET", "/api/v1/properties/"+villaID, nil, key, nil, 404)
	do("POST", "/api/v1/native/session/role", map[string]string{"role": "manager"}, key, nil, 403)
	var permanent bool
	if err := db.QueryRow(ctx, "SELECT expires_at='infinity' FROM sessions WHERE token_hash=$1", tokenHash(key)).Scan(&permanent); err != nil || !permanent {
		t.Fatal("expected a permanent device session", err)
	}
	status("active")
	do("DELETE", revoke, nil, worker, nil, 403)
	do("DELETE", revoke, nil, manager, nil, 204)
	do("GET", session, nil, key, nil, 401)
	status("inactive")
	newCode := func() string {
		var next deviceInvitation
		decode(do("POST", replace, nil, manager, nil, 201), &next)
		if next.Account.ID != id {
			t.Fatal("replacement created another user")
		}
		return next.Token
	}
	previous := newCode()
	current := newCode()
	do("POST", native, code(previous), "", nil, 400)
	w := do("POST", web, code(current), "", nil, 201)
	var browser sessionResult
	decode(w, &browser)
	cookies := w.Result().Cookies()
	if browser.Token != "" || len(cookies) != 1 || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].MaxAge <= 0 {
		t.Fatal("invalid browser credential")
	}
	headers := map[string]string{"Cookie": sessionCookie + "=" + cookies[0].Value}
	restored := do("GET", session, nil, "", headers, 200)
	if refreshed := restored.Result().Cookies(); len(refreshed) != 1 || refreshed[0].Value != cookies[0].Value {
		t.Fatal("browser cookie was not renewed")
	}
	if err := db.QueryRow(ctx, "SELECT expires_at='infinity' FROM sessions WHERE token_hash=$1", tokenHash(cookies[0].Value)).Scan(&permanent); err != nil || !permanent {
		t.Fatal("expected a permanent browser session", err)
	}
	expired := newCode()
	do("GET", session, nil, "", headers, 401)
	if _, err := db.Exec(ctx, "UPDATE users SET device_code_expires_at=now() WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	status("expired")
	do("POST", native, code(expired), "", nil, 400)
	cancelled := newCode()
	do("DELETE", revoke, nil, manager, nil, 204)
	do("POST", native, code(cancelled), "", nil, 400)
	// Two phones can scan the same invitation at the same time.
	contested := newCode()
	responses := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() {
			req := httptest.NewRequest(http.MethodPost, native, strings.NewReader(`{"token":"`+contested+`"}`))
			req.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			responses <- response
		}()
	}
	first, second := <-responses, <-responses
	if second.Code == 201 {
		first, second = second, first
	}
	if first.Code != 201 || second.Code != 400 {
		t.Fatalf("two scans returned %d and %d", first.Code, second.Code)
	}
	var winner sessionResult
	decode(first, &winner)
	do("DELETE", session, nil, winner.Token, nil, 204)
	do("GET", session, nil, winner.Token, nil, 401)
	status("inactive")
	valid := newCode()
	if _, err := db.Exec(ctx, "DELETE FROM property_members WHERE user_id=(SELECT device_issuer_id FROM users WHERE id=$1) AND property_id=$2", id, casaID); err != nil {
		t.Fatal(err)
	}
	do("POST", native, code(valid), "", nil, 400)
	do("POST", replace, nil, manager, nil, 404)
	do("POST", path, input, manager, nil, 404)
}
