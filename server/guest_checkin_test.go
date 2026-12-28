package main

import (
	"fmt"
	"image/color"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func verifyGuestCheckin(t *testing.T,
	do func(string, string, any, string, map[string]string, int) *httptest.ResponseRecorder,
	db *pgxpool.Pool, manager, mateo, lucia string,
) {
	t.Helper()
	const jobs = "/api/v1/jobs"
	const templates = "/api/v1/checklist-templates"
	template := func(title, service string, steps ...checklistStep) checklistVersion {
		t.Helper()
		var version checklistVersion
		decodeSchedulingResponse(t, do("POST", templates, map[string]any{
			"title": title, "serviceType": service, "steps": steps,
		}, manager, nil, 201), &version)
		return version
	}
	checkin := template("Guest check-in readiness", "Guest check-in",
		checklistStep{Title: "Inspect the guest rooms", RequiredEvidence: []string{"photo"}},
		checklistStep{Title: "Photograph the prepared entry", RequiredEvidence: []string{"photo"}},
	)
	cleaning := template("Cleaning before guest check-in", "cleaning",
		checklistStep{Title: "Photograph the clean bathroom", RequiredEvidence: []string{"photo"}},
	)
	do("PUT", "/api/v1/properties/"+villaID+"/checklist-settings/guest_checkin", propertyChecklistSettings{
		Instructions: "Use the lockbox at the gate.",
		EvidenceSteps: []checklistStep{{
			Title: "Photograph the exterior gate", RequiredEvidence: []string{"photo"}, PreEntry: true,
		}},
	}, manager, nil, 200)

	workerIDs := map[string]string{}
	for _, propertyID := range []string{casaID, villaID} {
		var workers []struct{ ID, Name string }
		decodeSchedulingResponse(t, do("GET", "/api/v1/properties/"+propertyID+"/workers", nil, manager, nil, 200), &workers)
		for _, worker := range workers {
			workerIDs[worker.Name] = worker.ID
		}
	}
	start := time.Date(2027, 2, 12, 13, 0, 0, 0, time.UTC)
	schedule := func(title, property, worker string, version checklistVersion, mode, prerequisite string, status int) job {
		t.Helper()
		response := do("POST", jobs, scheduleJobRequest{
			Title: title, PropertyID: property, WorkerID: workerIDs[worker], ChecklistVersionID: version.ID,
			AccessStart: start, AccessEnd: start.Add(time.Hour), ScheduledAt: &start,
			CheckinMode: mode, PrerequisiteJobID: prerequisite,
		}, manager, nil, status)
		if status != 201 {
			return job{}
		}
		return getScheduledJob(t, response)
	}
	work := func(target, actor, method, suffix string, body any, status int) jobWork {
		t.Helper()
		response := do(method, jobs+"/"+target+"/work"+suffix, body, actor, nil, status)
		var current jobWork
		if status == 200 {
			decodeSchedulingResponse(t, response, &current)
		}
		return current
	}
	serial := 0
	nextID := func() string {
		serial++
		return fmt.Sprintf("c1500000-0000-4000-8000-%012x", serial)
	}
	action := func(target, actor string, operation operationInput, status int) jobWork {
		t.Helper()
		return work(target, actor, "POST", "", operation, status)
	}
	step := func(target, actor string, index, status int) jobWork {
		t.Helper()
		return action(target, actor, operationInput{ID: nextID(), Attempt: 1, Kind: "step", Step: &index}, status)
	}
	photo := evidenceJPEG(t, color.White)
	upload := func(target, actor string, index, status int) jobWork {
		t.Helper()
		path := fmt.Sprintf("/evidence/%s?attempt=1&step=%d", nextID(), index)
		return work(target, actor, "PUT", path, photo, status)
	}
	checkOutcome := func(result jobWork, expected string) {
		t.Helper()
		if expected == "" {
			if result.CheckinOutcome != nil {
				t.Fatalf("check-in outcome appeared before confirmation: %+v", result)
			}
		} else if result.State != workCompleted || result.CompletedAt == nil ||
			result.CheckinOutcome == nil || *result.CheckinOutcome != expected {
			t.Fatalf("wanted confirmed %s outcome, got %+v", expected, result)
		}
	}
	checkPlan := func(record job, mode string, titles ...string) {
		t.Helper()
		var actual []string
		for _, assigned := range record.Checklist.Steps {
			actual = append(actual, assigned.Title)
		}
		if record.CheckinMode == nil || *record.CheckinMode != mode || !slices.Equal(actual, titles) {
			t.Fatalf("unexpected assigned %s checklist: %+v", mode, record)
		}
	}

	schedule("Needs a mode", casaID, "Mateo Cruz", checkin, "", "", 400)
	schedule("Unknown mode", casaID, "Mateo Cruz", checkin, "automatic", "", 400)
	schedule("Mode on cleaning", casaID, "Mateo Cruz", cleaning, "self", "", 400)
	clean := schedule("Clean Casa before check-in", casaID, "Mateo Cruz", cleaning, "", "", 201)
	// A reservation update can add a cleaning prerequisite without updating
	// the job row. A waiting acceptance must see the newly committed gate.
	late := schedule("Check-in awaiting a schedule update", casaID, "Mateo Cruz", checkin, "staffed", "", 201)
	ctx := t.Context()
	scheduler, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer scheduler.Rollback(ctx)
	if _, err := scheduler.Exec(ctx, `SELECT id FROM jobs WHERE id=$1 FOR UPDATE`, late.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := scheduler.Exec(ctx, `INSERT INTO job_entry_requirements(job_id,prerequisite_job_id,property_id,requirement) VALUES($1,$2,$3,'cleaning')`, late.ID, clean.ID, casaID); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		result <- pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			target, err := lockWorkTarget(ctx, tx, user{ID: workerIDs["Mateo Cruz"], Role: "worker"}, late.ID)
			if err == nil && !target.entryBlocked {
				return fmt.Errorf("accepted a stale entry gate")
			}
			return err
		})
	}()
	commitWhileWaiting(t, scheduler, result)

	staffed := schedule("Staffed Casa check-in", casaID, "Mateo Cruz", checkin, "staffed", clean.ID, 201)
	checkPlan(staffed, "staffed", "Inspect the guest rooms", "Photograph the prepared entry",
		"Confirm property readiness", "Record access handoff")
	step(staffed.ID, mateo, 0, 409)
	upload(staffed.ID, mateo, 0, 409)
	step(clean.ID, mateo, 0, 409)
	upload(clean.ID, mateo, 0, 200)
	step(staffed.ID, mateo, 0, 409)
	step(clean.ID, mateo, 0, 200)

	do("POST", templates+"/"+checkin.TemplateID+"/versions", map[string]any{
		"previousVersion": 1, "steps": []checklistStep{{Title: "New readiness step", RequiredEvidence: []string{"photo"}}},
	}, manager, nil, 201)
	saved := getScheduledJob(t, do("GET", jobs+"/"+staffed.ID, nil, mateo, nil, 200))
	if !reflect.DeepEqual(staffed.Checklist, saved.Checklist) {
		t.Fatal("publishing a version changed the assigned check-in")
	}
	upload(staffed.ID, mateo, 0, 200)
	step(staffed.ID, mateo, 0, 200)
	step(staffed.ID, mateo, 1, 409)
	step(staffed.ID, mateo, 3, 409)
	staffedPhoto := upload(staffed.ID, mateo, 1, 200).Evidence[1].MediaID
	step(staffed.ID, mateo, 1, 200)
	upload(staffed.ID, mateo, 2, 200)
	checkOutcome(step(staffed.ID, mateo, 2, 200), "")
	last := 3
	handoff := operationInput{ID: nextID(), Attempt: 1, Kind: "step", Step: &last}
	action(staffed.ID, manager, handoff, 403)
	upload(staffed.ID, mateo, 3, 200)
	accepted := action(staffed.ID, mateo, handoff, 200)
	checkOutcome(accepted, "staffed_handoff")
	replayed := action(staffed.ID, mateo, handoff, 200)
	if !reflect.DeepEqual(accepted, replayed) {
		t.Fatalf("retry changed the accepted handoff: %+v", replayed)
	}
	step(staffed.ID, mateo, last, 409)
	checkOutcome(work(staffed.ID, manager, "GET", "", nil, 200), "staffed_handoff")

	self := schedule("Self check-in at Villa", villaID, "Lucía Vega", checkin, "self", "", 201)
	checkPlan(self, "self", "Photograph the exterior gate", "Check the gate", "Check the lockbox", "Inspect the guest rooms",
		"Photograph the prepared entry", "Confirm property readiness", "Record self check-in readiness")
	step(self.ID, lucia, 1, 409)
	selfPhoto := upload(self.ID, lucia, 0, 200).Evidence[0].MediaID
	for i, assigned := range self.Checklist.Steps {
		if i != 0 && len(assigned.RequiredEvidence) > 0 {
			upload(self.ID, lucia, i, 200)
		}
		result := step(self.ID, lucia, i, 200)
		if i < len(self.Checklist.Steps)-1 {
			checkOutcome(result, "")
		}
	}
	checkOutcome(work(self.ID, manager, "GET", "", nil, 200), "ready_for_self_checkin")

	for _, scenario := range []struct {
		property, worker, actor, mode, note string
	}{
		{casaID, "Mateo Cruz", mateo, "staffed", "The concierge could not accept the key."},
		{villaID, "Lucía Vega", lucia, "self", "The lockbox would not secure."},
	} {
		failed := schedule("Failed "+scenario.mode+" check-in", scenario.property, scenario.worker, checkin, scenario.mode, "", 201)
		checkOutcome(action(failed.ID, scenario.actor, operationInput{
			ID: nextID(), Attempt: 1, Kind: "block", Note: scenario.note,
		}, 200), "")
		blocked := work(failed.ID, manager, "GET", "", nil, 200)
		if blocked.State != workBlocked || len(blocked.History) != 1 || blocked.History[0].Note != scenario.note {
			t.Fatalf("manager could not see the failed %s check-in: %+v", scenario.mode, blocked)
		}
		checkOutcome(action(failed.ID, manager, operationInput{
			ID: nextID(), Attempt: 1, Kind: "exception", Note: "Service could not proceed.",
		}, 200), "")
	}

	for _, scope := range []struct{ allowed, denied, jobID, mediaID string }{
		{mateo, lucia, staffed.ID, staffedPhoto},
		{lucia, mateo, self.ID, selfPhoto},
	} {
		do("GET", jobs+"/"+scope.jobID, nil, scope.denied, nil, 404)
		work(scope.jobID, scope.denied, "GET", "", nil, 404)
		do("GET", "/api/v1/media/"+scope.mediaID, nil, scope.allowed, nil, 200)
		do("GET", "/api/v1/media/"+scope.mediaID, nil, scope.denied, nil, 404)
		var visible []job
		decodeSchedulingResponse(t, do("GET", jobs, nil, scope.denied, nil, 200), &visible)
		if slices.ContainsFunc(visible, func(record job) bool { return record.ID == scope.jobID }) {
			t.Fatalf("worker saw unrelated check-in %s", scope.jobID)
		}
	}

	// Write the columns present before migration 008, with the first original
	// step already verified. A legacy job must keep its next evidence index.
	var legacy string
	if err := db.QueryRow(t.Context(), `WITH legacy AS (
		INSERT INTO jobs(property_id,worker_id,title)
		SELECT property_id,worker_id,'Previously assigned check-in' FROM jobs WHERE id=$1 RETURNING id
	) INSERT INTO job_plans(job_id,checklist_version_id,access_start,access_end,scheduled_at,
		access_instructions,property_instructions,problem_spots,evidence_steps,pick_list)
		SELECT legacy.id,plan.checklist_version_id,plan.access_start,plan.access_end,plan.scheduled_at,
			plan.access_instructions,plan.property_instructions,plan.problem_spots,plan.evidence_steps,plan.pick_list
		FROM job_plans plan CROSS JOIN legacy WHERE plan.job_id=$1 RETURNING job_id`, staffed.ID).Scan(&legacy); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(t.Context(), `INSERT INTO job_work(job_id,attempt,state,completed_steps)
		VALUES ($1,1,'in_progress',1)`, legacy); err != nil {
		t.Fatal(err)
	}
	old := getScheduledJob(t, do("GET", jobs+"/"+legacy, nil, mateo, nil, 200))
	if old.CheckinMode != nil || !reflect.DeepEqual(old.Checklist.Steps, checkin.Steps) {
		t.Fatalf("legacy assignment changed: %+v", old)
	}
	step(legacy, mateo, 1, 409)
	upload(legacy, mateo, 1, 200)
	finished := step(legacy, mateo, 1, 200)
	if finished.State != workCompleted || finished.CompletedSteps != len(checkin.Steps) {
		t.Fatalf("legacy assignment did not complete with its original steps: %+v", finished)
	}
	checkOutcome(finished, "")
}
