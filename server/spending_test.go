package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"testing"
)

func TestSpendingAmount(t *testing.T) {
	for _, test := range []struct{ given, currency, want, code string }{
		{"0380", " dop ", "380.00", "DOP"},
		{"0.01", "USD", "0.01", "USD"},
		{"99999999999999.99", "USD", "99999999999999.99", "USD"},
		{"1", "JPY", "1", "JPY"},
		{"1.01", "JPY", "", ""},
		{"4.2", "KWD", "4.200", "KWD"},
		{"4.0015", "CLF", "4.0015", "CLF"},
		{"000.00", "USD", "", ""},
		{"1.001", "DOP", "", ""},
		{"100000000000000", "DOP", "", ""},
		{"1e2", "DOP", "", ""},
		{"-8", "DOP", "", ""},
		{"4.3", "XXX", "", ""},
	} {
		t.Run(test.given+test.currency, func(t *testing.T) {
			value, code, ok := normalizeSpendingAmount(test.given, test.currency)
			if value != test.want || code != test.code || ok != (test.want != "") {
				t.Fatalf("amount = %q, code = %q, valid = %v", value, code, ok)
			}
		})
	}
}

func verifySpending(t *testing.T, handler http.Handler,
	do func(string, string, any, string, map[string]string, int) *httptest.ResponseRecorder,
	manager, limitedManager, worker, owner, otherOwner string,
) {
	t.Helper()
	const route = "/api/v1/spending-requests"
	const work = "/api/v1/jobs/" + casaJob + "/work"
	const supplies = "/api/v1/jobs/" + casaJob + "/supplies"

	readRequest := func(response *httptest.ResponseRecorder) spendingRequest {
		t.Helper()
		var record spendingRequest
		decodeSchedulingResponse(t, response, &record)
		return record
	}
	list := func(key string) []spendingRequest {
		t.Helper()
		var records []spendingRequest
		decodeSchedulingResponse(t, do("GET", route, nil, key, nil, 200), &records)
		return records
	}
	draft := spendingDraft{
		OperationID: "91000000-0000-4000-8000-000000000001",
		PropertyID:  casaID, JobID: casaJob, Category: " Supplies  ", Amount: "380",
		Currency: "dop", Reason: "Replace damaged towels", Quote: "Vendor quote includes delivery.",
	}
	do("POST", route, draft, "", nil, 401)
	do("POST", route, draft, owner, nil, 403)
	do("POST", route, draft, worker, nil, 403)
	withForeignJob := draft
	withForeignJob.JobID = villaJob
	do("POST", route, withForeignJob, manager, nil, 404)
	do("POST", route, map[string]any{"amount": 38.01}, manager, nil, 400)
	type contender struct {
		path string
		body any
		key  string
	}
	run := func(actions ...contender) []*httptest.ResponseRecorder {
		t.Helper()
		start := make(chan struct{})
		responses := make(chan *httptest.ResponseRecorder, len(actions))
		for _, action := range actions {
			body, err := json.Marshal(action.body)
			if err != nil {
				t.Fatal(err)
			}
			go func() {
				request := httptest.NewRequest("POST", action.path, bytes.NewReader(body))
				request.Header.Set("Content-Type", "application/json")
				request.Header.Set("Authorization", "Bearer "+action.key)
				recorder := httptest.NewRecorder()
				<-start
				handler.ServeHTTP(recorder, request)
				responses <- recorder
			}()
		}
		close(start)
		result := make([]*httptest.ResponseRecorder, len(actions))
		for i := range result {
			result[i] = <-responses
		}
		sort.Slice(result, func(i, j int) bool { return result[i].Code < result[j].Code })
		return result
	}
	assertStatuses := func(results []*httptest.ResponseRecorder, first, second int) {
		t.Helper()
		if results[0].Code != first || results[1].Code != second {
			t.Fatalf("concurrent responses = %d %s and %d %s", results[0].Code, results[0].Body.String(),
				results[1].Code, results[1].Body.String())
		}
	}
	duplicate := run(contender{route, draft, manager}, contender{route, draft, manager})
	assertStatuses(duplicate, 200, 201)
	casa := readRequest(duplicate[0])
	if raced := readRequest(duplicate[1]); !reflect.DeepEqual(casa, raced) || casa.Amount != "380.00" ||
		casa.Currency != "DOP" || casa.Category != "Supplies" || casa.Status != "pending" ||
		casa.Quote != draft.Quote || casa.JobID != casaJob || casa.JobTitle == "" || casa.PropertyID != casaID ||
		len(casa.History) != 1 || casa.History[0].Kind != "submitted" || casa.History[0].Actor == "" || casa.History[0].At.IsZero() {
		t.Fatalf("invalid spending submission: %+v, replay %+v", casa, raced)
	}
	casaPath := route + "/" + casa.ID
	do("GET", "/workspace/spending/"+casa.ID, nil, "", nil, 200)
	do("GET", casaPath, nil, "", nil, 401)
	do("GET", casaPath, nil, otherOwner, nil, 404)
	do("GET", casaPath, nil, worker, nil, 404)
	if records := list(worker); len(records) > 0 {
		t.Fatalf("worker can list financial records: %+v", records)
	}
	if records := list(otherOwner); len(records) > 0 {
		t.Fatalf("owner can list another property's records: %+v", records)
	}
	if records := list(owner); len(records) != 1 || records[0].ID != casa.ID {
		t.Fatalf("owner cannot list their property's record: %+v", records)
	}

	changed := draft
	changed.Amount = "381"
	do("POST", route, changed, manager, nil, 409)
	do("PUT", casaPath, changed, manager, nil, 404)
	approved := spendingDecision{"91000000-0000-4000-8000-000000000002", "approved", "Use the quoted supplier."}
	do("POST", casaPath+"/decision", approved, manager, nil, 403)
	do("POST", casaPath+"/decision", approved, worker, nil, 403)
	do("POST", casaPath+"/decision", approved, otherOwner, nil, 404)
	decision := readRequest(do("POST", casaPath+"/decision", approved, owner, nil, 200))
	if decision.Status != "approved" || len(decision.History) != 2 ||
		decision.History[1].Actor == "" || decision.History[1].Kind != "approved" || decision.History[1].Note != approved.Note ||
		decision.History[1].At.Before(decision.History[0].At) || decision.Amount != casa.Amount || decision.Reason != casa.Reason {
		t.Fatalf("invalid recorded decision: %+v", decision)
	}
	for _, attempt := range []*httptest.ResponseRecorder{
		do("POST", casaPath+"/decision", approved, owner, nil, 200),
		do("POST", route, draft, manager, nil, 200),
		do("GET", casaPath, nil, manager, nil, 200),
	} {
		if got := readRequest(attempt); !reflect.DeepEqual(got, decision) {
			t.Fatalf("decision changed or gained another event: %+v", got)
		}
	}
	approved.Decision = "declined"
	do("POST", casaPath+"/decision", approved, owner, nil, 409)
	changed.OperationID = "91000000-0000-4000-8000-000000000003"
	republished := readRequest(do("POST", route, changed, manager, nil, 201))
	if republished.Amount != "381.00" || republished.Status != "pending" || republished.ID == casa.ID {
		t.Fatalf("changed proposal lost its new approval requirement: %+v", republished)
	}

	villa := changed
	villa.PropertyID, villa.JobID, villa.OperationID = villaID, villaJob, "91000000-0000-4000-8000-000000000004"
	do("POST", route, villa, limitedManager, nil, 404)
	villaRecord := readRequest(do("POST", route, villa, manager, nil, 201))
	villaPath := route + "/" + villaRecord.ID + "/decision"
	do("GET", route+"/"+villaRecord.ID, nil, limitedManager, nil, 404)
	if records := list(otherOwner); len(records) != 1 || records[0].ID != villaRecord.ID {
		t.Fatalf("other owner list = %+v, want just the Villa record", records)
	}
	responses := run(
		contender{villaPath, spendingDecision{"91000000-0000-4000-8000-000000000005", "approved", ""}, otherOwner},
		contender{villaPath, spendingDecision{"91000000-0000-4000-8000-000000000006", "declined", "Get another quote."}, otherOwner},
	)
	assertStatuses(responses, 200, 409)
	if got := readRequest(responses[0]); len(got.History) != 2 || got.Status == "pending" {
		t.Fatalf("a racing decision did not produce one history event: %+v", got)
	}

	newClaim := func(operation string) string {
		t.Helper()
		var job jobWork
		decodeSchedulingResponse(t, do("POST", supplies, map[string]string{
			"operationId": operation, "kind": "service", "note": "Replace worn towels.",
		}, worker, nil, 200), &job)
		return job.Supplies.Claims[len(job.Supplies.Claims)-1].ID
	}
	claim := newClaim("91000000-0000-4000-8000-000000000007")
	conversion := draft
	conversion.OperationID, conversion.JobID, conversion.SourceClaimID = "91000000-0000-4000-8000-000000000008", "", claim
	converted := readRequest(do("POST", route, conversion, manager, nil, 201))
	if converted.JobID != casaJob || converted.SourceClaimID != claim || converted.Status != "pending" {
		t.Fatalf("claim conversion lost the source: %+v", converted)
	}
	if replay := readRequest(do("POST", route, conversion, manager, nil, 200)); !reflect.DeepEqual(replay, converted) {
		t.Fatalf("claim conversion replay returned %+v", replay)
	}
	for role, key := range map[string]string{"manager": manager, "worker": worker} {
		var job jobWork
		decodeSchedulingResponse(t, do("GET", work, nil, key, nil, 200), &job)
		expectedLink := ""
		if role == "manager" {
			expectedLink = converted.ID
		}
		if got := job.Supplies.Claims[len(job.Supplies.Claims)-1]; got.Resolution != "spending_request" || got.SpendingRequestID != expectedLink {
			t.Fatalf("%s claim view = %+v, expected link %q", role, got, expectedLink)
		}
	}
	ownerRecord := readRequest(do("GET", route+"/"+converted.ID, nil, owner, nil, 200))
	if ownerRecord.SourceClaimID != "" || ownerRecord.JobID != casaJob {
		t.Fatalf("owner view exposed the worker claim: %+v", ownerRecord)
	}
	conversion.OperationID = "91000000-0000-4000-8000-000000000009"
	do("POST", route, conversion, manager, nil, 409)
	conversion.SourceClaimID = newClaim("91000000-0000-4000-8000-000000000010")
	before := len(list(manager))
	responses = run(
		contender{route, conversion, manager},
		contender{supplies, map[string]string{
			"operationId": "91000000-0000-4000-8000-000000000011", "kind": "resolve",
			"claimId": conversion.SourceClaimID, "note": "Replaced from existing stock.",
		}, manager},
	)
	winner := responses[0].Code
	if winner != 200 && winner != 201 {
		t.Fatalf("claim resolution race did not succeed: %d %s", winner, responses[0].Body.String())
	}
	assertStatuses(responses, winner, 409)
	after := len(list(manager))
	if (winner == 200 && before != after) || (winner == 201 && before+1 != after) {
		t.Fatalf("race leaked or lost a spending request: before = %d, after = %d, winner = %d", before, after, winner)
	}
}
