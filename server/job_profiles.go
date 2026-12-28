package main

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const defaultProfile = "Default"

const taskStaff = "@task"

type jobRule struct {
	Assignment     string `json:"assignment"`
	WorkerID       string `json:"workerId,omitempty"`
	Kind           string `json:"kind,omitempty"`
	Instructions   string `json:"instructions,omitempty"`
	ID             string `json:"id"`
	Title          string `json:"title"`
	TemplateID     string `json:"templateId"`
	Window         int    `json:"windowMinutes"`
	CheckinMode    string `json:"checkinMode,omitempty"`
	CheckoutAccess string `json:"checkoutAccessMethod,omitempty"`
	jobTrigger
}

type jobProfile struct {
	Zone     string    `json:"zone"`
	Name     string    `json:"name"`
	Revision int       `json:"revision"`
	Rules    []jobRule `json:"rules"`
}

type guestStay struct {
	ID       string    `json:"id"`
	Checkin  time.Time `json:"checkin"`
	Checkout time.Time `json:"checkout"`
}

type staffing struct {
	WorkerID   string `json:"workerId"`
	TemplateID string `json:"templateId,omitempty"`
}

type propertyAutomation struct {
	Revision    int                 `json:"revision"`
	Profile     string              `json:"profile"`
	Zone        string              `json:"zone"`
	Assignments map[string]staffing `json:"assignments"`
	Stays       []guestStay         `json:"stays"`
}

func (a *app) listJobProfiles(w http.ResponseWriter, r *http.Request, account user) {
	if !requireManager(w, account) {
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT name,revision,zone,rules FROM job_profiles WHERE manager_id=$1 ORDER BY name<>'Default',name`, account.ID)
	profiles, err := collect(rows, err, pgx.RowToStructByName[jobProfile])
	if len(profiles) == 0 || profiles[0].Name != defaultProfile {
		profiles = append([]jobProfile{{Name: defaultProfile, Rules: []jobRule{}}}, profiles...)
	}
	writeRecord(w, profiles, err)
}

func invalidSchedule(message string) error { return &workFault{http.StatusBadRequest, message} }

func templateService(ctx context.Context, tx pgx.Tx, manager, id string) (string, error) {
	if !validID(id) {
		return "", invalidSchedule("Choose a workflow.")
	}
	var service string
	err := tx.QueryRow(ctx, `SELECT service_type FROM checklist_templates WHERE manager_id=$1 AND id=$2`, manager, id).Scan(&service)
	return service, err
}

func (r jobRule) service(ctx context.Context, tx pgx.Tx, manager string) (string, error) {
	if r.Kind == "task" && r.TemplateID == "" && len(r.Instructions) <= 2000 {
		return taskStaff, nil
	}
	if (r.Kind != "" && r.Kind != "workflow") || r.Instructions != "" {
		return "", invalidSchedule("Choose a workflow or enter task instructions.")
	}
	return templateService(ctx, tx, manager, r.TemplateID)
}

func (p jobProfile) validate(ctx context.Context, tx pgx.Tx, manager string) error {
	if _, err := time.LoadLocation(p.Zone); err != nil || p.Zone == "" || p.Zone == "Local" {
		return invalidSchedule("Choose a profile time zone.")
	}
	if p.Name == "" || len(p.Name) > 80 || p.Revision < 0 || p.Rules == nil || len(p.Rules) > 64 {
		return invalidSchedule("Enter a profile name and up to 64 rules.")
	}
	ids := map[string]bool{}
	for i := range p.Rules {
		rule := &p.Rules[i]
		rule.Title = strings.TrimSpace(rule.Title)
		rule.ID = strings.ToLower(rule.ID)
		if !validID(rule.ID) || ids[rule.ID] || rule.Title == "" || len(rule.Title) > 120 || rule.Window < 1 || rule.Window > 10080 || !rule.valid() {
			return invalidSchedule("Check the job title, trigger and access duration for each rule.")
		}
		ids[rule.ID] = true
		switch rule.Assignment {
		case "property", "unassigned":
			if rule.WorkerID != "" {
				return invalidSchedule("Only a named worker rule can specify a worker.")
			}
		case "worker":
			if !validID(rule.WorkerID) {
				return invalidSchedule("Choose a worker for this rule.")
			}
			var allowed bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM property_members m JOIN property_members w USING(property_id)
  JOIN users u ON u.id=w.user_id WHERE m.user_id=$1 AND w.user_id=$2 AND u.role='worker')`, manager, rule.WorkerID).Scan(&allowed); err != nil {
				return err
			}
			if !allowed {
				return pgx.ErrNoRows
			}
		default:
			return invalidSchedule("Choose how jobs are assigned.")
		}
		service, err := rule.service(ctx, tx, manager)
		if err != nil {
			return err
		}
		if err := validateGuestOptions(service, rule.CheckoutAccess, rule.CheckinMode); err != nil {
			return err
		}
	}
	return nil
}

