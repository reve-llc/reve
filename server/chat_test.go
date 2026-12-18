package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func verifyChat(t *testing.T, db *pgxpool.Pool, handler http.Handler,
	do func(string, string, any, string, map[string]string, int) *httptest.ResponseRecorder,
	manager, limitedManager, worker, otherWorker, owner, otherOwner, casaChat, propertyChat, villaChat string,
) {
	t.Helper()
	const path = "/api/v1/conversations"
	op := func(number int) string { return fmt.Sprintf("99000000-0000-4000-8000-%012x", number) }
	client := func(method, route, key string, body any, want int) *httptest.ResponseRecorder {
		t.Helper()
		return do(method, route, body, key, nil, want)
	}
	open := func(actor, scope, propertyID string, reference *chatReferenceInput, want int) chatTarget {
		t.Helper()
		var result chatTarget
		response := client("POST", path, actor, map[string]any{"scope": scope, "propertyId": propertyID, "reference": reference}, want)
		if want == 200 {
			decodeSchedulingResponse(t, response, &result)
		}
		return result
	}
	list := func(actor, id, query string, want int) chatPage {
		t.Helper()
		var result chatPage
		response := client("GET", path+"/"+id+"/messages"+query, actor, nil, want)
		if want == 200 {
			decodeSchedulingResponse(t, response, &result)
		}
		return result
	}
	thread := func(actor, id string) conversation {
		t.Helper()
		var result conversation
		decodeSchedulingResponse(t, client("GET", path+"/"+id, actor, nil, 200), &result)
		return result
	}
	send := func(actor, id string, body chatDraft, want int) chatMessage {
		t.Helper()
		var result chatMessage
		response := client("POST", path+"/"+id+"/messages", actor, body, want)
		if want < 300 {
			decodeSchedulingResponse(t, response, &result)
		}
		return result
	}
	read := func(actor, id string, through int64, want int) {
		t.Helper()
		client("PUT", path+"/"+id+"/read", actor, map[string]int64{"through": through}, want)
	}

	client("GET", path, "", nil, 401)
	client("GET", "/workspace/chat/"+propertyChat, "", nil, 200)
	var ownerThreads []conversation
	decodeSchedulingResponse(t, client("GET", path, owner, nil, 200), &ownerThreads)
	if len(ownerThreads) != 1 || ownerThreads[0].ID != propertyChat {
		t.Fatalf("owner has unexpected threads: %+v", ownerThreads)
	}
	if got := list(owner, propertyChat, "", 200); got.Messages == nil || len(got.Messages) != 0 || got.HasEarlier {
		t.Fatalf("empty thread did not return an empty array: %+v", got)
	}
	list(owner, casaChat, "", 404)
	list(otherWorker, casaChat, "", 404)
	list(worker, propertyChat, "", 404)
	list(limitedManager, villaChat, "", 404)
	list(otherOwner, propertyChat, "", 404)
	list(owner, propertyChat, "?before=-1", 400)

	job := &chatReferenceInput{Kind: "job", ID: casaJob}
	villaJobLink := &chatReferenceInput{Kind: "job", ID: villaJob}
	if target := open(owner, "property", "", job, 200); target.Conversation.ID != propertyChat ||
		target.Reference == nil || target.Reference.Label == "" || target.Reference.JobID == nil || *target.Reference.JobID != casaJob {
		t.Fatalf("invalid property chat context: %+v", target)
	}
	if target := open(worker, "job", "", job, 200); target.Conversation.ID != casaChat {
		t.Fatalf("job context did not keep legacy conversation: %+v", target)
	}
	open(owner, "job", "", job, 404)
	open(worker, "property", casaID, nil, 404)
	open(otherWorker, "job", "", job, 404)
	open(otherOwner, "property", "", job, 404)
	open(manager, "property", casaID, villaJobLink, 404)
	open(owner, "property", "", &chatReferenceInput{Kind: "service", ID: casaJob}, 404)
	firstVilla := open(otherOwner, "property", villaID, nil, 200)
	if target := open(manager, "property", villaID, nil, 200); target.Conversation.ID != firstVilla.Conversation.ID {
		t.Fatalf("same property opened different threads: %+v and %+v", target, firstVilla)
	}

	body := chatDraft{OperationID: op(1), Text: "  Please review the Casa assignment.  ", Reference: job}
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{})
	responses := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() {
			request := httptest.NewRequest("POST", path+"/"+propertyChat+"/messages", bytes.NewReader(data))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Authorization", "Bearer "+manager)
			response := httptest.NewRecorder()
			<-ready
			handler.ServeHTTP(response, request)
			responses <- response
		}()
	}
	close(ready)
	first, replay := <-responses, <-responses
	if first.Code == 200 {
		first, replay = replay, first
	}
	if first.Code != 201 || replay.Code != 200 {
		t.Fatalf("concurrent message = %d %s and %d %s", first.Code, first.Body, replay.Code, replay.Body)
	}
	var initial, duplicate chatMessage
	decodeSchedulingResponse(t, first, &initial)
	decodeSchedulingResponse(t, replay, &duplicate)
	if !reflect.DeepEqual(initial, duplicate) || initial.Text != "Please review the Casa assignment." ||
		initial.Reference == nil || initial.Reference.ID != casaJob {
		t.Fatalf("message replay changed persisted data: %+v / %+v", initial, duplicate)
	}
	send(manager, propertyChat, chatDraft{OperationID: op(1), Text: "Changed", Reference: job}, 409)
	send(manager, propertyChat, chatDraft{OperationID: op(1), Text: body.Text}, 409)
	send(manager, casaChat, body, 409)
	send(manager, propertyChat, chatDraft{OperationID: op(2), Text: "Private record", Reference: villaJobLink}, 404)
	send(worker, propertyChat, chatDraft{OperationID: op(2), Text: "Wrong conversation"}, 404)

	second := send(manager, propertyChat, chatDraft{OperationID: op(2), Text: "One more detail arrived."}, 201)
	if thread(owner, propertyChat).UnreadCount != 2 || thread(manager, propertyChat).UnreadCount != 0 {
		t.Fatal("only incoming messages should be unread")
	}
	read(owner, propertyChat, initial.Sequence, 204)
	if thread(owner, propertyChat).UnreadCount != 1 {
		t.Fatal("reading an earlier message cleared an unseen message")
	}
	read(owner, propertyChat, initial.Sequence, 204)
	if thread(owner, propertyChat).UnreadCount != 1 {
		t.Fatal("repeating a read changed the cursor")
	}
	reply := send(owner, propertyChat, chatDraft{OperationID: op(3), Text: "I received it."}, 201)
	if thread(manager, propertyChat).UnreadCount != 1 || thread(owner, propertyChat).UnreadCount != 1 {
		t.Fatal("a reply changed unread state for the wrong participant")
	}
	read(owner, propertyChat, second.Sequence, 204)
	read(owner, propertyChat, initial.Sequence, 204)
	if thread(owner, propertyChat).UnreadCount != 0 {
		t.Fatal("a delayed read moved the cursor backward")
	}

	var work jobWork
	decodeSchedulingResponse(t, do("POST", "/api/v1/jobs/"+casaJob+"/supplies", map[string]any{
		"operationId": op(4), "kind": "service", "note": "Replace the bulb.",
	}, worker, nil, 200), &work)
	claimID := work.Supplies.Claims[len(work.Supplies.Claims)-1].ID
	claim := &chatReferenceInput{Kind: "claim", ID: claimID}
	if target := open(worker, "job", "", claim, 200); target.Conversation.ID != casaChat {
		t.Fatalf("claim did not find the assigned job thread: %+v", target)
	}
	open(manager, "property", casaID, claim, 404)
	open(owner, "property", casaID, claim, 404)
	open(otherWorker, "job", "", claim, 404)
	send(manager, propertyChat, chatDraft{OperationID: op(5), Text: "Private claim", Reference: claim}, 404)
	client("PUT", "/api/v1/push-device", worker, map[string]string{"installationId": "chat-worker-installation"}, 204)
	client("PUT", "/api/v1/push-device", owner, map[string]string{"installationId": "chat-owner-installation"}, 204)
	jobMessage := send(manager, casaChat, chatDraft{OperationID: op(6), Text: "I will check the bulb.", Reference: claim}, 201)
	send(worker, casaChat, chatDraft{OperationID: op(7), Text: "Thank you."}, 201)
	if jobMessage.Reference == nil || jobMessage.Reference.JobID == nil || *jobMessage.Reference.JobID != casaJob {
		t.Fatalf("missing claim link: %+v", jobMessage)
	}
	read(owner, propertyChat, jobMessage.Sequence, 404)
	read(worker, casaChat, jobMessage.Sequence, 204)
	if thread(worker, casaChat).UnreadCount != 0 || thread(manager, casaChat).UnreadCount != 1 {
		t.Fatal("job participants did not keep separate read cursors")
	}
	var alertID string
	var recipients int
	if err := db.QueryRow(t.Context(), `SELECT count(*) FROM notifications WHERE kind='chat_message' AND record_id=$1`, jobMessage.ID).
		Scan(&recipients); err != nil || recipients != 2 {
		t.Fatalf("job notification recipient count %d: %v", recipients, err)
	}
	if err := db.QueryRow(t.Context(), `SELECT n.id FROM notifications n JOIN notification_push_outbox q ON q.notification_id=n.id
		WHERE n.kind='chat_message' AND n.record_id=$1`, jobMessage.ID).Scan(&alertID); err != nil {
		t.Fatal(err)
	}
	var alert notification
	decodeSchedulingResponse(t, client("GET", "/api/v1/notifications/"+alertID, worker, nil, 200), &alert)
	if alert.Kind != "chat_message" || alert.Title != "New chat message" ||
		alert.ConversationID == nil || *alert.ConversationID != casaChat {
		t.Fatalf("unexpected chat push target: %+v", alert)
	}
	client("GET", "/api/v1/notifications/"+alertID, owner, nil, 404)
	client("PUT", "/api/v1/notifications/"+alertID+"/read", worker, nil, 204)

	var spending spendingRequest
	decodeSchedulingResponse(t, client("POST", "/api/v1/spending-requests", manager, spendingDraft{
		OperationID: op(8), PropertyID: casaID, Category: "Materials", Amount: "12.40", Currency: "DOP", Reason: "Pilot supplies",
	}, 201), &spending)
	var income incomeReceipt
	decodeSchedulingResponse(t, client("POST", "/api/v1/properties/"+casaID+"/income-receipts", manager, incomeDraft{
		OperationID: op(9), receiptValues: receiptValues{Amount: "12.40", Currency: "DOP", ReceivedDate: "2026-12-18", Reference: "Chat income fixture"},
	}, 201), &income)
	for _, ref := range []chatReferenceInput{{Kind: "spending", ID: spending.ID}, {Kind: "income", ID: income.ID}} {
		open(owner, "property", casaID, &ref, 200)
		open(worker, "job", "", &ref, 404)
		open(otherOwner, "property", "", &ref, 404)
	}

	var completedService string
	if err := db.QueryRow(t.Context(), `SELECT work.job_id FROM job_work work JOIN jobs j ON j.id=work.job_id
		WHERE j.property_id=$1 AND work.state='completed' ORDER BY work.job_id LIMIT 1`, casaID).Scan(&completedService); err != nil {
		t.Fatal(err)
	}
	service := &chatReferenceInput{Kind: "service", ID: completedService}
	open(owner, "property", "", service, 200)
	send(owner, propertyChat, chatDraft{OperationID: op(10), Text: "I see the completed service.", Reference: service}, 201)
	for i := 11; i < 62; i++ {
		send(owner, propertyChat, chatDraft{OperationID: op(i), Text: fmt.Sprintf("History %d", i)}, 201)
	}
	recent := list(owner, propertyChat, "", 200)
	if len(recent.Messages) != chatPageSize || !recent.HasEarlier {
		t.Fatalf("latest message window length = %d, hasEarlier=%v", len(recent.Messages), recent.HasEarlier)
	}
	earlier := list(owner, propertyChat, fmt.Sprintf("?before=%d", recent.Messages[0].Sequence), 200)
	combined := append(earlier.Messages, recent.Messages...)
	if len(combined) != 55 || earlier.HasEarlier || combined[0].ID != initial.ID || combined[2].ID != reply.ID ||
		!slices.IsSortedFunc(combined, func(a, b chatMessage) int { return cmp.Compare(a.Sequence, b.Sequence) }) {
		t.Fatal("pagination lost, repeated, or reordered conversation messages")
	}
}
