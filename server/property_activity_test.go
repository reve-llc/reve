package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/color"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"testing"
)

func verifyPropertyActivity(t *testing.T, handler http.Handler,
	do func(string, string, any, string, map[string]string, int) *httptest.ResponseRecorder,
	manager, limitedManager, worker, owner, otherOwner string,
) {
	t.Helper()
	const receiptPath = "/api/v1/income-receipts/"
	const casa = "/api/v1/properties/" + casaID
	const villa = "/api/v1/properties/" + villaID
	id := func(n int) string { return fmt.Sprintf("97000000-0000-4000-8000-%012x", n) }
	readReceipt := func(response *httptest.ResponseRecorder) incomeReceipt {
		t.Helper()
		var result incomeReceipt
		decodeSchedulingResponse(t, response, &result)
		return result
	}
	type activityRow struct {
		Kind, ID, Title, ServiceType, CompletedAt string
		receiptValues
		Version int
	}
	readActivity := func(path, key string) []activityRow {
		t.Helper()
		var result []activityRow
		decodeSchedulingResponse(t, do("GET", path+"/activity", nil, key, nil, 200), &result)
		return result
	}
	compete := func(path string, left, right incomeDraft, first, second int) []*httptest.ResponseRecorder {
		t.Helper()
		ready := make(chan struct{})
		replies := make(chan *httptest.ResponseRecorder, 2)
		for _, draft := range []incomeDraft{left, right} {
			body, err := json.Marshal(draft)
			if err != nil {
				t.Fatal(err)
			}
			go func() {
				request := httptest.NewRequest("POST", path, bytes.NewReader(body))
				request.Header.Set("Content-Type", "application/json")
				request.Header.Set("Authorization", "Bearer "+manager)
				reply := httptest.NewRecorder()
				<-ready
				handler.ServeHTTP(reply, request)
				replies <- reply
			}()
		}
		close(ready)
		responses := []*httptest.ResponseRecorder{<-replies, <-replies}
		sort.Slice(responses, func(i, j int) bool { return responses[i].Code < responses[j].Code })
		if responses[0].Code != first || responses[1].Code != second {
			t.Fatalf("racing receipt responses = %+v %s and %+v %s", responses[0].Code, responses[0].Body, responses[1].Code, responses[1].Body)
		}
		return responses
	}

	original := incomeDraft{
		receiptValues: receiptValues{Amount: "0042.1", Currency: "dop", ReceivedDate: "2028-02-29", Reference: "  Transfer-201  "},
		OperationID:   id(1),
	}
	do("GET", casa+"/activity", nil, "", nil, 401)
	do("GET", casa+"/activity", nil, worker, nil, 404)
	do("GET", casa+"/activity", nil, otherOwner, nil, 404)
	do("POST", casa+"/income-receipts", original, owner, nil, 403)
	do("POST", casa+"/income-receipts", original, worker, nil, 403)
	do("POST", villa+"/income-receipts", original, limitedManager, nil, 404)

	invalid := original
	for _, date := range []string{"0000-01-01", "2027-02-29", "2028-02-3", "2028-02-29T00:00:00Z"} {
		invalid.ReceivedDate = date
		do("POST", casa+"/income-receipts", invalid, manager, nil, 400)
	}
	invalid = original
	invalid.Amount = "4.125"
	do("POST", casa+"/income-receipts", invalid, manager, nil, 400)
	do("POST", casa+"/income-receipts", map[string]any{"amount": 4.12}, manager, nil, 400)

	concurrentReplay := compete(casa+"/income-receipts", original, original, 200, 201)
	record := readReceipt(concurrentReplay[0])
	if !reflect.DeepEqual(record, readReceipt(concurrentReplay[1])) || !validID(record.ID) || record.PropertyID != casaID ||
		record.Amount != "42.10" || record.Currency != "DOP" || record.ReceivedDate != original.ReceivedDate ||
		record.Reference != "Transfer-201" || record.Version != 1 || len(record.History) != 1 ||
		record.History[0].receiptValues != record.receiptValues || record.History[0].RecordedAt.IsZero() || !validID(record.History[0].ActorID) || record.History[0].Actor == "" {
		t.Fatalf("invalid recorded receipt after replay: %+v", record)
	}
	receipt := receiptPath + record.ID
	do("GET", "/workspace/income/"+record.ID, nil, "", nil, 200)
	do("GET", receipt, nil, otherOwner, nil, 404)
	do("GET", receipt, nil, worker, nil, 404)
	do("GET", receipt, nil, limitedManager, nil, 200)

	duplicate := original
	duplicate.OperationID, duplicate.Reference = id(2), "transfer-201"
	do("POST", casa+"/income-receipts", duplicate, manager, nil, 409)
	villaRecord := readReceipt(do("POST", villa+"/income-receipts", duplicate, manager, nil, 201))
	do("GET", receiptPath+villaRecord.ID, nil, limitedManager, nil, 404)
	do("GET", villa+"/activity", nil, otherOwner, nil, 200)

	otherTransfer := original
	otherTransfer.OperationID, otherTransfer.Reference = id(3), "Payout-202"
	racingTransfer := otherTransfer
	racingTransfer.OperationID, racingTransfer.Reference = id(4), "payout-202"
	compete(casa+"/income-receipts", otherTransfer, racingTransfer, 201, 409)

	correction := incomeDraft{
		receiptValues: receiptValues{Amount: "50.125", Currency: "KWD", ReceivedDate: "2028-03-01", Reference: "Transfer-203"},
		OperationID:   id(5), ExpectedVersion: 1, Reason: "Corrected the bank reference and amount.",
	}
	do("POST", receipt+"/corrections", correction, owner, nil, 403)
	do("POST", receipt+"/corrections", correction, worker, nil, 403)
	do("POST", receiptPath+villaRecord.ID+"/corrections", correction, limitedManager, nil, 404)
	usedReference := correction
	usedReference.Reference = "PAYOUT-202"
	do("POST", receipt+"/corrections", usedReference, manager, nil, 409)

	compete(receipt+"/corrections", correction, correction, 200, 201)
	stale := correction
	stale.OperationID = id(6)
	do("POST", receipt+"/corrections", stale, manager, nil, 409)
	fresh := readReceipt(do("GET", receipt, nil, owner, nil, 200))
	if fresh.Version != 2 || fresh.receiptValues != correction.receiptValues || len(fresh.History) != 2 ||
		!reflect.DeepEqual(fresh.History[0], record.History[0]) || fresh.History[1].Reason != correction.Reason {
		t.Fatalf("correction lost receipt history: %+v", fresh)
	}
	replayed := readReceipt(do("POST", casa+"/income-receipts", original, manager, nil, 200))
	if !reflect.DeepEqual(fresh, replayed) {
		t.Fatalf("replaying the original operation changed later revisions: %+v", replayed)
	}
	do("POST", casa+"/income-receipts", duplicate, manager, nil, 409)
	duplicate.Reference = "TRANSFER-203"
	do("POST", casa+"/income-receipts", duplicate, manager, nil, 409)

	var template checklistVersion
	decodeSchedulingResponse(t, do("POST", "/api/v1/checklist-templates", map[string]any{
		"title": "Test property activity", "serviceType": "repair", "steps": []checklistStep{{Title: "Verify repair", RequiredEvidence: []string{"photo"}}},
	}, manager, nil, 201), &template)
	var workers []struct{ ID, Name string }
	decodeSchedulingResponse(t, do("GET", casa+"/workers", nil, manager, nil, 200), &workers)
	workerID := ""
	for _, candidate := range workers {
		if candidate.Name == "Mateo Cruz" {
			workerID = candidate.ID
		}
	}
	job := getScheduledJob(t, do("POST", "/api/v1/jobs", map[string]any{
		"title": "Activity feed repair", "propertyId": casaID, "workerId": workerID, "checklistVersionId": template.ID,
		"accessStart": "2026-12-21T09:00:00-04:00", "accessEnd": "2026-12-21T11:00:00-04:00",
		"scheduledAt": "2026-12-21T09:30:00-04:00",
	}, manager, nil, 201))
	work := "/api/v1/jobs/" + job.ID + "/work"
	step := 0
	complete := operationInput{id(7), 1, "step", &step, ""}
	do("POST", work, complete, worker, nil, 409)
	for _, entry := range readActivity(casa, owner) {
		if entry.ID == job.ID {
			t.Fatalf("unverified work appeared in the activity feed: %+v", entry)
		}
	}
	do("PUT", work+"/evidence/"+id(8)+"?attempt=1&step=0", evidenceJPEG(t, color.White), worker, nil, 200)
	do("POST", work, complete, worker, nil, 200)
	do("POST", work, complete, worker, nil, 200)

	for _, check := range []struct{ path, key string }{{casa, owner}, {casa, manager}, {villa, otherOwner}} {
		var incomeCount, completionCount int
		for _, entry := range readActivity(check.path, check.key) {
			switch entry.ID {
			case fresh.ID:
				if check.path != casa || entry.Kind != "income_received" || entry.receiptValues != fresh.receiptValues || entry.Version != 2 {
					t.Fatalf("incorrect receipt activity for %s: %+v", check.path, entry)
				}
				incomeCount++
			case villaRecord.ID:
				if check.path != villa || entry.Kind != "income_received" {
					t.Fatalf("foreign receipt activity for %s: %+v", check.path, entry)
				}
				incomeCount++
			case job.ID:
				if check.path != casa || entry.Kind != "service_completed" || entry.ServiceType != "repair" ||
					entry.Title != job.Title || entry.CompletedAt == "" {
					t.Fatalf("inaccurate service activity for %s: %+v", check.path, entry)
				}
				completionCount++
			}
		}
		if incomeCount != 1 || (check.path == casa && completionCount != 1) {
			t.Fatalf("activity missing or duplicated for %s: income=%d service=%d", check.path, incomeCount, completionCount)
		}
	}
}
