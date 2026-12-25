package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

// The operator records documentary permission. Owners can narrow it. Neither
// Admin nor Owner input can grant access to an unsupported site or action.
type browserPermission struct {
	Account  b.BookingAccount `json:"account"`
	Owner    string           `json:"owner"`
	Evidence string           `json:"evidence"`
	Expires  time.Time        `json:"expires"`
	Actions  []b.Operation    `json:"actions"`
}

func browserPolicy(id string, account b.BookingAccount) (browserPermission, bool) {
	var permissions map[string]browserPermission
	if json.Unmarshal([]byte(os.Getenv("REVE_BROWSER_PERMISSIONS")), &permissions) != nil {
		return browserPermission{}, false
	}
	p := permissions[id]
	active := p.Account == account && validID(p.Owner) && bookingText(p.Evidence) && time.Now().Before(p.Expires) &&
		slices.Contains(p.Actions, b.OpReservations)
	return p, active
}

func (p browserPermission) replies() bool {
	return slices.Contains(p.Actions, b.OpSendMessage) && slices.Contains(p.Actions, b.OpOperationStatus)
}

// An account-wide session requires one owner with access to every current
// listing. Pending or conflicting mappings cannot participate.
func browserOwner(ctx context.Context, tx pgx.Tx, id, owner string) error {
	var allowed bool
	err := tx.QueryRow(ctx, `SELECT count(*)>0 AND bool_and(l.state='confirmed' AND u.id IS NOT NULL AND p.user_id IS NOT NULL)
    FROM booking_listings l LEFT JOIN booking_mappings m ON m.listing_key=l.id AND m.ended_at IS NULL
    LEFT JOIN booking_units u ON u.id=m.unit_id
    LEFT JOIN property_members p ON p.property_id=u.property_id AND p.user_id=$2
    AND EXISTS (SELECT FROM users WHERE id=$2 AND role='owner')
    WHERE l.connection_id=$1`, id, owner).Scan(&allowed)
	if err == nil && !allowed {
		return pgx.ErrNoRows
	}
	return err
}

