package main

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/reve-llc/reve/server/integration"
)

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
	var admin, address string
	sender := r.Header.Get("X-Reve-Verified-From")
	const permitted = `SELECT c.manager_id,s.address FROM booking_email_sources s JOIN booking_connections c ON c.id=s.connection_id
		WHERE s.connection_id=$1 AND s.bearer_hash=$2 AND s.sender=$3`
	hash := tokenHash(bearer)
	err := a.db.QueryRow(ctx, permitted, id, hash, sender).Scan(&admin, &address)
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
		if err := tx.QueryRow(ctx, permitted, id, hash, sender).Scan(&admin, &address); err != nil {
			return err
		}
		route, err := loadMailRoute(ctx, tx, id, admin)
		if err != nil {
			return err
		}
		if !route.accepts(sender, address) {
			return pgx.ErrNoRows
		}
		origin, err := route.origin(r.Header, id, sender, address, raw)
		if err != nil {
			return err
		}
		if origin != "verified" {
			return recordRelayCheck(ctx, tx, id, origin, sender, raw)
		}
		return receiveBookingEmail(ctx, tx, id, admin, route, address, sender, raw)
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
	Parser    string    `json:"parser"`
	Retryable bool      `json:"retryable"`
	Files     []string  `json:"files"`
}

type emailView struct {
	Offset         int             `json:"offset"`
	More           bool            `json:"more"`
	Sender         string          `json:"sender"`
	ApprovedSender string          `json:"approvedSender"`
	Address        string          `json:"address"`
	TestedAt       *time.Time      `json:"testedAt"`
	VerifiedAt     *time.Time      `json:"verifiedAt"`
	Problem        string          `json:"problem"`
	Bearer         string          `json:"bearer,omitempty"`
	Deliveries     []emailDelivery `json:"deliveries"`
}

// Vrbo and Expedia downloads require the original, still-active rental
// or allocation. The delivery list must use the same check as the file.
func mailFileMappings(ctx context.Context, tx pgx.Tx, id, admin string, route mailRoute) ([]string, error) {
	cfg := bookingSource(admin, route.Account)
	rows, err := tx.Query(ctx, `SELECT m.id,l.listing_id,l.external_unit_id FROM booking_mappings m
		JOIN booking_listings l ON l.id=m.listing_key WHERE l.connection_id=$1 AND m.ended_at IS NULL AND l.state='confirmed'`, id)
	type mapping struct{ ID, Listing, Unit string }
	items, err := collect(rows, err, pgx.RowToStructByPos[mapping])
	if err != nil {
		return nil, err
	}
	var allowed []string
	for _, m := range items {
		if route.Account.Channel == integration.Expedia {
			a := cfg.lodging(m.ID, m.Listing, m.Unit)
			if !slices.Contains(a.Email, integration.OpAttachment) || !slices.Contains(a.Email, integration.OpMessages) {
				continue
			}
		} else if !cfg.rentalAccess(m.ID, m.Listing, m.Unit).Inbox {
			continue
		}
		allowed = append(allowed, m.ID)
	}
	return allowed, nil
}

