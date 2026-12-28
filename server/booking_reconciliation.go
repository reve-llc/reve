package main

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Compare committed observations without triggering polls or provider writes.
// Manual requests reuse unfinished work. Scheduler retries also include
// abandoned manual runs and the requests made by the production poller.
func runBookingReconciliation(ctx context.Context, db *pgxpool.Pool, now time.Time, admin, connection string) error {
	if admin != "" {
		err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			if _, err := reconciliationAccess(ctx, tx, admin, connection); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO booking_reconciliation_runs(connection_id,run_date,requested_by)
				VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, connection, now.UTC().Format(time.DateOnly), admin)
			return err
		})
		if err != nil {
			return err
		}
	} else if _, err := db.Exec(ctx, `INSERT INTO booking_reconciliation_runs(connection_id,run_date)
		SELECT c.id,$1::date FROM booking_connections c WHERE c.channel='direct' OR EXISTS(
			SELECT FROM booking_methods m WHERE m.connection_id=c.id AND m.revoked_at IS NULL)
		ON CONFLICT DO NOTHING`, now.UTC().Format(time.DateOnly)); err != nil {
		return err
	}
	rows, err := db.Query(ctx, `SELECT r.id,c.id,c.manager_id FROM booking_reconciliation_runs r
		JOIN booking_connections c ON c.id=r.connection_id WHERE r.completed_at IS NULL
		AND ($1='' OR (r.connection_id=NULLIF($1,'')::uuid AND r.requested_by=NULLIF($2,'')::uuid))
		AND (r.requested_by IS NULL OR r.requested_by=c.manager_id) ORDER BY requested_at,r.id`, connection, admin)
	runs, err := collect(rows, err, pgx.RowToStructByPos[reconciliationRun])
	if err != nil {
		return err
	}
	var failures []error
	for _, run := range runs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err := run.resume(ctx, db)
		if err != nil && (admin != "" || !errors.Is(err, pgx.ErrNoRows)) {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func reconciliationAccess(ctx context.Context, tx pgx.Tx, admin, connection string) ([]string, error) {
	properties, err := bookingProperties(ctx, tx, admin)
	if err != nil {
		return nil, err
	}
	err = tx.QueryRow(ctx, `SELECT c.id FROM booking_connections c WHERE `+managedBookingConnection+`
		AND c.id=$3 FOR UPDATE`, admin, properties, connection).Scan(&connection)
	return properties, err
}

type reconciliationRun struct{ ID, Connection, Admin string }

func (r reconciliationRun) resume(ctx context.Context, db *pgxpool.Pool) error {
	var pending []string
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		properties, err := reconciliationAccess(ctx, tx, r.Admin, r.Connection)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `WITH started AS (UPDATE booking_reconciliation_runs SET started_at=now()
			WHERE id=$1 AND started_at IS NULL RETURNING id)
			INSERT INTO booking_reconciliation_checks(run_id,property_id)
			SELECT DISTINCT started.id,u.property_id FROM booking_units u JOIN booking_mappings m ON m.unit_id=u.id
			JOIN booking_listings l ON l.id=m.listing_key CROSS JOIN started
			WHERE l.connection_id=$2 AND u.property_id=ANY($3::uuid[])
			AND (m.ended_at IS NULL OR EXISTS(SELECT FROM booking_sync_stays b WHERE b.connection_id=$2 AND b.unit_id=u.id))`, r.ID, r.Connection, properties); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT property_id FROM booking_reconciliation_checks WHERE run_id=$1
			AND checked_at IS NULL ORDER BY attempts,property_id`, r.ID)
		pending, err = collect(rows, err, pgx.RowTo[string])
		return err
	})
	if err != nil {
		return err
	}
	var failures []error
	for _, property := range pending {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		step, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := r.check(step, db, property)
		cancel()
		if err != nil {
			_, recordErr := db.Exec(ctx, `UPDATE booking_reconciliation_checks SET attempts=attempts+1
				WHERE run_id=$1 AND property_id=$2 AND checked_at IS NULL`, r.ID, property)
			failures = append(failures, err, recordErr)
		}
	}
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error { return r.complete(ctx, tx) })
	return errors.Join(append(failures, err)...)
}

func (r reconciliationRun) check(ctx context.Context, db *pgxpool.Pool, property string) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		properties, err := reconciliationAccess(ctx, tx, r.Admin, r.Connection)
		if err != nil {
			return err
		}
		var done bool
		err = tx.QueryRow(ctx, `SELECT checked_at IS NOT NULL FROM booking_reconciliation_checks
			WHERE run_id=$1 AND property_id=$2 AND property_id=ANY($3::uuid[]) FOR UPDATE`, r.ID, property, properties).Scan(&done)
		if err != nil || done {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT u.id FROM booking_units u WHERE u.property_id=$1
			AND EXISTS(SELECT FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key
				WHERE m.unit_id=u.id AND l.connection_id=$2) ORDER BY u.id FOR UPDATE`, property, r.Connection)
		units, err := collect(rows, err, pgx.RowTo[string])
		if err != nil {
			return err
		}
		// Rebuild any missing disputed occupancy after an interrupted
		// rollout. Lock units in a fixed order, never touching other stays.
		rows, err = tx.Query(ctx, `SELECT b.id FROM booking_sync_stays b JOIN booking_units u ON u.id=b.unit_id
			WHERE b.connection_id=$1 AND u.property_id=$2 AND EXISTS (
				SELECT FROM booking_current_sources h WHERE h.stay_id=b.id AND h.state NOT IN ('cancelled','no_show')
				AND (b.state IN ('cancelled','no_show') OR h.arrival<b.arrival OR h.departure>b.departure))
			ORDER BY u.id,b.id FOR UPDATE OF u`, r.Connection, property)
		stays, err := collect(rows, err, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, stay := range stays {
			if err = protectSourceDates(ctx, tx, stay, false); err != nil {
				return err
			}
		}
		for _, unit := range units {
			if err = refreshUnitProtection(ctx, tx, unit); err != nil {
				return err
			}
		}
		if _, err = tx.Exec(ctx, compareBookingSources, r.Connection, property, r.ID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `WITH issues AS (
            SELECT (f->>'unit_id')::uuid unit_id,(f->>'arrival')::date arrival,(f->>'departure')::date departure,
                f->>'source' source,f->>'reason' reason
            FROM booking_reconciliation_checks k CROSS JOIN LATERAL jsonb_array_elements(k.findings) f
            WHERE run_id=$1 AND property_id=$2 AND f->>'unit_id' IS NOT NULL
        ), incidents AS (
            INSERT INTO booking_unit_protections(unit_id,reason,arrival,departure)
            SELECT DISTINCT unit_id,'comparison',arrival,departure FROM issues
            ON CONFLICT(unit_id,reason,mapping_id,arrival,departure) WHERE recovered_at IS NULL
            DO UPDATE SET verified_at=NULL,last_seen=clock_timestamp()
            RETURNING id,unit_id,arrival,departure
        )
        INSERT INTO booking_comparison_causes(protection_id,connection_id,source,reason)
        SELECT i.id,$3,f.source,f.reason FROM incidents i JOIN issues f USING(unit_id)
        WHERE (i.arrival,i.departure) IS NOT DISTINCT FROM (f.arrival,f.departure)
        ON CONFLICT DO NOTHING`, r.ID, property, r.Connection)
		return err
	})
}

