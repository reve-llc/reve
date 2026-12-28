package main

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

type reservationPlan struct {
	reservationScope
	event               stayEvent
	rules               reservationRules
	zone                *time.Location
	now                 time.Time
	apply               bool
	changes, exceptions []string
	recipients          map[string]bool
}

type occurrenceKey struct {
	Service string
	Number  int
}

func (k occurrenceKey) title() string {
	switch k.Service {
	case guestCheckinService:
		return "Guest check-in"
	case guestCheckoutService:
		return "Guest checkout"
	case cleaningService:
		return "Turnover cleaning"
	case "inspection":
		return "Readiness inspection"
	default:
		return fmt.Sprintf("Housekeeping visit %d", k.Number)
	}
}

type plannedService struct {
	occurrenceKey
	start, end time.Time
}

func (p *reservationPlan) schedule() []plannedService {
	var result []plannedService
	add := func(service string, n int, date time.Time) {
		rule := p.rules.Services[service]
		clock, _ := time.Parse("15:04", rule.At)
		start := time.Date(date.Year(), date.Month(), date.Day(), clock.Hour(), clock.Minute(), 0, 0, p.zone)
		result = append(result, plannedService{occurrenceKey{service, n}, start, start.Add(time.Duration(rule.Minutes) * time.Minute)})
	}
	add(guestCheckinService, 1, p.event.Arrival)
	for _, service := range turnoverServices[1:4] {
		add(service, 1, p.event.Departure)
	}
	if d := p.rules.EveryDays; d > 0 {
		for n := 1; ; n++ {
			date := p.event.Arrival.AddDate(0, 0, n*d)
			if !date.Before(p.event.Departure) {
				break
			}
			add("housekeeping", n, date)
		}
	}
	return result
}

type reservationJob struct {
	Service                            string
	Number                             int
	ID, Worker, Inspector              string
	Start, End                         time.Time
	Withdrawn, Override, Done, Started bool
	ManualPrerequisite                 bool
}

