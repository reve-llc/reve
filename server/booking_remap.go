package main

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// A preview is valid for one listing, assignment, revision, destination
// and set of occupied dates. Source arrivals need not bump the revision.
type remapTarget struct {
	PropertyID string   `json:"propertyId"`
	UnitID     string   `json:"unitId"`
	NewUnit    string   `json:"newUnit"`
	Dates      []string `json:"dates"`
}

type remapPreview struct {
	ID string `json:"id"`
	remapTarget
}

func (in bookingChange) reviewRemap(ctx context.Context, tx pgx.Tx) (string, error) {
	var mapping, unit string
	target := remapTarget{PropertyID: in.PropertyID, UnitID: in.UnitID, NewUnit: in.NewUnit}
	err := tx.QueryRow(ctx, `SELECT m.id,m.unit_id,ARRAY(
		SELECT h.arrival::text||' to '||h.departure::text FROM booking_current_sources h
		JOIN booking_mappings previous ON previous.id=h.mapping_id
		JOIN booking_assignment_days d ON d.id=previous.id
		WHERE previous.listing_key=l.id AND h.departure>d.today AND h.state NOT IN ('cancelled','no_show')
		UNION SELECT d.arrival::text||' to '||d.departure::text FROM booking_unapplied_dates d
		WHERE d.mapping_id=m.id ORDER BY 1)
		FROM booking_listings l JOIN booking_mappings m ON m.listing_key=l.id AND m.ended_at IS NULL
		WHERE l.id=$1 AND l.connection_id=$2`, in.Key, in.ConnectionID).Scan(&mapping, &unit, &target.Dates)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && unit == in.UnitID {
		if in.Action == "preview" || in.PreviewID != "" {
			return "", workConflict("Choose a different destination and preview again.")
		}
		return "", nil
	}
	if err != nil {
		return "", err
	}
	// Calendar verification needs a fresh snapshot on this exact assignment.
	// A fetch can fail after preview, so repeat the check at confirmation.
	var incident bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM booking_calendar_incidents WHERE mapping_id=$1 AND resolved_at IS NULL)", mapping).Scan(&incident); err != nil {
		return "", err
	}
	if incident {
		return "", workConflict("Verify open calendar incidents under Synchronization before reassigning this listing.")
	}
	if in.Action == "preview" {
		if !validID(in.UnitID) && !(in.UnitID == "" && bookingText(in.NewUnit)) || in.UnitID != "" && in.NewUnit != "" {
			return "", invalidBooking("Choose a unit or name a new unit.")
		}
		if in.UnitID != "" {
			if err = tx.QueryRow(ctx, `SELECT id FROM booking_units WHERE id=$1 AND property_id=$2 AND simulated=$3`, in.UnitID, in.PropertyID, in.Mode == "synthetic").Scan(&unit); err != nil {
				return "", err
			}
		}
		in.preview.remapTarget = target
		err = tx.QueryRow(ctx, `INSERT INTO booking_remap_previews(mapping_id,revision,target) VALUES($1,$2,$3)
			ON CONFLICT(mapping_id) DO UPDATE SET id=excluded.id,revision=excluded.revision,target=excluded.target,expires=excluded.expires
			RETURNING id`, mapping, in.Revision, target).Scan(&in.preview.ID)
		return mapping, err
	}
	tag, err := tx.Exec(ctx, `DELETE FROM booking_remap_previews WHERE mapping_id=$1 AND revision=$2
		AND target=$3::jsonb AND id::text=$4 AND expires>now()`, mapping, in.Revision, target, in.PreviewID)
	if err == nil && tag.RowsAffected() != 1 {
		return "", workConflict("Preview this reassignment again. The dates or destination may have changed.")
	}
	return mapping, err
}

// Account-wide automation must never follow a new physical assignment.
// Keep the free email route and calendars on unrelated mappings intact.
func (in bookingChange) retireAssignment(ctx context.Context, tx pgx.Tx, previous, admin string) error {
	if _, err := tx.Exec(ctx, `UPDATE booking_methods SET revoked_at=now(),health='revoked'
		WHERE connection_id=$1 AND method='browser' AND revoked_at IS NULL`, in.ConnectionID); err != nil {
		return err
	}
	if err := retireBrowser(ctx, tx, in.ConnectionID); err != nil {
		return err
	}
	if previous == "" {
		return nil
	}
	if err := disableBeds(ctx, tx, admin, in.ConnectionID, previous); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE booking_calendars SET source_hash=NULL,export_hash=NULL,refresh_after=NULL,
		generation=generation+1,pending=false WHERE mapping_id=$1`, previous); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE booking_streams SET webhook_hash=NULL WHERE connection_id=$1 AND method='api'`, in.ConnectionID); err != nil {
		return err
	}
	return revokeBookingPolicies(ctx, tx, in.ConnectionID, admin)
}