func (a *app) saveJobProfile(w http.ResponseWriter, r *http.Request, account user) {
	var p jobProfile
	if !requireManager(w, account) || !readJSONLimit(w, r, &p, 256<<10) {
		return
	}
	p.Name = strings.TrimSpace(p.Name)
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		if err := p.validate(ctx, tx, account.ID); err != nil {
			return err
		}
		if err := lockSchedule(ctx, tx, account.ID); err != nil {
			return err
		}
		var revision int
		if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT revision FROM job_profiles WHERE manager_id=$1 AND name=$2),0)`, account.ID, p.Name).Scan(&revision); err != nil {
			return err
		}
		if revision != p.Revision {
			return workConflict("This profile changed or its name is taken. Reload before saving.")
		}
		// Settle outstanding triggers under the previous rules before replacing them.
		rows, err := tx.Query(ctx, `SELECT property_id FROM property_automation WHERE manager_id=$1 AND COALESCE(profile,'Default')=$2 ORDER BY property_id`, account.ID, p.Name)
		properties, err := collect(rows, err, pgx.RowTo[string])
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		for _, property := range properties {
			if err := runPropertySchedule(ctx, tx, account.ID, property, now); err != nil {
				return err
			}
		}
		if p.Name == defaultProfile {
			if _, err := tx.Exec(ctx, `INSERT INTO property_automation(manager_id,property_id)
   SELECT user_id,property_id FROM property_members WHERE user_id=$1 ON CONFLICT DO NOTHING`, account.ID); err != nil {
				return err
			}
		}
		return tx.QueryRow(ctx, `INSERT INTO job_profiles(manager_id,name,rules,zone) VALUES ($1,$2,$3,$4)
   ON CONFLICT (manager_id,name) DO UPDATE SET rules=excluded.rules,zone=excluded.zone,revision=job_profiles.revision+1 RETURNING revision`, account.ID, p.Name, p.Rules, p.Zone).Scan(&p.Revision)
	})
	writeRecord(w, p, err)
}

// Serialize edits and timer ticks for one manager, including the first save.
func lockSchedule(ctx context.Context, tx pgx.Tx, manager string) error {
	var id string
	return tx.QueryRow(ctx, `SELECT id FROM users WHERE id=$1 AND role='manager' FOR NO KEY UPDATE`, manager).Scan(&id)
}

func (a *app) getAutomation(w http.ResponseWriter, r *http.Request, account user) {
	if !requireManager(w, account) {
		return
	}
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	var result propertyAutomation
	err := a.db.QueryRow(r.Context(), `SELECT COALESCE(a.settings,'{"assignments":{},"stays":[]}'::jsonb)
 FROM property_members m LEFT JOIN property_automation a ON a.manager_id=m.user_id AND a.property_id=m.property_id
 WHERE m.user_id=$1 AND m.property_id=$2`, account.ID, id).Scan(&result)
	writeRecord(w, result, err)
}

func (s propertyAutomation) validate(ctx context.Context, tx pgx.Tx, manager, property string) error {
	if _, err := time.LoadLocation(s.Zone); err != nil || s.Zone == "Local" {
		return invalidSchedule("Choose the property's time zone.")
	}
	if s.Profile != "" {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM job_profiles WHERE manager_id=$1 AND name=$2)`, manager, s.Profile).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return invalidSchedule("Choose an available profile.")
		}
	}
	if len(s.Assignments) > 128 || len(s.Stays) > 512 {
		return invalidSchedule("Use up to 128 job types and 512 stays.")
	}
	for kind, assignment := range s.Assignments {
		if (kind != taskStaff && !serviceTypePattern.MatchString(kind)) || assignment.WorkerID != "" && !validID(assignment.WorkerID) {
			return invalidSchedule("Choose a property worker for each job type.")
		}
		if assignment.WorkerID != "" {
			var member bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM property_members m JOIN users u ON u.id=m.user_id WHERE m.property_id=$1 AND u.id=$2 AND u.role='worker')`, property, assignment.WorkerID).Scan(&member); err != nil {
				return err
			}
			if !member {
				return pgx.ErrNoRows
			}
		}
		if assignment.TemplateID != "" {
			service, err := templateService(ctx, tx, manager, assignment.TemplateID)
			if err != nil {
				return err
			}
			if service != kind {
				return invalidSchedule("Choose a workflow for the same job type.")
			}
		}
	}
	ids := map[string]bool{}
	for i := range s.Stays {
		stay := &s.Stays[i]
		stay.ID = strings.ToLower(stay.ID)
		if !validID(stay.ID) || ids[stay.ID] || stay.Checkin.IsZero() || !stay.Checkout.After(stay.Checkin) {
			return invalidSchedule("Give each stay a check-in and a later checkout.")
		}
		ids[stay.ID] = true
	}
	return nil
}

func (a *app) saveAutomation(w http.ResponseWriter, r *http.Request, account user) {
	if !requireManager(w, account) {
		return
	}
	id, ok := checkedPathID(w, r)
	var s propertyAutomation
	if !ok || !readJSONLimit(w, r, &s, 128<<10) {
		return
	}
	if s.Profile == defaultProfile {
		s.Profile = ""
	}
	if s.Assignments == nil {
		s.Assignments = map[string]staffing{}
	}
	if s.Stays == nil {
		s.Stays = []guestStay{}
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		if err := lockSchedule(ctx, tx, account.ID); err != nil {
			return err
		}
		var revision int
		if err := tx.QueryRow(ctx, `SELECT COALESCE(a.revision,0) FROM property_members m LEFT JOIN property_automation a ON a.manager_id=m.user_id AND a.property_id=m.property_id WHERE m.user_id=$1 AND m.property_id=$2`, account.ID, id).Scan(&revision); err != nil {
			return err
		}
		if revision != s.Revision {
			return workConflict("Property schedule changed. Reload before saving.")
		}
		if err := s.validate(ctx, tx, account.ID, id); err != nil {
			return err
		}
		now := time.Now().UTC()
		if err := runPropertySchedule(ctx, tx, account.ID, id, now); err != nil {
			return err
		}
		s.Revision++
		_, err := tx.Exec(ctx, `INSERT INTO property_automation(manager_id,property_id,profile,settings,checked_through,revision)
			VALUES ($1,$2,NULLIF($3,''),$4,$5,$6)
			ON CONFLICT (manager_id,property_id) DO UPDATE SET
				profile=excluded.profile,settings=excluded.settings,revision=excluded.revision`, account.ID, id, s.Profile, s, now, s.Revision)
		return err
	})
	writeRecord(w, s, err)
}

func (a *app) assignJob(w http.ResponseWriter, r *http.Request, account user) {
	if !requireManager(w, account) {
		return
	}
	id, ok := checkedPathID(w, r)
	var input struct {
		WorkerID string `json:"workerId"`
	}
	if !ok || !readJSON(w, r, &input) {
		return
	}
	if !validID(input.WorkerID) {
		writeError(w, http.StatusBadRequest, "Choose a property worker.")
		return
	}
	ctx := r.Context()
	var result job
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE jobs j SET worker_id=$3
   FROM property_members manager JOIN property_members worker USING(property_id)
   JOIN users u ON u.id=worker.user_id AND u.role='worker'
   WHERE j.id=$1 AND j.property_id=manager.property_id AND manager.user_id=$2 AND worker.user_id=$3 AND j.withdrawn_at IS NULL AND j.worker_id IS NULL`, id, account.ID, input.WorkerID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return workConflict("Job or worker unavailable. Refresh the job to check its assignment.")
		}
		// Assignment now holds the job lock. Read inspections again in case
		// an inspector was assigned while this transaction waited.
		var conflict bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM inspections i JOIN jobs j ON j.id=i.job_id
			WHERE j.id=$1 AND i.state<>'passed'
			AND NOT independent_review(j.property_id,'inspection',i.inspector,j.worker_id))`, id).Scan(&conflict); err != nil {
			return err
		}
		if conflict {
			return workConflict("Choose a different worker. This person is assigned to inspect the job.")
		}
		result, err = queryJob(ctx, tx, account, id)
		return err
	})
	writeRecord(w, result, err)
}

func (a *app) profileWorkers(w http.ResponseWriter, r *http.Request, account user) {
	if !requireManager(w, account) {
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT DISTINCT u.id,u.name FROM property_members m JOIN property_members w USING(property_id)
  JOIN users u ON u.id=w.user_id WHERE m.user_id=$1 AND u.role='worker' ORDER BY u.name,u.id`, account.ID)
	type worker struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	result, err := collect(rows, err, pgx.RowToStructByPos[worker])
	writeRecord(w, result, err)
}
