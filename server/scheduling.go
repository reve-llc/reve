package main

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	maxChecklistSteps = 32
	maxLeadMinutes    = 1<<31 - 1
)

var serviceTypePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,47}$`)

type checklistStep struct {
	Title            string   `json:"title"`
	Instructions     string   `json:"instructions"`
	Position         string   `json:"position,omitempty"`
	RequiredEvidence []string `json:"requiredEvidence,omitempty"`
	PreEntry         bool     `json:"preEntry,omitempty"`
}

type checklistVersion struct {
	ID         string          `json:"id" db:"id"`
	TemplateID string          `json:"templateId" db:"template_id"`
	Title      string          `json:"title" db:"title"`
	Service    string          `json:"serviceType" db:"service_type"`
	Version    int             `json:"version" db:"version"`
	Steps      []checklistStep `json:"steps" db:"steps"`
}

type propertyChecklistSettings struct {
	AccessInstructions *string            `json:"accessInstructions,omitempty"`
	Instructions       string             `json:"instructions"`
	ProblemSpots       []string           `json:"problemSpots"`
	EvidenceSteps      []checklistStep    `json:"evidenceSteps,omitempty"`
	Supplies           []supplyItem       `json:"supplies,omitempty"`
	Fulfillment        *fulfillmentPolicy `json:"fulfillment,omitempty"`
}

type schedule struct {
	AccessStart    time.Time  `json:"accessStart"`
	AccessEnd      time.Time  `json:"accessEnd"`
	ScheduledAt    *time.Time `json:"scheduledAt,omitempty"`
	GuestArrivalAt *time.Time `json:"guestArrivalAt,omitempty"`
	LeadMinutes    *int       `json:"leadMinutes,omitempty"`
	DueAt          *time.Time `json:"dueAt,omitempty"`
}

type scheduleJobRequest struct {
	automatic            bool
	Kind                 string     `json:"kind,omitempty"`
	Instructions         string     `json:"instructions,omitempty"`
	Title                string     `json:"title"`
	PropertyID           string     `json:"propertyId"`
	WorkerID             string     `json:"workerId"`
	ChecklistVersionID   string     `json:"checklistVersionId"`
	AccessStart          time.Time  `json:"accessStart"`
	AccessEnd            time.Time  `json:"accessEnd"`
	ScheduledAt          *time.Time `json:"scheduledAt"`
	GuestArrivalAt       *time.Time `json:"guestArrivalAt"`
	LeadMinutes          *int       `json:"leadMinutes"`
	SourceClaimID        string     `json:"sourceClaimId,omitempty"`
	CheckoutAccessMethod string     `json:"checkoutAccessMethod,omitempty"`
	CheckinMode          string     `json:"checkinMode,omitempty"`
	PrerequisiteJobID    string     `json:"prerequisiteJobId,omitempty"`
}

func requireManager(w http.ResponseWriter, account user) bool {
	if account.Role == "manager" {
		return true
	}
	writeError(w, http.StatusForbidden, "Only managers can configure checklists or schedule jobs.")
	return false
}

func serviceKey(value string) string {
	service := strings.Join(strings.Fields(strings.ToLower(value)), "_")
	if service == "guest_check-in" {
		return guestCheckinService
	}
	return service
}

func normalizeSteps(steps []checklistStep) bool {
	if len(steps) < 1 || len(steps) > maxChecklistSteps {
		return false
	}
	for i := range steps {
		step := &steps[i]
		step.Title = strings.TrimSpace(step.Title)
		step.Instructions = strings.TrimSpace(step.Instructions)
		step.Position = strings.TrimSpace(step.Position)
		if step.Title == "" || len(step.Title) > 120 || len(step.Instructions) > 600 || utf8.RuneCountInString(step.Position) > 300 || len(step.RequiredEvidence) > 2 {
			return false
		}
		photo, video := false, false
		for _, kind := range step.RequiredEvidence {
			switch {
			case kind == "photo" && !photo:
				photo = true
			case kind == "video" && !video:
				video = true
			default:
				return false
			}
		}
		if step.PreEntry && (i != 0 || !photo) {
			return false
		}
	}
	return true
}

func (a *app) listChecklistTemplates(w http.ResponseWriter, r *http.Request, account user) {
	if !requireManager(w, account) {
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT v.id,t.id AS template_id,t.title,t.service_type,v.version,v.steps
		FROM checklist_templates t
		JOIN LATERAL (
			SELECT id,version,steps FROM checklist_versions WHERE template_id=t.id ORDER BY version DESC LIMIT 1
		) v ON true
		WHERE t.manager_id=$1 ORDER BY t.service_type,t.title,t.id`, account.ID)
	result, err := collect(rows, err, pgx.RowToStructByName[checklistVersion])
	writeRecord(w, result, err)
}

