package main

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// Only the connecting Admin can read this snapshot, after bookingSyncStatus
// checks the current mappings. Recheck property membership for historical
// activity, which may predate a listing move. No guest or bank references.
type bookingMonitor struct {
	Units        []monitoredUnit `json:"units"`
	History      []recoveryEntry `json:"history"`
	AsOf         time.Time       `json:"asOf"`
	QueueSeconds int64           `json:"queueSeconds"`
	Uncertain    int             `json:"uncertain"`
	AccessUntil  *time.Time      `json:"accessUntil,omitempty"`
	ClaimDue     *time.Time      `json:"claimDue,omitempty"`
	RequestDue   *time.Time      `json:"requestDue,omitempty"`
	Unmatched    int             `json:"unmatched"`
	Unsettled    int             `json:"unsettled"`
}

func (m *bookingMonitor) load(ctx context.Context, tx pgx.Tx, admin, connection string) error {
	if err := m.loadUnits(ctx, tx, admin, connection); err != nil {
		return err
	}
	// A proposal can own an outbox row with the same operation ID.
	// Count it once. A queued message has not yet been sent.
	return tx.QueryRow(ctx, `WITH properties AS (
		SELECT property_id FROM property_members WHERE user_id=$1
	), queue AS (
		SELECT e.received_at AS since,false AS uncertain FROM booking_sync_events e
			JOIN booking_streams s ON s.id=e.stream_id
			WHERE s.connection_id=$2 AND e.result IN ('received','waiting','review')
		UNION ALL
		SELECT o.queued_at,o.state='checking' OR (o.state='review' AND o.attempts>0)
			FROM booking_outbox o LEFT JOIN booking_sync_events e ON e.id=o.event_id
			LEFT JOIN booking_streams s ON s.id=e.stream_id
			WHERE (s.connection_id=$2 OR o.browser_id=$2) AND o.state<>'confirmed'
		UNION ALL
		SELECT a.started_at,true FROM booking_host_actions a
			JOIN booking_mappings m ON m.id=a.mapping_id JOIN booking_listings l ON l.id=m.listing_key
			JOIN booking_units u ON u.id=m.unit_id
			WHERE l.connection_id=$2 AND a.actor=$1 AND u.property_id IN (SELECT property_id FROM properties)
			AND a.reply_policy IS NOT NULL AND a.bridge_hash IS NOT NULL AND a.started_at IS NOT NULL AND a.checked_at IS NULL
		UNION ALL
		SELECT coalesce(p.dispatched_at,p.created_at),m.delivery IS DISTINCT FROM 'queued'
			FROM booking_proposals p LEFT JOIN guest_messages m ON m.operation_id=p.id
			WHERE p.connection_id=$2 AND p.property_id IN (SELECT property_id FROM properties)
			AND p.outcome='pending' AND NOT EXISTS (SELECT FROM booking_outbox o WHERE o.id=p.id AND o.state<>'confirmed')
	), cases AS (
		SELECT CASE state WHEN 'open' THEN submit_until WHEN 'submitted' THEN respond_until
			WHEN 'decided' THEN dispute_until WHEN 'disputed' THEN dispute_until END AS deadline, settlement
			FROM guest_cases WHERE connection_id=$2 AND created_by=$1 AND property_id IN (SELECT property_id FROM properties)
	)
	SELECT now(),greatest(0,floor(extract(epoch FROM now()-min(since)))::bigint),
		count(*) FILTER (WHERE uncertain),
		(SELECT (b.permission->>'expires')::timestamptz FROM booking_browsers b
			WHERE b.connection_id=$2 AND b.secret_hash IS NOT NULL),
		(SELECT min(deadline) FROM cases),
		(SELECT min(i.expires_at) FROM booking_inquiries i JOIN booking_units u ON u.id=i.unit_id
			WHERE i.connection_id=$2 AND i.state='request' AND u.property_id IN (SELECT property_id FROM properties)),
		(SELECT count(*) FROM booking_money WHERE connection_id=$2 AND outstanding<>0
			AND property_id IN (SELECT property_id FROM properties)),
		(SELECT count(*) FROM cases WHERE settlement IN ('pending','partial'))
	FROM queue`, admin, connection).Scan(&m.AsOf, &m.QueueSeconds, &m.Uncertain, &m.AccessUntil, &m.ClaimDue, &m.RequestDue, &m.Unmatched, &m.Unsettled)
}

