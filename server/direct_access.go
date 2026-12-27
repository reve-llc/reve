package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

type recoveryResult struct {
	ID    string     `json:"id"`
	Code  string     `json:"code,omitempty"`
	Until *time.Time `json:"until,omitempty"`
}

func currentGuest(ctx context.Context, tx pgx.Tx, r *http.Request) (string, error) {
	var session string
	err := tx.QueryRow(ctx, `SELECT id FROM direct_sessions WHERE token_hash=$1 AND expires_at>clock_timestamp() FOR UPDATE`, directHash(r)).Scan(&session)
	return session, err
}

func (a *app) tripRecovery(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	var in struct {
		Action string `json:"action"`
	}
	res := recoveryResult{ID: r.PathValue("id")}
	if !readJSONLimit(w, r, &in, 1024) || !a.allowAuthAttempts(w, r, authBudget{"guest-code", 90, time.Minute}) {
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		session, err := currentGuest(ctx, tx, r)
		if err != nil {
			return err
		}
		t, _, err := loadTrip(ctx, tx, session, res.ID)
		if err != nil {
			return err
		}
		if !t.Native {
			return pgx.ErrNoRows
		}
		switch in.Action {
		case "issue":
			res.Code = token()
			err = tx.QueryRow(ctx, `UPDATE direct_trips d SET recovery_hash=$1,recovery_until=least(g.retain_until,clock_timestamp()+interval '90 days')
                FROM guest_threads g WHERE d.inquiry_id=$2 AND d.session_id=$3 AND g.id=$4 AND NOT g.purged AND g.retain_until>clock_timestamp()
                RETURNING d.recovery_until`, tokenHash(res.Code), t.ID, session, t.thread).Scan(&res.Until)
		case "revoke":
			tag, e := tx.Exec(ctx, `UPDATE direct_trips SET recovery_hash=NULL,recovery_until=NULL
                WHERE inquiry_id=$1 AND session_id=$2 AND recovery_hash IS NOT NULL`, t.ID, session)
			if e != nil || tag.RowsAffected() == 0 {
				return e
			}
		default:
			return invalidBooking("Choose whether to create or revoke a recovery code.")
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO direct_access_events(inquiry_id,action) VALUES($1,$2)`, t.ID, in.Action)
		return err
	})
	writeRecord(w, res, err)
}

func (a *app) recoverTrip(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	var in struct {
		Code string `json:"code"`
	}
	if !readJSONLimit(w, r, &in, 1024) || !a.allowAuthAttempts(w, r, authBudget{"guest-recover", 60, time.Minute}) {
		return
	}
	ctx := r.Context()
	var res recoveryResult
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		if !validToken(in.Code) || len(in.Code) != 43 || directHash(r) == nil {
			return pgx.ErrNoRows
		}
		hash := tokenHash(in.Code)
		var old, session string
		err := tx.QueryRow(ctx, `SELECT inquiry_id,session_id FROM direct_trips
            WHERE recovery_hash=$1 AND recovery_until>clock_timestamp()`, hash).Scan(&res.ID, &old)
		if err != nil {
			return err
		}
		// Serialize with reads, posts, logout and transfers in both
		// directions. The original browser may already have signed out.
		if _, err = tx.Exec(ctx, `SELECT id FROM direct_sessions WHERE id=$1 OR token_hash=$2 ORDER BY id FOR UPDATE`, old, directHash(r)); err != nil {
			return err
		}
		session, err = currentGuest(ctx, tx, r)
		if err != nil {
			return err
		}
		if session == old {
			return workConflict("This trip is already in My trips on this browser.")
		}
		t, _, err := loadTrip(ctx, tx, old, res.ID)
		if err != nil {
			return err
		}
		if !t.Native {
			return pgx.ErrNoRows
		}
		tag, err := tx.Exec(ctx, `UPDATE direct_trips SET session_id=$1,recovery_hash=NULL,recovery_until=NULL
            WHERE inquiry_id=$2 AND session_id=$3 AND recovery_hash=$4 AND recovery_until>clock_timestamp()`,
			session, t.ID, old, hash)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return pgx.ErrNoRows
		}
		_, err = tx.Exec(ctx, `INSERT INTO direct_access_events(inquiry_id,action) VALUES($1,'recover')`, t.ID)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "This recovery code is unavailable. Check the code or look in My trips.")
		return
	}
	writeRecord(w, res, err)
}
