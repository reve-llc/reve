package main

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

func TestGoogleSignInConfiguration(t *testing.T) {
	t.Setenv("REVE_GOOGLE_ORIGIN", "")
	t.Setenv("REVE_GOOGLE_CLIENT_ID", "")
	t.Setenv("REVE_GOOGLE_CLIENT_SECRET", "")
	disabled, err := configuredGoogleSignIn(t.Context(), false)
	if err != nil || disabled != nil {
		t.Fatalf("empty configuration should disable Google sign-in: %v", err)
	}
	t.Setenv("REVE_GOOGLE_ORIGIN", "https://reve.test")
	if _, err := configuredGoogleSignIn(t.Context(), false); err == nil {
		t.Fatal("partial Google configuration accepted")
	}
	t.Setenv("REVE_GOOGLE_CLIENT_ID", "reve-test")
	t.Setenv("REVE_GOOGLE_CLIENT_SECRET", "fixture-secret")
	for _, test := range []struct {
		origin string
		local  bool
		valid  bool
	}{
		{"https://reve.test", false, true},
		{"https://reve.test/sign-in", false, false},
		{"https://reve.test/#fragment", false, false},
		{"https://user@reve.test", false, false},
		{"http://reve.test", false, false},
		{"http://reve.test", true, false},
		{"http://localhost:8080", true, true},
	} {
		t.Setenv("REVE_GOOGLE_ORIGIN", test.origin)
		google, err := configuredGoogleSignIn(t.Context(), test.local)
		if (err == nil) != test.valid {
			t.Fatalf("configuredGoogleSignIn(%q): %v", test.origin, err)
		}
		if test.valid && google.oauth.RedirectURL != test.origin+googleCallbackPath {
			t.Fatalf("callback for %q: %q", test.origin, google.oauth.RedirectURL)
		}
	}

	handler := (&app{}).handler()
	status := httptest.NewRecorder()
	handler.ServeHTTP(status, httptest.NewRequest(http.MethodGet, "/api/v1/session/google", nil))
	if status.Code != http.StatusOK || strings.TrimSpace(status.Body.String()) != `{"enabled":false}` {
		t.Fatalf("disabled Google status: %d %s", status.Code, status.Body.String())
	}
	for _, method := range []string{http.MethodPost, http.MethodGet} {
		endpoint := "/api/v1/session/google"
		if method == http.MethodGet {
			endpoint = googleCallbackPath
		}
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, httptest.NewRequest(method, endpoint, nil))
		if out.Code != http.StatusNotFound {
			t.Fatalf("disabled Google endpoint: %d", out.Code)
		}
	}
}

func TestGoogleWorkspaceReturnPath(t *testing.T) {
	for _, value := range []string{"", "//evil.test/workspace", "https://evil.test/workspace", "/stays",
		"/workspace/../sign-in", "/workspace/%2e%2e/sign-in", "/workspace/\\evil.test", "/workspaceevil",
		strings.Repeat("x", 2049)} {
		if got := workspaceReturnPath(value); got != "/workspace" {
			t.Errorf("non-workspace path %q returned %q", value, got)
		}
	}
	const valid = "/workspace/chat?filter=open#latest"
	if got := workspaceReturnPath(valid); got != valid {
		t.Errorf("valid workspace path changed to %q", got)
	}
}

type googleTestGrant struct {
	challenge string
	claims    map[string]any
}

func fakeGoogle(t *testing.T) (*googleSignIn, *sync.Map) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	var grants sync.Map
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value, found := grants.LoadAndDelete(r.Form.Get("code"))
		if !found || r.Form.Get("redirect_uri") != "https://reve.test"+googleCallbackPath ||
			r.Form.Get("client_id") != "reve-test" || r.Form.Get("client_secret") != "fixture-secret" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		grant := value.(googleTestGrant)
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if base64.RawURLEncoding.EncodeToString(sum[:]) != grant.challenge {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		payload, err := json.Marshal(grant.claims)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
		input := header + "." + base64.RawURLEncoding.EncodeToString(payload)
		digest := sha256.Sum256([]byte(input))
		signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{
			"access_token": "fixture-access-token", "token_type": "Bearer",
			"id_token": input + "." + base64.RawURLEncoding.EncodeToString(signature),
		})
	}))
	t.Cleanup(provider.Close)
	return &googleSignIn{
		host: "reve.test", client: provider.Client(),
		oauth: oauth2.Config{
			ClientID: "reve-test", ClientSecret: "fixture-secret", Scopes: []string{"openid", "email"},
			RedirectURL: "https://reve.test" + googleCallbackPath,
			Endpoint: oauth2.Endpoint{
				AuthURL: provider.URL + "/auth", TokenURL: provider.URL + "/token",
				AuthStyle: oauth2.AuthStyleInParams,
			},
		},
		verifier: oidc.NewVerifier(googleIssuer, &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{&key.PublicKey}},
			&oidc.Config{ClientID: "reve-test"}),
	}, &grants
}