// One row per physical unit. Keep records from neighboring accounts behind
// the same ownership and property checks as the account selector.
type monitoredUnit struct {
	ID         string             `json:"id"`
	PropertyID string             `json:"propertyId"`
	Property   string             `json:"property"`
	Name       string             `json:"name"`
	Approval   bool               `json:"approval"`
	Recovered  *time.Time         `json:"recovered"`
	Alerts     []syncAlert        `json:"alerts"`
	Channels   []monitoredChannel `json:"channels"`
}

type syncAlert struct {
	ID           string     `json:"id"`
	Reason       string     `json:"reason"`
	Channel      string     `json:"channel"`
	Local        bool       `json:"local"`
	Arrival      string     `json:"arrival"`
	Departure    string     `json:"departure"`
	Opened       time.Time  `json:"opened"`
	LastSeen     time.Time  `json:"lastSeen"`
	Acknowledged *time.Time `json:"acknowledged"`
	Verified     *time.Time `json:"verified"`
	Causes       []string   `json:"causes"`
	Generation   int64      `json:"generation"`
}

type monitoredChannel struct {
	Channel string     `json:"channel"`
	Mapping string     `json:"mapping"`
	Closure string     `json:"closure"`
	Receipt string     `json:"receipt"`
	Checked *time.Time `json:"checked"`
	Valid   *time.Time `json:"valid"`
	Next    *time.Time `json:"next"`
}

type recoveryEntry struct {
	At      time.Time `json:"at"`
	Actor   string    `json:"actor"`
	Action  string    `json:"action"`
	Before  string    `json:"before"`
	After   string    `json:"after"`
	Receipt string    `json:"receipt"`
	Unit    string    `json:"unit"`
}