func (a *app) createChecklistTemplate(w http.ResponseWriter, r *http.Request, account user) {
	if !requireManager(w, account) {
		return
	}
	var input struct {
		Title   string          `json:"title"`
		Service string          `json:"serviceType"`
		Steps   []checklistStep `json:"steps"`
	}
	if !readJSONLimit(w, r, &input, 64<<10) {
		return
	}
	input.Title = strings.TrimSpace(input.Title)
	input.Service = serviceKey(input.Service)
	if input.Title == "" || len(input.Title) > 120 || !serviceTypePattern.MatchString(input.Service) || !normalizeSteps(input.Steps) {
		writeError(w, http.StatusBadRequest, "Enter a title, a service type such as Cleaning, and 1 to 32 named steps. Put any exterior photo gate first.")
		return
	}
	result := checklistVersion{Title: input.Title, Service: input.Service, Version: 1, Steps: input.Steps}
	err := pgx.BeginFunc(r.Context(), a.db, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `INSERT INTO checklist_templates(manager_id,title,service_type)
			VALUES ($1,$2,$3) RETURNING id`, account.ID, input.Title, input.Service).Scan(&result.TemplateID); err != nil {
			return err
		}
		return insertChecklistVersion(r.Context(), tx, &result)
	})
	var constraint *pgconn.PgError
	if errors.As(err, &constraint) && constraint.Code == "23505" {
		writeError(w, http.StatusConflict, "A checklist already uses that title and service type.")
		return
	}
	writeCreated(w, result, err)
}

func (a *app) publishChecklistVersion(w http.ResponseWriter, r *http.Request, account user) {
	if !requireManager(w, account) {
		return
	}
	templateID, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	var input struct {
		PreviousVersion int             `json:"previousVersion"`
		Steps           []checklistStep `json:"steps"`
	}
	if !readJSONLimit(w, r, &input, 64<<10) {
		return
	}
	if input.PreviousVersion < 1 || !normalizeSteps(input.Steps) {
		writeError(w, http.StatusBadRequest, "Choose the previous version and enter 1 to 32 named steps.")
		return
	}
	result := checklistVersion{TemplateID: templateID, Steps: input.Steps}
	err := pgx.BeginFunc(r.Context(), a.db, func(tx pgx.Tx) error {
		ctx := r.Context()
		if err := tx.QueryRow(ctx, `SELECT title,service_type FROM checklist_templates WHERE id=$1 AND manager_id=$2 FOR UPDATE`,
			templateID, account.ID).Scan(&result.Title, &result.Service); err != nil {
			return err
		}
		var current int
		if err := tx.QueryRow(ctx, `SELECT max(version) FROM checklist_versions WHERE template_id=$1`, templateID).Scan(&current); err != nil {
			return err
		}
		if current != input.PreviousVersion {
			return errChecklistChanged
		}
		result.Version = current + 1
		return insertChecklistVersion(ctx, tx, &result)
	})
	if errors.Is(err, errChecklistChanged) {
		writeError(w, http.StatusConflict, "A newer checklist version was published. Reload before editing it.")
		return
	}
	writeCreated(w, result, err)
}

var errChecklistChanged = errors.New("checklist version changed")

func insertChecklistVersion(ctx context.Context, tx pgx.Tx, result *checklistVersion) error {
	return tx.QueryRow(ctx, `INSERT INTO checklist_versions(template_id,version,steps)
		VALUES ($1,$2,$3) RETURNING id`, result.TemplateID, result.Version, result.Steps).Scan(&result.ID)
}

func (a *app) listPropertyWorkers(w http.ResponseWriter, r *http.Request, account user) {
	if !requireManager(w, account) {
		return
	}
	propertyID, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	type worker struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	var result []worker
	err := a.db.QueryRow(r.Context(), `SELECT COALESCE((
		SELECT jsonb_agg(jsonb_build_object('id',u.id,'name',u.name) ORDER BY u.name,u.id)
		FROM property_members m JOIN users u ON u.id=m.user_id
		WHERE m.property_id=manager.property_id AND u.role='worker'
	), '[]'::jsonb)
	FROM property_members manager WHERE manager.user_id=$1 AND manager.property_id=$2`,
		account.ID, propertyID).Scan(&result)
	writeRecord(w, result, err)
}