// Keep the event and receipt IDs behind each comparison. A later clean
// snapshot explains why a previous discrepancy disappeared without editing it.
const compareBookingSources = `WITH stays AS (
	SELECT b.* FROM booking_calendar_stays b JOIN booking_units u ON u.id=b.unit_id
	WHERE b.connection_id=$1 AND u.property_id=$2
), heads AS (
	SELECT h.* FROM booking_current_sources h JOIN stays b ON b.id=h.stay_id
	WHERE h.connection_id=$1
), active AS (
	SELECT * FROM stays WHERE state NOT IN ('cancelled','no_show')
), expected AS (
	SELECT method FROM booking_methods WHERE connection_id=$1 AND revoked_at IS NULL
	AND ((method IN ('api','email') AND 'reservation.read'=ANY(grants))
		OR (method='calendar' AND 'availability.read'=ANY(grants)))
), deliveries AS (
	SELECT e.id,e.unit_id,e.method,e.arrival,e.departure,e.result,o.id AS operation,
		CASE WHEN e.connector IN ('production','beds24') THEN a.event_id IS NOT NULL
                AND (e.data->'bookingCom'->>'format' IS DISTINCT FROM 'ota-xml' OR o.state='confirmed')
			ELSE o.state='confirmed' AND r.result @> jsonb_build_object('ID',o.id,'State','confirmed',
				'Operation',o.operation,'Target',jsonb_build_object('method',e.method,'connector',e.connector,
				'externalId',coalesce(e.data->'bookingCom'->>'deliveryId',e.event_key),'revision',e.revision::text,
				'account',jsonb_build_object('channel',e.channel,'externalId',e.account))) END AS verified
	FROM booking_source_links e JOIN booking_units u ON u.id=e.unit_id
	LEFT JOIN booking_source_receipts a ON a.event_id=e.id
	LEFT JOIN booking_sync_events first_room ON first_room.stream_id=e.stream_id AND first_room.event_key=e.data->'bookingCom'->>'deliveryId'
    LEFT JOIN booking_outbox o ON o.event_id=coalesce(first_room.id,e.id)
	LEFT JOIN booking_simulated_receipts r ON r.operation_id=o.id
	WHERE e.connection_id=$1 AND u.property_id=$2
), operations AS (
	SELECT p.id,p.workflow,p.outcome,coalesce(m.unit_id,(p.request->>'unitId')::uuid) unit_id,
		(p.request->>'night')::date night,
		CASE WHEN p.workflow='reservation' THEN r.operation_id IS NOT NULL
			ELSE i.operation_id=p.id AND i.value=p.request->>'value' END AS verified
	FROM booking_proposals p LEFT JOIN booking_reservation_receipts r ON r.operation_id=p.id
	LEFT JOIN booking_mappings m ON m.id=(p.request->>'mappingId')::uuid
	LEFT JOIN booking_inventory_observations i ON i.mapping_id=m.id AND i.night=(p.request->>'night')::date AND i.field=p.request->>'field'
	WHERE p.connection_id=$1 AND p.property_id=$2 AND p.workflow IN ('reservation','inventory')
	AND p.outcome IN ('pending','confirmed')
	AND (p.workflow='reservation' OR NOT EXISTS(SELECT FROM booking_proposals newer
		WHERE newer.connection_id=$1 AND newer.workflow='inventory' AND newer.created_at>p.created_at
		AND newer.outcome='confirmed' AND newer.request->>'mappingId'=p.request->>'mappingId'
		AND newer.request->>'night'=p.request->>'night' AND newer.request->>'field'=p.request->>'field'))
), calendars AS (
	SELECT m.unit_id,c.mapping_id,c.generation,c.last_success FROM booking_calendars c
	JOIN booking_mappings m ON m.id=c.mapping_id JOIN booking_listings l ON l.id=m.listing_key
	JOIN booking_units u ON u.id=m.unit_id WHERE l.connection_id=$1 AND u.property_id=$2
), issues(unit_id,source,reason,arrival,departure,evidence) AS (
	SELECT b.unit_id,x.method,'missing',b.arrival,b.departure,b.id FROM active b CROSS JOIN expected x
	WHERE (b.kind='reservation.read' OR (b.identity LIKE 'stay:%' AND EXISTS(
		SELECT FROM heads linked WHERE linked.stay_id=b.id AND linked.method='calendar')))
		AND NOT EXISTS(SELECT FROM heads h WHERE h.stay_id=b.id
		AND h.method=x.method AND h.state NOT IN ('cancelled','no_show')
		AND (x.method='calendar' OR h.kind='reservation.read'))
	UNION ALL SELECT d.unit_id,'beds24','missing',d.arrival,d.departure,d.id
	FROM beds_missing d JOIN stays b ON b.id=d.id
	UNION ALL SELECT h.unit_id,h.method,'disagreement',h.arrival,h.departure,h.id
	FROM heads h JOIN stays b ON b.id=h.stay_id
	WHERE (h.arrival,h.departure)<>(b.arrival,b.departure)
		OR (h.state IN ('cancelled','no_show'))<>(b.state IN ('cancelled','no_show'))
		OR (h.kind=b.kind AND h.state<>b.state)
	UNION ALL SELECT b.unit_id,'unit','overlap',b.arrival,b.departure,b.id FROM active b
	WHERE EXISTS(SELECT FROM booking_calendar_stays other WHERE other.unit_id=b.unit_id AND other.id<>b.id
		AND other.state NOT IN ('cancelled','no_show') AND other.arrival<b.departure AND other.departure>b.arrival
		UNION ALL SELECT FROM booking_inventory_nights n WHERE n.unit_id=b.unit_id AND n.night>=b.arrival
		AND n.night<b.departure AND (n.settings @> '{"maintenance":true}' OR n.settings @> '{"hold":true}'))
	UNION ALL SELECT b.unit_id,'unit','disputed',b.arrival,b.departure,b.id FROM active b
		WHERE b.identity LIKE 'dispute:%'
	UNION ALL SELECT b.unit_id,'unit','unlinked',b.arrival,b.departure,b.id FROM active b
		WHERE b.kind='availability.read' AND b.identity NOT LIKE 'stay:%' AND b.identity NOT LIKE 'dispute:%'
	UNION ALL SELECT d.unit_id,d.method,'ambiguous',d.arrival,d.departure,d.id FROM deliveries d WHERE d.result='review'
	UNION ALL SELECT d.unit_id,d.method,'receipt',d.arrival,d.departure,d.id FROM deliveries d WHERE d.verified IS NOT TRUE
	UNION ALL SELECT o.unit_id,o.workflow,'receipt',o.night,o.night+1,o.id FROM operations o
		WHERE o.outcome<>'confirmed' OR o.verified IS NOT TRUE
	UNION ALL SELECT c.unit_id,'calendar',CASE WHEN i.reason IN ('missing','empty') THEN 'missing' ELSE 'calendar' END,
		i.arrival,i.departure,i.id FROM calendars c JOIN booking_calendar_incidents i USING(mapping_id) WHERE i.resolved_at IS NULL
)
UPDATE booking_reconciliation_checks SET checked_at=clock_timestamp(),attempts=attempts+1,
	evidence=jsonb_build_object(
		'heads',ARRAY(SELECT id FROM heads ORDER BY id),
		'stays',ARRAY(SELECT jsonb_build_array(id,revision,state,arrival,departure) FROM stays ORDER BY id),
		'expected',ARRAY(SELECT method FROM expected ORDER BY method),
		'calendars',ARRAY(SELECT to_jsonb(c) FROM calendars c ORDER BY mapping_id),
		'deliveries',ARRAY(SELECT jsonb_build_array(id,operation,verified) FROM deliveries ORDER BY id),
		'operations',ARRAY(SELECT to_jsonb(o) FROM operations o ORDER BY id)),
	findings=coalesce((SELECT jsonb_agg(to_jsonb(i) ORDER BY unit_id,source,reason,evidence) FROM issues i),'[]')
	WHERE run_id=$3 AND property_id=$2`

