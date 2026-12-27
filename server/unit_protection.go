package main

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// All callers hold the physical unit row until commit. Check ranges as
// property-local dates, without expanding a long stay into individual rows.
// A source listing owns only its own observations. Direct Reve shares our
// inventory and never needs a separate outbound closure.
const updateUnitProtection = `WITH targets AS MATERIALIZED (
	SELECT m.id,l.connection_id,c.channel,l.state,c.direct_quote_key IS NOT NULL AS native
	FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key
	JOIN booking_connections c ON c.id=l.connection_id
	WHERE m.unit_id=$1 AND m.ended_at IS NULL
), active AS MATERIALIZED (
	SELECT * FROM booking_calendar_stays WHERE unit_id=$1 AND state NOT IN ('cancelled','no_show')
), risks(reason,mapping_id,arrival,departure) AS MATERIALIZED (
	SELECT 'calendar',t.id,NULL::date,NULL::date FROM targets t JOIN booking_calendars c ON c.mapping_id=t.id
	WHERE c.source_hash IS NOT NULL AND (c.pending OR c.problem<>'' OR c.last_success IS NULL
		OR c.last_success<=clock_timestamp()-interval '30 minutes' OR c.refresh_after<clock_timestamp()-interval '15 minutes')
	UNION SELECT 'calendar',t.id,NULL,NULL FROM targets t JOIN booking_calendars c ON c.mapping_id=t.id
		WHERE c.source_hash IS NULL AND EXISTS(SELECT FROM booking_unit_protections g
			WHERE g.mapping_id=t.id AND g.reason='calendar' AND g.recovered_at IS NULL)
	UNION SELECT 'calendar',i.mapping_id,i.arrival,i.departure FROM booking_calendar_incidents i
		JOIN booking_mappings m ON m.id=i.mapping_id WHERE m.unit_id=$1 AND i.resolved_at IS NULL
	-- A new Direct decision can arrive before the nightly comparison.
    -- The two enabled free sources must agree on each occupied stay.
    UNION SELECT 'comparison',NULL,a.arrival,a.departure
        FROM active a JOIN booking_methods m ON m.connection_id=a.connection_id
        WHERE EXISTS(SELECT FROM targets WHERE native) AND m.connector='production'
        AND m.revoked_at IS NULL AND ((m.method='email' AND 'reservation.read'=ANY(m.grants))
            OR (m.method='calendar' AND 'availability.read'=ANY(m.grants)))
        AND (a.kind='reservation.read' OR (a.identity LIKE 'stay:%' AND EXISTS(
            SELECT FROM booking_current_sources h WHERE h.stay_id=a.id AND h.method='calendar')))
        AND NOT EXISTS(SELECT FROM booking_current_sources h WHERE h.stay_id=a.id
            AND h.method=m.method AND h.state NOT IN ('cancelled','no_show')
            AND (m.method='calendar' OR h.kind='reservation.read'))
    UNION SELECT 'comparison',NULL,g.arrival,g.departure FROM booking_unit_protections g
		JOIN booking_comparison_causes a ON a.protection_id=g.id
		WHERE g.unit_id=$1 AND g.recovered_at IS NULL AND a.reason='missing'
		AND NOT EXISTS(SELECT FROM booking_methods m WHERE m.connection_id=a.connection_id
			AND (m.method=a.source OR (m.connector='beds24' AND a.source='beds24' AND EXISTS(
				SELECT FROM beds_consents b JOIN booking_mappings k ON k.id=b.mapping_id
				JOIN beds_scans s ON s.mapping_id=b.mapping_id AND s.version=b.version
				WHERE b.connection_id=m.connection_id AND b.enabled AND k.unit_id=$1 AND s.full_scan
				AND s.completed_through IS NOT NULL)))
			AND m.revoked_at IS NULL AND m.health='healthy'
			AND CASE WHEN a.source='calendar' THEN 'availability.read' ELSE 'reservation.read' END=ANY(m.grants))
	UNION SELECT 'receipt',a.mapping_id,coalesce((a.fields->>'arrival')::date,s.arrival),coalesce((a.fields->>'departure')::date,s.departure)
        FROM booking_host_actions a JOIN booking_mappings m ON m.id=a.mapping_id
        LEFT JOIN booking_sync_stays s ON s.id=a.stay_id
        WHERE m.unit_id=$1 AND a.feature IN (14,18,19,20,21) AND a.started_at IS NOT NULL AND a.checked_at IS NULL
        AND (a.feature<>19 OR a.fields->>'status'='no_show') AND (a.feature<>18 OR a.fields->>'decision' IN ('accept','create'))
    UNION SELECT 'receipt',a.mapping_id,e.arrival,e.departure
        FROM booking_host_actions a JOIN booking_reservation_events e ON e.stay_id=a.stay_id AND e.revision=a.revision
        WHERE e.unit_id=$1 AND a.feature=20 AND a.started_at IS NOT NULL AND a.checked_at IS NULL
	UNION SELECT 'mapping',id,NULL,NULL FROM targets WHERE state<>'confirmed'
	UNION SELECT 'stream',t.id,NULL,NULL FROM targets t JOIN booking_streams s ON s.connection_id=t.connection_id
		WHERE s.problem<>'' OR s.poll_failures>0 OR s.next_poll_at<clock_timestamp()
		OR (s.connector='production' AND s.method='api' AND EXISTS(SELECT FROM booking_unit_protections g
			WHERE g.mapping_id=t.id AND g.reason='stream' AND g.recovered_at IS NULL
			AND (s.last_success IS NULL OR s.last_success<g.opened_at)))
	UNION SELECT 'unprocessed',d.mapping_id,d.arrival,d.departure FROM beds_deliveries d
		JOIN targets t ON t.id=d.mapping_id WHERE d.resolved_at IS NULL
	UNION SELECT 'stream',s.mapping_id,NULL,NULL FROM beds_scans s JOIN targets t ON t.id=s.mapping_id
		JOIN beds_consents c ON c.mapping_id=s.mapping_id AND c.version=s.version
		WHERE c.enabled AND (s.failed OR s.next_at<clock_timestamp()-interval '5 minutes')
	UNION SELECT 'comparison',mapping_id,arrival,departure FROM beds_missing WHERE unit_id=$1
	UNION SELECT 'unprocessed',mapping_id,arrival,departure FROM booking_unapplied_dates WHERE unit_id=$1
	UNION SELECT 'overlap',NULL,greatest(a.arrival,b.arrival),least(a.departure,b.departure)
		FROM active a JOIN active b ON a.id<b.id AND a.arrival<b.departure AND b.arrival<a.departure
	UNION SELECT 'dispute',h.mapping_id,h.arrival,h.departure FROM booking_expedia_holds h JOIN booking_mappings m ON m.id=h.mapping_id
		WHERE m.unit_id=$1 AND h.resolved_at IS NULL
	UNION SELECT 'dispute',NULL,a.arrival,a.departure FROM active a WHERE a.identity LIKE 'dispute:%'
	UNION SELECT 'dispute',h.mapping_id,h.arrival,h.departure FROM booking_current_sources h
		JOIN booking_sync_stays a ON a.id=h.stay_id WHERE a.unit_id=$1 AND h.state NOT IN ('cancelled','no_show')
		AND a.state NOT IN ('cancelled','no_show') AND (h.arrival,h.departure)<>(a.arrival,a.departure)
	UNION SELECT 'receipt',t.id,d.night,d.night+1 FROM targets t JOIN booking_inventory_deliveries d ON d.mapping_id=t.id
		LEFT JOIN booking_inventory_observations o ON o.mapping_id=t.id AND o.night=d.night AND o.field='remaining'
		WHERE d.outcome='pending' OR (d.id,d.value) IS DISTINCT FROM (o.operation_id,o.value)
	UNION SELECT 'receipt',NULL,coalesce((p.request->>'arrival')::date,i.arrival),coalesce((p.request->>'departure')::date,i.departure)
		FROM booking_proposals p LEFT JOIN booking_inquiries i ON i.id=(p.request->>'target')::uuid AND i.unit_id=$1
		WHERE p.workflow='reservation' AND p.request->>'unitId'=$1::uuid::text AND p.outcome IN ('pending','confirmed')
		AND p.dispatched_at IS NOT NULL AND NOT EXISTS(SELECT FROM booking_reservation_receipts WHERE operation_id=p.id)
	UNION SELECT 'write',t.id,r.night,r.night+1 FROM targets t JOIN booking_inventory_retries r ON r.mapping_id=t.id
		WHERE r.field='remaining'
	UNION SELECT 'closure',t.id,a.arrival,a.departure FROM targets t CROSS JOIN active a
		WHERE t.channel<>'direct' AND NOT EXISTS(SELECT FROM booking_current_sources h
			WHERE h.stay_id=a.id AND h.mapping_id=t.id AND h.state NOT IN ('cancelled','no_show')
			AND h.arrival<=a.arrival AND h.departure>=a.departure)
		AND NOT EXISTS(SELECT FROM booking_inquiries i JOIN direct_trips d ON d.inquiry_id=i.id
			WHERE a.kind='availability.read' AND i.connection_id=a.connection_id AND a.identity='stay:'||i.reference
			AND i.state='request')
		AND (SELECT count(*) FROM booking_inventory_observations o WHERE o.mapping_id=t.id
			AND o.night>=a.arrival AND o.night<a.departure AND o.field='remaining' AND o.value='0'
			AND (o.operation_id IS NOT NULL OR o.verification_id IS NOT NULL))<a.departure-a.arrival
), changed AS (
	UPDATE booking_unit_protections p SET verified_at=clock_timestamp()
	WHERE p.unit_id=$1 AND p.recovered_at IS NULL AND p.verified_at IS NULL
	AND NOT EXISTS(SELECT FROM risks r WHERE (r.reason,r.mapping_id,r.arrival,r.departure)
		IS NOT DISTINCT FROM (p.reason,p.mapping_id,p.arrival,p.departure))
)
INSERT INTO booking_unit_protections AS p(unit_id,reason,mapping_id,arrival,departure)
	SELECT $1,reason,mapping_id,arrival,departure FROM risks
	ON CONFLICT(unit_id,reason,mapping_id,arrival,departure) WHERE recovered_at IS NULL
	DO UPDATE SET verified_at=NULL,last_seen=clock_timestamp()`