func (a *app) propertySettingsKey(w http.ResponseWriter, r *http.Request, account user) (string, string, bool) {
	if !requireManager(w, account) {
		return "", "", false
	}
	propertyID, ok := checkedPathID(w, r)
	if !ok {
		return "", "", false
	}
	service := r.PathValue("service")
	if !serviceTypePattern.MatchString(service) {
		writeError(w, http.StatusBadRequest, "Choose a valid service type.")
		return "", "", false
	}
	return propertyID, service, true
}

func (a *app) getPropertyChecklistSettings(w http.ResponseWriter, r *http.Request, account user) {
	propertyID, service, ok := a.propertySettingsKey(w, r, account)
	if !ok {
		return
	}
	var result propertyChecklistSettings
	err := a.db.QueryRow(r.Context(), `SELECT COALESCE(s.instructions,''),COALESCE(s.problem_spots,ARRAY[]::text[]),COALESCE(s.evidence_steps,'[]'::jsonb),COALESCE(s.supplies,'[]'::jsonb),p.fulfillment_policy,p.access_instructions
		FROM property_members m JOIN properties p ON p.id=m.property_id LEFT JOIN property_checklist_settings s ON s.property_id=m.property_id AND s.service_type=$3
		WHERE m.user_id=$1 AND m.property_id=$2`, account.ID, propertyID, service).Scan(&result.Instructions, &result.ProblemSpots, &result.EvidenceSteps, &result.Supplies, &result.Fulfillment, &result.AccessInstructions)
	writeRecord(w, result, err)
}

func (a *app) savePropertyChecklistSettings(w http.ResponseWriter, r *http.Request, account user) {
	propertyID, service, ok := a.propertySettingsKey(w, r, account)
	if !ok {
		return
	}
	var input propertyChecklistSettings
	if !readJSONLimit(w, r, &input, 64<<10) {
		return
	}
	input.Instructions = strings.TrimSpace(input.Instructions)
	if input.AccessInstructions != nil {
		*input.AccessInstructions = strings.TrimSpace(*input.AccessInstructions)
		if len(*input.AccessInstructions) > 2000 {
			writeError(w, http.StatusBadRequest, "Use up to 2,000 bytes of entry instructions.")
			return
		}
	}
	if input.ProblemSpots == nil {
		input.ProblemSpots = []string{}
	}
	if len(input.Instructions) > 2000 || len(input.ProblemSpots) > 20 {
		writeError(w, http.StatusBadRequest, "Use up to 2,000 bytes of instructions and 20 recurring problem spots.")
		return
	}
	for i, spot := range input.ProblemSpots {
		input.ProblemSpots[i] = strings.TrimSpace(spot)
		if input.ProblemSpots[i] == "" || len(input.ProblemSpots[i]) > 160 {
			writeError(w, http.StatusBadRequest, "Each recurring problem spot needs a description of up to 160 bytes.")
			return
		}
	}
	if len(input.EvidenceSteps) > 0 && !normalizeSteps(input.EvidenceSteps) {
		writeError(w, http.StatusBadRequest, "Enter valid property steps and put any exterior photo gate first.")
		return
	}
	if !normalizeSupplies(input.Supplies, true) {
		writeError(w, http.StatusBadRequest, "Enter a name, storage location, and positive whole quantity for up to 32 supply items.")
		return
	}
	if input.Fulfillment != nil && !input.Fulfillment.valid() {
		writeError(w, http.StatusBadRequest, "Enter a valid fulfillment mode, eligible item names, currency, and positive purchase cap.")
		return
	}
	var supplies any
	if input.Supplies != nil {
		supplies = input.Supplies
	}
	var evidence any
	if input.EvidenceSteps != nil {
		evidence = input.EvidenceSteps
	}
	err := a.db.QueryRow(r.Context(), `WITH property_policy AS (
		UPDATE properties p SET fulfillment_policy=COALESCE($8::jsonb,p.fulfillment_policy),
			access_instructions=COALESCE($9,p.access_instructions)
		FROM property_members m WHERE p.id=m.property_id AND m.user_id=$1 AND p.id=$2
		RETURNING p.id,p.fulfillment_policy,p.access_instructions
	), settings AS (
		INSERT INTO property_checklist_settings(property_id,service_type,instructions,problem_spots,evidence_steps,supplies)
		SELECT m.id,$3,$4,$5,COALESCE($6::jsonb,'[]'::jsonb),COALESCE($7::jsonb,'[]'::jsonb)
		FROM property_policy m
		ON CONFLICT (property_id,service_type) DO UPDATE
		SET instructions=excluded.instructions,problem_spots=excluded.problem_spots,
		    evidence_steps=COALESCE($6::jsonb,property_checklist_settings.evidence_steps),
		    supplies=COALESCE($7::jsonb,property_checklist_settings.supplies)
		RETURNING instructions,problem_spots,evidence_steps,supplies
	) SELECT settings.*,property_policy.fulfillment_policy,property_policy.access_instructions FROM settings CROSS JOIN property_policy`,
		account.ID, propertyID, service, input.Instructions, input.ProblemSpots, evidence, supplies, input.Fulfillment, input.AccessInstructions).
		Scan(&input.Instructions, &input.ProblemSpots, &input.EvidenceSteps, &input.Supplies, &input.Fulfillment, &input.AccessInstructions)
	writeRecord(w, input, err)
}

