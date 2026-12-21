package main

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func verifyScheduling(t *testing.T,
	do func(string, string, any, string, map[string]string, int) *httptest.ResponseRecorder,
	manager, limitedManager, worker, owner, unassigned, otherWorker string,
) {
	t.Helper()
	const templatesPath = "/api/v1/checklist-templates"
	const jobsPath = "/api/v1/jobs"
	settingsPath := "/api/v1/properties/" + casaID + "/checklist-settings/cleaning"
	workersPath := "/api/v1/properties/" + casaID + "/workers"
	steps := []checklistStep{{Title: "Kitchen", Instructions: "Wipe the counter.", RequiredEvidence: []string{"photo"}}, {Title: "Balcony", RequiredEvidence: []string{"photo"}}}
	body := map[string]any{"title": "Turnover cleaning", "serviceType": "Cleaning", "steps": steps}
	do("POST", templatesPath, body, owner, nil, 403)
	do("GET", templatesPath, nil, worker, nil, 403)
	for _, bad := range [][]string{nil, {}, {"photo", "video"}, {"video", "photo"}, {"video", "video"}, {"audio"}} {
		invalid := []checklistStep{{Title: "Invalid", RequiredEvidence: bad}}
		do("POST", templatesPath, map[string]any{"title": "Invalid", "serviceType": "Cleaning", "steps": invalid}, manager, nil, 400)
		do("PUT", settingsPath, map[string]any{"evidenceSteps": invalid}, manager, nil, 400)
	}
	result := do("POST", templatesPath, body, manager, nil, 201)
	var v1 checklistVersion
	decodeSchedulingResponse(t, result, &v1)
	if v1.Version != 1 || v1.Service != "cleaning" || !reflect.DeepEqual(v1.Steps, steps) {
		t.Fatalf("unexpected version 1: %+v", v1)
	}
	var limitedTemplates []checklistVersion
	decodeSchedulingResponse(t, do("GET", templatesPath, nil, limitedManager, nil, 200), &limitedTemplates)
	if len(limitedTemplates) != 0 {
		t.Fatal("manager saw another manager's reusable templates")
	}

	entry := "Collect the key from the concierge."
	original := propertyChecklistSettings{AccessInstructions: &entry, Instructions: "Ask the concierge for the supply key.", ProblemSpots: []string{"Balcony drain"},
		Fulfillment: &fulfillmentPolicy{Mode: "storage_only"}}
	do("PUT", settingsPath, original, worker, nil, 403)
	do("PUT", "/api/v1/properties/"+villaID+"/checklist-settings/cleaning", original, limitedManager, nil, 404)
	do("PUT", settingsPath, original, manager, nil, 200)
	var settings propertyChecklistSettings
	decodeSchedulingResponse(t, do("GET", settingsPath, nil, limitedManager, nil, 200), &settings)
	if !reflect.DeepEqual(settings, original) {
		t.Fatalf("shared property instructions = %+v, want %+v", settings, original)
	}

	var workers []struct{ ID, Name string }
	decodeSchedulingResponse(t, do("GET", workersPath, nil, manager, nil, 200), &workers)
	var mateoID string
	for _, candidate := range workers {
		switch candidate.Name {
		case "Mateo Cruz":
			mateoID = candidate.ID
		case "New Worker":
		default:
			t.Fatalf("unexpected worker option: %+v", candidate)
		}
	}
	if mateoID == "" {
		t.Fatal("the assigned property worker was not offered")
	}
	do("GET", workersPath, nil, owner, nil, 403)

	legacy := getScheduledJob(t, do("GET", jobsPath+"/"+casaJob, nil, worker, nil, 200))
	if legacy.Schedule != nil || legacy.Checklist != nil {
		t.Fatal("an existing job gained synthetic scheduling data")
	}
	input := map[string]any{
		"title": "Apartment turnover", "propertyId": casaID, "workerId": mateoID, "checklistVersionId": v1.ID,
		"accessStart": "2026-12-21T09:00:00-04:00", "accessEnd": "2026-12-21T11:00:00-04:00",
		"scheduledAt": "2026-12-21T09:30:00-04:00",
	}
	do("POST", jobsPath, input, worker, nil, 403)
	do("POST", jobsPath, input, limitedManager, nil, 404)
	input["propertyId"] = villaID
	do("POST", jobsPath, input, limitedManager, nil, 404)
	do("POST", jobsPath, input, manager, nil, 404)
	input["propertyId"] = casaID
	input["scheduledAt"] = input["accessEnd"]
	do("POST", jobsPath, input, manager, nil, 400)
	input["scheduledAt"] = "2026-12-21T09:30:00-04:00"
	manual := getScheduledJob(t, do("POST", jobsPath, input, manager, nil, 201))
	if manual.Schedule == nil || !manual.Schedule.AccessStart.Equal(time.Date(2026, 12, 21, 13, 0, 0, 0, time.UTC)) ||
		manual.Schedule.ScheduledAt == nil || !manual.Schedule.ScheduledAt.Equal(time.Date(2026, 12, 21, 13, 30, 0, 0, time.UTC)) ||
		manual.Schedule.DueAt != nil {
		t.Fatalf("manual scheduling result: %+v", manual.Schedule)
	}
	if manual.Checklist == nil || manual.Checklist.ID != v1.ID || manual.Checklist.Version != 1 ||
		manual.Checklist.PropertyInstructions != original.Instructions || !reflect.DeepEqual(manual.Checklist.ProblemSpots, original.ProblemSpots) {
		t.Fatalf("assigned checklist = %+v", manual.Checklist)
	}
	var workerJobs []job
	decodeSchedulingResponse(t, do("GET", jobsPath, nil, worker, nil, 200), &workerJobs)
	if len(workerJobs) != 2 || workerJobs[1].ID != manual.ID && workerJobs[0].ID != manual.ID {
		t.Fatalf("worker jobs = %+v", workerJobs)
	}
	do("GET", jobsPath+"/"+manual.ID, nil, owner, nil, 200)
	do("GET", jobsPath+"/"+manual.ID, nil, unassigned, nil, 404)
	do("GET", jobsPath+"/"+manual.ID, nil, otherWorker, nil, 404)

	versionPath := templatesPath + "/" + v1.TemplateID + "/versions"
	versionInput := map[string]any{"previousVersion": 1, "steps": []checklistStep{{Title: "New kitchen instructions", RequiredEvidence: []string{"photo"}}}}
	do("POST", versionPath, versionInput, limitedManager, nil, 404)
	var v2 checklistVersion
	decodeSchedulingResponse(t, do("POST", versionPath, versionInput, manager, nil, 201), &v2)
	do("POST", versionPath, versionInput, manager, nil, 409)
	if v2.Version != 2 || v1.ID == v2.ID {
		t.Fatalf("unexpected version 2: %+v", v2)
	}
	updatedEntry := "Use the lockbox by the gate."
	changed := propertyChecklistSettings{AccessInstructions: &updatedEntry, Instructions: "Call the manager for access."}
	do("PUT", settingsPath, changed, manager, nil, 200)
	existing := getScheduledJob(t, do("GET", jobsPath+"/"+manual.ID, nil, worker, nil, 200))
	if !reflect.DeepEqual(existing.Checklist, manual.Checklist) || existing.AccessInstructions != entry {
		t.Fatalf("old job checklist changed after publication: %+v", existing.Checklist)
	}

	input["checklistVersionId"] = v2.ID
	input["guestArrivalAt"] = "2026-12-21T12:30:00-04:00"
	input["leadMinutes"] = 120
	do("POST", jobsPath, input, manager, nil, 400)
	delete(input, "scheduledAt")
	relative := getScheduledJob(t, do("POST", jobsPath, input, manager, nil, 201))
	if relative.AccessInstructions != updatedEntry {
		t.Fatalf("new job did not receive the updated entry instructions: %q", relative.AccessInstructions)
	}
	if relative.Schedule == nil || relative.Schedule.ScheduledAt != nil || relative.Schedule.DueAt == nil ||
		!relative.Schedule.DueAt.Equal(time.Date(2026, 12, 21, 14, 30, 0, 0, time.UTC)) {
		t.Fatalf("relative scheduling result: %+v", relative.Schedule)
	}
	if relative.Checklist == nil || relative.Checklist.Version != v2.Version ||
		relative.Checklist.PropertyInstructions != changed.Instructions || len(relative.Checklist.ProblemSpots) != 0 {
		t.Fatalf("new job does not have the updated checklist and property settings: %+v", relative.Checklist)
	}
}

func getScheduledJob(t *testing.T, response *httptest.ResponseRecorder) job {
	t.Helper()
	var result job
	decodeSchedulingResponse(t, response, &result)
	return result
}

func decodeSchedulingResponse(t *testing.T, response *httptest.ResponseRecorder, value any) {
	t.Helper()
	if err := json.NewDecoder(response.Body).Decode(value); err != nil {
		t.Fatal(err)
	}
}
