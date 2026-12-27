package main

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	b "github.com/reve-llc/reve/server/integration"
)

// A failure never spends the free feeds' retry budget or advances their
// cursors. Separate transactions let a disable interrupt a paged scan.
func runBeds(ctx context.Context, db *pgxpool.Pool, now time.Time) error {
	var ids []string
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var err error
		ids, err = bedsMappings(ctx, tx)
		return err
	})
	if err != nil || len(ids) == 0 {
		return err
	}
	bounded, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	// Start at a different mapping each minute so a slow account cannot
	// monopolize the available time or the first credits after reset.
	var failures []error
	for i := range ids {
		id := ids[(i+int(now.Unix()/60))%len(ids)]
		if bounded.Err() != nil {
			break
		}
		for _, mode := range []string{"hook", "delta", "full", "closure"} {
			err := runBedsStep(bounded, db, now.UTC(), id, mode)
			if err != nil {
				failures = append(failures, err)
				break
			}
		}
	}
	return errors.Join(failures...)
}

func runBedsStep(ctx context.Context, db *pgxpool.Pool, now time.Time, mapping, mode string) error {
	var intent string
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		cfg, err := activeBeds(ctx, tx, mapping, b.OpReservations)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		c := bedsClient{bedsBinding: cfg, tx: tx, now: now}
		switch mode {
		case "hook":
			if !cfg.allows(b.OpNotifications) {
				return nil
			}
			err = c.lookup(ctx)
		case "delta", "full":
			err = c.scan(ctx, mode == "full")
			if errors.Is(err, errBedsRetry) || errors.Is(err, errBedsQuota) {
				return c.refresh(ctx)
			}
		case "closure":
			if !cfg.allows(b.OpBlock) || !cfg.allows(b.OpOperationStatus) {
				return nil
			}
			intent, err = c.closure(ctx)
		}
		return c.finish(ctx, err)
	})
	if err != nil || intent == "" {
		return err
	}
	// The only code allowed to POST is the process that committed the intent.
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		cfg, err := activeBeds(ctx, tx, mapping, b.OpBlock, b.OpOperationStatus)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		c := bedsClient{bedsBinding: cfg, tx: tx, now: now}
		return c.finish(ctx, c.closeNight(ctx, intent))
	})
}

func (c bedsClient) refresh(ctx context.Context) error {
	if _, err := c.tx.Exec(ctx, `SELECT id FROM booking_units WHERE id=$1 FOR UPDATE`, c.Unit); err != nil {
		return err
	}
	return refreshUnitProtection(ctx, c.tx, c.Unit)
}

func (c bedsClient) finish(ctx context.Context, err error) error {
	if errors.Is(err, errBedsDenied) {
		return revokeBeds(ctx, c.tx, c.Mapping, c.Version)
	}
	if errors.Is(err, errBedsRetry) || errors.Is(err, errBedsQuota) {
		return nil
	}
	return err
}

func (c bedsClient) roomQuery() url.Values {
	return url.Values{"propertyId": {bedsNumber(c.BedsProperty)}, "roomId": {bedsNumber(c.BedsRoom)}}
}

type bedsPage struct {
	Success bool
	Pages   struct{ NextPageExists *bool }
	Data    []bedsBooking
}

func (c *bedsClient) bookings(ctx context.Context, q url.Values) (bedsPage, error) {
	var p bedsPage
	if err := c.authenticate(ctx, "read:bookings"); err != nil {
		return p, err
	}
	q.Set("channel", c.channel())
	// The default provider filters exclude cancelled bookings.
	q["status"] = []string{"confirmed", "new", "cancelled"}
	if err := c.call(ctx, "/bookings", q, nil, &p); err != nil {
		return p, err
	}
	if !p.Success || p.Data == nil || p.Pages.NextPageExists == nil || *p.Pages.NextPageExists && len(p.Data) == 0 {
		return p, errBedsRetry
	}
	return p, nil
}

