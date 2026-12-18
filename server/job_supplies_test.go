package main

import (
	"fmt"
	"net/http/httptest"
	"reflect"
	"testing"
)

func verifyJobSupplies(t *testing.T,
	do func(string, string, any, string, map[string]string, int) *httptest.ResponseRecorder,
	manager, worker, owner, otherWorker string,
) {
	t.Helper()
	const jobsPath = "/api/v1/jobs"
	settingsPath := "/api/v1/properties/" + casaID + "/checklist-settings/supply_check"
	planned := []supplyItem{
		{Name: "Towel", Quantity: 3, StorageLocation: "Linen cabinet"},
		{Name: "Toilet roll", Quantity: 2, StorageLocation: "Hall closet"},
	}
	do("PUT", settingsPath, map[string]any{"supplies": planned}, worker, nil, 403)
	do("PUT", settingsPath, map[string]any{"supplies": []supplyItem{{Name: "Towel", Quantity: 1}}}, manager, nil, 400)
	do("PUT", settingsPath, map[string]any{"supplies": planned}, manager, nil, 200)
	// Clients that omit the supplies field must not clear the manager's configuration.
	do("PUT", settingsPath, map[string]any{"instructions": "Ask for the closet key."}, manager, nil, 200)
	var template checklistVersion
	decodeSchedulingResponse(t, do("POST", "/api/v1/checklist-templates", map[string]any{
		"title": "Supply verification", "serviceType": "supply_check", "steps": []checklistStep{{Title: "Clean kitchen"}},
	}, manager, nil, 201), &template)
	var workers []struct{ ID, Name string }
	decodeSchedulingResponse(t, do("GET", "/api/v1/properties/"+casaID+"/workers", nil, manager, nil, 200), &workers)
	workerID := ""
	for _, candidate := range workers {
		if candidate.Name == "Mateo Cruz" {
			workerID = candidate.ID
		}
	}
	if workerID == "" {
		t.Fatal("did not find the fixture worker")
	}
	draft := map[string]any{
		"title": "Supply verification", "propertyId": casaID, "workerId": workerID, "checklistVersionId": template.ID,
		"accessStart": "2026-12-21T09:00:00-04:00", "accessEnd": "2026-12-21T11:00:00-04:00",
		"scheduledAt": "2026-12-21T09:30:00-04:00",
	}
	assigned := getScheduledJob(t, do("POST", jobsPath, draft, manager, nil, 201))
	changed := []supplyItem{{Name: "Shampoo", Quantity: 4, StorageLocation: "Supply room"}}
	do("PUT", settingsPath, map[string]any{"supplies": changed}, manager, nil, 200)
	jobPath := jobsPath + "/" + assigned.ID
	if actual := getScheduledJob(t, do("GET", jobPath, nil, worker, nil, 200)).PickList; !reflect.DeepEqual(actual, planned) {
		t.Fatalf("stored pick list = %+v, want %+v", actual, planned)
	}

	operationID := func(n int) string { return fmt.Sprintf("e9400000-0000-4000-8000-%012x", n) }
	send := func(n int, kind, actor string, fields map[string]any, code int) jobWork {
		t.Helper()
		if fields == nil {
			fields = map[string]any{}
		}
		fields["operationId"], fields["kind"] = operationID(n), kind
		response := do("POST", jobPath+"/supplies", fields, actor, nil, code)
		var work jobWork
		if code == 200 {
			decodeSchedulingResponse(t, response, &work)
		}
		return work
	}
	pickup := map[string]any{"picked": []int{2, 0}}
	send(1, "pickup", otherWorker, pickup, 404)
	send(1, "pickup", manager, pickup, 403)
	send(1, "pickup", worker, map[string]any{"picked": []any{nil, 0}}, 400)
	send(1, "pickup", worker, map[string]any{"picked": []int{4, 0}}, 409)
	first := send(1, "pickup", worker, pickup, 200).Supplies
	replay := send(1, "pickup", worker, pickup, 200).Supplies
	send(1, "pickup", worker, map[string]any{"picked": []int{1, 0}}, 409)
	send(2, "pickup", worker, pickup, 409)
	if !reflect.DeepEqual(first, replay) || first.Pickup == nil || !reflect.DeepEqual(first.Pickup.Picked, []int{2, 0}) ||
		len(first.Claims) != 1 || !reflect.DeepEqual(first.Claims[0].Items, []supplyItem{
		{Name: "Towel", Quantity: 1, StorageLocation: "Linen cabinet"}, planned[1],
	}) {
		t.Fatalf("unexpected pickup, shortage claim, or replay: %+v / %+v", first, replay)
	}

	workPath := jobPath + "/work"
	do("POST", workPath, operationInput{ID: operationID(3), Attempt: 1, Kind: "flag", Note: "Check layout."}, worker, nil, 200)
	do("POST", workPath, operationInput{ID: operationID(4), Attempt: 1, Kind: "rework", Note: "Repeat checklist."}, manager, nil, 200)
	step := 0
	do("POST", workPath, operationInput{ID: operationID(5), Attempt: 2, Kind: "step", Step: &step}, worker, nil, 200)
	request := send(6, "service", worker, map[string]any{"note": "Clean the balcony."}, 200)
	if request.Attempt != 2 || request.State != workCompleted || len(request.Supplies.Claims) != 2 {
		t.Fatalf("claim submitted after completed rework: %+v", request)
	}
	claimID := request.Supplies.Claims[1].ID
	if got := getScheduledJob(t, do("GET", jobPath, nil, manager, nil, 200)).OpenClaims; got != 2 {
		t.Fatalf("manager open claim count = %d", got)
	}
	var ownerWork jobWork
	decodeSchedulingResponse(t, do("GET", workPath, nil, owner, nil, 200), &ownerWork)
	if len(ownerWork.Supplies.Claims) != 0 {
		t.Fatal("owner saw worker claims")
	}

	resolved := send(7, "resolve", manager, map[string]any{
		"claimId": first.Claims[0].ID, "note": "Move extra linen from the laundry.",
	}, 200).Supplies.Claims[0]
	if resolved.Resolution != "resolved" || resolved.ResolvedBy == "" || resolved.ResolvedAt == nil ||
		resolved.ResolutionNote != "Move extra linen from the laundry." {
		t.Fatalf("unexpected direct resolution: %+v", resolved)
	}

	draft["title"], draft["sourceClaimId"], draft["propertyId"] = "Balcony follow-up", claimID, villaID
	do("POST", jobsPath, draft, manager, nil, 404)
	draft["propertyId"], draft["workerId"] = casaID, villaID
	do("POST", jobsPath, draft, manager, nil, 404)
	draft["workerId"] = workerID
	followUp := getScheduledJob(t, do("POST", jobsPath, draft, manager, nil, 201))
	if followUp.SourceClaimID == nil || *followUp.SourceClaimID != claimID ||
		followUp.SourceClaimJobID == nil || *followUp.SourceClaimJobID != assigned.ID ||
		!reflect.DeepEqual(followUp.PickList, changed) {
		t.Fatalf("missing follow-up link or latest supply configuration: %+v", followUp)
	}
	do("POST", jobsPath, draft, manager, nil, 409)
	var finished jobWork
	decodeSchedulingResponse(t, do("GET", workPath, nil, manager, nil, 200), &finished)
	if got := finished.Supplies.Claims[1]; got.Resolution != "follow_up" || got.FollowUpJobID != followUp.ID {
		t.Fatalf("missing link to created follow-up: %+v", got)
	}
	if got := getScheduledJob(t, do("GET", jobPath, nil, manager, nil, 200)).OpenClaims; got != 0 {
		t.Fatalf("manager open claim count after outcomes = %d", got)
	}

	var legacy jobWork
	decodeSchedulingResponse(t, do("POST", jobsPath+"/"+casaJob+"/supplies", map[string]any{
		"operationId": operationID(8), "kind": "supplies",
		"items": []supplyItem{{Name: "Soap", Quantity: 2}, {Name: "Shampoo", Quantity: 1}},
	}, worker, nil, 200), &legacy)
	if legacy.Supplies.Pickup != nil || len(legacy.Supplies.Claims) != 1 || len(legacy.Supplies.Claims[0].Items) != 2 {
		t.Fatalf("legacy job could not record a structured supply claim: %+v", legacy.Supplies)
	}
}
