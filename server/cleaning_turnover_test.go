package main

import (
	"fmt"
	"image/color"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func verifyCleaningTurnover(t *testing.T,
	do func(string, string, any, string, map[string]string, int) *httptest.ResponseRecorder,
	manager, mateo, lucia, otherCasaWorker string,
) {
	t.Helper()
	const templates = "/api/v1/checklist-templates"
	const jobs = "/api/v1/jobs"
	createTemplate := func(title, service string, steps ...checklistStep) checklistVersion {
		t.Helper()
		var version checklistVersion
		decodeSchedulingResponse(t, do("POST", templates, map[string]any{
			"title": title, "serviceType": service, "steps": steps,
		}, manager, nil, 201), &version)
		return version
	}
	casaSteps := []checklistStep{
		{Title: "Kitchen", Instructions: "Wipe the counters and clean the sink.", RequiredEvidence: []string{"photo"}},
		{Title: "Bathroom", Instructions: "Restock and photograph the bathroom.", RequiredEvidence: []string{"photo"}},
		{Title: "Bedroom", Instructions: "Change the linens.", RequiredEvidence: []string{"photo"}},
		{Title: "Balcony", Instructions: "Sweep and clear the balcony drain.", RequiredEvidence: []string{"photo"}},
	}
	casaVersion := createTemplate("Casa Maré turnover", "Cleaning", casaSteps...)
	checkoutVersion := createTemplate("Casa Maré checkout", "Guest checkout", checklistStep{Title: "Lock the door", RequiredEvidence: []string{"photo"}})
	checkinVersion := createTemplate("Casa Maré check-in", "Guest check-in", checklistStep{Title: "Confirm entry", RequiredEvidence: []string{"photo"}})
	planned := []supplyItem{
		{Name: "Towel", Quantity: 4, StorageLocation: "Hall cupboard"},
		{Name: "Toilet paper roll", Quantity: 3, StorageLocation: "Bathroom cabinet"},
	}
	casaSettings := "/api/v1/properties/" + casaID + "/checklist-settings/cleaning"
	instructions := "Collect the unit key from the concierge."
	do("PUT", casaSettings, propertyChecklistSettings{Instructions: instructions, Supplies: planned}, manager, nil, 200)

	workerIDs := map[string]string{}
	for _, propertyID := range []string{casaID, villaID} {
		var workers []struct{ ID, Name string }
		decodeSchedulingResponse(t, do("GET", "/api/v1/properties/"+propertyID+"/workers", nil, manager, nil, 200), &workers)
		for _, worker := range workers {
			workerIDs[worker.Name] = worker.ID
		}
	}
	start := time.Date(2026, 12, 21, 13, 0, 0, 0, time.FixedZone("AST", -4*60*60))
	end := start.Add(2 * time.Hour)
	schedule := func(title, propertyID, worker string, version checklistVersion, access, prerequisite string, status int) job {
		t.Helper()
		var mode string
		if version.Service == guestCheckinService {
			mode = "staffed"
		}
		response := do("POST", jobs, scheduleJobRequest{
			Title: title, PropertyID: propertyID, WorkerID: workerIDs[worker], ChecklistVersionID: version.ID,
			AccessStart: start, AccessEnd: end, ScheduledAt: &start,
			CheckoutAccessMethod: access, CheckinMode: mode, PrerequisiteJobID: prerequisite,
		}, manager, nil, status)
		if status != 201 {
			return job{}
		}
		return getScheduledJob(t, response)
	}
	serial := 0
	nextID := func() string {
		serial++
		return fmt.Sprintf("c1400000-0000-4000-8000-%012x", serial)
	}
	read := func(target job, actor string) job {
		t.Helper()
		return getScheduledJob(t, do("GET", jobs+"/"+target.ID, nil, actor, nil, 200))
	}
	work := func(target job, actor, method, suffix string, body any, status int) jobWork {
		t.Helper()
		response := do(method, jobs+"/"+target.ID+"/work"+suffix, body, actor, nil, status)
		var result jobWork
		if status == 200 {
			decodeSchedulingResponse(t, response, &result)
		}
		return result
	}
	step := func(target job, actor string, index, status int) jobWork {
		t.Helper()
		return work(target, actor, "POST", "", operationInput{ID: nextID(), Attempt: 1, Kind: "step", Step: &index}, status)
	}
	photo := evidenceJPEG(t, color.White)
	upload := func(target job, actor, operation string, index, status int) jobWork {
		t.Helper()
		path := fmt.Sprintf("/evidence/%s?attempt=1&step=%d", operation, index)
		return work(target, actor, "PUT", path, photo, status)
	}
	assertGate := func(target job, actor, state, visiblePrerequisite string) {
		t.Helper()
		record := read(target, actor)
		current := work(target, actor, "GET", "", nil, 200)
		gate := current.EntryGate
		if gate == nil || !reflect.DeepEqual(record.EntryGate, gate) || gate.Requirement != "cleaning" || gate.State != state {
			t.Fatalf("wanted %s cleaning gate, got job %+v and work %+v", state, record.EntryGate, gate)
		}
		if state == "blocked" && gate.ReleasedBy != nil ||
			state == "released" && (gate.ReleasedBy == nil || *gate.ReleasedBy != "verification") {
			t.Fatalf("unexpected release source: %+v", gate)
		}
		if visiblePrerequisite == "" && gate.PrerequisiteJobID != nil ||
			visiblePrerequisite != "" && (gate.PrerequisiteJobID == nil || *gate.PrerequisiteJobID != visiblePrerequisite) {
			t.Fatalf("unexpected prerequisite visibility: %+v", gate)
		}
	}

	checkout := schedule("Casa checkout before cleaning", casaID, "Mateo Cruz", checkoutVersion, "concierge", "", 201)
	for i, checklistStep := range checkout.Checklist.Steps {
		if len(checklistStep.RequiredEvidence) != 0 {
			upload(checkout, mateo, nextID(), i, 200)
		}
		step(checkout, mateo, i, 200)
	}
	cleaning := schedule("Clean Casa Maré", casaID, "Mateo Cruz", casaVersion, "", checkout.ID, 201)
	if gate := cleaning.EntryGate; gate == nil || gate.ReleasedBy == nil || *gate.ReleasedBy != "verification" {
		t.Fatalf("checkout did not release cleaning: %+v", gate)
	}
	checkin := schedule("Welcome the guest", casaID, "New Worker", checkinVersion, "", cleaning.ID, 201)
	schedule("Wrong property", villaID, "Lucía Vega", checkinVersion, "", cleaning.ID, 404)
	schedule("Wrong service", casaID, "Mateo Cruz", checkinVersion, "", checkout.ID, 404)
	assertGate(checkin, manager, "blocked", cleaning.ID)
	assertGate(checkin, otherCasaWorker, "blocked", "")
	step(checkin, otherCasaWorker, 0, 409)
	upload(checkin, otherCasaWorker, nextID(), 0, 409)
	do("GET", jobs+"/"+cleaning.ID, nil, otherCasaWorker, nil, 404)
	do("GET", jobs+"/"+checkin.ID, nil, lucia, nil, 404)

	do("POST", templates+"/"+casaVersion.TemplateID+"/versions", map[string]any{
		"previousVersion": 1, "steps": []checklistStep{{Title: "New cleaning steps", RequiredEvidence: []string{"photo"}}},
	}, manager, nil, 201)
	assigned := read(cleaning, mateo)
	if assigned.Checklist.ID != casaVersion.ID || assigned.Checklist.PropertyInstructions != instructions ||
		!reflect.DeepEqual(assigned.Checklist.Steps, casaSteps) || !reflect.DeepEqual(assigned.PickList, planned) {
		t.Fatalf("unexpected assigned cleaning checklist or pick list: %+v", assigned)
	}
	if len(assigned.LinkedCheckinJobs) != 0 {
		t.Fatal("cleaning worker received an unassigned check-in reference")
	}
	managerCleaning := read(cleaning, manager)
	if len(managerCleaning.LinkedCheckinJobs) != 1 || managerCleaning.LinkedCheckinJobs[0].ID != checkin.ID {
		t.Fatalf("manager could not follow the linked check-in: %+v", managerCleaning.LinkedCheckinJobs)
	}
	do("POST", jobs+"/"+cleaning.ID+"/supplies", map[string]any{
		"operationId": nextID(), "kind": "pickup", "picked": []int{2, 1},
	}, mateo, nil, 200)
	shortage := []supplyItem{{Name: "Towel", Quantity: 2, StorageLocation: planned[0].StorageLocation},
		{Name: "Toilet paper roll", Quantity: 2, StorageLocation: planned[1].StorageLocation}}
	if claims := work(cleaning, manager, "GET", "", nil, 200).Supplies.Claims; len(claims) != 1 ||
		!reflect.DeepEqual(claims[0].Items, shortage) {
		t.Fatalf("unexpected cleaning shortage: %+v", claims)
	}
	upload(cleaning, mateo, nextID(), 0, 200)
	step(cleaning, mateo, 0, 200)
	step(cleaning, mateo, 1, 409)
	assertGate(checkin, otherCasaWorker, "blocked", "")
	operation := nextID()
	bathroom := upload(cleaning, mateo, operation, 1, 200)
	bathroomRetry := upload(cleaning, mateo, operation, 1, 200)
	if len(bathroom.Evidence) != 2 || !reflect.DeepEqual(bathroom.Evidence, bathroomRetry.Evidence) {
		t.Fatalf("bathroom photo retry changed evidence: %+v", bathroomRetry.Evidence)
	}
	assertGate(checkin, otherCasaWorker, "blocked", "")
	for i := 1; i < len(casaSteps); i++ {
		if i > 1 {
			upload(cleaning, mateo, nextID(), i, 200)
		}
		step(cleaning, mateo, i, 200)
	}
	assertGate(checkin, manager, "released", cleaning.ID)
	assertGate(checkin, otherCasaWorker, "released", "")
	upload(checkin, otherCasaWorker, nextID(), 0, 200)
	step(checkin, otherCasaWorker, 0, 200)
	media := "/api/v1/media/" + bathroom.Evidence[1].MediaID
	do("GET", media, nil, mateo, nil, 200)
	do("GET", media, nil, lucia, nil, 404)

	villaSteps := []checklistStep{{Title: "Kitchen", RequiredEvidence: []string{"photo"}}, {Title: "Bedrooms", RequiredEvidence: []string{"photo"}}, {Title: "Bathrooms", RequiredEvidence: []string{"photo"}}, {Title: "Patio", RequiredEvidence: []string{"photo"}}, {Title: "Pool deck", RequiredEvidence: []string{"photo"}}}
	villaVersion := createTemplate("Villa Jacaranda cleaning", "Cleaning", villaSteps...)
	villaSettings := "/api/v1/properties/" + villaID + "/checklist-settings/cleaning"
	do("PUT", villaSettings, propertyChecklistSettings{EvidenceSteps: []checklistStep{
		{Title: "Photograph the exterior gate", RequiredEvidence: []string{"photo"}, PreEntry: true},
	}}, manager, nil, 200)
	villa := schedule("Standalone Villa cleaning", villaID, "Lucía Vega", villaVersion, "", "", 201)
	assigned = read(villa, lucia)
	if assigned.EntryGate != nil || assigned.Schedule == nil || !assigned.Schedule.AccessStart.Equal(start) ||
		!assigned.Schedule.AccessEnd.Equal(end) || !strings.Contains(assigned.AccessInstructions, "lockbox") ||
		!assigned.Checklist.Steps[0].PreEntry || !reflect.DeepEqual(assigned.Checklist.Steps[1:], villaSteps) {
		t.Fatalf("unexpected standalone cleaning plan: %+v", assigned)
	}
	step(villa, lucia, 1, 409)
	step(villa, lucia, 0, 409)
	exteriorID := nextID()
	exterior := upload(villa, lucia, exteriorID, 0, 200)
	for i := range assigned.Checklist.Steps {
		if i > 0 {
			upload(villa, lucia, nextID(), i, 200)
		}
		step(villa, lucia, i, 200)
	}
	replayed := upload(villa, lucia, exteriorID, 0, 200)
	if replayed.State != workCompleted || replayed.CompletedAt == nil || len(exterior.Evidence) != 1 ||
		len(replayed.Evidence) != len(assigned.Checklist.Steps) || !reflect.DeepEqual(exterior.Evidence[0], replayed.Evidence[0]) {
		t.Fatalf("unexpected completion or evidence after standalone cleaning replay: %+v", replayed)
	}
	do("GET", jobs+"/"+villa.ID, nil, mateo, nil, 404)
	do("GET", "/api/v1/media/"+exterior.Evidence[0].MediaID, nil, mateo, nil, 404)
	for actor, deniedID := range map[string]string{mateo: villa.ID, lucia: cleaning.ID} {
		var visible []job
		decodeSchedulingResponse(t, do("GET", jobs, nil, actor, nil, 200), &visible)
		if slices.ContainsFunc(visible, func(record job) bool { return record.ID == deniedID }) {
			t.Fatalf("worker saw an unrelated cleaning assignment %s", deniedID)
		}
	}

	blocked := schedule("Unverified cleaning", casaID, "Mateo Cruz", casaVersion, "", "", 201)
	waiting := schedule("Wait for cleaning verification", casaID, "Mateo Cruz", checkinVersion, "", blocked.ID, 201)
	work(blocked, mateo, "POST", "", operationInput{
		ID: nextID(), Attempt: 1, Kind: "block", Note: "Bathroom cannot be cleaned yet.",
	}, 200)
	work(blocked, manager, "POST", "", operationInput{
		ID: nextID(), Attempt: 1, Kind: exceptionRelease, Note: "Ready for guest entry.",
	}, 409)
	resolved := work(blocked, manager, "POST", "", operationInput{
		ID: nextID(), Attempt: 1, Kind: "exception", Note: "Repairs are scheduled separately.",
	}, 200)
	if resolved.State != workException || resolved.CompletedAt != nil {
		t.Fatalf("cleaning exception became verified completion: %+v", resolved)
	}
	assertGate(waiting, mateo, "blocked", blocked.ID)
}
