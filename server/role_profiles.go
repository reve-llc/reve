package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

func (account *user) loadRoles(ctx context.Context, db queryRow) error {
	return db.QueryRow(ctx, `SELECT ARRAY(
		SELECT role FROM users WHERE id = $1 OR login_id = $1 ORDER BY role
	)`, account.loginID).Scan(&account.Roles)
}

func (a *app) getSession(w http.ResponseWriter, r *http.Request, account user) {
	if err := account.loadRoles(r.Context(), a.db); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sessionResult{User: account})
}

func (a *app) switchRole(w http.ResponseWriter, r *http.Request, account user) {
	native := r.URL.Path == "/api/v1/native/session/role"
	if native != (r.Header.Get("Authorization") != "") {
		writeError(w, http.StatusUnauthorized, "Sign in to continue.")
		return
	}
	var input struct {
		Role string `json:"role"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if account.Email == "" {
		writeError(w, http.StatusForbidden, "This invitation is for a single role.")
		return
	}
	if input.Role != "manager" && input.Role != "owner" && input.Role != "worker" && input.Role != "inspector" {
		writeError(w, http.StatusBadRequest, "Choose a workspace role.")
		return
	}

	ctx := r.Context()
	next := account
	value := token()
	var expiresAt time.Time
	denied := false
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT id,role FROM users
			WHERE (id = $1 OR login_id = $1) AND role = $2`, account.loginID, input.Role).Scan(&next.ID, &next.Role)
		if errors.Is(err, pgx.ErrNoRows) {
			denied = true
		}
		if err != nil {
			return err
		}
		if err := next.loadRoles(ctx, tx); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `DELETE FROM sessions
			WHERE token_hash = $1 AND user_id = $2 AND expires_at > now()
			RETURNING expires_at`, tokenHash(requestToken(r)), account.ID).Scan(&expiresAt)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO sessions (token_hash,user_id,expires_at) VALUES ($1,$2,$3)`,
			tokenHash(value), next.ID, expiresAt)
		return err
	})
	switch {
	case denied:
		writeError(w, http.StatusForbidden, "That workspace role is unavailable.")
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, http.StatusUnauthorized, "Sign in to continue.")
	case err != nil:
		serverError(w, err)
	default:
		result := sessionResult{User: next}
		if native {
			result.Token = value
		} else {
			a.setSessionCookie(w, value, max(1, int(time.Until(expiresAt).Seconds())))
		}
		writeJSON(w, http.StatusOK, result)
	}
}