func (v *emailView) load(ctx context.Context, tx pgx.Tx, id, admin string, route mailRoute) error {
	v.ApprovedSender = route.Sender
	err := tx.QueryRow(ctx, `SELECT sender,address,tested_at,verified_at,problem FROM booking_email_sources WHERE connection_id=$1`, id).
		Scan(&v.Sender, &v.Address, &v.TestedAt, &v.VerifiedAt, &v.Problem)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if v.Address != "" && !route.accepts(v.Sender, v.Address) {
		v.Problem = "The approved relay settings changed. Replace this address before forwarding."
		v.VerifiedAt, v.TestedAt = nil, nil
		v.Address = ""
	}
	agoda := !route.Simulated && route.Account.Channel == integration.Agoda
	scoped := !route.Simulated && (route.Account.Channel == integration.Vrbo || route.Account.Channel == integration.Expedia)
	var messages, files, mappings []string
	if scoped {
		var denied *integration.CapabilityError
		if err = requireBookingMethod(ctx, tx, id, integration.Email, integration.OpAttachment); err == nil {
			mappings, err = mailFileMappings(ctx, tx, id, admin, route)
		}
		if err != nil && !errors.As(err, &denied) {
			return err
		}
	}
	if agoda {
		messages, files, err = agodaMailAccess(ctx, tx, id, admin, route)
		if err != nil {
			return err
		}
	}
	rows, err := tx.Query(ctx, `SELECT d.id,d.message_id,d.received_at,d.outcome,d.reason,d.attempts,
			COALESCE(n.kind,''),COALESCE(n.record_key,''),COALESCE(n.revision,0),
			d.parser,COALESCE(d.original IS NOT NULL AND d.recipient=$4 AND d.received_at>now()-interval '30 days', false),
			ARRAY(SELECT id::text FROM booking_email_files WHERE notice_id=n.id AND (NOT $5 OR g.thread_id=ANY($7::uuid[]))
				AND (NOT $8 OR EXISTS(SELECT FROM guest_threads t WHERE t.id=g.thread_id AND t.host_mapping=ANY($9::uuid[])
					AND t.retain_until>now() AND NOT t.purged)) ORDER BY id)
		FROM booking_email_deliveries d LEFT JOIN booking_email_notices n ON n.id=d.notice_id
		LEFT JOIN booking_units u ON u.id=n.unit_id
		LEFT JOIN guest_messages g ON g.id=n.guest_message_id
		WHERE d.connection_id=$1 AND (NOT $5 OR n.kind IS DISTINCT FROM 'message' OR g.thread_id=ANY($6::uuid[])) AND (n.id IS NULL OR EXISTS(
			SELECT FROM property_members WHERE user_id=$2 AND property_id=u.property_id))
		ORDER BY d.outcome='review' DESC,d.received_at DESC,d.id LIMIT 51 OFFSET $3`, id, admin, v.Offset, v.Address, agoda, messages, files, scoped, mappings)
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
			route, err := loadMailRoute(ctx, tx, id, u.ID)
			if err != nil {
				return err
			}
			if !route.Simulated && route.Account.Channel == integration.Agoda {
				_, threads, err := agodaMailAccess(ctx, tx, id, u.ID, route)
				if err != nil {
					return err
				}
				if err := tx.QueryRow(ctx, `SELECT f.id FROM booking_email_files f JOIN booking_email_notices n ON n.id=f.notice_id
					JOIN guest_messages g ON g.id=n.guest_message_id WHERE f.id=$1 AND n.connection_id=$2 AND g.thread_id=ANY($3::uuid[])`, file, id, threads).Scan(&file); err != nil {
					return err
				}
			}
			if !route.Simulated && (route.Account.Channel == integration.Vrbo || route.Account.Channel == integration.Expedia) {
				mappings, err := mailFileMappings(ctx, tx, id, u.ID, route)
				if err != nil {
					return err
				}
				if err := tx.QueryRow(ctx, `SELECT f.id FROM booking_email_files f JOIN booking_email_notices n ON n.id=f.notice_id
					JOIN guest_messages g ON g.id=n.guest_message_id JOIN guest_threads t ON t.id=g.thread_id
					WHERE f.id=$1 AND n.connection_id=$2 AND t.host_mapping=ANY($3::uuid[])`, file, id, mappings).Scan(&file); err != nil {
					return err
				}
			}
			return tx.QueryRow(ctx, `SELECT f.content FROM booking_email_files f JOIN booking_email_notices n ON n.id=f.notice_id
				JOIN booking_units b ON b.id=n.unit_id JOIN property_members p ON p.property_id=b.property_id
				WHERE n.connection_id=$1 AND f.id=$2 AND p.user_id=$3
                 AND (n.guest_message_id IS NULL OR EXISTS(SELECT FROM guest_messages m JOIN guest_threads t ON t.id=m.thread_id
                    JOIN booking_mappings map ON map.unit_id=t.unit_id AND map.ended_at IS NULL
                    JOIN booking_listings l ON l.id=map.listing_key AND l.connection_id=t.connection_id AND l.state='confirmed'
                    WHERE m.id=n.guest_message_id AND t.retain_until>now() AND NOT t.purged))`, id, file, u.ID).Scan(&content)
		}
		route, err := loadMailRoute(ctx, tx, id, u.ID)
		if err != nil {
			return err
		}
		if r.Method == http.MethodPost {
			switch in.Action {
			case "rotate":
				addr, err := mail.ParseAddress(in.Sender)
				if err != nil || addr.Address != in.Sender || !validEmail(in.Sender) {
					return invalidBooking("Enter the exact sender address.")
				}
				if !route.Simulated && in.Sender != route.Sender {
					return workConflict("Use the sender approved by the operator for this account.")
				}
				view.Bearer = token()
				address := "booking-" + hex.EncodeToString(randBytes()[:16]) + "@" + route.Domain
				_, err = tx.Exec(ctx, `INSERT INTO booking_email_sources(connection_id,sender,bearer_hash,address) VALUES($1,$2,$3,$4)
					ON CONFLICT(connection_id) DO UPDATE SET sender=excluded.sender,bearer_hash=excluded.bearer_hash,
						address=excluded.address,tested_at=NULL,verified_at=NULL,problem=''`,
					id, in.Sender, tokenHash(view.Bearer), address)
				if err != nil {
					return err
				}
			case "revoke":
				if _, err := tx.Exec(ctx, `DELETE FROM booking_email_sources WHERE connection_id=$1`, id); err != nil {
					return err
				}
			case "retry":
				if !validID(in.Delivery) {
					return pgx.ErrNoRows
				}
				if err := retryBookingEmail(ctx, tx, id, u.ID, in.Delivery, route); err != nil {
					return err
				}
			default:
				return invalidBooking("Choose rotate, revoke or retry.")
			}
		}
		return view.load(ctx, tx, id, u.ID, route)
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

func retryBookingEmail(ctx context.Context, tx pgx.Tx, id, admin, delivery string, route mailRoute) error {
	var raw []byte
	var sender, address string
	err := tx.QueryRow(ctx, `SELECT d.original,d.sender,d.recipient FROM booking_email_deliveries d
					JOIN booking_email_sources s ON s.connection_id=d.connection_id AND s.sender=d.sender
					WHERE d.connection_id=$1 AND d.id=$2 AND d.outcome='review' AND d.recipient=s.address
						AND d.original IS NOT NULL AND d.received_at>now()-interval '30 days'`, id, delivery).Scan(&raw, &sender, &address)
	if err != nil {
		return err
	}
	if !route.accepts(sender, address) {
		return pgx.ErrNoRows
	}
	msg, _, err := readBookingMail(raw, sender)
	if err != nil {
		return err
	}
	return processBookingEmail(ctx, tx, id, admin, delivery, route, msg)
}
