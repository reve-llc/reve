package main

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

const calendarFreshness = 2 * calendarInterval

var calendarProblems = map[string]string{
	"source":         "Source changed or unavailable. Verify the configured calendar and enable it again.",
	"failed":         calendarFetchError.Error(),
	"missed":         "A scheduled check was missed. Check the scheduler and verify availability with the channel.",
	"malformed":      invalidCalendar.Error(),
	"partial":        "The feed was cut short or contains invalid entries. Check the complete calendar.",
	"empty_response": "The server returned an empty response. Verify the feed.",
	"empty":          "The calendar is unexpectedly empty. Verify the missing dates with the channel.",
	"missing":        "An expected event is missing. Verify the dates with the channel.",
	"older":          "The feed returned an older revision. Check the latest channel record.",
	"conflict":       "The same event has conflicting details. Verify both ranges.",
	"reference":      "The calendar disagrees with another record. Check the reservation reference and dates.",
	"cancellation":   "A cancellation could not be verified. Check the latest channel revision.",
	"gap":            calendarGap.Error(),
}

type calendarFinding struct {
	Reason    string `json:"reason"`
	Arrival   string `json:"arrival"`
	Departure string `json:"departure"`
	Message   string `json:"message"`
	key       string
}

type calendarReport struct {
	calendarFeed
	health   string
	findings []calendarFinding
}

func (r *calendarReport) flag(reason string, e calendarEvent) {
	r.findings = append(r.findings, calendarFinding{Reason: reason, key: e.Key, Arrival: e.Arrival, Departure: e.Departure})
	switch reason {
	case "missed":
		// Evaluate the returned document separately from a missed poll.
	case "older", "conflict", "reference", "cancellation":
		r.health = "inconsistent"
	case "source", "failed":
		r.health = "stale"
	default:
		if r.health == "current" {
			r.health = "incomplete"
		}
	}
}

func (r *calendarReport) save(ctx context.Context, tx pgx.Tx, mapping string, generation int64, now time.Time) error {
	var digest []byte
	if r.problem == "" || r.problem == "partial" {
		data, err := json.Marshal(r.events)
		if err != nil {
			return err
		}
		digest = tokenHash(string(data))
		if _, err = tx.Exec(ctx, `INSERT INTO booking_calendar_contents(mapping_id,digest,events)
            VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, mapping, digest, data); err != nil {
			return err
		}
	}
	reasons := []string{}
	problem := ""
	for _, f := range r.findings {
		if !slices.Contains(reasons, f.Reason) {
			reasons = append(reasons, f.Reason)
		}
		if problem == "" && f.Reason != "missed" {
			problem = calendarProblems[f.Reason]
		}
		if _, err := tx.Exec(ctx, `INSERT INTO booking_calendar_incidents(mapping_id,reason,record_key,arrival,departure,first_seen,last_seen)
            VALUES($1,$2,$3,NULLIF($4,'')::date,NULLIF($5,'')::date,$6,$6)
            ON CONFLICT(mapping_id,reason,record_key,arrival,departure) WHERE resolved_at IS NULL
            DO UPDATE SET last_seen=excluded.last_seen`, mapping, f.Reason, f.key, f.Arrival, f.Departure, now); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO booking_calendar_snapshots(mapping_id,generation,fetched_at,coverage_start,coverage_end,digest,health,reasons)
        VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, mapping, generation, now, r.start, r.end, digest, r.health, reasons)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE booking_calendars SET problem=$2,pending=false,
        last_success=CASE WHEN $2='' THEN $3 ELSE last_success END WHERE mapping_id=$1`, mapping, problem, now)
	return err
}
