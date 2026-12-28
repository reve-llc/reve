package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/crypto/bcrypt"
)

const (
	sessionCookie     = "reve_session"
	sessionLife       = 365 * 24 * time.Hour
	sessionRenewAfter = 24 * time.Hour
)

var dummyPasswordHash, _ = bcrypt.GenerateFromPassword([]byte("invalid-account-sentinel"), bcrypt.DefaultCost)
var errInvitation = errors.New("invitation is invalid or unavailable")

type user struct {
	ID      string   `json:"id"`
	Email   string   `json:"email"`
	Name    string   `json:"name"`
	Role    string   `json:"role"`
	Roles   []string `json:"roles,omitempty"`
	loginID string
}

type sessionResult struct {
	User  user   `json:"user"`
	Token string `json:"token,omitempty"`
}

func token() string {
	return base64.RawURLEncoding.EncodeToString(randBytes())
}

func randBytes() []byte {
	bytes := make([]byte, 32)
	rand.Read(bytes)
	return bytes
}

func tokenHash(value string) []byte {
	hash := sha256.Sum256([]byte(value))
	return hash[:]
}

func validToken(value string) bool {
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(value)
	return err == nil && len(decoded) == 32
}

func requestToken(r *http.Request) string {
	if header := r.Header.Get("Authorization"); header != "" {
		prefix, value, found := strings.Cut(header, " ")
		if found && strings.EqualFold(prefix, "Bearer") {
			return value
		}
		return ""
	}
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		return cookie.Value
	}
	return ""
}

func (a *app) authenticate(r *http.Request) (user, time.Time, error) {
	value := requestToken(r)
	if !validToken(value) {
		return user{}, time.Time{}, pgx.ErrNoRows
	}
	var account user
	var expiresAt pgtype.Timestamptz
	err := a.db.QueryRow(r.Context(), `SELECT u.id, COALESCE(login.email,''), login.name, u.role, login.id, s.expires_at
		FROM sessions s JOIN users u ON s.user_id = u.id
		JOIN users login ON login.id = COALESCE(u.login_id, u.id)
		WHERE s.token_hash = $1 AND s.expires_at > now()`,
		tokenHash(value)).Scan(&account.ID, &account.Email, &account.Name, &account.Role, &account.loginID, &expiresAt)
	return account, expiresAt.Time, err
}

func (a *app) renewSession(w http.ResponseWriter, r *http.Request, expiresAt time.Time) error {
	// pgx maps PostgreSQL infinity to a zero Time. An invitation session
	// lasts until revocation, but the browser cookie needs a fresh lifetime.
	if expiresAt.IsZero() {
		if r.URL.Path == "/api/v1/session" && r.Header.Get("Authorization") == "" {
			a.setSessionCookie(w, requestToken(r), int(sessionLife.Seconds()))
		}
		return nil
	}
	// Role switches replace the credential and set their own cookie.
	if time.Until(expiresAt) > sessionLife-sessionRenewAfter ||
		r.URL.Path == "/api/v1/session/role" || r.URL.Path == "/api/v1/native/session/role" {
		return nil
	}
	// Only one concurrent request needs to renew this session. Never recreate
	// a session deleted by sign-out or a switch to another role.
	value := requestToken(r)
	updated, err := a.db.Exec(r.Context(), `UPDATE sessions SET expires_at = $1
		WHERE token_hash = $2 AND expires_at = $3 AND expires_at > now()`,
		time.Now().Add(sessionLife), tokenHash(value), expiresAt)
	if err != nil {
		return err
	}
	if updated.RowsAffected() == 1 && r.Header.Get("Authorization") == "" {
		a.setSessionCookie(w, value, int(sessionLife.Seconds()))
	}
	return nil
}

