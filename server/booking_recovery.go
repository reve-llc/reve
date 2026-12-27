package main

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/reve-llc/reve/server/integration"
)

type recoveryRequest struct {
	AlertID    string `json:"alertId"`
	PropertyID string `json:"propertyId"`
	UnitID     string `json:"unitId"`
	Generation int64  `json:"generation"`
	Evidence   string `json:"evidence"`
	StreamID   string `json:"streamId"`
}

func (in recoveryRequest) apply(ctx context.Context, tx pgx.Tx, admin, connection, action string) error {
	if !validID(in.AlertID) || !validID(in.UnitID) || !validID(in.PropertyID) {
		return pgx.ErrNoRows
	}
	properties, err := reconciliationAccess(ctx, tx, admin, connection)
	if err != nil {
		return err
	}
	var mapping, reason string
	err = tx.QueryRow(ctx, `SELECT coalesce(g.mapping_id::text,''),g.reason FROM booking_unit_protections g
		JOIN booking_units u ON u.id=g.unit_id
		WHERE g.id=$1 AND g.unit_id=$2 AND u.property_id=$3 AND u.property_id=ANY($4::uuid[])
		AND g.recovered_at IS NULL AND EXISTS(SELECT FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key
			WHERE m.unit_id=u.id AND l.connection_id=$5 AND m.ended_at IS NULL
			AND (g.mapping_id IS NULL OR m.id=g.mapping_id)) FOR UPDATE OF u`,
		in.AlertID, in.UnitID, in.PropertyID, properties, connection).Scan(&mapping, &reason)
	if err != nil {
		return err
	}
	detail := map[string]any{"unitId": in.UnitID, "alertId": in.AlertID, "before": "open", "after": "acknowledged"}
	if action == "acknowledge" {
		tag, err := tx.Exec(ctx, `UPDATE booking_unit_protections SET acknowledged_by=$2,acknowledged_at=clock_timestamp()
			WHERE id=$1 AND acknowledged_at IS NULL AND recovered_at IS NULL`, in.AlertID, admin)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
	} else {
		if reason != "calendar" || mapping == "" {
			return pgx.ErrNoRows
		}
		if err = requireBookingMethod(ctx, tx, connection, integration.Calendar, integration.OpAvailability); err != nil {
			return err
		}
		if err := checkRentalCalendar(ctx, tx, connection, mapping); err != nil {
			return err
		}
		raw := calendarSources()[mapping]
		if raw == "" {
			return workConflict("Configure and authorize the calendar before retrying.")
		}
		if action == "retry_calendar" {
			// Queue a fresh read on this mapping only. Supersede any slow
			// response and preserve the last valid checkpoint and all holds.
			tag, err := tx.Exec(ctx, `UPDATE booking_calendars SET refresh_after=now(),pending=true,generation=generation+1
				WHERE mapping_id=$1 AND source_hash=$2 AND NOT pending`, mapping, tokenHash(raw))
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return workConflict("Check calendar access or wait for the pending import.")
			}
			detail["after"] = "retry queued"
		} else {
			if !bookingText(in.Evidence) {
				return invalidBooking("Enter the channel confirmation reference.")
			}
			// Verify the whole group against exactly the reviewed snapshot.
			// A narrower window or an absent UID cannot prove a correction.
			tag, err := tx.Exec(ctx, `WITH checks AS (
				SELECT i.id,s.generation IS NOT NULL AND s.health='current' AND s.fetched_at>i.last_seen
					AND s.fetched_at>clock_timestamp()-interval '30 minutes' AND c.last_success=s.fetched_at
					AND c.source_hash=$3 AND NOT c.pending AND c.problem='' AND c.generation=$4
					AND (i.arrival IS NULL OR (s.coverage_start<=i.arrival AND s.coverage_end>=i.departure))
					AND (i.record_key='' OR EXISTS(SELECT FROM jsonb_array_elements(d.events) e WHERE e->>'Key'=i.record_key))
					AND NOT EXISTS(SELECT FROM booking_calendar_events b WHERE b.mapping_id=i.mapping_id
						AND b.disputed_for=i.record_key AND b.observation->>'state'='blocked') AS valid
				FROM booking_calendar_incidents i JOIN booking_unit_protections g ON g.mapping_id=i.mapping_id
				JOIN booking_calendars c ON c.mapping_id=i.mapping_id
				LEFT JOIN booking_calendar_snapshots s ON s.mapping_id=c.mapping_id AND s.generation=c.generation
				LEFT JOIN booking_calendar_contents d ON d.mapping_id=s.mapping_id AND d.digest=s.digest
				WHERE g.id=$1 AND g.recovered_at IS NULL AND i.resolved_at IS NULL
					AND (i.arrival,i.departure) IS NOT DISTINCT FROM (g.arrival,g.departure)
			)
			UPDATE booking_calendar_incidents SET verified_by=$2,verified_generation=$4,evidence=$5,resolved_at=clock_timestamp()
			WHERE id IN (SELECT id FROM checks) AND NOT EXISTS(SELECT FROM checks WHERE valid IS NOT TRUE)`,
				in.AlertID, admin, tokenHash(raw), in.Generation, in.Evidence)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return workConflict("A fresh, complete calendar must confirm every disputed record. Refresh and check the dates again.")
			}
			detail["after"] = "verified · reconcile all accounts"
			detail["receipt"] = fmt.Sprintf("Calendar snapshot %d", in.Generation)
		}
		detail["mappingId"] = mapping
	}
	p := bookingPolicy{admin: admin, connection: connection, property: in.PropertyID}
	return p.audit(ctx, tx, action, detail)
}

func replaySource(ctx context.Context, tx pgx.Tx, s bookingStream, admin, action string, events []bookingObservation) error {
	var before int64
	if err := tx.QueryRow(ctx, "SELECT checkpoint FROM booking_streams WHERE id=$1", s.ID).Scan(&before); err != nil {
		return err
	}
	if action == "backfill" {
		if len(events) == 0 || events[0].Position != before+1 {
			return workConflict("Start at the first missing position.")
		}
		if err := stageBookingPage(ctx, tx, s, events); err != nil {
			return err
		}
	}
	if err := pollBookingPage(ctx, tx, s, time.Now().UTC(), true); err != nil {
		return err
	}
	return recordStreamRecovery(ctx, tx, s.ID, admin, action, before)
}

func recordStreamRecovery(ctx context.Context, tx pgx.Tx, id, admin, action string, before int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO booking_policy_history(connection_id,actor,action,detail)
		SELECT connection_id,$2,$3,jsonb_build_object('streamId',id,'before',method||' position '||$4::bigint,
			'after',method||' position '||checkpoint||CASE WHEN problem='' AND poll_failures=0 THEN '' ELSE ' · check source' END)
		FROM booking_streams WHERE id=$1`, id, admin, action, before)
	return err
}
