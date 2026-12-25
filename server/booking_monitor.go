package main

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Only the connecting Admin can read this snapshot, after bookingSyncStatus
// checks the current mappings. Recheck property membership for historical
// activity, which may predate a listing move. No guest or bank references.
type bookingMonitor struct {
	AsOf         time.Time  `json:"asOf"`
	QueueSeconds int64      `json:"queueSeconds"`
	Uncertain    int        `json:"uncertain"`
	AccessUntil  *time.Time `json:"accessUntil,omitempty"`
	ClaimDue     *time.Time `json:"claimDue,omitempty"`
	RequestDue   *time.Time `json:"requestDue,omitempty"`
	Unmatched    int        `json:"unmatched"`
	Unsettled    int        `json:"unsettled"`
}

func (m *bookingMonitor) load(ctx context.Context, tx pgx.Tx, admin, connection string) error {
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
