package main

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/workflow"
)

func dispatchSchedules(ctx context.Context, db *pgxpool.Pool) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		if err := runSchedules(ctx, db, time.Now().UTC()); err != nil && ctx.Err() == nil {
			slog.Error("automatic jobs", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

var mockPayments, mockBooks integration.Simulator

func runSchedules(ctx context.Context, db *pgxpool.Pool, now time.Time) error {
	type target struct{ Manager, Property string }
	rows, err := db.Query(ctx, `SELECT manager_id,property_id FROM property_automation WHERE checked_through<$1 ORDER BY manager_id,property_id`, now)
	properties, err := collect(rows, err, pgx.RowToStructByPos[target])
	if err != nil {
		return err
	}
	var failures []error
	for _, p := range properties {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			if err := lockSchedule(ctx, tx, p.Manager); err != nil {
				return err
			}
			return runPropertySchedule(ctx, tx, p.Manager, p.Property, now)
		})
		if err != nil {
			failures = append(failures, err)
		}
	}
	failures = append(failures, runRecurring(ctx, db, now), runBookingSync(ctx, db, now), runProductionSources(ctx, db, now, fetchRecoveryPage), expireBookingRequests(ctx, db, now))
	failures = append(failures, runGuestSchedules(ctx, db, now), runGuestInbox(ctx, db, now), expireBookingEmail(ctx, db, now))
	failures = append(failures, reconcileReviews(ctx, db))
	failures = append(failures, workflow.Drain(ctx, db, now, &mockPayments, &mockBooks))
	failures = append(failures, runReservationOperations(ctx, db, now), stockAlerts(ctx, db))
	return errors.Join(append(failures, runCalendars(ctx, db, now, fetchCalendar), runInventory(ctx, db), runBeds(ctx, db, now), runBookingReconciliation(ctx, db, now, "", ""))...)
}

// Caller holds the manager lock. The cursor and every job it covers commit
// together. A slow or repeated sweep can never move the cursor backwards.
func runPropertySchedule(ctx context.Context, tx pgx.Tx, manager, property string, now time.Time) error {
	var settings propertyAutomation
	var rules []jobRule
	var after time.Time
	var profile, defaultZone string
	err := tx.QueryRow(ctx, `SELECT a.settings,a.checked_through,COALESCE(p.zone,'UTC'),COALESCE(a.profile,'Default'),COALESCE(p.rules,'[]')
 FROM property_automation a LEFT JOIN job_profiles p ON p.manager_id=a.manager_id AND p.name=COALESCE(a.profile,'Default')
 WHERE a.manager_id=$1 AND a.property_id=$2`, manager, property).Scan(&settings, &after, &defaultZone, &profile, &rules)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil || !after.Before(now) {
		return err
	}
	if settings.Zone == "" {
		settings.Zone = defaultZone
	}
	zone, err := time.LoadLocation(settings.Zone)
	if err != nil {
		return err
	}
	for _, rule := range rules {
		create := func(key string, at time.Time) error {
			return createOccurrence(ctx, tx, manager, property, settings, profile, rule, key, at)
		}
		if rule.Trigger == "checkin" || rule.Trigger == "checkout" {
			for _, stay := range settings.Stays {
				at := rule.guestTime(stay.Checkin, stay.Checkout)
				if at.After(after) && !at.After(now) {
					if err := create(stay.ID, at); err != nil {
						return err
					}
				}
			}
		} else {
			for at := rule.next(after, zone); !at.After(now); at = rule.next(at, zone) {
				if err := create(at.Format(time.DateOnly), at); err != nil {
					return err
				}
			}
		}
	}
	_, err = tx.Exec(ctx, `UPDATE property_automation SET checked_through=$3 WHERE manager_id=$1 AND property_id=$2`, manager, property, now)
	return err
}

// A guest rule runs once per stay, even if its dates change after dispatch.
// Recurrences run once per local calendar date, even across a clock change.
func createOccurrence(ctx context.Context, tx pgx.Tx, manager, property string, settings propertyAutomation,
	profile string, rule jobRule, key string, at time.Time) error {
	service, err := rule.service(ctx, tx, manager)
	if err != nil {
		return err
	}
	staff := settings.Assignments[service]
	var worker string
	switch rule.Assignment {
	case "property":
		worker = staff.WorkerID
	case "worker":
		worker = rule.WorkerID
	}
	var version string
	template := rule.TemplateID
	if staff.TemplateID != "" {
		template = staff.TemplateID
	}
	if rule.Kind != "task" {
		err := tx.QueryRow(ctx, `SELECT v.id FROM checklist_versions v
    JOIN checklist_templates t ON t.id=v.template_id AND t.manager_id=$1 AND t.service_type=$2
    WHERE t.id=$3 ORDER BY version DESC LIMIT 1`, manager, service, template).Scan(&version)
		if err != nil {
			return err
		}
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM automatic_jobs WHERE property_id=$1 AND manager_id=$2 AND profile=$3 AND rule_id=$4 AND occurrence=$5)`,
		property, manager, profile, rule.ID, key).Scan(&exists); err != nil || exists {
		return err
	}
	input := scheduleJobRequest{
		automatic: true, Kind: rule.Kind, Instructions: rule.Instructions, Title: rule.Title,
		PropertyID: property, WorkerID: worker, ChecklistVersionID: version,
		ScheduledAt: &at, AccessStart: at, AccessEnd: at.Add(time.Duration(rule.Window) * time.Minute),
		CheckoutAccessMethod: rule.CheckoutAccess, CheckinMode: rule.CheckinMode,
	}
	id, _, err := createPlannedJob(ctx, tx, manager, input, nil)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO automatic_jobs(property_id,manager_id,profile,rule_id,occurrence,job_id) VALUES ($1,$2,$3,$4,$5,$6)`, property, manager, profile, rule.ID, key, id)
	return err
}
