package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

const (
	googleIssuer       = "https://accounts.google.com"
	googleCallbackPath = "/api/v1/session/google/callback"
	googleLinkPath     = "/api/v1/session/google/link"
	googleFlowCookie   = "reve_google_flow"
	googleLinkCookie   = "reve_google_link"
	googleFlowLife     = 10 * time.Minute
)

var errGoogleLink = errors.New("Google account cannot be linked")

type googleSignIn struct {
	host     string
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
	client   *http.Client
}

type googleIdentity struct {
	subject       string
	email         string
	authoritative bool
}

func configuredGoogleSignIn(ctx context.Context, localHTTP bool) (*googleSignIn, error) {
	origin := strings.TrimSpace(os.Getenv("REVE_GOOGLE_ORIGIN"))
	clientID := strings.TrimSpace(os.Getenv("REVE_GOOGLE_CLIENT_ID"))
	secret := strings.TrimSpace(os.Getenv("REVE_GOOGLE_CLIENT_SECRET"))
	if origin == "" && clientID == "" && secret == "" {
		return nil, nil
	}
	if origin == "" || clientID == "" || secret == "" {
		return nil, errors.New("set REVE_GOOGLE_ORIGIN, REVE_GOOGLE_CLIENT_ID, and REVE_GOOGLE_CLIENT_SECRET together")
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.Path != "" ||
		parsed.RawQuery != "" || parsed.ForceQuery || strings.Contains(origin, "#") {
		return nil, errors.New("REVE_GOOGLE_ORIGIN must be the workspace origin without a path, query, or fragment")
	}
	if parsed.Scheme != "https" {
		host := parsed.Hostname()
		if !localHTTP || parsed.Scheme != "http" || (host != "localhost" && !net.ParseIP(host).IsLoopback()) {
			return nil, errors.New("REVE_GOOGLE_ORIGIN requires HTTPS outside the local loopback setup")
		}
	}
	client := &http.Client{Timeout: 10 * time.Second}
	// Google documents this JWKS URI in its fixed OpenID discovery document.
	keys := oidc.NewRemoteKeySet(oidc.ClientContext(ctx, client), "https://www.googleapis.com/oauth2/v3/certs")
	return &googleSignIn{
		host: parsed.Host,
		oauth: oauth2.Config{
			ClientID: clientID, ClientSecret: secret, Endpoint: google.Endpoint,
			RedirectURL: origin + googleCallbackPath, Scopes: []string{oidc.ScopeOpenID, "email"},
		},
		verifier: oidc.NewVerifier(googleIssuer, keys, &oidc.Config{ClientID: clientID}),
		client:   client,
	}, nil
}

func (g *googleSignIn) verifyCode(ctx context.Context, code, verifier, nonce string) (googleIdentity, error) {
	ctx, cancel := context.WithTimeout(oidc.ClientContext(ctx, g.client), 10*time.Second)
	defer cancel()
	tokens, err := g.oauth.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return googleIdentity{}, errors.New("Google code exchange failed")
	}
	raw, ok := tokens.Extra("id_token").(string)
	if !ok || raw == "" {
		return googleIdentity{}, errors.New("Google did not return an ID token")
	}
	id, err := g.verifier.Verify(ctx, raw)
	if err != nil || id.Nonce != nonce || id.Subject == "" || len(id.Subject) > 255 {
		return googleIdentity{}, errors.New("Google ID token could not be verified")
	}
	var claims struct {
		Email         string
		EmailVerified bool   `json:"email_verified"`
		HostedDomain  string `json:"hd"`
		Presenter     string `json:"azp"`
	}
	if err := id.Claims(&claims); err != nil {
		return googleIdentity{}, errors.New("Google identity claims are invalid")
	}
	email := strings.ToLower(strings.TrimSpace(claims.Email))
	if !claims.EmailVerified || !validEmail(email) ||
		(claims.Presenter != "" && claims.Presenter != g.oauth.ClientID) ||
		(len(id.Audience) != 1 && claims.Presenter != g.oauth.ClientID) {
		return googleIdentity{}, errors.New("Google identity claims are invalid")
	}
	// Google can verify initial ownership of an outside mailbox without
	// controlling its future reassignment. Require the Reve password in that case.
	return googleIdentity{id.Subject, email, claims.HostedDomain != "" || strings.HasSuffix(email, "@gmail.com")}, nil
}