// Work, visit and inspection writes take the same job lock. Read history in
// a second statement so a concurrent offline upload that won the lock counts.
func (p *reservationPlan) existing(ctx context.Context, tx pgx.Tx) ([]reservationJob, error) {
	if _, err := tx.Exec(ctx, `SELECT FROM reservation_jobs r JOIN jobs j ON j.id=r.job_id
     WHERE r.stay_id=$1 ORDER BY j.id FOR UPDATE OF j`, p.event.Stay); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT r.service,r.occurrence,r.job_id,r.worker_id,coalesce(i.inspector::text,''),r.scheduled_at,r.access_end,
   j.withdrawn_at IS NOT NULL,
   (j.worker_id,plan.scheduled_at,plan.access_start,plan.access_end) IS DISTINCT FROM (r.worker_id,r.scheduled_at,r.scheduled_at,r.access_end),
   coalesce(w.state='completed',false) OR coalesce(i.state='passed',false),
   w.job_id IS NOT NULL OR EXISTS(SELECT FROM job_visit_events WHERE job_id=j.id)
    OR EXISTS(SELECT FROM job_work_operations WHERE job_id=j.id)
    OR EXISTS(SELECT FROM worker_claims WHERE job_id=j.id)
    OR EXISTS(SELECT FROM spending_requests WHERE job_id=j.id)
    OR EXISTS(SELECT FROM job_supply_operations WHERE job_id=j.id)
    OR EXISTS(SELECT FROM job_supply_pickups WHERE job_id=j.id)
    OR EXISTS(SELECT FROM inspections WHERE job_id=j.id AND id IS DISTINCT FROM r.inspection_id)
    OR EXISTS(SELECT FROM inspection_events WHERE inspection=i.id),
   EXISTS(SELECT FROM reservation_jobs source
     JOIN job_entry_requirements gate ON gate.prerequisite_job_id=source.job_id
     JOIN jobs dependent ON dependent.id=gate.job_id AND dependent.withdrawn_at IS NULL
     WHERE source.stay_id=r.stay_id
       AND NOT EXISTS(SELECT FROM reservation_jobs generated WHERE generated.job_id=dependent.id)
       AND (r.job_id=source.job_id OR source.service='cleaning' AND r.service IN ('guest_checkout','inspection')))
   FROM reservation_jobs r JOIN jobs j ON j.id=r.job_id JOIN job_plans plan ON plan.job_id=j.id
   LEFT JOIN job_work w ON w.job_id=j.id LEFT JOIN inspections i ON i.id=r.inspection_id
   WHERE r.stay_id=$1 ORDER BY r.service,r.occurrence`, p.event.Stay)
	return collect(rows, err, pgx.RowToStructByPos[reservationJob])
}

func (p *reservationPlan) run(ctx context.Context, tx pgx.Tx, revision int64) error {
	if _, err := tx.Exec(ctx, `SELECT FROM booking_units WHERE id=$1 FOR UPDATE`, p.event.Unit); err != nil {
		return err
	}
	jobs, err := p.existing(ctx, tx)
	if err != nil {
		return err
	}
	current := map[occurrenceKey]reservationJob{}
	for _, j := range jobs {
		current[occurrenceKey{j.Service, j.Number}] = j
	}
	turnoverBlocked := false
	switch p.event.State {
	case "confirmed", "active":
		if days := p.rules.EveryDays; days > 0 && p.event.Arrival.AddDate(0, 0, 513*days).Before(p.event.Departure) {
			turnoverBlocked = true
			p.exceptions = append(p.exceptions, "More than 512 visits. Increase the housekeeping interval.")
			break
		}
		var prerequisite string
		for _, item := range p.schedule() {
			job := current[item.occurrenceKey]
			delete(current, item.occurrenceKey)
			if (item.Service == cleaningService || item.Service == "inspection") && prerequisite == "" {
				turnoverBlocked = true
				p.exceptions = append(p.exceptions, item.title()+" needs a scheduled prerequisite.")
				continue
			}
			before := len(p.exceptions)
			id, err := p.ensure(ctx, tx, item, job, prerequisite)
			if err != nil {
				return err
			}
			if len(p.exceptions) > before && item.Service != guestCheckinService && item.Service != "housekeeping" {
				turnoverBlocked = true
			}
			if item.Service == guestCheckoutService || item.Service == cleaningService {
				prerequisite = id
			}
		}
		fallthrough
	case "cancelled", "no_show":
		for _, job := range jobs {
			key := occurrenceKey{job.Service, job.Number}
			if _, obsolete := current[key]; !obsolete || job.Withdrawn {
				continue
			}
			// Manual arrivals are never relinked. Preserve their cleaning,
			// the checkout it needs and its required inspection together.
			if job.ManualPrerequisite && !job.Done {
				p.exceptions = append(p.exceptions, key.title()+" is required by a manually scheduled job.")
				continue
			}
			if !p.eligible(key, job) {
				continue
			}
			p.changes = append(p.changes, "Withdraw "+key.title()+" · "+job.Start.In(p.zone).Format("2006-01-02 15:04"))
			if p.apply {
				if _, err := tx.Exec(ctx, `UPDATE jobs SET withdrawn_at=$2 WHERE id=$1`, job.ID, p.now); err != nil {
					return err
				}
				p.notify(job.Worker, job.Inspector)
			}
		}
	}
	outcome := "observed"
	if p.apply {
		outcome = "applied"
		if len(p.exceptions) > 0 {
			outcome = "exception"
		}
	} else if p.rules.Mode == "assisted" {
		outcome = "proposed"
	}
	var id string
	var hold *bool
	if p.apply {
		hold = &turnoverBlocked
	}
	if err := tx.QueryRow(ctx, `INSERT INTO reservation_decisions(event_id,revision,outcome,changes,exceptions,turnover_blocked) VALUES($1,$2,$3,$4,$5,$6)
    ON CONFLICT(event_id,revision) DO UPDATE SET outcome=excluded.outcome,turnover_blocked=excluded.turnover_blocked,
      changes=CASE WHEN reservation_decisions.outcome='proposed' THEN excluded.changes ELSE reservation_decisions.changes||excluded.changes END,
      exceptions=excluded.exceptions RETURNING id`,
		p.event.ID, revision, outcome, p.changes, p.exceptions, hold).Scan(&id); err != nil {
		return err
	}
	if p.apply {
		if err := p.linkArrivals(ctx, tx); err != nil {
			return err
		}
	}
	if len(p.changes)+len(p.exceptions) > 0 {
		p.notify(p.Manager)
	}
	for recipient := range p.recipients {
		if _, err := tx.Exec(ctx, `INSERT INTO notifications(recipient_id,property_id,kind,record_id)
    SELECT user_id,property_id,'schedule_changed',$3 FROM property_members WHERE user_id=$1 AND property_id=$2
    ON CONFLICT DO NOTHING`, recipient, p.Property, id); err != nil {
			return err
		}
	}
	return nil
}

func (p *reservationPlan) notify(ids ...string) {
	for _, id := range ids {
		if id != "" {
			p.recipients[id] = true
		}
	}
}

// A device may have captured a visit during the access window without
// uploading anything yet. Keep the assignment available for that sync.
func (p *reservationPlan) eligible(key occurrenceKey, j reservationJob) bool {
	switch {
	case j.Done:
		p.changes = append(p.changes, "Keep completed "+key.title())
	case j.Override:
		p.exceptions = append(p.exceptions, key.title()+" has a manual override.")
	case j.Started || (!j.Withdrawn && !j.Start.After(p.now)):
		p.exceptions = append(p.exceptions, key.title()+" may be in progress or awaiting offline sync.")
	default:
		return true
	}
	return false
}

func (p *reservationPlan) ensure(ctx context.Context, tx pgx.Tx, item plannedService, j reservationJob, prerequisite string) (string, error) {
	key := item.occurrenceKey
	rule := p.rules.Services[item.Service]
	worker := rule.WorkerID
	inspector := ""
	if item.Service == "inspection" {
		inspector = p.rules.Inspector
	}
	if item.start.Format("15:04") != rule.At {
		p.exceptions = append(p.exceptions, item.title()+" has no matching local time on the scheduled date.")
		return j.ID, nil
	}
	// An amendment can leave a future occurrence at the same time while
	// its staff have become unavailable. Recheck before clearing a hold.
	unchanged := !j.Withdrawn && !j.Override && item.start.Equal(j.Start) && item.end.Equal(j.End)
	if j.ID != "" {
		if unchanged && (j.Done || j.Started || !j.Start.After(p.now)) {
			return j.ID, nil
		}
		if !p.eligible(key, j) {
			return j.ID, nil
		}
		// Published jobs keep the assigned team and checklist snapshot.
		worker, inspector = j.Worker, j.Inspector
	}
	when := item.title() + " · " + item.start.Format("2006-01-02 15:04")
	if !item.start.After(p.now) {
		p.exceptions = append(p.exceptions, when+" has already started.")
		return j.ID, nil
	}
	var available, conflict bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM users u JOIN property_members m ON u.id=m.user_id
    WHERE u.id=$1 AND u.role='worker' AND m.property_id=$2)
   AND ($3='' OR EXISTS(SELECT FROM users u JOIN property_members m ON u.id=m.user_id
    WHERE u.id=nullif($3,'')::uuid AND u.role='inspector' AND m.property_id=$2)),
   EXISTS(SELECT FROM jobs j JOIN job_plans plan ON plan.job_id=j.id LEFT JOIN inspections i ON i.job_id=j.id
    WHERE j.id IS DISTINCT FROM nullif($4,'')::uuid AND j.withdrawn_at IS NULL
    AND (j.worker_id=$1 OR i.inspector=nullif($3,'')::uuid)
    AND plan.access_start<$6 AND plan.access_end>$5)`, worker, p.Property, inspector, j.ID, item.start, item.end).Scan(&available, &conflict)
	if err != nil {
		return "", err
	}
	if !available || conflict {
		p.exceptions = append(p.exceptions, when+" has a conflicting or unavailable assignment.")
		return j.ID, nil
	}
	if unchanged {
		return j.ID, nil
	}
	action := "Create "
	if j.ID != "" {
		action = "Move "
	}
	p.changes = append(p.changes, action+when)
	if !p.apply {
		return "proposed", nil
	}
	p.notify(worker, inspector)
	if j.ID == "" {
		return p.create(ctx, tx, item, prerequisite)
	}
	_, err = tx.Exec(ctx, `WITH moved AS (
    UPDATE job_plans SET scheduled_at=$2,access_start=$2,access_end=$3 WHERE job_id=$1
   ), restored AS (UPDATE jobs SET withdrawn_at=NULL WHERE id=$1)
   UPDATE reservation_jobs SET scheduled_at=$2,access_end=$3 WHERE job_id=$1`, j.ID, item.start, item.end)
	return j.ID, err
}