func TestGoogleSignIn(t *testing.T) {
	db := workspaceTestDatabase(t)
	ctx := t.Context()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	var propertyID, otherPropertyID string
	if err := db.QueryRow(ctx, `INSERT INTO properties (name,access_instructions) VALUES ('Invited property','Test fixture') RETURNING id`).Scan(&propertyID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO properties (name,access_instructions) VALUES ('Other property','Test fixture') RETURNING id`).Scan(&otherPropertyID); err != nil {
		t.Fatal(err)
	}

	google, grants := fakeGoogle(t)
	handler := (&app{db: db, google: google}).handler()
	request := func(method, path, body string, want int, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		in := httptest.NewRequest(method, "https://reve.test"+path, strings.NewReader(body))
		if body != "" {
			in.Header.Set("Content-Type", "application/json")
		}
		for _, cookie := range cookies {
			in.AddCookie(cookie)
		}
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, in)
		if out.Code != want {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, out.Code, want, out.Body.String())
		}
		return out
	}
	findCookie := func(out *httptest.ResponseRecorder, name string) *http.Cookie {
		t.Helper()
		for _, cookie := range out.Result().Cookies() {
			if cookie.Name == name {
				return cookie
			}
		}
		t.Fatalf("no %q cookie: %v", name, out.Header().Values("Set-Cookie"))
		return nil
	}
	assertOutcome := func(out *httptest.ResponseRecorder, outcome string) {
		t.Helper()
		target, err := url.Parse(out.Header().Get("Location"))
		if err != nil || target.Path != "/sign-in" || target.Query().Get("google") != outcome {
			t.Fatalf("wanted Google outcome %q, redirect was %q", outcome, out.Header().Get("Location"))
		}
	}
	const (
		email      = "reve-pilot-test-owner@gmail.com"
		otherEmail = "worker@example.test"
		password   = "fixture password only"
		returnTo   = "/workspace/properties?filter=open#latest"
	)
	invite := func(email, role string, accept bool) {
		t.Helper()
		invitation, err := issueInvitation(ctx, db, email, role, propertyID, nil)
		if err != nil {
			t.Fatal(err)
		}
		if accept {
			request(http.MethodPost, "/api/v1/invitations/accept",
				`{"token":"`+invitation.Token+`","name":"Synthetic invited account","password":"`+password+`"}`, http.StatusNoContent)
		}
	}
	invite(email, "owner", true)
	invite(email, "manager", true)
	invite(otherEmail, "worker", true)
	invite("reve-pilot-pending@gmail.com", "owner", false)

	type flow struct {
		browser *http.Cookie
		state   string
		code    string
	}
	start := func(email, subject string, override map[string]any) flow {
		t.Helper()
		out := request(http.MethodPost, "/api/v1/session/google", `{"returnTo":"`+returnTo+`"}`, http.StatusOK)
		var authorize struct{ URL string }
		if err := json.Unmarshal(out.Body.Bytes(), &authorize); err != nil {
			t.Fatal(err)
		}
		authURL, err := url.Parse(authorize.URL)
		if err != nil {
			t.Fatal(err)
		}
		q := authURL.Query()
		if q.Get("response_type") != "code" || q.Get("scope") != "openid email" ||
			q.Get("code_challenge_method") != "S256" || !validToken(q.Get("nonce")) || !validToken(q.Get("state")) {
			t.Fatalf("unexpected authorize URL: %s", authURL)
		}
		cookie := findCookie(out, "__Host-"+googleFlowCookie)
		if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" {
			t.Fatalf("invalid Google flow cookie flags: %v", cookie)
		}
		code := token()
		claims := map[string]any{
			"iss": googleIssuer, "sub": subject, "aud": "reve-test", "exp": time.Now().Add(time.Minute).Unix(),
			"iat": time.Now().Unix(), "nonce": q.Get("nonce"), "email": email, "email_verified": true,
		}
		for claim, value := range override {
			claims[claim] = value
		}
		grants.Store(code, googleTestGrant{challenge: q.Get("code_challenge"), claims: claims})
		return flow{cookie, q.Get("state"), code}
	}
	callback := func(flow flow, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		return request(http.MethodGet, googleCallbackPath+"?state="+flow.state+"&code="+flow.code,
			"", http.StatusSeeOther, cookie)
	}
	assertRole := func(session *http.Cookie, role, email string) {
		t.Helper()
		out := request(http.MethodGet, "/api/v1/session", "", http.StatusOK, session)
		var result sessionResult
		if err := json.Unmarshal(out.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.User.Email != email || result.User.Role != role || result.Token != "" {
			t.Fatalf("wrong session user: %+v", result.User)
		}
	}

	passwordLogin := request(http.MethodPost, "/api/v1/session", `{"email":"`+email+`","password":"`+password+`"}`, http.StatusCreated)
	assertRole(findCookie(passwordLogin, sessionCookie), "owner", email)

	gmail := start(email, "google-owner", nil)
	wrongBrowser := *gmail.browser
	wrongBrowser.Value = token()
	assertOutcome(callback(gmail, &wrongBrowser), "rejected")
	mismatchedState := gmail
	mismatchedState.state = token()
	assertOutcome(callback(mismatchedState, gmail.browser), "rejected")

	out := callback(gmail, gmail.browser)
	if redirect := out.Header().Get("Location"); redirect != returnTo {
		t.Fatalf("Google did not restore the workspace URL: %s", redirect)
	}
	session := findCookie(out, sessionCookie)
	if !session.Secure || !session.HttpOnly || session.SameSite != http.SameSiteStrictMode {
		t.Fatalf("invalid workspace session cookie: %v", session)
	}
	assertRole(session, "owner", email)
	request(http.MethodGet, "/api/v1/properties/"+propertyID, "", http.StatusOK, session)
	request(http.MethodGet, "/api/v1/properties/"+otherPropertyID, "", http.StatusNotFound, session)
	assertOutcome(callback(gmail, gmail.browser), "rejected")
	switched := request(http.MethodPost, "/api/v1/session/role", `{"role":"manager"}`, http.StatusOK, session)
	assertRole(findCookie(switched, sessionCookie), "manager", email)

	renamed := start("renamed-owner@gmail.com", "google-owner", nil)
	assertRole(findCookie(callback(renamed, renamed.browser), sessionCookie), "owner", email)
	newSubject := start(email, "google-imposter", nil)
	assertOutcome(callback(newSubject, newSubject.browser), "rejected")
	pending := start("reve-pilot-pending@gmail.com", "google-pending", nil)
	assertOutcome(callback(pending, pending.browser), "rejected")

	for name, claims := range map[string]map[string]any{
		"nonce":     {"nonce": "wrong"},
		"audience":  {"aud": "another-client"},
		"presenter": {"azp": "another-client"},
		"issuer":    {"iss": "https://another-provider.test"},
		"expiry":    {"exp": time.Now().Add(-time.Minute).Unix()},
		"email":     {"email_verified": false},
	} {
		t.Run(name, func(t *testing.T) {
			invalid := start(email, "google-owner", claims)
			assertOutcome(callback(invalid, invalid.browser), "rejected")
		})
	}

	cancelled := start(email, "google-owner", nil)
	out = request(http.MethodGet, googleCallbackPath+"?state="+cancelled.state+"&error=access_denied",
		"", http.StatusSeeOther, cancelled.browser)
	assertOutcome(out, "cancelled")
	assertOutcome(callback(cancelled, cancelled.browser), "rejected")

	external := start(otherEmail, "google-worker", nil)
	out = callback(external, external.browser)
	assertOutcome(out, "confirm")
	link := findCookie(out, "__Host-"+googleLinkCookie)
	request(http.MethodPost, googleLinkPath, `{"email":"`+email+`","password":"`+password+`"}`, http.StatusUnauthorized, link)
	request(http.MethodPost, googleLinkPath, `{"email":"`+otherEmail+`","password":"wrong fixture password"}`, http.StatusUnauthorized, link)
	out = request(http.MethodPost, googleLinkPath, `{"email":"`+otherEmail+`","password":"`+password+`"}`, http.StatusCreated, link)
	assertRole(findCookie(out, sessionCookie), "worker", otherEmail)
	request(http.MethodPost, googleLinkPath, `{"email":"`+otherEmail+`","password":"`+password+`"}`, http.StatusUnauthorized, link)
	repeat := start(otherEmail, "google-worker", nil)
	assertRole(findCookie(callback(repeat, repeat.browser), sessionCookie), "worker", otherEmail)

	out = request(http.MethodPost, "/api/v1/session", `{"email":"`+email+`","password":"`+password+`"}`, http.StatusCreated)
	assertRole(findCookie(out, sessionCookie), "owner", email)
	out = request(http.MethodPost, "/api/v1/native/session", `{"email":"`+email+`","password":"`+password+`"}`, http.StatusCreated)
	var native sessionResult
	if err := json.Unmarshal(out.Body.Bytes(), &native); err != nil || !validToken(native.Token) || native.User.Email != email {
		t.Fatalf("native password flow changed: %v", err)
	}
}
