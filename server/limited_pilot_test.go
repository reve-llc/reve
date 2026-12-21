package main

import (
	"bytes"
	"fmt"
	"image/color"
	"io"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"
	"testing/iotest"
	"time"
)

func TestLimitedPilot(t *testing.T) {
	db := workspaceTestDatabase(t)
	password := token()
	if err := migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if err := seed(t.Context(), db, password); err != nil {
		t.Fatal(err)
	}
	handler := (&app{db: db, objects: &testStore{}}).handler()
	do := workspaceTestRequester(t, handler)
	signIn := workspaceTestSignIn(t, do, password)
	manager, mateo := signIn("manager@example.test"), signIn("mateo@example.test")
	lucia, elena := signIn("lucia@example.test"), signIn("elena@example.test")
	owner := do("POST", "/api/v1/session", map[string]string{
		"email": "ines@example.test", "password": password,
	}, "", nil, 201).Result().Cookies()
	if len(owner) != 1 || !owner[0].Secure || !owner[0].HttpOnly {
		t.Fatal("pilot browser session must use a secure HttpOnly cookie")
	}
	ownerHeaders := map[string]string{"Cookie": owner[0].Name + "=" + owner[0].Value}

	const (
		jobs     = "/api/v1/jobs"
		casa     = "/api/v1/properties/" + casaID
		inbox    = "/api/v1/notifications"
		requests = "/api/v1/spending-requests"
	)
	operation := 0
	nextID := func() string {
		operation++
		return fmt.Sprintf("ca100000-0000-4000-8000-%012x", operation)
	}
	template := func(title, service string, steps ...checklistStep) checklistVersion {
		t.Helper()
		var version checklistVersion
		decodeSchedulingResponse(t, do("POST", "/api/v1/checklist-templates", map[string]any{
			"title": title, "serviceType": service, "steps": steps,
		}, manager, nil, 201), &version)
		return version
	}
	workerID := func(property, name string) string {
		t.Helper()
		var workers []struct{ ID, Name string }
		decodeSchedulingResponse(t, do("GET", "/api/v1/properties/"+property+"/workers", nil, manager, nil, 200), &workers)
		for _, worker := range workers {
			if worker.Name == name {
				return worker.ID
			}
		}
		t.Fatalf("missing pilot worker %q", name)
		return ""
	}
	casaWorker, villaWorker := workerID(casaID, "Mateo Cruz"), workerID(villaID, "Lucía Vega")
	start := time.Date(2027, 2, 13, 13, 0, 0, 0, time.UTC)
	plan := func(title, property, worker string, version checklistVersion) scheduleJobRequest {
		return scheduleJobRequest{
			Title: title, PropertyID: property, WorkerID: worker, ChecklistVersionID: version.ID,
			AccessStart: start, AccessEnd: start.Add(2 * time.Hour), ScheduledAt: &start,
		}
	}
	assign := func(draft scheduleJobRequest) job {
		t.Helper()
		return getScheduledJob(t, do("POST", jobs, draft, manager, nil, 201))
	}
	workPath := func(target job) string { return jobs + "/" + target.ID + "/work" }
	work := func(target job, actor string) jobWork {
		t.Helper()
		var current jobWork
		decodeSchedulingResponse(t, do("GET", workPath(target), nil, actor, nil, 200), &current)
		return current
	}
	step := func(target job, actor string, input operationInput) jobWork {
		t.Helper()
		var current jobWork
		decodeSchedulingResponse(t, do("POST", workPath(target), input, actor, nil, 200), &current)
		return current
	}
	action := func(index int) operationInput {
		return operationInput{ID: nextID(), Attempt: 1, Kind: "step", Step: &index}
	}
	evidencePath := func(target job, index int) string {
		return fmt.Sprintf("%s/evidence/%s?attempt=1&step=%d", workPath(target), nextID(), index)
	}
	photo := evidenceJPEG(t, color.White)
	finish := func(target job, actor string) jobWork {
		t.Helper()
		var latest jobWork
		for index, assigned := range target.Checklist.Steps {
			if len(assigned.RequiredEvidence) != 0 {
				do("PUT", evidencePath(target, index), photo, actor, nil, 200)
			}
			latest = step(target, actor, action(index))
		}
		if latest.State != workCompleted {
			t.Fatalf("pilot assignment %q did not complete: %+v", target.Title, latest)
		}
		return latest
	}
	alerts := func(actor string, headers map[string]string, kind string) []notification {
		t.Helper()
		var items []notification
		decodeSchedulingResponse(t, do("GET", inbox, nil, actor, headers, 200), &items)
		return slices.DeleteFunc(items, func(item notification) bool { return item.Kind != kind })
	}

	// The owner subscribes only to confirmed cleaning and recorded income.
	do("PUT", casa+"/notification-preferences", map[string]any{
		"incomeEnabled": true, "serviceMode": "selected", "serviceTypes": []string{"cleaning"},
	}, "", ownerHeaders, 200)
	do("PUT", casa+"/checklist-settings/cleaning", propertyChecklistSettings{
		Supplies: []supplyItem{
			{Name: "Towel", Quantity: 4, StorageLocation: "Hall cupboard"},
			{Name: "Toilet paper roll", Quantity: 3, StorageLocation: "Bathroom cabinet"},
		},
	}, manager, nil, 200)

	checkoutPlan := plan("Pilot Casa checkout", casaID, casaWorker,
		template("Pilot checkout", "guest_checkout", checklistStep{Title: "Close the door", RequiredEvidence: []string{"photo"}}))
	checkoutPlan.CheckoutAccessMethod = "concierge"
	checkout := assign(checkoutPlan)
	cleaningPlan := plan("Pilot Casa cleaning", casaID, casaWorker,
		template("Pilot cleaning", "cleaning",
			checklistStep{Title: "Photograph the bathroom", RequiredEvidence: []string{"photo"}},
			checklistStep{Title: "Inspect the prepared rooms", RequiredEvidence: []string{"photo"}}))
	cleaningPlan.PrerequisiteJobID = checkout.ID
	cleaning := assign(cleaningPlan)
	checkinPlan := plan("Pilot Casa check-in", casaID, casaWorker,
		template("Pilot check-in", "guest_checkin", checklistStep{Title: "Inspect the entrance", RequiredEvidence: []string{"photo"}}))
	checkinPlan.CheckinMode, checkinPlan.PrerequisiteJobID = "staffed", cleaning.ID
	checkin := assign(checkinPlan)
	villa := assign(plan("Pilot Villa inspection", villaID, villaWorker,
		template("Pilot inspection", "pilot_inspection",
			checklistStep{Title: "Photograph the prepared entrance", RequiredEvidence: []string{"photo"}})))

	do("POST", workPath(cleaning), action(0), mateo, nil, 409)
	finish(checkout, mateo)
	villaWork := finish(villa, lucia)
	do("GET", jobs+"/"+cleaning.ID, nil, lucia, nil, 404)
	do("GET", jobs+"/"+villa.ID, nil, mateo, nil, 404)
	do("GET", jobs+"/"+villa.ID, nil, "", ownerHeaders, 404)
	do("GET", jobs+"/"+cleaning.ID, nil, elena, nil, 404)

	// A retry after an interrupted request uses the same evidence operation.
	upload := evidencePath(cleaning, 0)
	interrupted := httptest.NewRequest("PUT", upload, io.MultiReader(
		bytes.NewReader(photo[:len(photo)/2]), iotest.ErrReader(io.ErrUnexpectedEOF)))
	interrupted.Header.Set("Authorization", "Bearer "+mateo)
	failed := httptest.NewRecorder()
	handler.ServeHTTP(failed, interrupted)
	if failed.Code < 400 || len(work(cleaning, mateo).Evidence) != 0 {
		t.Fatal("interrupted upload accepted evidence")
	}
	if got := alerts("", ownerHeaders, "service_completed"); len(got) != 0 {
		t.Fatalf("incomplete cleaning produced an alert: %+v", got)
	}
	firstStep := action(0)
	do("POST", workPath(cleaning), firstStep, mateo, nil, 409)
	var photographed jobWork
	decodeSchedulingResponse(t, do("PUT", upload, photo, mateo, nil, 200), &photographed)
	if len(photographed.Evidence) != 1 {
		t.Fatalf("retried upload evidence = %+v", photographed.Evidence)
	}
	var photoReplay jobWork
	decodeSchedulingResponse(t, do("PUT", upload, photo, mateo, nil, 200), &photoReplay)
	if !reflect.DeepEqual(photoReplay.Evidence, photographed.Evidence) {
		t.Fatal("evidence replay changed the accepted photo")
	}
	step(cleaning, mateo, firstStep)
	do("POST", workPath(checkin), action(0), mateo, nil, 409)
	if got := alerts("", ownerHeaders, "service_completed"); len(got) != 0 {
		t.Fatalf("photo without the final checklist step produced an alert: %+v", got)
	}

	supplies := jobs + "/" + cleaning.ID + "/supplies"
	pickup := map[string]any{"operationId": nextID(), "kind": "pickup", "picked": []int{2, 1}}
	var shortage jobWork
	decodeSchedulingResponse(t, do("POST", supplies, pickup, mateo, nil, 200), &shortage)
	if claims := shortage.Supplies.Claims; len(claims) != 1 || !reflect.DeepEqual(claims[0].Items, []supplyItem{
		{Name: "Towel", Quantity: 2, StorageLocation: "Hall cupboard"},
		{Name: "Toilet paper roll", Quantity: 2, StorageLocation: "Bathroom cabinet"},
	}) {
		t.Fatalf("unexpected shortage claim: %+v", claims)
	}
	do("POST", supplies, pickup, mateo, nil, 200)
	var requested jobWork
	decodeSchedulingResponse(t, do("POST", supplies, map[string]any{
		"operationId": nextID(), "kind": "service", "note": "Inspect the balcony drain.",
	}, mateo, nil, 200), &requested)
	var serviceClaim workerClaim
	for _, claim := range requested.Supplies.Claims {
		if claim.Kind == "service" {
			serviceClaim = claim
		}
	}
	followUpPlan := plan("Pilot balcony drain follow-up", casaID, casaWorker,
		template("Pilot follow-up", "maintenance", checklistStep{Title: "Inspect the balcony drain", RequiredEvidence: []string{"photo"}}))
	followUpPlan.SourceClaimID = serviceClaim.ID
	followUp := assign(followUpPlan)
	do("POST", jobs, followUpPlan, manager, nil, 409)
	if followUp.SourceClaimID == nil || *followUp.SourceClaimID != serviceClaim.ID ||
		followUp.SourceClaimJobID == nil || *followUp.SourceClaimJobID != cleaning.ID {
		t.Fatalf("follow-up lost its source claim or job: %+v", followUp)
	}

	for _, rule := range []approvalRuleDraft{
		{Currency: "DOP", Limit: "100"},
		{Currency: "DOP", Category: "Supplies", Limit: "70"},
		{Currency: "DOP", Category: "Maintenance", Limit: "150"},
	} {
		do("PUT", casa+"/approval-rules", rule, "", ownerHeaders, 200)
	}
	shortageDraft := spendingDraft{
		OperationID: nextID(), PropertyID: casaID, SourceClaimID: shortage.Supplies.Claims[0].ID,
		Category: "Supplies", Amount: "70", Currency: "DOP", Reason: "Replace the missing guest supplies.",
	}
	var equal, replay spendingRequest
	decodeSchedulingResponse(t, do("POST", requests, shortageDraft, manager, nil, 201), &equal)
	decodeSchedulingResponse(t, do("POST", requests, shortageDraft, manager, nil, 200), &replay)
	if !reflect.DeepEqual(equal, replay) || equal.Status != "pending" || equal.JobID != cleaning.ID ||
		equal.SourceClaimID != shortageDraft.SourceClaimID || equal.ApprovalEvaluation == nil ||
		equal.ApprovalEvaluation.Limit != "70.00" {
		t.Fatalf("equal category threshold or retry produced %+v", equal)
	}
	for _, test := range []struct{ category, amount, status, limit string }{
		{"Supplies", "69.99", "approved", "70.00"},
		{"Supplies", "85", "pending", "70.00"},
		{"Maintenance", "125", "approved", "150.00"},
		{"Equipment", "100", "pending", "100.00"},
	} {
		var saved spendingRequest
		decodeSchedulingResponse(t, do("POST", requests, spendingDraft{
			OperationID: nextID(), PropertyID: casaID, JobID: followUp.ID, Category: test.category,
			Amount: test.amount, Currency: "DOP", Reason: "Verify pilot approval limits.",
		}, manager, nil, 201), &saved)
		if saved.Status != test.status || saved.ApprovalEvaluation == nil || saved.ApprovalEvaluation.Limit != test.limit {
			t.Fatalf("pilot %s %s approval = %+v, want %s at %s", test.category, test.amount, saved, test.status, test.limit)
		}
	}
	decision := spendingDecision{OperationID: nextID(), Decision: "approved", Note: "Replace the missing supplies."}
	approvalPath := requests + "/" + equal.ID + "/decision"
	var approved, approvedReplay spendingRequest
	decodeSchedulingResponse(t, do("POST", approvalPath, decision, "", ownerHeaders, 200), &approved)
	decodeSchedulingResponse(t, do("POST", approvalPath, decision, "", ownerHeaders, 200), &approvedReplay)
	if approved.Status != "approved" || len(approved.History) != 2 || !reflect.DeepEqual(approved, approvedReplay) {
		t.Fatalf("owner approval or replay is invalid: %+v", approved)
	}
	do("GET", requests+"/"+approved.ID, nil, elena, nil, 404)
	do("GET", requests+"/"+approved.ID, nil, mateo, nil, 404)

	do("PUT", evidencePath(cleaning, 1), photo, mateo, nil, 200)
	final := action(1)
	if finished := step(cleaning, mateo, final); finished.State != workCompleted || len(finished.Evidence) != 2 {
		t.Fatalf("resumed cleaning did not finish with one photo per step: %+v", finished)
	}
	step(cleaning, mateo, final)
	serviceAlerts := alerts("", ownerHeaders, "service_completed")
	if len(serviceAlerts) != 1 || serviceAlerts[0].RecordID != cleaning.ID {
		t.Fatalf("owner service alert did not identify verified cleaning once: %+v", serviceAlerts)
	}
	alertPath := inbox + "/" + serviceAlerts[0].ID
	do("GET", alertPath, nil, "", ownerHeaders, 200)
	do("PUT", alertPath+"/read", nil, "", ownerHeaders, 204)
	do("GET", jobs+"/"+serviceAlerts[0].RecordID, nil, "", ownerHeaders, 200)
	if result := finish(checkin, mateo); result.CheckinOutcome == nil || *result.CheckinOutcome != "staffed_handoff" {
		t.Fatalf("check-in did not record handoff: %+v", result)
	}
	if got := alerts(elena, nil, "service_completed"); len(got) != 0 {
		t.Fatalf("Villa owner saw a service alert: %+v", got)
	}
	if got := alerts("", ownerHeaders, "income_received"); len(got) != 0 {
		t.Fatalf("income alert appeared before receipt: %+v", got)
	}
	var receipt incomeReceipt
	income := incomeDraft{OperationID: nextID(), receiptValues: receiptValues{
		Amount: "125.00", Currency: "DOP", ReceivedDate: "2027-02-13", Reference: "Pilot bank receipt",
	}}
	decodeSchedulingResponse(t, do("POST", casa+"/income-receipts", income, manager, nil, 201), &receipt)
	do("POST", casa+"/income-receipts", income, manager, nil, 200)
	incomeAlerts := alerts("", ownerHeaders, "income_received")
	if len(incomeAlerts) != 1 || incomeAlerts[0].RecordID != receipt.ID || len(alerts(elena, nil, "income_received")) != 0 {
		t.Fatalf("income receipt did not create one scoped alert: %+v", incomeAlerts)
	}
	do("GET", "/api/v1/income-receipts/"+receipt.ID, nil, elena, nil, 404)

	// Use the same records from both the bearer and browser-cookie histories.
	claimRef := chatReferenceInput{Kind: "claim", ID: shortageDraft.SourceClaimID}
	spendingRef := chatReferenceInput{Kind: "spending", ID: approved.ID}
	open := func(scope string, reference chatReferenceInput, actor string, headers map[string]string) chatTarget {
		t.Helper()
		var result chatTarget
		decodeSchedulingResponse(t, do("POST", "/api/v1/conversations", map[string]any{
			"scope": scope, "reference": reference,
		}, actor, headers, 200), &result)
		return result
	}
	workerChat := open("job", claimRef, mateo, nil)
	ownerChat := open("property", spendingRef, "", ownerHeaders)
	workerMessages := "/api/v1/conversations/" + workerChat.Conversation.ID + "/messages"
	ownerMessages := "/api/v1/conversations/" + ownerChat.Conversation.ID + "/messages"
	do("POST", workerMessages, chatDraft{
		OperationID: nextID(), Text: "Supplies are missing.", Reference: &claimRef,
	}, mateo, nil, 201)
	reply := chatDraft{OperationID: nextID(), Text: "The replacement is approved.", Reference: &spendingRef}
	do("POST", ownerMessages, reply, manager, nil, 201)
	do("POST", ownerMessages, reply, manager, nil, 200)
	do("POST", ownerMessages, chatDraft{
		OperationID: nextID(), Text: "I can see the approved request.", Reference: &spendingRef,
	}, "", ownerHeaders, 201)
	var ownerHistory, workerHistory chatPage
	decodeSchedulingResponse(t, do("GET", ownerMessages, nil, "", ownerHeaders, 200), &ownerHistory)
	decodeSchedulingResponse(t, do("GET", workerMessages, nil, manager, nil, 200), &workerHistory)
	if len(ownerHistory.Messages) != 2 || ownerHistory.Messages[0].Reference == nil ||
		ownerHistory.Messages[0].Reference.ID != approved.ID ||
		ownerHistory.Messages[0].AuthorID == ownerHistory.Messages[1].AuthorID || len(workerHistory.Messages) != 1 ||
		workerHistory.Messages[0].Reference == nil || workerHistory.Messages[0].Reference.ID != claimRef.ID {
		t.Fatalf("chat did not preserve the related records: owner=%+v worker=%+v", ownerHistory, workerHistory)
	}
	do("GET", workerMessages, nil, "", ownerHeaders, 404)
	do("GET", workerMessages, nil, lucia, nil, 404)
	do("GET", ownerMessages, nil, elena, nil, 404)
	do("GET", alertPath, nil, elena, nil, 404)

	casaMedia := "/api/v1/media/" + photographed.Evidence[0].MediaID
	villaMedia := "/api/v1/media/" + villaWork.Evidence[0].MediaID
	do("GET", casaMedia, nil, lucia, nil, 404)
	do("GET", casaMedia, nil, elena, nil, 404)
	do("GET", villaMedia, nil, mateo, nil, 404)
	do("GET", villaMedia, nil, "", ownerHeaders, 404)
	if saved := do("GET", casaMedia, nil, "", ownerHeaders, 200).Body.Bytes(); !bytes.Equal(saved, photo) {
		t.Fatal("owner did not receive the verified bathroom photo")
	}
	do("GET", villaMedia, nil, elena, nil, 200)
}
