package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

// Production automation is limited to one offline report selected by the Owner.
// The existing simulator's permission and pairing keys cannot grant this read.
type listingExportGrant struct {
	Property  string      `json:"propertyId"`
	Owner     string      `json:"ownerId"`
	Evidence  string      `json:"evidence"`
	Expires   time.Time   `json:"expires"`
	Operation b.Operation `json:"operation"`
}

type exportView struct {
	Account  b.BookingAccount    `json:"account"`
	Property string              `json:"property"`
	Grant    *listingExportGrant `json:"grant,omitempty"`
	Pairing  string              `json:"pairing,omitempty"`
	Imported int                 `json:"imported"`
	Revision int64               `json:"revision"`
	admin    string
}

func (v *exportView) load(ctx context.Context, tx pgx.Tx, id string) error {
	err := tx.QueryRow(ctx, `SELECT manager_id,channel,external_id,revision FROM booking_connections
		WHERE id=$1 AND NOT simulated AND channel<>'direct' FOR UPDATE`, id).Scan(&v.admin, &v.Account.Channel, &v.Account.ExternalID, &v.Revision)
	if err != nil {
		return err
	}
	cfg := bookingSource(v.admin, v.Account)
	g := cfg.ListingExport
	if g == nil || !validID(g.Property) || !validID(g.Owner) || !bookingText(g.Evidence) || g.Operation != b.OpListings || !g.Expires.After(time.Now()) {
		return nil
	}
	for _, method := range []b.ConnectionMethod{b.Calendar, b.Email} {
		op := b.OpAvailability
		if method == b.Email {
			op = b.OpReservations
		}
		err = requireBookingMethod(ctx, tx, id, method, op)
		if err == nil {
			break
		}
		var denied *b.CapabilityError
		if !errors.Is(err, pgx.ErrNoRows) && !errors.As(err, &denied) {
			return err
		}
	}
	if err != nil {
		return nil
	}
	err = tx.QueryRow(ctx, `SELECT p.name FROM properties p
		JOIN property_members o ON o.property_id=p.id AND o.user_id=$1
		JOIN property_members a ON a.property_id=p.id AND a.user_id=$2
		JOIN users u ON u.id=o.user_id AND u.role='owner'
		JOIN users admin ON admin.id=a.user_id AND admin.role='manager'
		WHERE p.id=$3
		AND NOT EXISTS (SELECT FROM booking_listings l LEFT JOIN booking_mappings m ON m.listing_key=l.id AND m.ended_at IS NULL
			LEFT JOIN booking_units b ON b.id=m.unit_id WHERE l.connection_id=$4
			AND (l.review_property_id<>p.id OR b.property_id<>p.id OR l.state='conflict'))
		FOR KEY SHARE OF o,a`, g.Owner, v.admin, g.Property, id).Scan(&v.Property)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err == nil {
		v.Grant = g
	}
	return err
}

func (a *app) exportSettings(w http.ResponseWriter, r *http.Request, u user) {
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	if r.Header.Get("X-Reve-Profile") != u.ID || (u.Role != "owner" && u.Role != "manager") {
		missing(w)
		return
	}
	var in struct {
		Action   string             `json:"action"`
		Revision int64              `json:"revision"`
		Grant    listingExportGrant `json:"grant"`
	}
	if r.Method == http.MethodPost && !readJSON(w, r, &in) {
		return
	}
	var v exportView
	ctx := r.Context()
	w.Header().Set("Cache-Control", "no-store")
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		if err := v.load(ctx, tx, id); err != nil {
			return err
		}
		if u.Role == "manager" {
			if u.ID != v.admin {
				return pgx.ErrNoRows
			}
			props, err := bookingProperties(ctx, tx, u.ID)
			if err != nil {
				return err
			}
			if err = tx.QueryRow(ctx, "SELECT id FROM booking_connections c WHERE "+managedBookingConnection+" AND c.id=$3", u.ID, props, id).Scan(&id); err != nil {
				return err
			}
		} else if v.Grant == nil || v.Grant.Owner != u.ID {
			return pgx.ErrNoRows
		}
		if r.Method == http.MethodGet {
			return nil
		}
		if in.Action != "revoke" && (in.Action != "authorize" || u.Role != "owner" || v.Grant == nil) {
			return pgx.ErrNoRows
		}
		if in.Action == "authorize" && (in.Revision != v.Revision || in.Grant != *v.Grant) {
			return workConflict("Permission or assignment changed. Review it again.")
		}
		if _, err := tx.Exec(ctx, "UPDATE booking_listing_exports SET stopped_at=now(),secret_hash=NULL WHERE connection_id=$1 AND stopped_at IS NULL", id); err != nil {
			return err
		}
		if in.Action == "revoke" {
			return nil
		}
		v.Pairing = token()
		_, err := tx.Exec(ctx, `INSERT INTO booking_listing_exports(connection_id,revision,permission,expires_at,secret_hash)
			VALUES($1,$2,$3,least(now()+interval '5 minutes',$4::timestamptz),$5)`, id, v.Revision, v.Grant, v.Grant.Expires, tokenHash(v.Pairing))
		return err
	})
	writeRecord(w, v, err)
}