func (input scheduleJobRequest) dueTime() (*time.Time, string) {
	if input.AccessStart.IsZero() || !input.AccessEnd.After(input.AccessStart) {
		return nil, "Enter an access window with an end after its start."
	}
	if input.ScheduledAt != nil && input.GuestArrivalAt == nil && input.LeadMinutes == nil {
		if input.ScheduledAt.Before(input.AccessStart) || !input.ScheduledAt.Before(input.AccessEnd) {
			return nil, "The scheduled time must fall within the access window."
		}
		return nil, ""
	}
	if input.ScheduledAt == nil && input.GuestArrivalAt != nil && !input.GuestArrivalAt.IsZero() &&
		input.LeadMinutes != nil && *input.LeadMinutes >= 1 && *input.LeadMinutes <= maxLeadMinutes {
		minutes := *input.LeadMinutes
		due := input.GuestArrivalAt.UTC().AddDate(0, 0, -minutes/(24*60)).
			Add(-time.Duration(minutes%(24*60)) * time.Minute)
		if due.Before(input.AccessStart) {
			return nil, "The due time is before the access window opens."
		}
		return &due, ""
	}
	return nil, "Enter a scheduled time or a guest arrival with a positive lead time in whole minutes."
}

func (a *app) scheduleJob(w http.ResponseWriter, r *http.Request, account user) {
	if !requireManager(w, account) {
		return
	}
	var input scheduleJobRequest
	if !readJSON(w, r, &input) {
		return
	}
	input.Title = strings.TrimSpace(input.Title)
	input.Instructions = strings.TrimSpace(input.Instructions)
	if input.Kind == "task" {
		if input.ChecklistVersionID != "" || input.SourceClaimID != "" || input.PrerequisiteJobID != "" || len(input.Instructions) > 2000 {
			writeError(w, http.StatusBadRequest, "Tasks take up to 2000 bytes of instructions and no workflow or prerequisite.")
			return
		}
	} else if (input.Kind != "" && input.Kind != "workflow") || input.Instructions != "" || !validID(input.ChecklistVersionID) {
		writeError(w, http.StatusBadRequest, "Choose a valid workflow or task.")
		return
	}
	if input.Title == "" || len(input.Title) > 120 || !validID(input.PropertyID) ||
		!validID(input.WorkerID) {
		writeError(w, http.StatusBadRequest, "Enter a job title and choose a property and worker.")
		return
	}
	if input.SourceClaimID != "" && !validID(input.SourceClaimID) {
		writeError(w, http.StatusBadRequest, "Choose a valid source claim.")
		return
	}
	if input.PrerequisiteJobID != "" && !validID(input.PrerequisiteJobID) {
		writeError(w, http.StatusBadRequest, "Choose a valid prerequisite job.")
		return
	}
	dueAt, message := input.dueTime()
	if message != "" {
		writeError(w, http.StatusBadRequest, message)
		return
	}
	var result job
	err := pgx.BeginFunc(r.Context(), a.db, func(tx pgx.Tx) error {
		ctx := r.Context()
		var claim fulfillmentClaim
		if input.SourceClaimID != "" {
			var member bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM property_members WHERE property_id=$1 AND user_id=$2)`,
				input.PropertyID, account.ID).Scan(&member); err != nil {
				return err
			}
			if !member {
				return pgx.ErrNoRows
			}
			var err error
			claim, err = lockFulfillmentClaim(ctx, tx, input.PropertyID, input.SourceClaimID)
			if err != nil {
				return err
			}
			if claim.Resolution != "" || claim.FollowUp != "" {
				return workConflict("This claim already has a resolution or a follow-up.")
			}
			if claim.Tracked && claim.Spending != "" {
				var purchase bool
				if err := tx.QueryRow(ctx, `SELECT worker_purchase FROM spending_requests WHERE id=$1`, claim.Spending).Scan(&purchase); err != nil {
					return err
				}
				if !purchase {
					if err := requireApprovedSpending(ctx, tx, claim.Spending); err != nil {
						return err
					}
				}
			}
		}
		id, service, err := createPlannedJob(ctx, tx, account.ID, input, dueAt)
		if err != nil {
			return err
		}
		if input.SourceClaimID != "" {
			if claim.Tracked {
				err = assignFulfillment(ctx, tx, claim, input, id, service)
			} else {
				_, err = tx.Exec(ctx, `UPDATE worker_claims SET resolution='follow_up',follow_up_job_id=$2,
					resolved_by=$3,resolved_at=now() WHERE id=$1`, input.SourceClaimID, id, account.ID)
			}
			if err != nil {
				return err
			}
		}
		result, err = queryJob(ctx, tx, account, id)
		return err
	})
	writeCreated(w, result, err)
}

// Both manual and automatic jobs snapshot the same property settings and
// apply the same membership checks and guest workflow requirements.
func createPlannedJob(ctx context.Context, tx pgx.Tx, managerID string, input scheduleJobRequest, dueAt *time.Time) (string, string, error) {
	var id, service string
	var instructions *string
	if input.Kind == "task" {
		instructions = &input.Instructions
	}
	err := tx.QueryRow(ctx, `WITH assignment AS (
			SELECT p.id AS property_id,u.id AS worker_id,v.id AS version_id,COALESCE(t.service_type,'task') AS service_type,p.access_instructions,
				COALESCE(s.instructions,'') AS instructions,COALESCE(s.problem_spots,ARRAY[]::text[]) AS problem_spots,
				COALESCE(s.evidence_steps,'[]'::jsonb) AS evidence_steps,COALESCE(s.supplies,'[]'::jsonb) AS supplies
			FROM properties p
			JOIN property_members m ON m.property_id=p.id AND m.user_id=$1
			LEFT JOIN property_members worker ON worker.property_id=p.id AND worker.user_id=NULLIF($3,'')::uuid
			LEFT JOIN users u ON u.id=worker.user_id AND u.role='worker'
			LEFT JOIN checklist_versions v ON v.id=NULLIF($5,'')::uuid
			LEFT JOIN checklist_templates t ON t.id=v.template_id AND t.manager_id=$1
			LEFT JOIN property_checklist_settings s ON s.property_id=p.id AND s.service_type=t.service_type
			WHERE p.id=$2 AND ($13 OR u.id IS NOT NULL) AND (t.id IS NOT NULL OR ($5='' AND $12::text IS NOT NULL))
		), created AS (
			INSERT INTO jobs(property_id,worker_id,title)
			SELECT property_id,worker_id,$4 FROM assignment RETURNING id
		), planned AS (
			INSERT INTO job_plans(job_id,checklist_version_id,access_start,access_end,scheduled_at,guest_arrival_at,
				lead_minutes,due_at,access_instructions,property_instructions,problem_spots,evidence_steps,pick_list,task_instructions)
			SELECT created.id,assignment.version_id,$6,$7,$8,$9,$10,$11,assignment.access_instructions,
				assignment.instructions,assignment.problem_spots,assignment.evidence_steps,assignment.supplies,$12
			FROM created CROSS JOIN assignment RETURNING job_id
		)
		SELECT planned.job_id,assignment.service_type FROM planned CROSS JOIN assignment`,
		managerID, input.PropertyID, input.WorkerID, input.Title, input.ChecklistVersionID,
		input.AccessStart.UTC(), input.AccessEnd.UTC(), utcTime(input.ScheduledAt), utcTime(input.GuestArrivalAt),
		input.LeadMinutes, utcTime(dueAt), instructions, input.automatic).Scan(&id, &service)
	if err == nil {
		err = configureTurnover(ctx, tx, id, service, input)
	}
	return id, service, err
}

func utcTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	result := value.UTC()
	return &result
}

func writeCreated(w http.ResponseWriter, value any, err error) {
	if err != nil {
		writeRecord(w, nil, err)
		return
	}
	writeJSON(w, http.StatusCreated, value)
}