type reconciliationStatus struct {
	RequestedAt time.Time             `json:"requestedAt"`
	CompletedAt *time.Time            `json:"completedAt"`
	Manual      bool                  `json:"manual"`
	Checks      []reconciliationCheck `json:"checks"`
}
type reconciliationCheck struct {
	Property  string                  `json:"property"`
	CheckedAt *time.Time              `json:"checkedAt"`
	Attempts  int                     `json:"attempts"`
	Sources   int                     `json:"sources"`
	Findings  []reconciliationFinding `json:"findings"`
}
type reconciliationFinding struct {
	Unit      string `json:"unit"`
	Source    string `json:"source"`
	Reason    string `json:"reason"`
	Arrival   string `json:"arrival"`
	Departure string `json:"departure"`
}

func latestReconciliation(ctx context.Context, tx pgx.Tx, admin, connection string) (*reconciliationStatus, error) {
	var s reconciliationStatus
	var id string
	err := tx.QueryRow(ctx, `SELECT id,requested_at,completed_at,requested_by IS NOT NULL
		FROM booking_reconciliation_runs WHERE connection_id=$1 ORDER BY requested_at DESC,id LIMIT 1`, connection).
		Scan(&id, &s.RequestedAt, &s.CompletedAt, &s.Manual)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT p.name,c.checked_at,c.attempts,coalesce(jsonb_array_length(c.evidence->'heads'),0),
		ARRAY(SELECT json_build_object('unit',coalesce(u.name,''),'source',f->>'source','reason',f->>'reason',
			'arrival',f->>'arrival','departure',f->>'departure')
			FROM jsonb_array_elements(c.findings) f LEFT JOIN booking_units u ON u.id=(f->>'unit_id')::uuid AND u.property_id=p.id)
		FROM booking_reconciliation_checks c JOIN properties p ON p.id=c.property_id
		JOIN property_members m ON m.property_id=p.id AND m.user_id=$2
		WHERE c.run_id=$1 ORDER BY p.name,p.id`, id, admin)
	s.Checks, err = collect(rows, err, pgx.RowToStructByPos[reconciliationCheck])
	return &s, err
}
