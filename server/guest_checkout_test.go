package main

import (
	"fmt"
	"image/color"
	"net/http/httptest"
	"testing"
	"time"
)

func verifyGuestCheckout(t *testing.T,
	do func(string, string, any, string, map[string]string, int) *httptest.ResponseRecorder,
	manager, mateo, lucia, otherCasaWorker string,
) {
	t.Helper()
	const jobs = "/api/v1/jobs"
	var checkoutTemplate, cleaningTemplate checklistVersion
	decodeSchedulingResponse(t, do("POST", "/api/v1/checklist-templates", map[string]any{
		"title": "Verify guest checkout", "serviceType": "guest_checkout",
		"steps": []checklistStep{{Title: "Checkout inspection photo", RequiredEvidence: []string{"photo"}}},
	}, manager, nil, 201), &checkoutTemplate)
	decodeSchedulingResponse(t, do("POST", "/api/v1/checklist-templates", map[string]any{
		"title": "Cleaning after checkout", "serviceType": "cleaning",
		"steps": []checklistStep{{Title: "Clean the rooms", RequiredEvidence: []string{"photo"}}},
	}, manager, nil, 201), &cleaningTemplate)
	do("PUT", "/api/v1/properties/"+casaID+"/checklist-settings/guest_checkout", map[string]any{
		"evidenceSteps": []checklistStep{{Title: "Exterior photo", RequiredEvidence: []string{"photo"}, PreEntry: true}},
	}, manager, nil, 200)
	workerIDs := map[string]string{}
	for _, property := range []string{casaID, villaID} {
		var workers []struct{ ID, Name string }
		decodeSchedulingResponse(t, do("GET", "/api/v1/properties/"+property+"/workers", nil, manager, nil, 200), &workers)
		for _, worker := range workers {
			workerIDs[worker.Name] = worker.ID
		}
	}
	start := time.Date(2026, 12, 21, 13, 0, 0, 0, time.UTC)
	schedule := func(title, property, worker, version, access, predecessor string, status int) job {
		t.Helper()
		input := scheduleJobRequest{
			Title: title, PropertyID: property, WorkerID: workerIDs[worker], ChecklistVersionID: version,
			AccessStart: start, AccessEnd: start.Add(time.Hour), ScheduledAt: &start,
			CheckoutAccessMethod: access, PrerequisiteJobID: predecessor,
		}
		response := do("POST", jobs, input, manager, nil, status)
		if status != 201 {
			return job{}
		}
		return getScheduledJob(t, response)
	}
	var serial int
	nextID := func() string {
		serial++
		return fmt.Sprintf("c1300000-0000-4000-8000-%012x", serial)
	}
	post := func(target job, actor, kind string, step *int, note, operation string, status int) jobWork {
		t.Helper()
		if operation == "" {
			operation = nextID()
		}
		var result jobWork
		response := do("POST", jobs+"/"+target.ID+"/work", operationInput{operation, 1, kind, step, note}, actor, nil, status)
		if status == 200 {
			decodeSchedulingResponse(t, response, &result)
		}
		return result
	}
	photo := evidenceJPEG(t, color.White)
	upload := func(target job, actor string, step, status int) jobWork {
		t.Helper()
		var result jobWork
		path := fmt.Sprintf("%s/%s/work/evidence/%s?attempt=1&step=%d", jobs, target.ID, nextID(), step)
		response := do("PUT", path, photo, actor, nil, status)
		if status == 200 {
			decodeSchedulingResponse(t, response, &result)
		}
		return result
	}
	assertGate := func(gate *entryGate, release string) {
		t.Helper()
		if gate == nil || gate.Requirement != "checkout" {
			t.Fatalf("missing checkout gate: %+v", gate)
		}
		if release == "" {
			if gate.State != "blocked" || gate.ReleasedBy != nil {
				t.Fatalf("wanted blocked gate: %+v", gate)
			}
		} else if gate.State != "released" || gate.ReleasedBy == nil || *gate.ReleasedBy != release {
			t.Fatalf("wanted gate released by %s: %+v", release, gate)
		}
	}
	checkGate := func(target job, actor, release string) entryGate {
		t.Helper()
		record := getScheduledJob(t, do("GET", jobs+"/"+target.ID, nil, actor, nil, 200))
		var work jobWork
		decodeSchedulingResponse(t, do("GET", jobs+"/"+target.ID+"/work", nil, actor, nil, 200), &work)
		assertGate(record.EntryGate, release)
		assertGate(work.EntryGate, release)
		return *work.EntryGate
	}

	casaCheckout := schedule("Casa checkout", casaID, "Mateo Cruz", checkoutTemplate.ID, "concierge", "", 201)
	casaCleaning := schedule("Casa cleaning", casaID, "New Worker", cleaningTemplate.ID, "", casaCheckout.ID, 201)
	assertGate(casaCleaning.EntryGate, "")
	steps := casaCheckout.Checklist.Steps
	if len(steps) != 6 || !steps[0].PreEntry || steps[1].Title != "Confirm vacancy" || steps[2].Title != "Confirm concierge key return" {
		t.Fatalf("unexpected Casa checkout steps: %+v", steps)
	}
	schedule("Wrong property", villaID, "Lucía Vega", cleaningTemplate.ID, "", casaCheckout.ID, 404)
	schedule("Wrong prerequisite", casaID, "Mateo Cruz", cleaningTemplate.ID, "", casaCleaning.ID, 404)
	schedule("Missing checkout access", casaID, "Mateo Cruz", checkoutTemplate.ID, "", "", 400)
	if gate := checkGate(casaCleaning, otherCasaWorker, ""); gate.PrerequisiteJobID != nil {
		t.Fatal("cleaning worker could see an unassigned checkout reference")
	}
	if gate := checkGate(casaCleaning, manager, ""); gate.PrerequisiteJobID == nil || *gate.PrerequisiteJobID != casaCheckout.ID {
		t.Fatal("manager could not follow the checkout reference")
	}
	workerCheckout := getScheduledJob(t, do("GET", jobs+"/"+casaCheckout.ID, nil, mateo, nil, 200))
	managerCheckout := getScheduledJob(t, do("GET", jobs+"/"+casaCheckout.ID, nil, manager, nil, 200))
	if len(workerCheckout.LinkedCleaningJobs) != 0 || len(managerCheckout.LinkedCleaningJobs) != 1 ||
		managerCheckout.LinkedCleaningJobs[0].ID != casaCleaning.ID {
		t.Fatal("checkout exposed the wrong cleaning references")
	}
	do("GET", jobs+"/"+casaCheckout.ID, nil, otherCasaWorker, nil, 404)
	do("GET", jobs+"/"+casaCheckout.ID+"/work", nil, lucia, nil, 404)
	zero, one := 0, 1
	post(casaCleaning, otherCasaWorker, "step", &zero, "", "", 409)
	upload(casaCleaning, otherCasaWorker, zero, 409)
	post(casaCheckout, mateo, "step", &one, "", "", 409)
	for index := range steps[:len(steps)-1] {
		upload(casaCheckout, mateo, index, 200)
		post(casaCheckout, mateo, "step", &index, "", "", 200)
	}
	last := len(steps) - 1
	post(casaCheckout, mateo, "step", &last, "", "", 409)
	checkGate(casaCleaning, manager, "")
	beforeComplete := upload(casaCheckout, mateo, last, 200)
	do("GET", "/api/v1/media/"+beforeComplete.Evidence[len(beforeComplete.Evidence)-1].MediaID, nil, otherCasaWorker, nil, 404)
	checkGate(casaCleaning, manager, "")
	verified := post(casaCheckout, mateo, "step", &last, "", "", 200)
	if verified.State != workCompleted {
		t.Fatalf("checkout did not verify: %+v", verified)
	}
	checkGate(casaCleaning, otherCasaWorker, "verification")
	upload(casaCleaning, otherCasaWorker, 0, 200)
	post(casaCleaning, otherCasaWorker, "step", &zero, "", "", 200)

	lateCheckout := schedule("Late guest checkout", casaID, "Mateo Cruz", checkoutTemplate.ID, "concierge", "", 201)
	lateCleaning := schedule("Cleaning after cleared blocker", casaID, "Mateo Cruz", cleaningTemplate.ID, "", lateCheckout.ID, 201)
	post(lateCheckout, mateo, "block", nil, "Guest still present", "", 200)
	checkGate(lateCleaning, mateo, "")
	post(lateCheckout, mateo, exceptionRelease, nil, "Unauthorized worker decision", "", 403)
	post(lateCheckout, manager, exceptionRelease, nil, "", "", 400)
	releaseID := nextID()
	note := "Guest has left and the concierge has the key."
	released := post(lateCheckout, manager, exceptionRelease, nil, note, releaseID, 200)
	replayed := post(lateCheckout, manager, exceptionRelease, nil, note, releaseID, 200)
	if released.State != workException || released.CompletedAt != nil || len(replayed.History) != 2 ||
		replayed.History[1].Kind != exceptionRelease || replayed.History[1].Note != note {
		t.Fatalf("explicit release decision not retained once: %+v", replayed)
	}
	checkGate(lateCleaning, mateo, "exception")

	villaCheckout := schedule("Villa checkout", villaID, "Lucía Vega", checkoutTemplate.ID, "lockbox", "", 201)
	villaCleaning := schedule("Villa cleaning", villaID, "Lucía Vega", cleaningTemplate.ID, "", villaCheckout.ID, 201)
	if villaCheckout.Checklist.Steps[1].Title != "Check the gate" || villaCheckout.Checklist.Steps[2].Title != "Check the lockbox" {
		t.Fatal("Villa checkout did not use lockbox instructions")
	}
	upload(villaCheckout, lucia, 0, 200)
	post(villaCheckout, lucia, "step", &zero, "", "", 200)
	firstReport := post(villaCheckout, lucia, "block", nil, "Lockbox would not secure", "", 200)
	checkGate(villaCleaning, manager, "")
	post(villaCheckout, manager, "resume", nil, "Worker will check the lockbox again", "", 200)
	checkGate(villaCleaning, manager, "")
	upload(villaCheckout, lucia, 1, 200)
	post(villaCheckout, lucia, "step", &one, "", "", 200)
	lockbox := 2
	upload(villaCheckout, lucia, lockbox, 200)
	post(villaCheckout, lucia, "step", &lockbox, "", "", 200)
	damageStep := 3
	damageWork := upload(villaCheckout, lucia, damageStep, 200)
	laterReport := post(villaCheckout, lucia, "flag", nil, "Patio damage found", "", 200)
	media := "/api/v1/media/" + damageWork.Evidence[damageStep].MediaID
	do("GET", media, nil, manager, nil, 200)
	do("GET", media, nil, mateo, nil, 404)
	// The same attempt was resumed, then flagged for a different reason.
	post(villaCheckout, manager, exceptionRelease, nil, "Stale client with no report", "", 409)
	decision := map[string]any{"operationId": nextID(), "attempt": 1, "kind": exceptionRelease, "note": "Lockbox fixed", "reportId": firstReport.History[0].ReportID}
	do("POST", jobs+"/"+villaCheckout.ID+"/work", decision, manager, nil, 409)
	checkGate(villaCleaning, lucia, "")
	decision["reportId"] = laterReport.History[2].ReportID
	decision["kind"], decision["note"] = "exception", "Cleaning must wait for damage assessment"
	do("POST", jobs+"/"+villaCheckout.ID+"/work", decision, manager, nil, 200)
	do("POST", jobs+"/"+villaCheckout.ID+"/work", decision, manager, nil, 200)
	checkGate(villaCleaning, lucia, "")
}
