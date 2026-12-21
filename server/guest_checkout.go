package main

import (
	"context"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"
)

const (
	guestCheckoutService = "guest_checkout"
	guestCheckinService  = "guest_checkin"
	cleaningService      = "cleaning"
	exceptionRelease     = "exception_release"
)

type entryGate struct {
	State             string  `json:"state"`
	Requirement       string  `json:"requirement"`
	ReleasedBy        *string `json:"releasedBy,omitempty"`
	PrerequisiteJobID *string `json:"prerequisiteJobId,omitempty"`
}

type linkedTurnoverJob struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// The prerequisite's identity follows the same assignment rule as a direct job lookup.
const entryGateRecord = `(SELECT jsonb_strip_nulls(jsonb_build_object(
	'state', CASE WHEN gate.released_by IS NULL THEN 'blocked' ELSE 'released' END,
	'requirement', gate.requirement, 'releasedBy', gate.released_by,
	'prerequisiteJobId', CASE WHEN $2 <> 'worker' OR prerequisite.worker_id=$1 THEN prerequisite.id END
)) FROM job_entry_status gate JOIN jobs prerequisite ON prerequisite.id=gate.prerequisite_job_id
WHERE gate.job_id=j.id)`

const linkedTurnoverRecords = `COALESCE((SELECT jsonb_agg(
	jsonb_build_object('id', dependent.id, 'title', dependent.title) ORDER BY dependent.title, dependent.id
) FROM job_entry_requirements gate JOIN jobs dependent ON dependent.id=gate.job_id
WHERE gate.prerequisite_job_id=j.id AND ($2 <> 'worker' OR dependent.worker_id=$1) AND gate.requirement=`

const linkedCleaningRecords = linkedTurnoverRecords + `'checkout'),'[]'::jsonb)`
const linkedCheckinRecords = linkedTurnoverRecords + `'cleaning'),'[]'::jsonb)`

func checkoutSteps(steps []checklistStep, accessMethod string) []checklistStep {
	access := checklistStep{
		Title:        "Confirm concierge key return",
		Instructions: "Confirm that the concierge received the key and can provide it to the next worker.",
	}
	if accessMethod == "lockbox" {
		access = checklistStep{
			Title:        "Check gate and lockbox",
			Instructions: "Confirm the gate works, the key is inside the lockbox, and the lockbox secures correctly. Report a blocker if access fails.",
		}
	}
	required := []checklistStep{
		{Title: "Confirm vacancy", Instructions: "Verify that the guests have left. Report a blocker if a guest is still present."},
		access,
		{Title: "Inspect for damage", Instructions: "Check the areas named in the property instructions. Attach evidence before flagging damage for manager review."},
		{Title: "Check for items left behind", Instructions: "Inspect the property for items left by guests. Document any finding that needs a manager's attention."},
	}
	return afterPreEntry(steps, required)
}

func afterPreEntry(steps, required []checklistStep) []checklistStep {
	firstIndoor := 0
	for firstIndoor < len(steps) && steps[firstIndoor].PreEntry {
		firstIndoor++
	}
	return slices.Concat(steps[:firstIndoor], required, steps[firstIndoor:])
}

func validateGuestOptions(service, access, mode string) error {
	if service != guestCheckoutService && access != "" {
		return &workFault{http.StatusBadRequest, "Only guest checkout jobs use a checkout access method."}
	}
	if service != guestCheckinService && mode != "" {
		return &workFault{http.StatusBadRequest, "Only guest check-in jobs use a check-in mode."}
	}
	if service == guestCheckoutService && access != "concierge" && access != "lockbox" {
		return invalidSchedule("Choose concierge or lockbox access for guest checkout.")
	}
	if service == guestCheckinService && mode != "staffed" && mode != "self" {
		return invalidSchedule("Choose staffed or self check-in.")
	}
	return nil
}

func configureGuestWorkflow(ctx context.Context, tx pgx.Tx, id, service string, input scheduleJobRequest) error {
	if err := validateGuestOptions(service, input.CheckoutAccessMethod, input.CheckinMode); err != nil {
		return err
	}
	switch service {
	case guestCheckoutService:
		steps, err := readRegularAssignedSteps(ctx, tx, id)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE job_plans SET checkout_access_method=$2,checkout_steps=$3::jsonb
			WHERE job_id=$1`, id, input.CheckoutAccessMethod, checkoutSteps(steps, input.CheckoutAccessMethod))
		return err
	case guestCheckinService:
		steps, err := readRegularAssignedSteps(ctx, tx, id)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE job_plans SET checkin_mode=$2,checkin_steps=$3::jsonb
			WHERE job_id=$1`, id, input.CheckinMode, checkinSteps(steps, input.CheckinMode))
		return err
	}
	return nil
}

func readRegularAssignedSteps(ctx context.Context, tx pgx.Tx, id string) ([]checklistStep, error) {
	var steps []checklistStep
	err := tx.QueryRow(ctx, `SELECT `+regularAssignedSteps+` FROM job_plans plan
		JOIN checklist_versions v ON v.id=plan.checklist_version_id WHERE plan.job_id=$1`, id).Scan(&steps)
	return steps, err
}

func configureTurnover(ctx context.Context, tx pgx.Tx, id, service string, input scheduleJobRequest) error {
	if err := configureGuestWorkflow(ctx, tx, id, service, input); err != nil {
		return err
	}
	if input.PrerequisiteJobID == "" {
		return nil
	}
	var requirement string
	switch service {
	case cleaningService:
		requirement = "checkout"
	case guestCheckinService:
		requirement = "cleaning"
	default:
		return &workFault{http.StatusBadRequest, "Only cleaning and guest check-in jobs can have a prerequisite."}
	}
	result, err := tx.Exec(ctx, `INSERT INTO job_entry_requirements (job_id,prerequisite_job_id,property_id,requirement)
		SELECT $1,source.id,source.property_id,$4 FROM jobs source
		JOIN job_plans plan ON plan.job_id=source.id
		JOIN checklist_versions version ON version.id=plan.checklist_version_id
		JOIN checklist_templates template ON template.id=version.template_id
		WHERE source.id=$2 AND source.property_id=$3 AND CASE $4
			WHEN 'checkout' THEN plan.checkout_access_method IS NOT NULL
			WHEN 'cleaning' THEN template.service_type='cleaning'
		END`, id, input.PrerequisiteJobID, input.PropertyID, requirement)
	if err == nil && result.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return err
}