func (p *reservationPlan) create(ctx context.Context, tx pgx.Tx, item plannedService, prerequisite string) (string, error) {
	rule := p.rules.Services[item.Service]
	input := scheduleJobRequest{PropertyID: p.Property, WorkerID: rule.WorkerID, Title: item.title(), ScheduledAt: &item.start, AccessStart: item.start, AccessEnd: item.end}
	if item.Service == "inspection" {
		input.Kind = "task"
		input.Instructions = "Coordinate readiness with the Inspector. Record corrections in Inspections."
	} else {
		if err := tx.QueryRow(ctx, `SELECT id FROM checklist_versions WHERE template_id=$1 ORDER BY version DESC LIMIT 1`, rule.TemplateID).Scan(&input.ChecklistVersionID); err != nil {
			return "", err
		}
	}
	switch item.Service {
	case guestCheckinService:
		input.CheckinMode = p.rules.CheckinMode
	case guestCheckoutService:
		input.CheckoutAccessMethod = p.rules.CheckoutAccess
	case cleaningService:
		input.PrerequisiteJobID = prerequisite
	}
	id, _, err := createPlannedJob(ctx, tx, p.Manager, input, nil)
	if err != nil {
		return "", err
	}
	var inspection *string
	if item.Service == "inspection" {
		err = tx.QueryRow(ctx, `INSERT INTO inspections(id,job_id,assigned_by,inspector,standards,required)
    VALUES(gen_random_uuid(),$1,$2,$3,$4,true) RETURNING id`, id, p.Manager, p.rules.Inspector, p.rules.Standards).Scan(&inspection)
		if err != nil {
			return "", err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO job_entry_requirements(job_id,prerequisite_job_id,property_id,requirement)
    VALUES($1,$2,$3,'cleaning')`, id, prerequisite, p.Property); err != nil {
			return "", err
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO reservation_jobs(stay_id,service,occurrence,job_id,worker_id,scheduled_at,access_end,inspection_id)
   VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, p.event.Stay, item.Service, item.Number, id, rule.WorkerID, item.start, item.end, inspection)
	return id, err
}

// Stays can arrive out of order and through different accounts. Only the
// preceding turnover on this unit can release a pending generated check-in.
func (p *reservationPlan) linkArrivals(ctx context.Context, tx pgx.Tx) error {
	// Pick the preceding stay before looking for a cleaning. Falling
	// back to an older clean when assignment fails would release the gate.
	_, err := tx.Exec(ctx, `WITH applied AS (
      SELECT DISTINCT ON(e.stay_id) e.stay_id,e.arrival,e.departure,e.state,d.turnover_blocked
      FROM booking_reservation_events e JOIN reservation_decisions d ON d.event_id=e.id
      WHERE e.unit_id=$1 AND d.turnover_blocked IS NOT NULL AND e.state<>'completed'
      ORDER BY e.stay_id,e.revision DESC,d.revision DESC
    ), links AS (
      SELECT r.job_id,prior.stay_id,
        CASE WHEN NOT prior.turnover_blocked AND prior.departure<=s.arrival AND cj.withdrawn_at IS NULL
          THEN clean.job_id END AS source
      FROM applied s JOIN reservation_jobs r ON r.stay_id=s.stay_id JOIN jobs j ON j.id=r.job_id
      LEFT JOIN LATERAL (
        SELECT * FROM applied a WHERE a.state IN ('confirmed','active') AND a.stay_id<>s.stay_id
          AND a.arrival<=s.arrival ORDER BY a.arrival DESC,a.departure DESC,a.stay_id LIMIT 1
      ) prior ON true
      LEFT JOIN reservation_jobs clean ON clean.stay_id=prior.stay_id AND clean.service='cleaning'
      LEFT JOIN jobs cj ON cj.id=clean.job_id
      WHERE r.service='guest_checkin' AND j.withdrawn_at IS NULL
       AND (r.scheduled_at>$2 OR EXISTS(SELECT FROM job_entry_requirements g WHERE g.job_id=r.job_id AND g.prerequisite_job_id IS NULL))
       AND NOT EXISTS(SELECT FROM job_work WHERE job_id=j.id)
       AND NOT EXISTS(SELECT FROM job_visit_events WHERE job_id=j.id)
      FOR UPDATE OF j
    ), cleared AS (
      DELETE FROM job_entry_requirements g USING links l WHERE g.job_id=l.job_id AND l.stay_id IS NULL
    )
    INSERT INTO job_entry_requirements(job_id,prerequisite_job_id,property_id,requirement)
    SELECT job_id,source,$3,'cleaning' FROM links WHERE stay_id IS NOT NULL
    ON CONFLICT(job_id) DO UPDATE SET prerequisite_job_id=excluded.prerequisite_job_id`, p.event.Unit, p.now, p.Property)
	return err
}