// A sweep normally creates these groups. Refresh under the same lock before
// displaying them so a newly overdue feed cannot be reported as healthy.
func (m *bookingMonitor) loadUnits(ctx context.Context, tx pgx.Tx, admin, connection string) error {
	properties, err := bookingProperties(ctx, tx, admin)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT u.id FROM booking_units u WHERE u.property_id=ANY($2::uuid[])
		AND EXISTS(SELECT FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key
			WHERE m.unit_id=u.id AND m.ended_at IS NULL AND l.connection_id=$1)
		ORDER BY u.id FOR UPDATE`, connection, properties)
	units, err := collect(rows, err, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, unit := range units {
		if err = refreshUnitProtection(ctx, tx, unit); err != nil {
			return err
		}
	}
	rows, err = tx.Query(ctx, `WITH visible AS MATERIALIZED (
		SELECT c.id,c.channel FROM booking_connections c WHERE `+managedBookingConnection+`
	), targets AS MATERIALIZED (
		SELECT m.id,m.unit_id,c.id connection_id,c.channel,l.state FROM booking_mappings m
		JOIN booking_listings l ON l.id=m.listing_key JOIN visible c ON c.id=l.connection_id
		WHERE m.unit_id=ANY($3::uuid[]) AND m.ended_at IS NULL
	),
	occupied AS MATERIALIZED (
		SELECT * FROM booking_sync_stays WHERE unit_id=ANY($3::uuid[]) AND state NOT IN ('cancelled','no_show')
	), receipts AS MATERIALIZED (
		SELECT o.mapping_id,o.night,o.observed_at,coalesce(o.verification_id,o.operation_id) receipt
		FROM booking_inventory_observations o JOIN targets t ON t.id=o.mapping_id
		LEFT JOIN booking_inventory_deliveries d ON d.mapping_id=t.id AND d.night=o.night AND d.id=o.operation_id
		LEFT JOIN booking_closure_verifications v ON v.id=o.verification_id AND v.mapping_id=t.id AND v.night=o.night
		WHERE o.field='remaining' AND o.value='0' AND (v.id IS NOT NULL OR (d.outcome='confirmed' AND d.value='0'))
	), risks AS MATERIALIZED (
		SELECT * FROM booking_unit_protections WHERE unit_id=ANY($3::uuid[]) AND recovered_at IS NULL
	)
	SELECT u.id,p.id,p.name,u.name,EXISTS(SELECT FROM risks WHERE unit_id=u.id),
		(SELECT max(recovered_at) FROM booking_unit_protections WHERE unit_id=u.id),
		ARRAY(SELECT json_build_object('id',r.id,'reason',r.reason,'channel',t.channel,
			'local',t.connection_id=$4 OR r.mapping_id IS NULL,'arrival',r.arrival,'departure',r.departure,
			'opened',r.opened_at,'lastSeen',r.last_seen,'acknowledged',r.acknowledged_at,'verified',r.verified_at,
			'generation',CASE WHEN t.connection_id=$4 AND r.reason='calendar' AND c.source_hash IS NOT NULL
				AND c.problem='' AND NOT c.pending AND EXISTS(SELECT FROM booking_calendar_incidents i
					WHERE i.mapping_id=t.id AND i.resolved_at IS NULL AND (i.arrival,i.departure)
					IS NOT DISTINCT FROM (r.arrival,r.departure)) THEN c.generation END,
			'causes',ARRAY(SELECT DISTINCT i.reason FROM booking_calendar_incidents i WHERE i.mapping_id=t.id
				AND r.reason='calendar' AND i.resolved_at IS NULL AND (i.arrival,i.departure)
				IS NOT DISTINCT FROM (r.arrival,r.departure)
				UNION SELECT v.channel||' · '||a.source||' · '||a.reason FROM booking_comparison_causes a
				JOIN visible v ON v.id=a.connection_id WHERE a.protection_id=r.id ORDER BY 1))
			FROM risks r LEFT JOIN targets t ON t.id=r.mapping_id LEFT JOIN booking_calendars c ON c.mapping_id=t.id
			WHERE r.unit_id=u.id AND (r.mapping_id IS NULL OR t.id IS NOT NULL)
			ORDER BY r.verified_at NULLS FIRST,r.opened_at,r.id),
		ARRAY(SELECT json_build_object('channel',t.channel,'mapping',t.id,'closure',CASE
			WHEN t.channel='direct' THEN 'local'
			WHEN t.state<>'confirmed' THEN 'unmapped'
			WHEN EXISTS(SELECT FROM risks r WHERE r.mapping_id=t.id AND r.reason='write' AND r.verified_at IS NULL) THEN 'failed'
			WHEN EXISTS(SELECT FROM risks r WHERE r.mapping_id=t.id AND r.reason='receipt' AND r.verified_at IS NULL) THEN 'pending'
			WHEN EXISTS(SELECT FROM risks r WHERE r.mapping_id=t.id AND r.reason='closure' AND r.verified_at IS NULL)
				THEN CASE WHEN pol.simulator AND rule.method='simulator' THEN 'pending' ELSE 'unsupported' END
			WHEN EXISTS(SELECT FROM risks r WHERE r.unit_id=u.id AND r.verified_at IS NULL
				AND (r.mapping_id IS NULL OR r.mapping_id=t.id)) THEN 'pending'
			WHEN NOT EXISTS(SELECT FROM occupied a WHERE a.unit_id=u.id) THEN 'none'
			WHEN EXISTS(SELECT FROM occupied a WHERE a.unit_id=u.id AND NOT EXISTS(
				SELECT FROM booking_current_sources h WHERE h.stay_id=a.id AND h.mapping_id=t.id
				AND h.state NOT IN ('cancelled','no_show') AND h.arrival<=a.arrival AND h.departure>=a.departure)
				AND (SELECT count(*) FROM receipts o WHERE o.mapping_id=t.id AND o.night>=a.arrival AND o.night<a.departure)
					<a.departure-a.arrival) THEN 'pending'
			WHEN EXISTS(SELECT FROM receipts o JOIN occupied a ON o.night>=a.arrival AND o.night<a.departure
				WHERE o.mapping_id=t.id AND a.unit_id=u.id) THEN 'verified' ELSE 'source' END,
			'receipt',(SELECT o.receipt FROM receipts o WHERE o.mapping_id=t.id AND EXISTS(
				SELECT FROM occupied a WHERE a.unit_id=u.id AND o.night>=a.arrival AND o.night<a.departure)
				ORDER BY o.observed_at DESC LIMIT 1),
			'checked',(SELECT max(fetched_at) FROM booking_calendar_snapshots WHERE mapping_id=t.id),
			'valid',c.last_success,'next',c.refresh_after)
			FROM targets t LEFT JOIN booking_calendars c ON c.mapping_id=t.id
			LEFT JOIN booking_policy pol ON pol.connection_id=t.connection_id AND pol.property_id=u.property_id
			LEFT JOIN booking_rules rule ON rule.connection_id=t.connection_id AND rule.property_id=u.property_id
				AND rule.operation='availability.block'
			WHERE t.unit_id=u.id ORDER BY t.channel,t.id)
	FROM booking_units u JOIN properties p ON p.id=u.property_id WHERE u.id=ANY($3::uuid[]) ORDER BY p.name,u.name,u.id`,
		admin, properties, units, connection)
	m.Units, err = collect(rows, err, pgx.RowToStructByPos[monitoredUnit])
	if err != nil {
		return err
	}
	rows, err = tx.Query(ctx, `SELECT h.recorded_at,CASE WHEN h.detail->>'scheduled'='true' THEN 'Scheduler' ELSE a.name END,h.action,coalesce(h.detail->>'before',''),
		coalesce(h.detail->>'after',(h.detail->>'method')||' · '||(h.detail->>'health'),''),coalesce(h.detail->>'receipt',''),coalesce(u.name,'')
		FROM booking_policy_history h JOIN users a ON a.id=h.actor
		LEFT JOIN booking_units u ON u.id::text=h.detail->>'unitId' AND u.property_id=h.property_id
		WHERE h.connection_id=$1 AND (h.property_id IS NULL OR h.property_id=ANY($2::uuid[]))
		AND h.action IN ('acknowledge','verify_calendar','retry_calendar','replay','backfill','remap','verify_closure','reconcile','recovered','access')
		ORDER BY h.id DESC LIMIT 30`, connection, properties)
	m.History, err = collect(rows, err, pgx.RowToStructByPos[recoveryEntry])
	return err
}

type syncNotice struct {
	Connection     string `json:"connection"`
	Property       string `json:"property"`
	UnitID         string `json:"unitId"`
	Unit           string `json:"unit"`
	Synthetic      bool   `json:"synthetic"`
	Open           int    `json:"open"`
	Unacknowledged int    `json:"unacknowledged"`
}

// Show one notice per unit across the workspace. Prefer the account of
// the newest unacknowledged incident. Never expose private listing names.
func (a *app) bookingAlerts(w http.ResponseWriter, r *http.Request, account user) {
	w.Header().Set("Cache-Control", "private, no-store")
	if account.Role != "manager" || r.Header.Get("X-Reve-Profile") != account.ID {
		missing(w)
		return
	}
	ctx := r.Context()
	var notices []syncNotice
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		props, err := bookingProperties(ctx, tx, account.ID)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `WITH targets AS MATERIALIZED (
			SELECT m.id,m.unit_id,c.id connection_id FROM booking_mappings m
			JOIN booking_listings l ON l.id=m.listing_key JOIN booking_connections c ON c.id=l.connection_id
			WHERE m.ended_at IS NULL AND `+managedBookingConnection+`
		), items AS (
			SELECT DISTINCT ON (g.id) g.id,g.unit_id,g.opened_at,g.recovered_at,g.acknowledged_at,t.connection_id
			FROM booking_unit_protections g JOIN targets t ON t.unit_id=g.unit_id
				AND (g.mapping_id IS NULL OR g.mapping_id=t.id)
			WHERE g.recovered_at IS NULL OR g.recovered_at>now()-interval '24 hours'
			ORDER BY g.id,EXISTS(SELECT FROM booking_comparison_causes a WHERE a.protection_id=g.id
				AND a.connection_id=t.connection_id) DESC,t.connection_id
		)
		SELECT (array_agg(i.connection_id ORDER BY i.recovered_at NULLS FIRST,i.acknowledged_at NULLS FIRST,
			i.opened_at DESC,i.id))[1],p.name,u.id,u.name,u.simulated,
			count(*) FILTER(WHERE i.recovered_at IS NULL) AS opened,
			count(*) FILTER(WHERE i.recovered_at IS NULL AND i.acknowledged_at IS NULL)
		FROM items i JOIN booking_units u ON u.id=i.unit_id JOIN properties p ON p.id=u.property_id
		WHERE p.id=ANY($2::uuid[]) GROUP BY p.name,u.id ORDER BY opened DESC,p.name,u.name,u.id`, account.ID, props)
		notices, err = collect(rows, err, pgx.RowToStructByPos[syncNotice])
		return err
	})
	writeRecord(w, notices, err)
}