// Recheck the account, operator policy, owner consent and membership on
// every dispatch and every scheduler sweep, including already staged work.
func requireBrowserConsent(ctx context.Context, tx pgx.Tx, id string, account b.BookingAccount) error {
	p, ok := browserPolicy(id, account)
	if !ok {
		return pgx.ErrNoRows
	}
	var authorized bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_browsers WHERE connection_id=$1 AND owner_id=$2 AND permission=$3::jsonb AND secret_hash IS NOT NULL)`, id, p.Owner, p).Scan(&authorized)
	if err != nil {
		return err
	}
	if !authorized {
		return pgx.ErrNoRows
	}
	return browserOwner(ctx, tx, id, p.Owner)
}

type browserState struct {
	Account      b.BookingAccount `json:"account"`
	Health       string           `json:"health"`
	Guidance     string           `json:"guidance"`
	ReadAllowed  bool             `json:"readAllowed"`
	ReplyAllowed bool             `json:"replyAllowed"`
	Replies      bool             `json:"replies"`
	ReplyRule    bool             `json:"replyRule"`
	Evidence     string           `json:"evidence,omitempty"`
	Expires      *time.Time       `json:"expires,omitempty"`
	LastSuccess  *time.Time       `json:"lastSuccess"`
	LastAction   string           `json:"lastAction"`
	Queued       int              `json:"queued"`
	Held         int              `json:"held"`
	Review       int              `json:"review"`
	Uncertain    int              `json:"uncertain"`
	Confirmed    int              `json:"confirmed"`
	Pairing      string           `json:"pairing,omitempty"`
}

func browserAccount(ctx context.Context, tx pgx.Tx, id string) (string, b.BookingAccount, error) {
	var manager string
	var account b.BookingAccount
	err := tx.QueryRow(ctx, `SELECT c.manager_id,c.channel,c.external_id FROM booking_connections c
        WHERE c.id=$1 AND c.simulated FOR UPDATE`, id).Scan(&manager, &account.Channel, &account.ExternalID)
	if err != nil {
		return "", account, err
	}
	props, err := bookingProperties(ctx, tx, manager)
	if err != nil {
		return "", account, err
	}
	err = tx.QueryRow(ctx, `SELECT c.id FROM booking_connections c WHERE `+visibleBookingConnection+` AND c.id=$3`, manager, props, id).Scan(&id)
	return manager, account, err
}

func (v *browserState) load(ctx context.Context, tx pgx.Tx, id string, p browserPermission, permitted bool) error {
	row := tx.QueryRow(ctx, `SELECT COALESCE(m.health,'unpaired'),COALESCE('message.send'=ANY(m.grants),false),
        l.success_at,COALESCE(l.last_action,''),l.seen_at IS NULL OR l.seen_at<now()-interval '2 minutes',
        COALESCE(l.permission=$2::jsonb,false),
        (SELECT count(*) FROM booking_outbox WHERE browser_id=$1 AND state='queued'),
        (SELECT count(*) FROM booking_outbox WHERE browser_id=$1 AND state='checking'),
        (SELECT count(*) FROM booking_outbox WHERE browser_id=$1 AND state='review' AND attempts=0),
        (SELECT count(*) FROM booking_outbox WHERE browser_id=$1 AND state='review' AND attempts>0),
        (SELECT count(*) FROM booking_outbox WHERE browser_id=$1 AND state='confirmed'),
        EXISTS(SELECT FROM booking_rules WHERE connection_id=$1 AND operation='message.send')
        FROM (SELECT 1) base LEFT JOIN booking_browsers l ON l.connection_id=$1
        LEFT JOIN booking_methods m ON m.connection_id=l.connection_id AND m.method='browser' AND m.connector='simulator'`, id, p)
	var offline, same bool
	if e := row.Scan(&v.Health, &v.Replies, &v.LastSuccess, &v.LastAction, &offline, &same, &v.Queued, &v.Uncertain, &v.Held, &v.Review, &v.Confirmed, &v.ReplyRule); e != nil {
		return e
	}
	if !permitted {
		v.Health = "restricted"
		v.Guidance = "Reservation reads and replies disabled. Obtain documented provider permission for this account and ask the operator to register it."
		return nil
	}
	if err := browserOwner(ctx, tx, id, p.Owner); err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		v.Health = "restricted"
		v.Guidance = "Confirm all listing mappings and check that the designated Owner has access to each property."
		return nil
	}
	v.ReadAllowed = true
	v.ReplyAllowed = p.replies()
	v.Evidence = p.Evidence
	v.Expires = &p.Expires
	if !same && v.Health != "unpaired" && v.Health != "revoked" {
		v.Health = "expired"
	}
	if v.Health == "healthy" && offline {
		v.Health = "offline"
	}
	switch v.Health {
	case "healthy":
		v.Guidance = "Reservation polling is active."
	case "offline":
		v.Guidance = "Start the dedicated browser on the Owner’s device. Pair again if needed."
	case "challenge":
		v.Guidance = "Access challenge. The Owner must complete it manually and pair again."
	case "changed":
		v.Guidance = "Unexpected page. Stop automation until the operator verifies the page and the Owner pairs again."
	case "expired":
		v.Guidance = "Authorization expired or changed. The Owner must sign in and pair again."
	default:
		v.Guidance = "The designated Owner must authorize and pair a dedicated browser."
	}
	return nil
}

// Retire old authority before a fresh consent or revocation. Never carry
// unsent work into another pairing. Already attempted writes remain
// eligible only for status checks.
func retireBrowser(ctx context.Context, tx pgx.Tx, id string) error {
	if _, err := tx.Exec(ctx, `UPDATE booking_browsers SET secret_hash=NULL WHERE connection_id=$1`, id); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `WITH held AS (UPDATE booking_outbox SET state='review' WHERE browser_id=$1 AND state='queued' RETURNING id)
        INSERT INTO booking_delivery_history(operation_id,outcome) SELECT id,'held on disconnect' FROM held`, id)
	return err
}

func pairBrowser(ctx context.Context, tx pgx.Tx, id string, p browserPermission, replies bool) (string, error) {
	if replies && !p.replies() {
		return "", workConflict("Provider permission is required for replies and status checks.")
	}
	if err := retireBrowser(ctx, tx, id); err != nil {
		return "", err
	}
	secret := token()
	grants := []string{string(b.OpSync), string(b.OpReservations), string(b.OpAcknowledge), string(b.OpOperationStatus)}
	if replies {
		grants = append(grants, string(b.OpSendMessage))
	}
	_, err := tx.Exec(ctx, `INSERT INTO booking_methods(connection_id,method,connector,grants,health)
        VALUES($1,'browser','simulator',$2,'healthy') ON CONFLICT(connection_id,method,connector)
        DO UPDATE SET grants=excluded.grants,health='healthy',revoked_at=NULL`, id, grants)
	if err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `INSERT INTO booking_browsers(connection_id,owner_id,permission,secret_hash)
        VALUES($1,$2,$3,$4) ON CONFLICT(connection_id) DO UPDATE SET owner_id=$2,permission=$3,
        approved_at=now(),secret_hash=$4,seen_at=NULL`, id, p.Owner, p, tokenHash(secret))
	return secret, err
}

func (a *app) browserSettings(w http.ResponseWriter, r *http.Request, u user) {
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	if (u.Role != "manager" && u.Role != "owner") || r.Header.Get("X-Reve-Profile") != u.ID {
		missing(w)
		return
	}
	var in struct {
		Action    string `json:"action"`
		Replies   bool   `json:"replies"`
		Operation string `json:"operation"`
		Text      string `json:"text"`
	}
	if r.Method == http.MethodPost && !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	var view browserState
	w.Header().Set("Cache-Control", "no-store")
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		admin, account, err := browserAccount(ctx, tx, id)
		if err != nil {
			return err
		}
		view.Account = account
		p, permitted := browserPolicy(id, account)
		if u.Role == "manager" && u.ID != admin {
			return pgx.ErrNoRows
		}
		if u.Role == "owner" {
			if p.Owner != u.ID || p.Account != account {
				return pgx.ErrNoRows
			}
			if err := browserOwner(ctx, tx, id, u.ID); err != nil {
				return err
			}
		}
		if r.Method == http.MethodPost {
			switch in.Action {
			case "authorize":
				if u.Role != "owner" || !permitted {
					return pgx.ErrNoRows
				}
				view.Pairing, err = pairBrowser(ctx, tx, id, p, in.Replies)
			case "revoke":
				_, err = tx.Exec(ctx, `UPDATE booking_methods SET revoked_at=now(),health='revoked' WHERE connection_id=$1 AND method='browser'`, id)
				if err == nil {
					err = retireBrowser(ctx, tx, id)
				}
			case "recheck":
				if u.Role != "manager" || !permitted || !p.replies() {
					return pgx.ErrNoRows
				}
				if err = requireBookingMethod(ctx, tx, id, b.Browser, b.OpSendMessage); err != nil {
					return err
				}
				_, err = tx.Exec(ctx, `WITH resumed AS (
                    UPDATE booking_outbox SET state='checking',attempts=1,available=now()
                    WHERE browser_id=$1 AND state='review' AND attempts>0 RETURNING id)
                    INSERT INTO booking_delivery_history(operation_id,outcome) SELECT id,'operator requested verification' FROM resumed`, id)
			case "reply":
				if u.Role != "manager" || !permitted || !p.replies() {
					return pgx.ErrNoRows
				}
				if err = allowDirectBrowserReply(ctx, tx, id, in.Operation); err != nil {
					return err
				}
				err = queueBrowserReply(ctx, tx, id, in.Operation, in.Text)
			default:
				return invalidBooking("Choose authorize, revoke, reply or recheck.")
			}
			if err != nil {
				return err
			}
		}
		return view.load(ctx, tx, id, p, permitted)
	})
	var denied *b.CapabilityError
	if errors.As(err, &denied) {
		err = workConflict(denied.Error())
	}
	writeRecord(w, view, err)
}