func (a *app) googleAvailable(r *http.Request) bool {
	return a.google != nil && strings.EqualFold(a.google.host, r.Host)
}

func (a *app) googleSignInStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, struct {
		Enabled bool `json:"enabled"`
	}{a.googleAvailable(r)})
}

func (a *app) googleCookieName(name string) string {
	if a.localHTTP {
		return name
	}
	return "__Host-" + name
}

func (a *app) setGoogleCookie(w http.ResponseWriter, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: a.googleCookieName(name), Value: value, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: !a.localHTTP, MaxAge: maxAge,
	})
}

func (a *app) startGoogleSignIn(w http.ResponseWriter, r *http.Request) {
	if !a.googleAvailable(r) {
		missing(w)
		return
	}
	var input struct {
		ReturnTo string `json:"returnTo"`
	}
	if !readJSON(w, r, &input) ||
		!a.allowAuthAttempts(w, r, authBudget{bucket: "google-start", limit: 60, window: time.Minute}) {
		return
	}
	browser, state, nonce, verifier := token(), token(), token(), oauth2.GenerateVerifier()
	err := pgx.BeginFunc(r.Context(), a.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `DELETE FROM google_sign_ins WHERE expires_at <= now()`); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `DELETE FROM google_account_links WHERE expires_at <= now()`); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), `INSERT INTO google_sign_ins (browser_hash,state_hash,verifier,nonce,return_to,expires_at)
			VALUES ($1,$2,$3,$4,$5,$6)`, tokenHash(browser), tokenHash(state), verifier, nonce,
			workspaceReturnPath(input.ReturnTo), time.Now().Add(googleFlowLife))
		return err
	})
	if err != nil {
		serverError(w, err)
		return
	}
	a.setGoogleCookie(w, googleFlowCookie, browser, int(googleFlowLife.Seconds()))
	a.setGoogleCookie(w, googleLinkCookie, "", -1)
	writeJSON(w, http.StatusOK, struct {
		URL string `json:"url"`
	}{a.google.oauth.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier), oidc.Nonce(nonce))})
}

func workspaceReturnPath(value string) string {
	if len(value) > 2048 {
		return "/workspace"
	}
	target, err := url.Parse(value)
	if err != nil || target.IsAbs() || target.Host != "" || strings.ContainsAny(target.Path, "\\\x00\r\n\t") ||
		!workspacePath(target.Path) || !workspacePath(path.Clean(target.Path)) {
		return "/workspace"
	}
	return target.String()
}

func workspacePath(path string) bool {
	return path == "/workspace" || strings.HasPrefix(path, "/workspace/")
}