func (c *bedsClient) lookup(ctx context.Context) error {
	var id int64
	err := c.tx.QueryRow(ctx, `SELECT booking FROM beds_deliveries WHERE mapping_id=$1 AND version=$2 AND resolved_at IS NULL
 AND stopped_at IS NULL AND (retry_at IS NULL OR retry_at<=$3) ORDER BY received_at LIMIT 1`, c.Mapping, c.Version, c.now).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err = c.tx.Exec(ctx, `UPDATE beds_deliveries SET retry_at=$4 WHERE mapping_id=$1 AND version=$2 AND booking=$3
 AND resolved_at IS NULL`, c.Mapping, c.Version, id, c.now.Add(recoveryInterval)); err != nil {
		return err
	}
	q := c.roomQuery()
	q.Set("id", bedsNumber(id))
	p, err := c.bookings(ctx, q)
	if err != nil {
		return err
	}
	if len(p.Data) != 1 || p.Data[0].ID != id || *p.Pages.NextPageExists {
		return errBedsRetry
	}
	return pgx.BeginFunc(ctx, c.tx, func(tx pgx.Tx) error { return c.apply(ctx, tx, p.Data, true, nil) })
}

const bedsTimestamp = "2006-01-02T15:04:05"

func (c *bedsClient) scan(ctx context.Context, full bool) error {
	if _, err := c.tx.Exec(ctx, `INSERT INTO beds_scans(mapping_id,version,full_scan,next_at)
 VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, c.Mapping, c.Version, full, c.now); err != nil {
		return err
	}
	var page int
	var through time.Time
	var completed *time.Time
	err := c.tx.QueryRow(ctx, `UPDATE beds_scans SET through_at=coalesce(through_at,date_trunc('second',$4::timestamptz)),failed=true,
 next_at=$4::timestamptz+interval '1 minute'
 WHERE mapping_id=$1 AND version=$2 AND full_scan=$3 AND next_at<=$4
 RETURNING page,through_at,completed_through`, c.Mapping, c.Version, full, c.now).Scan(&page, &through, &completed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	through = through.UTC()
	q := c.roomQuery()
	q.Set("page", strconv.Itoa(page))
	var snapshot *time.Time
	if full {
		snapshot = &through
		q.Set("departureFrom", through.AddDate(0, 0, -2).Format(time.DateOnly))
	} else {
		from := through.Add(-recoveryInterval)
		if completed != nil {
			from = completed.UTC()
		}
		q.Set("modifiedFrom", from.Add(-time.Minute).Format(bedsTimestamp))
		q.Set("modifiedTo", through.Format(bedsTimestamp))
	}
	p, err := c.bookings(ctx, q)
	if err != nil {
		return err
	}
	// Invalid pages leave the cursor and nightly absence check untouched.
	err = pgx.BeginFunc(ctx, c.tx, func(tx pgx.Tx) error { return c.apply(ctx, tx, p.Data, false, snapshot) })
	if err != nil {
		return err
	}
	if *p.Pages.NextPageExists {
		_, err = c.tx.Exec(ctx, `UPDATE beds_scans SET page=page+1,failed=false,next_at=$4 WHERE mapping_id=$1 AND version=$2 AND full_scan=$3`, c.Mapping, c.Version, full, c.now)
		return err
	}
	next := through.Add(recoveryInterval)
	if full {
		next = through.Truncate(24 * time.Hour).Add(24 * time.Hour)
	}
	_, err = c.tx.Exec(ctx, `UPDATE beds_scans SET page=1,failed=false,completed_through=through_at,through_at=NULL,next_at=$4
 WHERE mapping_id=$1 AND version=$2 AND full_scan=$3`, c.Mapping, c.Version, full, next)
	if err != nil || !full {
		return err
	}
	// A nightly comparison may have finished before the final page arrived.
	_, err = c.tx.Exec(ctx, `INSERT INTO booking_reconciliation_runs(connection_id,run_date,beds_mapping_id)
 SELECT $1,$2,$3 WHERE EXISTS(SELECT FROM booking_reconciliation_runs WHERE connection_id=$1 AND run_date=$2
 AND requested_by IS NULL AND beds_mapping_id IS NULL AND started_at IS NOT NULL) ON CONFLICT DO NOTHING`, c.Connection, c.now.Format(time.DateOnly), c.Mapping)
	if err != nil {
		return err
	}
	return c.refresh(ctx)
}