func refreshUnitProtection(ctx context.Context, tx pgx.Tx, unit string) error {
	_, err := tx.Exec(ctx, updateUnitProtection, unit)
	return err
}

// A pending decision must not survive remapping or a newly unsafe unit.
// Never rewrite the account-wide rule or a different unit's routing.
func acceptanceScope(ctx context.Context, tx pgx.Tx, unit string) (string, bool, error) {
	var scope string
	var protected bool
	err := tx.QueryRow(ctx, `SELECT jsonb_build_object('mappings',ARRAY(
		SELECT m.id FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key
		WHERE m.unit_id=$1 AND m.ended_at IS NULL AND l.state='confirmed' ORDER BY m.id),
		'guards',guards)::text, cardinality(guards)>0 FROM (SELECT ARRAY(
			SELECT id FROM booking_unit_protections WHERE unit_id=$1 AND recovered_at IS NULL ORDER BY id) guards) s`,
		unit).Scan(&scope, &protected)
	return scope, protected, err
}

// A successful check on one channel cannot clear an incident while any
// other listing of the same physical unit has an older or incomplete check.
func (r reconciliationRun) complete(ctx context.Context, tx pgx.Tx) error {
	props, err := reconciliationAccess(ctx, tx, r.Admin, r.Connection)
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE booking_reconciliation_runs SET completed_at=clock_timestamp()
		WHERE id=$1 AND completed_at IS NULL AND NOT EXISTS(
			SELECT FROM booking_reconciliation_checks WHERE run_id=$1 AND checked_at IS NULL)`, r.ID)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT u.id FROM booking_units u WHERE u.property_id=ANY($2::uuid[])
		AND EXISTS(SELECT FROM booking_unit_protections WHERE unit_id=u.id AND recovered_at IS NULL)
		AND EXISTS(SELECT FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key
			WHERE m.unit_id=u.id AND l.connection_id=$1 AND m.ended_at IS NULL) ORDER BY u.id FOR UPDATE`, r.Connection, props)
	units, err := collect(rows, err, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, unit := range units {
		if err = refreshUnitProtection(ctx, tx, unit); err != nil {
			return err
		}
		tag, err = tx.Exec(ctx, `WITH ready AS (
			SELECT max(verified_at) AS since FROM booking_unit_protections
			WHERE unit_id=$1 AND recovered_at IS NULL HAVING bool_and(verified_at IS NOT NULL)
		)
		UPDATE booking_unit_protections SET recovered_at=clock_timestamp() FROM ready
		WHERE unit_id=$1 AND recovered_at IS NULL AND NOT EXISTS (
			SELECT FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key JOIN booking_units u ON u.id=m.unit_id
			LEFT JOIN LATERAL (
				SELECT k.checked_at,k.findings,r.completed_at FROM booking_reconciliation_runs r
				LEFT JOIN booking_reconciliation_checks k ON k.run_id=r.id AND k.property_id=u.property_id
				WHERE r.connection_id=l.connection_id ORDER BY r.requested_at DESC,r.id LIMIT 1
			) latest ON true
			WHERE m.unit_id=$1 AND m.ended_at IS NULL AND (latest.completed_at IS NULL OR latest.checked_at IS NULL
				OR latest.checked_at<greatest(ready.since,m.confirmed_at)
				OR latest.findings @> jsonb_build_array(jsonb_build_object('unit_id',u.id))))`, unit)
		if err != nil {
			return err
		}
		if tag.RowsAffected() > 0 {
			_, err = tx.Exec(ctx, `INSERT INTO booking_policy_history(connection_id,property_id,actor,action,detail)
				SELECT DISTINCT l.connection_id,u.property_id,$2,'recovered',jsonb_build_object('unitId',u.id,
					'before','Admin approval required','after','configured policy restored','receipt',r.id,'scheduled',r.requested_by IS NULL)
				FROM booking_mappings m JOIN booking_units u ON u.id=m.unit_id JOIN booking_listings l ON l.id=m.listing_key
				JOIN booking_connections c ON c.id=l.connection_id AND c.manager_id=$2
				JOIN booking_reconciliation_runs r ON r.id=$3 WHERE u.id=$1 AND m.ended_at IS NULL`, unit, r.Admin, r.ID)
			if err != nil {
				return err
			}
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO booking_policy_history(connection_id,property_id,actor,action,detail)
		SELECT r.connection_id,k.property_id,$2,'reconcile',jsonb_build_object('before','comparison requested',
			'after',jsonb_array_length(k.findings)||' findings','receipt',r.id,'scheduled',r.requested_by IS NULL)
		FROM booking_reconciliation_runs r JOIN booking_reconciliation_checks k ON k.run_id=r.id WHERE r.id=$1`, r.ID, r.Admin)
	return err
}
