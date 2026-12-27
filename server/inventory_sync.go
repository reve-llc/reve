package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	b "github.com/reve-llc/reve/server/integration"
)

// Consume a bounded slice of each changed range. Concurrent schedulers
// claim disjoint work. Dates are integers relative to the local arrival,
// never 24-hour increments across a daylight saving boundary.
func runInventory(ctx context.Context, db *pgxpool.Pool) error {
	_, err := db.Exec(ctx, `WITH work AS MATERIALIZED (
        SELECT * FROM booking_inventory_ranges ORDER BY id LIMIT 100 FOR UPDATE SKIP LOCKED
    ), advance AS (
        UPDATE booking_inventory_ranges r SET first_night=w.first_night+90
        FROM work w WHERE r.id=w.id AND w.first_night+90<w.departure
    ), done AS (
        DELETE FROM booking_inventory_ranges r USING work w WHERE r.id=w.id AND w.first_night+90>=w.departure
    )
    INSERT INTO booking_inventory_nights(unit_id,night)
    SELECT unit_id,first_night+i FROM work CROSS JOIN LATERAL generate_series(0,least(89,departure-first_night-1)) i
    ORDER BY 1,2 ON CONFLICT DO NOTHING`)
	if err != nil {
		return err
	}
	rows, err := db.Query(ctx, inventoryTargets+` AND c.simulated AND EXISTS(SELECT FROM booking_policy p
        WHERE p.connection_id=c.id AND p.property_id=u.property_id AND p.simulator)
        ORDER BY c.id,m.id`)
	targets, err := collect(rows, err, pgx.RowToStructByPos[inventoryTarget])
	if err != nil {
		return err
	}
	var failures []error
	for _, t := range targets {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			p, err := t.lock(ctx, tx)
			if err != nil || !p.Simulator {
				return err
			}
			rows, err := tx.Query(ctx, `SELECT night::text FROM booking_inventory_nights
                WHERE unit_id=$1 AND night>COALESCE((SELECT through_night FROM booking_inventory_scans WHERE mapping_id=$2),'-infinity'::date)
                ORDER BY night LIMIT 90`, t.Unit, t.Mapping)
			days, err := collect(rows, err, pgx.RowTo[string])
			if err != nil {
				return err
			}
			for _, day := range days {
				s, err := t.snapshot(ctx, tx, day)
				if err != nil {
					return err
				}
				if err := s.sync(ctx, tx, p, t.Mapping); err != nil {
					failures = append(failures, err)
				}
			}
			var through *string
			if len(days) == 90 {
				through = &days[len(days)-1]
			}
			_, err = tx.Exec(ctx, `INSERT INTO booking_inventory_scans AS s(mapping_id,through_night)
                VALUES($1,$2) ON CONFLICT(mapping_id) DO UPDATE SET through_night=excluded.through_night
                WHERE s.through_night IS DISTINCT FROM excluded.through_night`, t.Mapping, through)
			return err
		})
		// An ended mapping or withdrawn membership stops delivery.
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			failures = append(failures, err)
		}
	}
	// Include listings without a simulator route. Evaluate after permitted
	// writes have had a chance to return their receipts.
	rows, err = db.Query(ctx, `SELECT DISTINCT unit_id FROM booking_mappings WHERE ended_at IS NULL ORDER BY unit_id`)
	units, err := collect(rows, err, pgx.RowTo[string])
	if err != nil {
		return errors.Join(append(failures, err)...)
	}
	for _, unit := range units {
		err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "SELECT id FROM booking_units WHERE id=$1 FOR UPDATE", unit); err != nil {
				return err
			}
			return refreshUnitProtection(ctx, tx, unit)
		})
		if err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