type exportRow struct {
	Listing string `json:"listingId"`
	Unit    string `json:"externalUnitId"`
}

func (a *app) readListingExport(w http.ResponseWriter, r *http.Request) {
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	key := requestToken(r)
	if !validToken(key) {
		missing(w)
		return
	}
	var in struct {
		Action   string           `json:"action"`
		Account  b.BookingAccount `json:"account"`
		Property string           `json:"propertyId"`
		Rows     []exportRow      `json:"rows"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	var v exportView
	w.Header().Set("Cache-Control", "no-store")
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		if err := v.load(ctx, tx, id); err != nil {
			return err
		}
		if v.Grant == nil {
			return pgx.ErrNoRows
		}
		var check string
		err := tx.QueryRow(ctx, `SELECT id FROM booking_listing_exports WHERE connection_id=$1 AND secret_hash=$2 AND permission=$3
			AND revision=$4 AND stopped_at IS NULL AND expires_at>clock_timestamp() AND (started_at IS NULL)=$5 FOR UPDATE`,
			id, tokenHash(key), v.Grant, v.Revision, in.Action == "begin").Scan(&check)
		if err != nil {
			return err
		}
		if in.Action == "begin" {
			_, err = tx.Exec(ctx, "UPDATE booking_listing_exports SET started_at=now() WHERE id=$1", check)
			return err
		}
		if in.Action != "import" || in.Account != v.Account || in.Property != v.Grant.Property || len(in.Rows) < 1 || len(in.Rows) > 100 {
			return invalidBooking("Check the report, account and property.")
		}
		cfg := bookingSource(v.admin, v.Account)
		for _, row := range in.Rows {
			match, issue := cfg.matchListing(row.Listing, row.Unit)
			if issue != "" || (match.ListingID != "" && match.PropertyID != v.Grant.Property) {
				return workConflict("Verify the report scope and room quantity with the operator.")
			}
			if !bookingText(row.Listing) || !bookingText(row.Unit) {
				return invalidBooking("Check the exported identifiers.")
			}
			tag, err := tx.Exec(ctx, `INSERT INTO booking_listings(connection_id,listing_id,external_unit_id,title,unit_name,amenities,review_property_id,state)
				VALUES($1,$2,$3,$2,$3,'{}',$4,'pending') ON CONFLICT DO NOTHING`, id, row.Listing, row.Unit, v.Grant.Property)
			if err != nil {
				return err
			}
			v.Imported += int(tag.RowsAffected())
		}
		if _, err = tx.Exec(ctx, "UPDATE booking_listing_exports SET stopped_at=now(),secret_hash=NULL,imported=$2 WHERE id=$1", check, v.Imported); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "UPDATE booking_connections SET revision=revision+1 WHERE id=$1", id)
		return err
	})
	if err != nil {
		writeRecord(w, nil, err)
		return
	}
	writeRecord(w, map[string]any{"account": v.Account, "propertyId": v.Grant.Property, "imported": v.Imported}, nil)
}
