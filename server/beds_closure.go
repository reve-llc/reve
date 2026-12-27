package main

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

// An intent is durable before any write. Existing intents, including an
// interrupted POST, only permit a readback. No Beds24 route reopens a night.
func (c *bedsClient) closure(ctx context.Context) (string, error) {
	if err := c.lockQuota(ctx); err != nil {
		return "", err
	}
	if err := c.refresh(ctx); err != nil {
		return "", err
	}
	var night, id string
	err := c.tx.QueryRow(ctx, `SELECT id,fields->>'arrival' FROM booking_host_actions WHERE mapping_id=$1
 AND night_field='remaining' AND fields->>'bedsVersion'=$2 AND checked_at IS NULL AND NOT fields ? 'bedsReceipt'
 AND coalesce((fields->>'checkAfter')::timestamptz,started_at)<=$3 ORDER BY coalesce((fields->>'checkAfter')::timestamptz,started_at) LIMIT 1 FOR UPDATE`,
		c.Mapping, bedsNumber(c.Version), c.now).Scan(&id, &night)
	if err == nil {
		if _, err = c.tx.Exec(ctx, `UPDATE booking_host_actions SET fields=fields||jsonb_build_object('checkAfter',$2::timestamptz)
   WHERE id=$1`, id, c.now.Add(recoveryInterval)); err != nil {
			return "", err
		}
		return "", c.readClosure(ctx, id, night)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	err = c.tx.QueryRow(ctx, `SELECT (g.arrival+n)::text FROM booking_unit_protections g JOIN booking_assignment_days d ON d.id=g.mapping_id
 CROSS JOIN LATERAL generate_series(greatest(0,d.today-g.arrival),least(g.departure,d.today+365)-g.arrival-1) n
 LEFT JOIN beds_checked_nights x ON x.mapping_id=g.mapping_id AND x.night=g.arrival+n AND x.version=$2
 WHERE (x.checked_at IS NULL OR x.checked_at<=$3::timestamptz-interval '1 hour')
 AND g.mapping_id=$1 AND g.reason='closure' AND g.recovered_at IS NULL AND g.verified_at IS NULL
 AND NOT EXISTS(SELECT FROM booking_inventory_observations o WHERE o.mapping_id=$1 AND o.field='remaining'
    AND o.night=g.arrival+n AND o.value='0')
 AND NOT EXISTS(SELECT FROM booking_host_actions a WHERE a.mapping_id=$1 AND a.feature=14 AND a.checked_at IS NULL
    AND (a.night_field IS NULL OR a.fields->>'arrival'=(g.arrival+n)::text))
 ORDER BY x.checked_at NULLS FIRST,g.arrival+n LIMIT 1`, c.Mapping, c.Version, c.now).Scan(&night)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if err = c.authenticate(ctx, "read:inventory", "write:inventory"); err != nil {
		return "", err
	}
	// Room inventory writes have no property parameter. Verify the remote
	// property before writing and leave existing restrictions alone.
	override, err := c.override(ctx, night)
	if err != nil || override != "none" {
		// Do not claim ownership of an independent closure. Rotate to
		// untouched nights before rechecking an existing restriction.
		if errors.Is(err, errBedsQuota) || errors.Is(err, errBedsDenied) {
			return "", err
		}
		if _, dbErr := c.tx.Exec(ctx, `INSERT INTO beds_checked_nights(mapping_id,version,night,checked_at)
		 VALUES($1,$2,$3,$4) ON CONFLICT(mapping_id,version,night) DO UPDATE SET checked_at=excluded.checked_at`, c.Mapping, c.Version, night, c.now); dbErr != nil {
			return "", dbErr
		}
		return "", err
	}
	day, _ := time.Parse(time.DateOnly, night)
	fields := map[string]string{"arrival": night, "departure": day.AddDate(0, 0, 1).Format(time.DateOnly), "plan": (nightlyPlan{}).key(),
		"operation": string(b.OpBlock), "value": "0", "bedsVersion": bedsNumber(c.Version), "checkAfter": c.now.Add(recoveryInterval).Format(time.RFC3339)}
	err = c.tx.QueryRow(ctx, `INSERT INTO booking_host_actions(id,mapping_id,actor,feature,fields,night_field,started_at)
 VALUES(gen_random_uuid(),$1,$2,14,$3,'remaining',clock_timestamp()) RETURNING id`, c.Mapping, c.Admin, fields).Scan(&id)
	if err != nil {
		return "", err
	}

	return id, nil
}

func (c *bedsClient) closeNight(ctx context.Context, id string) error {
	if err := c.lockQuota(ctx); err != nil {
		if errors.Is(err, errBedsQuota) {
			return c.discardUnsent(ctx, id)
		}
		return err
	}
	if err := c.refresh(ctx); err != nil {
		return err
	}
	var night string
	err := c.tx.QueryRow(ctx, `SELECT fields->>'arrival' FROM booking_host_actions a WHERE a.mapping_id=$1 AND a.id=$2
 AND a.night_field='remaining' AND fields->>'bedsVersion'=$3 AND checked_at IS NULL AND EXISTS(
 SELECT FROM booking_unit_protections g WHERE g.reason='closure' AND g.mapping_id=a.mapping_id
 AND g.recovered_at IS NULL AND g.verified_at IS NULL AND (a.fields->>'arrival')::date>=g.arrival
 AND (a.fields->>'arrival')::date<g.departure) FOR UPDATE`, c.Mapping, id, bedsNumber(c.Version)).Scan(&night)
	if errors.Is(err, pgx.ErrNoRows) {
		return c.discardUnsent(ctx, id)
	}
	if err != nil {
		return err
	}
	if err = c.authenticate(ctx, "read:inventory", "write:inventory"); err != nil {
		return err
	}
	body, _ := json.Marshal([]any{map[string]any{"roomId": c.BedsRoom, "calendar": []any{map[string]string{"from": night, "to": night, "override": "blackout"}}}})
	var response []struct {
		Success          bool
		Errors, Warnings []json.RawMessage
	}
	err = c.call(ctx, "/inventory/rooms/calendar", nil, body, &response)
	if errors.Is(err, errBedsQuota) {
		// reserve rejected the POST before any network operation. No
		// uncertain write exists, so a later sweep may start a new intent.
		return c.discardUnsent(ctx, id)
	}
	if err != nil {
		return err
	}
	if len(response) != 1 || !response[0].Success || len(response[0].Errors)+len(response[0].Warnings) > 0 {
		return errBedsRetry
	}
	return c.readClosure(ctx, id, night)
}

func (c *bedsClient) override(ctx context.Context, night string) (string, error) {
	q := c.roomQuery()
	q.Set("startDate", night)
	q.Set("endDate", night)
	q.Set("includeOverride", "true")
	var response struct {
		Success bool
		Data    []struct {
			PropertyID, RoomID int64
			Calendar           []struct{ From, To, Override string }
		}
	}
	if err := c.call(ctx, "/inventory/rooms/calendar", q, nil, &response); err != nil {
		return "", err
	}
	if !response.Success || len(response.Data) != 1 {
		return "", errBedsRetry
	}
	row := response.Data[0]
	if row.PropertyID != c.BedsProperty || row.RoomID != c.BedsRoom || len(row.Calendar) != 1 ||
		row.Calendar[0].From != night || row.Calendar[0].To != night {
		return "", errBedsRetry
	}
	return row.Calendar[0].Override, nil
}

func (c *bedsClient) readClosure(ctx context.Context, id, night string) error {
	if err := c.authenticate(ctx, "read:inventory"); err != nil {
		return err
	}
	state, err := c.override(ctx, night)
	if err != nil || state != "blackout" {
		return err
	}
	return c.confirmClosure(ctx, id, night)
}

// A room blackout is a receipt from the channel manager only. Keep the
// original action open until the Admin verifies it on the upstream channel.
// Do not create an inventory observation or claim an OTA delivery here.
func (c *bedsClient) confirmClosure(ctx context.Context, id, night string) error {
	receipt := "beds24/" + bedsNumber(c.BedsAccount) + "/" + bedsNumber(c.BedsProperty) + "/" + bedsNumber(c.BedsRoom) + "/" + night + "/" + id
	_, err := c.tx.Exec(ctx, `UPDATE booking_host_actions SET fields=fields||jsonb_build_object('bedsReceipt',$2::text,'bedsChecked',$3::timestamptz)
	WHERE id=$1 AND checked_at IS NULL`, id, receipt, c.now)
	return err
}

func (c *bedsClient) discardUnsent(ctx context.Context, id string) error {
	_, err := c.tx.Exec(ctx, `UPDATE booking_host_actions SET outcome='discarded',checked_at=clock_timestamp()
 WHERE id=$1 AND mapping_id=$2 AND fields->>'bedsVersion'=$3 AND checked_at IS NULL`, id, c.Mapping, bedsNumber(c.Version))
	return err
}
