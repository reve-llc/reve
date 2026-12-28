package main

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type deviceAccount struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Role       string `json:"role"`
	PropertyID string `json:"propertyId"`
	Status     string `json:"status"`
}

type deviceInvitation struct {
	invitation
	Account deviceAccount `json:"account"`
}

// Only the issuing manager can manage a login, and only while still assigned.
const managedDevice = ` FROM users d
    JOIN property_members m ON m.property_id=d.device_property_id AND m.user_id=d.device_issuer_id
    WHERE d.device_issuer_id=$1`

func (a *app) deviceAccounts(w http.ResponseWriter, r *http.Request, manager user) {
	if manager.Role != "manager" {
		writeError(w, http.StatusForbidden, "Only managers can manage invitations.")
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT d.id,d.name,d.role,d.device_property_id,
		CASE WHEN d.device_code_expires_at>now() THEN 'pending'
			WHEN d.device_code_hash IS NOT NULL THEN 'expired'
			WHEN EXISTS(SELECT FROM sessions s WHERE s.user_id=d.id AND s.expires_at>now()) THEN 'active'
			ELSE 'inactive' END`+managedDevice+` ORDER BY d.name,d.id`, manager.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	accounts, err := pgx.CollectRows(rows, pgx.RowToStructByPos[deviceAccount])
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, accounts)
}

func (a *app) issueDeviceCode(w http.ResponseWriter, r *http.Request, manager user) {
	if manager.Role != "manager" {
		writeError(w, http.StatusForbidden, "Only managers can manage invitations.")
		return
	}
	var result deviceInvitation
	d := &result.Account
	d.ID = r.PathValue("id")
	if d.ID == "" {
		var input struct {
			Name       string `json:"name"`
			Role       string `json:"role"`
			PropertyID string `json:"propertyId"`
		}
		if !readJSON(w, r, &input) {
			return
		}
		d.Name, d.Role, d.PropertyID = strings.TrimSpace(input.Name), input.Role, input.PropertyID
		if accountNameTooLong(d.Name) {
			writeError(w, http.StatusBadRequest, errAccountNameLength.Error())
			return
		}
		if d.Name == "" || !validID(d.PropertyID) || (d.Role != "owner" && d.Role != "worker" && d.Role != "inspector") {
			writeError(w, http.StatusBadRequest, "Enter a name and choose a property and a worker, owner or inspector role.")
			return
		}
	} else if !validID(d.ID) {
		missing(w)
		return
	}
	ctx := r.Context()
	revoke := r.Method == http.MethodDelete
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		if d.ID == "" {
			if err := tx.QueryRow(ctx, `INSERT INTO users(name,role,device_property_id,device_issuer_id)
				SELECT $1,$2,property_id,user_id FROM property_members WHERE property_id=$3 AND user_id=$4
				RETURNING id`, d.Name, d.Role, d.PropertyID, manager.ID).Scan(&d.ID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO property_members(property_id,user_id) VALUES($1,$2)`, d.PropertyID, d.ID); err != nil {
				return err
			}
		} else {
			// Serialize replacement and revocation with redemption on the same user row.
			if err := tx.QueryRow(ctx, `SELECT d.name,d.role,d.device_property_id`+managedDevice+` AND d.id=$2 FOR UPDATE OF d`, manager.ID, d.ID).Scan(&d.Name, &d.Role, &d.PropertyID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1`, d.ID); err != nil {
				return err
			}
		}
		if revoke {
			_, err := tx.Exec(ctx, `UPDATE users SET device_code_hash=NULL,device_code_expires_at=NULL WHERE id=$1`, d.ID)
			return err
		}
		result.Token = token()
		d.Status = "pending"
		return tx.QueryRow(ctx, `UPDATE users SET device_code_hash=$2,device_code_expires_at=now()+interval '48 hours'
			WHERE id=$1 RETURNING device_code_expires_at`, d.ID, tokenHash(result.Token)).Scan(&result.ExpiresAt)
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		missing(w)
	case err != nil:
		serverError(w, err)
	case revoke:
		w.WriteHeader(http.StatusNoContent)
	default:
		writeJSON(w, http.StatusCreated, result)
	}
}

func (a *app) redeemDeviceCode(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Token string `json:"token"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if !a.allowAuthAttempts(w, r, authBudget{bucket: "invitation", limit: 60, window: time.Minute}) {
		return
	}
	if !validToken(input.Token) {
		writeError(w, http.StatusBadRequest, "Enter a valid invitation link or code.")
		return
	}
	native := r.URL.Path == "/api/v1/native/session/invitation"
	value := token()
	var result sessionResult
	account := &result.User
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `UPDATE users d SET device_code_hash=NULL,device_code_expires_at=NULL
			WHERE d.device_code_hash=$1 AND d.device_code_expires_at>now()
			AND EXISTS(SELECT FROM property_members m JOIN users u ON u.id=m.user_id
				WHERE m.property_id=d.device_property_id AND u.id=d.device_issuer_id AND u.role='manager')
			AND EXISTS(SELECT FROM property_members m WHERE m.property_id=d.device_property_id AND m.user_id=d.id)
			RETURNING d.id,d.name,d.role`, tokenHash(input.Token)).Scan(&account.ID, &account.Name, &account.Role)
		if err != nil {
			return err
		}
		account.Roles = []string{account.Role}
		_, err = tx.Exec(ctx, `INSERT INTO sessions(token_hash,user_id,expires_at) VALUES($1,$2,'infinity')`, tokenHash(value), account.ID)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusBadRequest, "This invitation is invalid, expired or already used. Ask your manager for a new one.")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if native {
		result.Token = value
	} else {
		a.setSessionCookie(w, value, int(sessionLife.Seconds()))
	}
	writeJSON(w, http.StatusCreated, result)
}