func (a *app) startSession(w http.ResponseWriter, r *http.Request) {
	linkGoogle := r.URL.Path == googleLinkPath
	if linkGoogle && !a.googleAvailable(r) {
		missing(w)
		return
	}
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(input.Email))
	if !validEmail(email) || !validPassword(input.Password) {
		writeError(w, http.StatusUnauthorized, "Incorrect email or password.")
		return
	}
	if !a.allowAuthAttempts(w, r,
		authBudget{bucket: "password", limit: 120, window: time.Minute},
		authBudget{bucket: "email:" + hex.EncodeToString(tokenHash(email)), limit: 12, window: 5 * time.Minute},
	) {
		return
	}
	var account user
	var hash []byte
	err := a.db.QueryRow(r.Context(), `SELECT id, email, name, role, password_hash FROM users WHERE email = $1`, email).
		Scan(&account.ID, &account.Email, &account.Name, &account.Role, &hash)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		serverError(w, err)
		return
	}
	if errors.Is(err, pgx.ErrNoRows) {
		hash = dummyPasswordHash
	}
	if hashErr := bcrypt.CompareHashAndPassword(hash, []byte(input.Password)); hashErr != nil || err != nil {
		writeError(w, http.StatusUnauthorized, "Incorrect email or password.")
		return
	}

	value := token()
	account.loginID = account.ID
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		if linkGoogle {
			if err := a.completeGoogleLink(r, tx, account); err != nil {
				return err
			}
		}
		if err := account.loadRoles(ctx, tx); err != nil {
			return err
		}
		return storeSession(r, tx, account.ID, value)
	})
	if errors.Is(err, errGoogleLink) {
		writeError(w, http.StatusUnauthorized, "Could not link this Google account. Start Google sign-in again, or use your Reve password to sign in.")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	result := sessionResult{User: account}
	if r.URL.Path == "/api/v1/native/session" {
		result.Token = value
	} else {
		if linkGoogle {
			a.setGoogleCookie(w, googleLinkCookie, "", -1)
		}
		a.setSessionCookie(w, value, int(sessionLife.Seconds()))
	}
	writeJSON(w, http.StatusCreated, result)
}

func storeSession(r *http.Request, tx pgx.Tx, accountID, value string) error {
	ctx := r.Context()
	if previous := requestToken(r); validToken(previous) {
		if _, err := tx.Exec(ctx, `DELETE FROM sessions s USING users u
			WHERE s.token_hash = $1 AND s.user_id = u.id AND COALESCE(u.login_id, u.id) = $2`, tokenHash(previous), accountID); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO sessions (token_hash,user_id,expires_at) VALUES ($1,$2,$3)`,
		tokenHash(value), accountID, time.Now().Add(sessionLife))
	return err
}

func (a *app) setSessionCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: value, Path: "/api/v1", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Secure: !a.localHTTP, MaxAge: maxAge})
}

func (a *app) endSession(w http.ResponseWriter, r *http.Request) {
	value := requestToken(r)
	if !validToken(value) {
		writeError(w, http.StatusUnauthorized, "Sign in to continue.")
		return
	}
	// The token authorizes deletion of this single session even after it
	// expires, so a device can complete a queued sign-out after reconnecting.
	if _, err := a.db.Exec(r.Context(), `DELETE FROM sessions WHERE token_hash = $1`, tokenHash(value)); err != nil {
		serverError(w, err)
		return
	}
	a.setSessionCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

type invitation struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expiresAt"`
}

func (a *app) createInvitation(w http.ResponseWriter, r *http.Request, account user) {
	var input struct {
		Email      string `json:"email"`
		Role       string `json:"role"`
		PropertyID string `json:"propertyId"`
	}
	if account.Role != "manager" {
		writeError(w, http.StatusForbidden, "Only managers can invite users.")
		return
	}
	if !readJSON(w, r, &input) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(input.Email))
	if !validEmail(email) || !validID(input.PropertyID) || (input.Role != "owner" && input.Role != "worker" && input.Role != "inspector") {
		writeError(w, http.StatusBadRequest, "Enter an email address, an assigned property, and an owner, worker or inspector role.")
		return
	}
	result, err := issueInvitation(r.Context(), a.db, email, input.Role, input.PropertyID, &account.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		missing(w)
	} else if err != nil {
		serverError(w, err)
	} else {
		writeJSON(w, http.StatusCreated, result)
	}
}

