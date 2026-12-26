package main

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/reve-llc/reve/server/integration"
)

// A production relay may only attest the sender approved for this account.
func checkRelaySender(ctx context.Context, tx pgx.Tx, connection, admin, sender string) error {
	var account integration.BookingAccount
	var simulated bool
	if err := tx.QueryRow(ctx, `SELECT channel,external_id,simulated FROM booking_connections WHERE id=$1`, connection).Scan(&account.Channel, &account.ExternalID, &simulated); err != nil {
		return err
	}
	if !simulated && sender != bookingSource(admin, account).EmailSender {
		return pgx.ErrNoRows
	}
	return nil
}

// Both intake and review lock the account before checking the source or
// changing a delivery. A revocation invalidates the relay even after reconnect.
func lockEmailAccount(ctx context.Context, tx pgx.Tx, connection, admin string) error {
	properties, err := bookingProperties(ctx, tx, admin)
	if err != nil {
		return err
	}
	if err = tx.QueryRow(ctx, `SELECT c.id FROM booking_connections c WHERE `+managedBookingConnection+`
		AND c.id=$3 FOR UPDATE`, admin, properties, connection).Scan(&connection); err != nil {
		return err
	}
	return requireBookingMethod(ctx, tx, connection, integration.Email, integration.OpSync)
}

// The relay authenticates the original envelope before forwarding. Sender
// headers in a message alone are never authorization to import it.
func (a *app) receiveEmail(w http.ResponseWriter, r *http.Request) {
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || !validToken(bearer) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if kind != "message/rfc822" {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		return
	}
	ctx := r.Context()
	var admin string
	sender := r.Header.Get("X-Reve-Verified-From")
	const permitted = `SELECT c.manager_id FROM booking_email_sources s JOIN booking_connections c ON c.id=s.connection_id
		WHERE s.connection_id=$1 AND s.bearer_hash=$2 AND s.sender=$3`
	hash := tokenHash(bearer)
	err := a.db.QueryRow(ctx, permitted, id, hash, sender).Scan(&admin)
	if errors.Is(err, pgx.ErrNoRows) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	defer r.Body.Close()
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, emailLimit))
	if err != nil {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return
	}
	err = pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		if err := lockEmailAccount(ctx, tx, id, admin); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, permitted, id, hash, sender).Scan(&admin); err != nil {
			return err
		}
		if err := checkRelaySender(ctx, tx, id, admin, sender); err != nil {
			return err
		}
		return receiveBookingEmail(ctx, tx, id, admin, sender, raw)
	})
	var denied *integration.CapabilityError
	switch {
	case err == nil:
		w.WriteHeader(http.StatusAccepted)
	case errors.Is(err, pgx.ErrNoRows) || errors.As(err, &denied):
		w.WriteHeader(http.StatusUnauthorized)
	default:
		writeRecord(w, nil, err)
	}
}

type emailDelivery struct {
	ID        string    `json:"id"`
	MessageID string    `json:"messageId"`
	Received  time.Time `json:"received"`
	Outcome   string    `json:"outcome"`
	Reason    string    `json:"reason"`
	Attempts  int       `json:"attempts"`
	Kind      string    `json:"kind"`
	Record    string    `json:"record"`
	Revision  int64     `json:"revision"`
	Files     []string  `json:"files"`
}

type emailView struct {
	Offset     int             `json:"offset"`
	More       bool            `json:"more"`
	Sender     string          `json:"sender"`
	Bearer     string          `json:"bearer,omitempty"`
	Deliveries []emailDelivery `json:"deliveries"`
}

func (v *emailView) load(ctx context.Context, tx pgx.Tx, id, admin string) error {
	err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT sender FROM booking_email_sources WHERE connection_id=$1),'')`, id).Scan(&v.Sender)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT d.id,d.message_id,d.received_at,d.outcome,d.reason,d.attempts,
			COALESCE(n.kind,''),COALESCE(n.record_key,''),COALESCE(n.revision,0),
			ARRAY(SELECT id::text FROM booking_email_files WHERE notice_id=n.id ORDER BY id)
		FROM booking_email_deliveries d LEFT JOIN booking_email_notices n ON n.id=d.notice_id
		LEFT JOIN booking_units u ON u.id=n.unit_id
		WHERE d.connection_id=$1 AND (n.id IS NULL OR EXISTS(
			SELECT FROM property_members WHERE user_id=$2 AND property_id=u.property_id))
		ORDER BY d.outcome='review' DESC,d.received_at DESC,d.id LIMIT 51 OFFSET $3`, id, admin, v.Offset)
	v.Deliveries, err = collect(rows, err, pgx.RowToStructByPos[emailDelivery])
	if len(v.Deliveries) > 50 {
		v.More = true
		v.Deliveries = v.Deliveries[:50]
	}
	return err
}

