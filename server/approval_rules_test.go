package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func verifyApprovalRules(t *testing.T, handler http.Handler,
	do func(string, string, any, string, map[string]string, int) *httptest.ResponseRecorder,
	manager, worker, owner, otherOwner string,
) {
	t.Helper()
	const route = "/api/v1/spending-requests"
	const rules = "/api/v1/properties/" + casaID + "/approval-rules"
	save := func(draft approvalRuleDraft) approvalRule {
		t.Helper()
		var rule approvalRule
		decodeSchedulingResponse(t, do("PUT", rules, draft, owner, nil, 200), &rule)
		return rule
	}
	read := func(response *httptest.ResponseRecorder) spendingRequest {
		t.Helper()
		var record spendingRequest
		decodeSchedulingResponse(t, response, &record)
		return record
	}
	get := func(id, key string) spendingRequest {
		t.Helper()
		return read(do("GET", route+"/"+id, nil, key, nil, 200))
	}

	do("GET", "/workspace/spending/approval-rules", nil, "", nil, 200)
	empty := do("GET", rules, nil, owner, nil, 200)
	if empty.Body.String() != "[]\n" {
		t.Fatalf("rules on an unconfigured property = %s", empty.Body.String())
	}
	generalDraft := approvalRuleDraft{Currency: " dop ", Limit: "100"}
	do("GET", rules, nil, otherOwner, nil, 404)
	do("PUT", rules, generalDraft, otherOwner, nil, 404)
	do("GET", rules, nil, manager, nil, 403)
	do("PUT", rules, generalDraft, worker, nil, 403)
	do("PUT", rules, generalDraft, manager, nil, 403)
	do("PUT", rules, approvalRuleDraft{Currency: "JPY", Limit: "4.20"}, owner, nil, 400)
	do("PUT", rules, approvalRuleDraft{Currency: "DOP", Limit: "0"}, owner, nil, 400)

	noRuleDraft := spendingDraft{
		OperationID: "92000000-0000-4000-8000-000000000019", PropertyID: casaID,
		Category: "Pool supplies", Amount: "10", Currency: "DOP", Reason: "Purchase a net.",
	}
	noRule := read(do("POST", route, noRuleDraft, manager, nil, 201))
	if noRule.Status != "pending" || noRule.ApprovalEvaluation != nil {
		t.Fatalf("request without rules = %+v", noRule)
	}

	general := save(generalDraft)
	category := save(approvalRuleDraft{Currency: "DOP", Category: "  Pool   supplies  ", Limit: "60"})
	flooring := save(approvalRuleDraft{Currency: "DOP", Category: "Flooring", Limit: "150"})
	large := save(approvalRuleDraft{Currency: "USD", Limit: "99999999999999.99"})
	if general.PropertyID != casaID || general.Currency != "DOP" || general.Limit != "100.00" ||
		category.Category != "Pool supplies" || category.Limit != "60.00" {
		t.Fatalf("rules did not preserve normalized values: general=%+v category=%+v", general, category)
	}
	var listed []approvalRule
	decodeSchedulingResponse(t, do("GET", rules, nil, owner, nil, 200), &listed)
	if !reflect.DeepEqual(listed, []approvalRule{general, flooring, category, large}) {
		t.Fatalf("property rules = %+v", listed)
	}
	do("DELETE", rules+"/"+category.ID, nil, otherOwner, nil, 404)
	do("DELETE", "/api/v1/properties/"+villaID+"/approval-rules/"+category.ID, nil, otherOwner, nil, 404)
	do("DELETE", rules+"/"+category.ID, nil, manager, nil, 403)

	var automaticDraft spendingDraft
	var automatic, held spendingRequest
	for index, test := range []struct {
		name, property, scope, amount, currency string
		rule                                    *approvalRule
		automatic                               bool
	}{
		{"below category", casaID, "pool  SuPpLiEs", "59.99", "DOP", &category, true},
		{"equal category", casaID, "pool supplies", "60", "DOP", &category, false},
		{"above category but below general", casaID, "Pool Supplies", "70", "DOP", &category, false},
		{"above general but below category", casaID, "flooring", "120", "DOP", &flooring, true},
		{"fallback to general", casaID, "Electrical", "99.99", "DOP", &general, true},
		{"equal general", casaID, "Electrical", "100", "DOP", &general, false},
		{"above general", casaID, "Electrical", "100.01", "DOP", &general, false},
		{"currency isolation", casaID, "Pool supplies", "1", "EUR", nil, false},
		{"property isolation", villaID, "Pool supplies", "1", "DOP", nil, false},
		{"fallback within its own currency", casaID, "Pool supplies", "99999999999999.98", "USD", &large, true},
		{"exact high-value equality", casaID, "Electrical", "99999999999999.99", "USD", &large, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			draft := spendingDraft{
				OperationID: fmt.Sprintf("92000000-0000-4000-8000-%012d", index+1),
				PropertyID:  test.property, Category: test.scope, Amount: test.amount, Currency: test.currency, Reason: test.name,
			}
			var record spendingRequest
			if index == 0 {
				// Two simultaneous submissions must share one evaluation, request and approval event.
				first, second := raceRuleSubmission(t, handler, route, manager, draft)
				record = read(first)
				if duplicate := read(second); !reflect.DeepEqual(record, duplicate) {
					t.Fatalf("duplicate approval returned different records: %+v and %+v", record, duplicate)
				}
				automaticDraft, automatic = draft, record
			} else {
				record = read(do("POST", route, draft, manager, nil, 201))
			}
			if index == 1 {
				held = record
			}
			var want *approvalEvaluation
			status, outcome, events := "pending", "manual", 1
			if test.automatic {
				status, outcome, events = "approved", "automatic", 2
			}
			if test.rule != nil {
				want = &approvalEvaluation{test.rule.ID, test.rule.Category, test.rule.Limit, outcome}
			}
			if record.Status != status || len(record.History) != events || !reflect.DeepEqual(record.ApprovalEvaluation, want) {
				t.Fatalf("status/history/evaluation = %s/%+v/%+v, want %s/%d/%+v", record.Status, record.History, record.ApprovalEvaluation, status, events, want)
			}
			if test.automatic {
				event := record.History[1]
				if event.Kind != "automatically_approved" || event.ActorID == "" || event.ActorID == record.History[0].ActorID ||
					event.Actor == "" || event.At.Before(record.History[0].At) {
					t.Fatalf("automatic event = %+v", event)
				}
			}
		})
	}

	do("GET", route+"/"+automatic.ID, nil, otherOwner, nil, 404)
	do("GET", route+"/"+automatic.ID, nil, worker, nil, 404)
	for _, key := range []string{owner, manager} {
		if record := get(automatic.ID, key); !reflect.DeepEqual(record, automatic) {
			t.Fatalf("visible auto approval record differs: %+v", record)
		}
	}
	manual := spendingDecision{"92000000-0000-4000-8000-000000000020", "approved", "Use this quote."}
	do("POST", route+"/"+automatic.ID+"/decision", manual, owner, nil, 409)
	edited := save(approvalRuleDraft{Currency: "DOP", Category: "POOL SUPPLIES", Limit: "55"})
	if edited.ID != category.ID || edited.Limit != "55.00" {
		t.Fatalf("case-insensitive update failed: %+v", edited)
	}
	newDraft := automaticDraft
	newDraft.OperationID = "92000000-0000-4000-8000-000000000021"
	afterEdit := read(do("POST", route, newDraft, manager, nil, 201))
	if afterEdit.Status != "pending" || afterEdit.ApprovalEvaluation == nil || afterEdit.ApprovalEvaluation.Limit != "55.00" {
		t.Fatalf("new request did not use the edited rule: %+v", afterEdit)
	}
	do("DELETE", rules+"/"+category.ID, nil, owner, nil, 204)
	do("DELETE", rules+"/"+category.ID, nil, owner, nil, 404)
	if replay := read(do("POST", route, automaticDraft, manager, nil, 200)); !reflect.DeepEqual(replay, automatic) {
		t.Fatalf("rule changes affected an automatic request replay: %+v", replay)
	}
	if record := get(held.ID, manager); !reflect.DeepEqual(record, held) {
		t.Fatalf("rule removal affected a pending request: %+v", record)
	}
	resolved := read(do("POST", route+"/"+held.ID+"/decision", manual, owner, nil, 200))
	if resolved.Status != "approved" || len(resolved.History) != 2 || resolved.History[1].Kind != "approved" ||
		resolved.History[1].ActorID != automatic.History[1].ActorID ||
		!reflect.DeepEqual(resolved.ApprovalEvaluation, held.ApprovalEvaluation) {
		t.Fatalf("manual decision changed the recorded evaluation: %+v", resolved)
	}
	newDraft.OperationID = "92000000-0000-4000-8000-000000000022"
	afterRemoval := read(do("POST", route, newDraft, manager, nil, 201))
	if afterRemoval.Status != "approved" || afterRemoval.ApprovalEvaluation == nil || afterRemoval.ApprovalEvaluation.RuleID != general.ID {
		t.Fatalf("new request did not use the remaining rule: %+v", afterRemoval)
	}
	if replay := read(do("POST", route, noRuleDraft, manager, nil, 200)); !reflect.DeepEqual(replay, noRule) {
		t.Fatalf("adding rules changed a request submitted before configuration: %+v", replay)
	}

	var work jobWork
	decodeSchedulingResponse(t, do("POST", "/api/v1/jobs/"+casaJob+"/supplies", map[string]string{
		"operationId": "92000000-0000-4000-8000-000000000023", "kind": "service", "note": "Pick up the replacement net.",
	}, worker, nil, 200), &work)
	claimID := work.Supplies.Claims[len(work.Supplies.Claims)-1].ID
	conversion := noRuleDraft
	conversion.OperationID, conversion.SourceClaimID = "92000000-0000-4000-8000-000000000024", claimID
	converted := read(do("POST", route, conversion, manager, nil, 201))
	if converted.SourceClaimID != claimID || converted.JobID != casaJob || converted.Status != "approved" ||
		converted.ApprovalEvaluation == nil || converted.ApprovalEvaluation.RuleID != general.ID {
		t.Fatalf("automatic approval did not preserve the associated worker claim: %+v", converted)
	}
	if replay := read(do("POST", route, conversion, manager, nil, 200)); !reflect.DeepEqual(replay, converted) {
		t.Fatalf("automatic approval of a worker claim replay returned %+v", replay)
	}
}

func raceRuleSubmission(t *testing.T, handler http.Handler, route, token string, draft spendingDraft) (*httptest.ResponseRecorder, *httptest.ResponseRecorder) {
	t.Helper()
	body, err := json.Marshal(draft)
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() {
			request := httptest.NewRequest("POST", route, bytes.NewReader(body))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Authorization", "Bearer "+token)
			recorder := httptest.NewRecorder()
			<-start
			handler.ServeHTTP(recorder, request)
			results <- recorder
		}()
	}
	close(start)
	first, second := <-results, <-results
	if first.Code > second.Code {
		first, second = second, first
	}
	if first.Code != 200 || second.Code != 201 {
		t.Fatalf("racing submissions returned %d %s and %d %s", first.Code, first.Body, second.Code, second.Body)
	}
	return first, second
}