type queryRow interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func issueInvitation(ctx context.Context, db queryRow, email, role, property string, issuer *string) (invitation, error) {
	value := token()
	result := invitation{Token: value}
	err := db.QueryRow(ctx, `INSERT INTO invitations (token_hash, email, role, property_id, issued_by, expires_at)
		SELECT $1,$2,$3,p.id,$5::uuid,now() + interval '48 hours' FROM properties p
		WHERE p.id = $4 AND ($5::uuid IS NULL OR EXISTS (
			SELECT FROM property_members m JOIN users u ON u.id = m.user_id
			WHERE m.property_id = p.id AND m.user_id = $5 AND u.role = 'manager'))
		RETURNING expires_at`, tokenHash(value), email, role, property, issuer).Scan(&result.ExpiresAt)
	return result, err
}

// The web forms limit account names to 160 UTF-16 code units.
func accountNameTooLong(name string) bool {
	return len(utf16.Encode([]rune(name))) > 160
}

var errAccountNameLength = errors.New("Use up to 160 characters for your name.")

func (a *app) acceptInvitation(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Token    string `json:"token"`
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	name := strings.TrimSpace(input.Name)
	if !validToken(input.Token) || !validPassword(input.Password) {
		writeError(w, http.StatusBadRequest, "Enter an invitation code and a password of 12 to 72 bytes.")
		return
	}
	if !a.allowAuthAttempts(w, r, authBudget{bucket: "invitation", limit: 60, window: time.Minute}) {
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		var email, role, property string
		err := tx.QueryRow(ctx, `UPDATE invitations i SET accepted_at = now()
			WHERE i.token_hash = $1 AND i.accepted_at IS NULL AND i.expires_at > now()
			AND (i.issued_by IS NULL OR EXISTS (
				SELECT FROM property_members m JOIN users u ON u.id = m.user_id
				WHERE m.property_id = i.property_id AND m.user_id = i.issued_by AND u.role = 'manager'))
			RETURNING i.email, i.role, i.property_id`, tokenHash(input.Token)).Scan(&email, &role, &property)
		if errors.Is(err, pgx.ErrNoRows) {
			return errInvitation
		}
		if err != nil {
			return err
		}
		// Lock each email through account creation, including concurrent acceptance of distinct codes.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1)::bigint)`, email); err != nil {
			return err
		}
		var id, existingRole string
		var existingHash []byte
		err = tx.QueryRow(ctx, `SELECT id, role, password_hash FROM users WHERE email = $1`, email).Scan(&id, &existingRole, &existingHash)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			if accountNameTooLong(name) {
				return errAccountNameLength
			}
			if name == "" {
				return fmt.Errorf("%w: new account needs a name", errInvitation)
			}
			hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
			if err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `INSERT INTO users (email,name,role,password_hash)
				VALUES ($1,$2,$3,$4) RETURNING id`, email, name, role, hash).Scan(&id); err != nil {
				return err
			}
		case err != nil:
			return err
		case bcrypt.CompareHashAndPassword(existingHash, []byte(input.Password)) != nil:
			return errInvitation
		}
		if existingRole != "" && existingRole != role {
			err = tx.QueryRow(ctx, `INSERT INTO users (login_id,name,role)
				SELECT id,name,$2 FROM users WHERE id = $1
				ON CONFLICT (login_id,role) DO UPDATE SET name = excluded.name RETURNING id`, id, role).Scan(&id)
			if err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO property_members (property_id,user_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, property, id)
		return err
	})
	if errors.Is(err, errAccountNameLength) {
		writeError(w, http.StatusBadRequest, err.Error())
	} else if errors.Is(err, errInvitation) {
		writeError(w, http.StatusBadRequest, "Could not accept that invitation. Check the code and password, and include your name for a new account.")
	} else if err != nil {
		serverError(w, err)
	} else {
		w.WriteHeader(http.StatusNoContent)
	}
}