func (a *app) bookingEmail(w http.ResponseWriter, r *http.Request, u user) {
	w.Header().Set("Cache-Control", "private, no-store")
	if u.Role != "manager" {
		missing(w)
		return
	}
	file := r.PathValue("file")
	if file == "" && r.Header.Get("X-Reve-Profile") != u.ID {
		writeError(w, http.StatusConflict, "Reload the current workspace.")
		return
	}
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	var in struct{ Action, Sender, Delivery string }
	if r.Method == http.MethodPost && !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	var view emailView
	if raw := r.URL.Query().Get("offset"); raw != "" {
		offset, err := strconv.ParseUint(raw, 10, 31)
		if err != nil {
			writeError(w, http.StatusBadRequest, "Invalid history offset.")
			return
		}
		view.Offset = int(offset)
	}
	var content []byte
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		if err := lockEmailAccount(ctx, tx, id, u.ID); err != nil {
			return err
		}
		if file != "" {
			if !validID(file) {
				return pgx.ErrNoRows
			}
			if err := requireBookingMethod(ctx, tx, id, integration.Email, integration.OpAttachment); err != nil {
				return err
			}
			return tx.QueryRow(ctx, `SELECT f.content FROM booking_email_files f JOIN booking_email_notices n ON n.id=f.notice_id
				JOIN booking_units b ON b.id=n.unit_id JOIN property_members p ON p.property_id=b.property_id
				WHERE n.connection_id=$1 AND f.id=$2 AND p.user_id=$3
                 AND (n.guest_message_id IS NULL OR EXISTS(SELECT FROM guest_messages m JOIN guest_threads t ON t.id=m.thread_id
                    JOIN booking_mappings map ON map.unit_id=t.unit_id AND map.ended_at IS NULL
                    JOIN booking_listings l ON l.id=map.listing_key AND l.connection_id=t.connection_id AND l.state='confirmed'
                    WHERE m.id=n.guest_message_id AND t.retain_until>now() AND NOT t.purged))`, id, file, u.ID).Scan(&content)
		}
		if r.Method == http.MethodPost {
			switch in.Action {
			case "rotate":
				addr, err := mail.ParseAddress(in.Sender)
				if err != nil || addr.Address != in.Sender || !validEmail(in.Sender) {
					return invalidBooking("Enter the exact sender address.")
				}
				if err := checkRelaySender(ctx, tx, id, u.ID, in.Sender); err != nil {
					if errors.Is(err, pgx.ErrNoRows) {
						return workConflict("Use the sender approved by the operator for this account.")
					}
					return err
				}
				view.Bearer = token()
				_, err = tx.Exec(ctx, `INSERT INTO booking_email_sources(connection_id,sender,bearer_hash) VALUES($1,$2,$3)
					ON CONFLICT(connection_id) DO UPDATE SET sender=excluded.sender,bearer_hash=excluded.bearer_hash`,
					id, in.Sender, tokenHash(view.Bearer))
				if err != nil {
					return err
				}
			case "retry":
				if !validID(in.Delivery) {
					return pgx.ErrNoRows
				}
				var raw []byte
				var sender string
				err := tx.QueryRow(ctx, `SELECT d.original,d.sender FROM booking_email_deliveries d
					JOIN booking_email_sources s ON s.connection_id=d.connection_id AND s.sender=d.sender
					WHERE d.connection_id=$1 AND d.id=$2 AND d.outcome='review'`, id, in.Delivery).Scan(&raw, &sender)
				if err != nil {
					return err
				}
				if err := checkRelaySender(ctx, tx, id, u.ID, sender); err != nil {
					return err
				}
				msg, _, err := readBookingMail(raw, sender)
				if err != nil {
					return err
				}
				if err = processBookingEmail(ctx, tx, id, u.ID, in.Delivery, msg); err != nil {
					return err
				}
			default:
				return invalidBooking("Choose rotate or retry.")
			}
		}
		return view.load(ctx, tx, id, u.ID)
	})
	var denied *integration.CapabilityError
	if errors.As(err, &denied) {
		err = workConflict(denied.Error())
	}
	if file != "" && err == nil {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="notification-file"`)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Write(content)
		return
	}
	writeRecord(w, view, err)
}
