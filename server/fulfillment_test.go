package main

import (
	"bytes"
	"fmt"
	"image/color"
	"net/url"
	"reflect"
	"testing"
)

func TestPropertyFulfillmentPilot(t *testing.T) {
	db := workspaceTestDatabase(t)
	if err := migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	password := token()
	if err := seed(t.Context(), db, password); err != nil {
		t.Fatal(err)
	}
	// Both fixture workers can be assigned at Casa Maré, so follow-up scope is exercised.
	if _, err := db.Exec(t.Context(), `INSERT INTO property_members(property_id,user_id)
		SELECT $1,id FROM users WHERE email='lucia@example.test'`, casaID); err != nil {
		t.Fatal(err)
	}
	objects := &interleavedStore{testStore: &testStore{}}
	server := &app{db: db, objects: objects, localHTTP: true}
	do := workspaceTestRequester(t, server.handler())
	signIn := workspaceTestSignIn(t, do, password)
	manager := signIn("manager@example.test")
	cleaner := signIn("mateo@example.test")
	technician := signIn("lucia@example.test")
	owner := signIn("ines@example.test")
	villaOwner := signIn("elena@example.test")
	request := func(method, path string, payload any, actor string, want int) jobWork {
		t.Helper()
		response := do(method, "/api/v1"+path, payload, actor, nil, want)
		var work jobWork
		if want == 200 {
			decodeSchedulingResponse(t, response, &work)
		}
		return work
	}
	action := func(job, actor string, n int, kind string, values map[string]any, want int) jobWork {
		t.Helper()
		if values == nil {
			values = map[string]any{}
		}
		values["kind"], values["operationId"] = kind, pilotOperation(n)
		return request("POST", "/jobs/"+job+"/supplies", values, actor, want)
	}
	configure := func(property, service string, policy fulfillmentPolicy, supplies []supplyItem) {
		t.Helper()
		var saved propertyChecklistSettings
		decodeSchedulingResponse(t, do("PUT", "/api/v1/properties/"+property+"/checklist-settings/"+service,
			propertyChecklistSettings{Supplies: supplies, Fulfillment: &policy}, manager, nil, 200), &saved)
		if saved.Fulfillment == nil || saved.Fulfillment.Mode != policy.Mode {
			t.Fatalf("property did not retain policy: %+v", saved)
		}
	}
	template := func(service, label string) string {
		t.Helper()
		var version checklistVersion
		decodeSchedulingResponse(t, do("POST", "/api/v1/checklist-templates", map[string]any{
			"title": label, "serviceType": service, "steps": []checklistStep{{Title: "Verify completed work", RequiredEvidence: []string{"photo"}}},
		}, manager, nil, 201), &version)
		return version.ID
	}
	findWorker := func(name string) string {
		t.Helper()
		var id string
		if err := db.QueryRow(t.Context(), `SELECT id FROM users WHERE email=$1`, name+"@example.test").Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	draft := func(property, worker, template, claim string) map[string]any {
		return map[string]any{"title": "Fulfillment pilot visit", "propertyId": property,
			"workerId": worker, "checklistVersionId": template, "sourceClaimId": claim,
			"accessStart": "2026-12-21T13:00:00Z", "accessEnd": "2026-12-21T16:00:00Z", "scheduledAt": "2026-12-21T14:00:00Z"}
	}
	schedule := func(draft map[string]any) string {
		t.Helper()
		return getScheduledJob(t, do("POST", "/api/v1/jobs", draft, manager, nil, 201)).ID
	}
	spend := func(n int, property, claim, amount, quote string, purchase bool, want int) spendingRequest {
		t.Helper()
		response := do("POST", "/api/v1/spending-requests", spendingDraft{OperationID: pilotOperation(n), PropertyID: property,
			SourceClaimID: claim, WorkerPurchase: purchase, Amount: amount, Currency: "USD",
			Category: "Property maintenance", Reason: "Fulfill the worker claim", Quote: quote}, manager, nil, want)
		var result spendingRequest
		if want == 201 || want == 200 {
			decodeSchedulingResponse(t, response, &result)
		}
		return result
	}
	decide := func(n int, id, actor, decision string) {
		t.Helper()
		do("POST", "/api/v1/spending-requests/"+id+"/decision",
			spendingDecision{OperationID: pilotOperation(n), Decision: decision}, actor, nil, 200)
	}

	storage := fulfillmentPolicy{Mode: "storage_only", Storage: "Central linen depot"}
	capped := fulfillmentPolicy{Mode: "capped_purchase", Storage: "Villa depot", EligibleItems: []string{"Towel"},
		Cap: "25.00", Currency: "USD"}
	linens := []supplyItem{{Name: "Towel", Quantity: 3, StorageLocation: "Linen shelf"},
		{Name: "Mattress", Quantity: 1, StorageLocation: "Depot oversized shelf"}}
	configure(casaID, "cleaning", storage, linens[:1])
	configure(villaID, "cleaning", capped, linens)
	cleaning := template("cleaning", "Cleaning pilot")
	checkin := template("guest_checkin", "Check-in pilot")
	repair := template("maintenance", "Technician pilot")
	workerID, techID := findWorker("mateo"), findWorker("lucia")
	casa := schedule(draft(casaID, workerID, cleaning, ""))
	villa := schedule(draft(villaID, techID, cleaning, ""))

	t.Run("storage-only and partial delivery", func(t *testing.T) {
		pickup := action(casa, cleaner, 1, "pickup", map[string]any{"picked": []int{1}}, 200)
		claim := pickup.Supplies.Claims[0].ID
		spend(2, casaID, claim, "10", "", true, 409)
		action(casa, cleaner, 3, "delivery", map[string]any{"picked": []int{1}}, 200)
		action(casa, cleaner, 4, "claim_delivery", map[string]any{"claimId": claim, "picked": []int{1}}, 409)
		followUp := schedule(draft(casaID, techID, repair, claim))
		assigned := request("GET", "/jobs/"+followUp+"/work", nil, technician, 200).Supplies.Claims[0]
		if assigned.Resolution != "" || !assigned.Linked || !assigned.AssignedHere || assigned.Items[0].StorageLocation != "Linen shelf" {
			t.Fatalf("unexpected storage follow-up: %+v", assigned)
		}
		action(followUp, cleaner, 5, "claim_pickup", map[string]any{"claimId": claim, "picked": []int{2}}, 404)
		action(followUp, technician, 5, "claim_pickup", map[string]any{"claimId": claim, "picked": []int{2}}, 200)
		part := map[string]any{"claimId": claim, "picked": []int{1}}
		progress := action(followUp, technician, 6, "claim_delivery", part, 200).Supplies.Claims[0]
		retry := action(followUp, technician, 6, "claim_delivery", part, 200).Supplies.Claims[0]
		if progress.Resolution != "" || !reflect.DeepEqual(progress, retry) || !reflect.DeepEqual(progress.Delivered, []int{1}) {
			t.Fatalf("partial delivery or replay changed the claim: %+v / %+v", progress, retry)
		}
		done := action(followUp, technician, 7, "claim_delivery", part, 200).Supplies.Claims[0]
		if done.Resolution != "resolved" || !reflect.DeepEqual(done.Delivered, []int{2}) {
			t.Fatalf("completed delivery did not close the claim: %+v", done)
		}
	})

	t.Run("capped purchase, stale policy and private receipt", func(t *testing.T) {
		pickup := action(villa, technician, 10, "pickup", map[string]any{"picked": []int{0, 0}}, 200)
		claim := pickup.Supplies.Claims[0].ID
		spend(11, villaID, claim, "25.01", "", true, 409)
		proposal := spend(12, villaID, claim, "25", "", true, 201)
		if got := spend(12, villaID, claim, "25", "", true, 200); !reflect.DeepEqual(got, proposal) {
			t.Fatalf("purchase proposal replay changed: %+v", got)
		}
		eligible := request("GET", "/jobs/"+villa+"/work", nil, technician, 200).Supplies.Claims[0].Purchase
		if eligible == nil || eligible.Status != "pending" || !reflect.DeepEqual(eligible.Eligible, []bool{true, false}) {
			t.Fatalf("unexpected eligibility: %+v", eligible)
		}
		photo := evidenceJPEG(t, color.White)
		upload := func(n int, quantities string, want int) jobWork {
			t.Helper()
			path := "/api/v1/jobs/" + villa + "/supplies/photo/" + pilotOperation(n) +
				"?kind=receipt&claimId=" + claim + "&amount=20.50&currency=USD" + quantities
			response := do("PUT", path, photo, technician, nil, want)
			var work jobWork
			if want == 200 {
				decodeSchedulingResponse(t, response, &work)
			}
			return work
		}
		const bought = "&quantity=3&quantity=0"
		upload(13, bought, 409)
		decide(14, proposal.ID, villaOwner, "approved")
		upload(15, "&quantity=3&quantity=1", 409)
		configure(villaID, "maintenance", storage, nil)
		upload(13, bought, 409) // Simulate Android syncing a receipt queued under the prior policy.
		if len(objects.files) != 0 {
			t.Fatal("the stale receipt reached media storage")
		}
		configure(villaID, "maintenance", capped, nil)
		saved := upload(13, bought, 200).Supplies.Claims[0]
		if retry := upload(13, bought, 200).Supplies.Claims[0]; !reflect.DeepEqual(saved, retry) || len(objects.files) != 1 {
			t.Fatalf("receipt replay did not preserve a single reimbursement: %+v / %+v", saved, retry)
		}
		var reimbursements int
		if err := db.QueryRow(t.Context(), `SELECT count(*) FROM worker_reimbursements WHERE claim_id=$1`, claim).
			Scan(&reimbursements); err != nil || reimbursements != 1 {
			t.Fatalf("found %d reimbursements: %v", reimbursements, err)
		}
		upload(13, "&quantity=2&quantity=0", 409)
		if saved.Reimbursement == nil {
			t.Fatal("missing reimbursement")
		}
		receipt := "/api/v1/media/" + saved.Reimbursement.ReceiptID
		do("GET", receipt, nil, villaOwner, nil, 404)
		if result := do("GET", receipt, nil, manager, nil, 200); !bytes.Equal(result.Body.Bytes(), photo) {
			t.Fatal("manager did not receive the receipt photo")
		}
		action(villa, manager, 16, "record_repayment", map[string]any{"claimId": claim}, 409)
		action(villa, manager, 17, "review_receipt", map[string]any{"claimId": claim}, 200)
		action(villa, manager, 18, "record_repayment", map[string]any{"claimId": claim}, 200)
		purchaseDelivery := action(villa, technician, 19, "claim_delivery", map[string]any{"claimId": claim, "picked": []int{3, 0}}, 200)
		if got := purchaseDelivery.Supplies.Claims[0]; got.Reimbursement.PaidAt == nil || got.Resolution != "" {
			t.Fatalf("worker should see repayment while the bulky item is outstanding: %+v", got)
		}
		followUp := schedule(draft(villaID, techID, repair, claim))
		action(followUp, technician, 20, "claim_pickup", map[string]any{"claimId": claim, "picked": []int{0, 1}}, 200)
		done := action(followUp, technician, 21, "claim_delivery", map[string]any{"claimId": claim, "picked": []int{0, 1}}, 200)
		if done.Supplies.Claims[0].Resolution != "resolved" {
			t.Fatal("mixed storage and purchase fulfillment is still open")
		}
	})

	t.Run("replenishment supersedes a pending receipt", func(t *testing.T) {
		job := schedule(draft(villaID, techID, cleaning, ""))
		claim := action(job, technician, 400, "pickup", map[string]any{"picked": []int{0, 1}}, 200).Supplies.Claims[0]
		proposal := spend(401, villaID, claim.ID, "20", "", true, 201)
		decide(402, proposal.ID, villaOwner, "approved")
		path := "/api/v1/jobs/" + job + "/supplies/photo/" + pilotOperation(403) + "?kind=receipt&claimId=" + claim.ID + "&amount=20&currency=USD&quantity=3"
		before := len(objects.files)
		objects.afterPut = func() { schedule(draft(villaID, techID, repair, claim.ID)) }
		for range 2 {
			do("PUT", path, evidenceJPEG(t, color.White), technician, nil, 409)
		}
		if objects.afterPut != nil || len(objects.files) != before {
			t.Fatal("receipt did not reach storage or remained after reassignment")
		}
	})

	t.Run("check-in delivery clears its own shortage only", func(t *testing.T) {
		configure(villaID, "guest_checkin", capped, linens[:1])
		input := draft(villaID, techID, checkin, "")
		input["prerequisiteJobId"], input["checkinMode"] = villa, "self"
		job := schedule(input)
		claim := action(job, technician, 500, "pickup", map[string]any{"picked": []int{0}, "blocksReadiness": true}, 200).Supplies.Claims[0]
		proposal := spend(501, villaID, claim.ID, "20", "", true, 201)
		decide(502, proposal.ID, villaOwner, "approved")
		path := "/api/v1/jobs/" + job + "/supplies/photo/" + pilotOperation(503) + "?kind=receipt&claimId=" + claim.ID + "&amount=20&currency=USD&quantity=3"
		do("PUT", path, evidenceJPEG(t, color.White), technician, nil, 200)
		delivery := map[string]any{"claimId": claim.ID, "picked": []int{3}}
		action(job, technician, 504, "claim_delivery", delivery, 409)
		do("PUT", "/api/v1/jobs/"+villa+"/work/evidence/"+pilotOperation(505)+"?attempt=1&step=0&advance=true", evidenceJPEG(t, color.White), technician, nil, 200)
		ready := request("GET", "/jobs/"+job+"/work", nil, technician, 200)
		done := action(job, technician, 504, "claim_delivery", delivery, 200)
		if ready.EntryGate.State != "blocked" || !ready.Supplies.Claims[0].DeliveryAllowed {
			t.Fatalf("expected delivery only, got %+v", ready)
		}
		if done.Supplies.Claims[0].Resolution != "resolved" || done.EntryGate.State != "released" || done.State != workBlocked {
			t.Fatalf("unexpected result after delivery: %+v", done)
		}
	})

	t.Run("repair quote, technician scheduling and readiness", func(t *testing.T) {
		checkinDraft := draft(casaID, techID, checkin, "")
		checkinDraft["prerequisiteJobId"], checkinDraft["checkinMode"] = casa, "self"
		checkinJob := schedule(checkinDraft)
		photo := evidenceJPEG(t, color.Black)
		path := "/api/v1/jobs/" + casa + "/supplies/photo/" + pilotOperation(30) + "?kind=repair&blocksReadiness=true"
		headers := map[string]string{"X-Reve-Claim-Note": url.PathEscape("AC runs but does not cool.")}
		var report jobWork
		decodeSchedulingResponse(t, do("PUT", path, photo, cleaner, headers, 200), &report)
		claim := report.Supplies.Claims[len(report.Supplies.Claims)-1]
		if report.State != workBlocked || !claim.BlocksReadiness || claim.ProblemPhotoID == "" {
			t.Fatalf("repair did not use blocker flow: %+v", report)
		}
		request("POST", "/jobs/"+casa+"/work", operationInput{ID: pilotOperation(31), Attempt: 1, Kind: "resume", Note: "Resume"}, manager, 409)
		spend(32, casaID, claim.ID, "180", "", false, 409)
		quote := spend(33, casaID, claim.ID, "180", "Replace the condenser fan under a written quote.", false, 201)
		assignment := draft(casaID, techID, repair, claim.ID)
		do("POST", "/api/v1/jobs", assignment, manager, nil, 409)
		decide(34, quote.ID, owner, "approved")
		repairJob := schedule(assignment)
		source := request("GET", "/jobs/"+casa+"/work", nil, manager, 200)
		open := source.Supplies.Claims[len(source.Supplies.Claims)-1]
		if open.Resolution != "" || open.FollowUpJobID != repairJob || open.SpendingRequestID != quote.ID {
			t.Fatalf("approval and scheduled technician did not remain linked on an open claim: %+v", open)
		}
		action(repairJob, technician, 35, "repair_complete", map[string]any{"claimId": claim.ID}, 409)
		request("POST", "/jobs/"+repairJob+"/work", operationInput{ID: pilotOperation(300), Attempt: 1, Kind: "flag", Note: "Need replacement parts"}, technician, 200)
		request("POST", "/jobs/"+repairJob+"/work", operationInput{ID: pilotOperation(301), Attempt: 1, Kind: "exception", Note: "Parts ordered"}, manager, 409)
		request("POST", "/jobs/"+repairJob+"/work", operationInput{ID: pilotOperation(302), Attempt: 1, Kind: "resume", Note: "Parts delivered"}, manager, 200)
		step := 0
		do("PUT", "/api/v1/jobs/"+repairJob+"/work/evidence/"+pilotOperation(136)+"?attempt=1&step=0", photo, technician, nil, 200)
		request("POST", "/jobs/"+repairJob+"/work", operationInput{ID: pilotOperation(36), Attempt: 1, Kind: "step", Step: &step}, technician, 200)
		if gate := request("GET", "/jobs/"+checkinJob+"/work", nil, technician, 200).EntryGate; gate == nil || gate.State != "blocked" {
			t.Fatalf("check-in should still be blocked: %+v", gate)
		}
		action(repairJob, technician, 37, "repair_complete", map[string]any{"claimId": claim.ID}, 200)
		request("POST", "/jobs/"+casa+"/work", operationInput{ID: pilotOperation(31), Attempt: 1, Kind: "resume", Note: "Resume"}, manager, 200)
		do("PUT", "/api/v1/jobs/"+casa+"/work/evidence/"+pilotOperation(138)+"?attempt=1&step=0", photo, cleaner, nil, 200)
		request("POST", "/jobs/"+casa+"/work", operationInput{ID: pilotOperation(38), Attempt: 1, Kind: "step", Step: &step}, cleaner, 200)
		if gate := request("GET", "/jobs/"+checkinJob+"/work", nil, technician, 200).EntryGate; gate == nil || gate.State != "released" {
			t.Fatalf("completed repair and cleaning did not release check-in: %+v", gate)
		}
	})
}

func pilotOperation(n int) string {
	return fmt.Sprintf("ae120000-0000-4000-8000-%012x", n)
}