// A failed field must not roll back the desired edit or any other receipt.
// Each attempt runs in a savepoint. Retain only the affected key, never
// driver error details or raw provider content.
func (s inventorySnapshot) sync(ctx context.Context, tx pgx.Tx, p bookingPolicy, mapping string) error {
	var failures []error
	for _, d := range s.differences(p, mapping) {
		if d.Status != "queued" {
			continue
		}
		d.Decision = s.Retries[d.Key]
		if d.Decision == "" {
			if err := tx.QueryRow(ctx, "SELECT gen_random_uuid()").Scan(&d.Decision); err != nil {
				return err
			}
		}
		err := pgx.BeginFunc(ctx, tx, func(part pgx.Tx) error { return d.apply(ctx, part, p, "propose") })
		if err != nil {
			failures = append(failures, err)
			_, err = tx.Exec(ctx, `INSERT INTO booking_inventory_retries(mapping_id,night,field,operation_id)
                VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, mapping, s.Night, d.Key, d.Decision)
		} else if s.Retries[d.Key] != "" {
			_, err = tx.Exec(ctx, `DELETE FROM booking_inventory_retries WHERE mapping_id=$1 AND night=$2 AND field=$3`, mapping, s.Night, d.Key)
		}
		if err != nil {
			return err
		}
	}
	return errors.Join(failures...)
}

// Call only on the current difference computed under both locks. Admin
// decisions select an existing ID and never supply a destination or value.
func (d inventoryDifference) apply(ctx context.Context, tx pgx.Tx, p bookingPolicy, action string) error {
	id := d.Decision
	raw, err := json.Marshal(d.Command)
	if err != nil {
		return err
	}
	return p.act(ctx, tx, bookingIntent{Workflow: "inventory", ID: id, Operation: d.Operation, Request: raw}, action, dispatchInventory)
}

// The pilot adapter returns a versioned receipt for the exact field written.
// Checking an uncertain receipt must not issue another write.
func dispatchInventory(ctx context.Context, tx pgx.Tx, p bookingPolicy, a bookingProposal, check bool) (bool, error) {
	if a.Method != b.Simulation {
		return false, workConflict("Select the simulator for inventory writes.")
	}
	var v inventoryCommand
	if err := json.Unmarshal(a.Request, &v); err != nil {
		return false, err
	}
	if !check {
		tag, err := tx.Exec(ctx, `INSERT INTO booking_inventory_observations AS o(mapping_id,night,field,value,revision,operation_id)
            VALUES($1,$2,$3,$4,1,$5)
            ON CONFLICT (mapping_id,night,field) DO UPDATE SET value=excluded.value,revision=o.revision+1,
            operation_id=excluded.operation_id,verification_id=NULL,observed_at=clock_timestamp()
            WHERE NOT (o.field='remaining' AND o.value='0' AND o.operation_id IS NULL)`, v.Mapping, v.Night, v.Field, v.Value, a.ID)
		if err != nil {
			return false, err
		}
		if tag.RowsAffected() == 0 {
			return false, workConflict("The channel closure changed. Review this night before retrying.")
		}
	}
	var confirmed bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_inventory_observations
        WHERE mapping_id=$1 AND night=$2 AND field=$3 AND value=$4 AND operation_id=$5)`,
		v.Mapping, v.Night, v.Field, v.Value, a.ID).Scan(&confirmed)
	return confirmed, err
}

// A matching date or an untrusted naming prefix cannot suppress a real
// block. Verify the exact immutable receipt, including its original mapping.
func inventoryEcho(ctx context.Context, tx pgx.Tx, s bookingStream, unit string, e bookingObservation) (bool, error) {
	id, ok := strings.CutPrefix(e.RecordID, "reve-inventory-")
	if !ok || !validID(id) || s.Kind != b.OpAvailability || e.Reference != "" || e.Arrival == "" || e.Departure == "" {
		return false, nil
	}
	var matched bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_proposals p
        JOIN booking_mappings m ON p.request->>'mappingId'=m.id::text
        JOIN booking_listings l ON l.id=m.listing_key
        WHERE p.id=$1 AND p.connection_id=$2 AND p.workflow='inventory' AND p.outcome='confirmed'
        AND m.ended_at IS NULL AND m.unit_id=$3 AND l.listing_id=$4 AND l.external_unit_id=$5
        AND p.request->>'night'=$6::date::text AND $6::date+1=$7::date
        AND p.operation=CASE WHEN $8='blocked' THEN 'availability.block' ELSE 'availability.release' END
        UNION ALL SELECT FROM booking_host_actions a JOIN booking_mappings m ON m.id=a.mapping_id
        JOIN booking_listings l ON l.id=m.listing_key WHERE a.id=$1 AND a.night_field='remaining' AND a.outcome='verified'
        AND l.connection_id=$2 AND m.ended_at IS NULL AND m.unit_id=$3 AND l.listing_id=$4 AND l.external_unit_id=$5
        AND a.fields->>'arrival'=$6::date::text AND a.fields->>'departure'=$7::date::text
        AND a.fields->>'operation'=CASE WHEN $8='blocked' THEN 'availability.block' ELSE 'availability.release' END)`,
		id, s.ConnectionID, unit, e.ListingID, e.ExternalUnitID, e.Arrival, e.Departure, e.State).Scan(&matched)
	return matched, err
}