func (a *app) finishGoogleSignIn(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !a.googleAvailable(r) {
		missing(w)
		return
	}
	redirectSignIn := func(outcome, returnTo string) {
		query := url.Values{"google": {outcome}, "returnTo": {returnTo}}
		http.Redirect(w, r, "/sign-in?"+query.Encode(), http.StatusSeeOther)
	}
	query := r.URL.Query()
	state := query.Get("state")
	browser, cookieErr := r.Cookie(a.googleCookieName(googleFlowCookie))
	if cookieErr != nil || !validToken(browser.Value) || !validToken(state) {
		redirectSignIn("rejected", "/workspace")
		return
	}
	var verifier, nonce, returnTo string
	err := a.db.QueryRow(r.Context(), `DELETE FROM google_sign_ins
		WHERE browser_hash = $1 AND state_hash = $2 AND expires_at > now()
		RETURNING verifier, nonce, return_to`, tokenHash(browser.Value), tokenHash(state)).Scan(&verifier, &nonce, &returnTo)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			slog.Error("could not consume Google sign-in", "error", err)
		}
		redirectSignIn("rejected", "/workspace")
		return
	}
	a.setGoogleCookie(w, googleFlowCookie, "", -1)
	returnTo = workspaceReturnPath(returnTo)
	if query.Get("error") == "access_denied" {
		redirectSignIn("cancelled", returnTo)
		return
	}
	if query.Get("error") != "" || query.Get("code") == "" {
		redirectSignIn("rejected", returnTo)
		return
	}

	identity, err := a.google.verifyCode(r.Context(), query.Get("code"), verifier, nonce)
	if err != nil {
		// Provider responses can contain credentials. Log only the controlled error.
		slog.Warn("Google sign-in rejected", "reason", err.Error())
		redirectSignIn("rejected", returnTo)
		return
	}
	nextSession, nextLink := token(), token()
	var needsPassword bool
	err = pgx.BeginFunc(r.Context(), a.db, func(tx pgx.Tx) error {
		var accountID string
		err := tx.QueryRow(r.Context(), `SELECT id FROM users WHERE google_subject = $1 FOR UPDATE`, identity.subject).Scan(&accountID)
		switch {
		case err == nil:
			return storeSession(r, tx, accountID, nextSession)
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		case !identity.authoritative:
			needsPassword = true
			_, err := tx.Exec(r.Context(), `INSERT INTO google_account_links (browser_hash,email,subject,expires_at)
				VALUES ($1,$2,$3,$4)`, tokenHash(nextLink), identity.email, identity.subject, time.Now().Add(googleFlowLife))
			return err
		}
		err = tx.QueryRow(r.Context(), `SELECT id FROM users WHERE email = $1 FOR UPDATE`, identity.email).Scan(&accountID)
		if errors.Is(err, pgx.ErrNoRows) {
			return errGoogleLink
		}
		if err != nil {
			return err
		}
		if err := bindGoogleSubject(r.Context(), tx, accountID, identity.subject); err != nil {
			return err
		}
		return storeSession(r, tx, accountID, nextSession)
	})
	if err != nil {
		if !errors.Is(err, errGoogleLink) {
			slog.Error("could not complete Google sign-in", "error", err)
		}
		redirectSignIn("rejected", returnTo)
		return
	}
	if needsPassword {
		a.setGoogleCookie(w, googleLinkCookie, nextLink, int(googleFlowLife.Seconds()))
		redirectSignIn("confirm", returnTo)
		return
	}
	a.setSessionCookie(w, nextSession, int(sessionLife.Seconds()))
	http.Redirect(w, r, returnTo, http.StatusSeeOther)
}

func (a *app) completeGoogleLink(r *http.Request, tx pgx.Tx, account user) error {
	link, err := r.Cookie(a.googleCookieName(googleLinkCookie))
	if err != nil || !validToken(link.Value) {
		return errGoogleLink
	}
	var subject string
	err = tx.QueryRow(r.Context(), `DELETE FROM google_account_links
		WHERE browser_hash = $1 AND email = $2 AND expires_at > now()
		RETURNING subject`, tokenHash(link.Value), account.Email).Scan(&subject)
	if errors.Is(err, pgx.ErrNoRows) {
		return errGoogleLink
	}
	if err != nil {
		return err
	}
	return bindGoogleSubject(r.Context(), tx, account.ID, subject)
}

func bindGoogleSubject(ctx context.Context, tx pgx.Tx, accountID, subject string) error {
	tag, err := tx.Exec(ctx, `UPDATE users SET google_subject = $2
		WHERE id = $1 AND (google_subject IS NULL OR google_subject = $2)`, accountID, subject)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "users_google_subject_key" {
		return errGoogleLink
	}
	if err == nil && tag.RowsAffected() != 1 {
		return errGoogleLink
	}
	return err
}
