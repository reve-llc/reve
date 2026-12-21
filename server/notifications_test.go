package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func verifyNotifications(t *testing.T, db *pgxpool.Pool,
	do func(string, string, any, string, map[string]string, int) *httptest.ResponseRecorder,
	manager, worker, owner, otherOwner string, freshOwnerSession func() string,
) {
	t.Helper()
	ctx := t.Context()
	const inbox = "/api/v1/notifications"
	const device = "/api/v1/push-device"
	const casa = "/api/v1/properties/" + casaID
	const villa = "/api/v1/properties/" + villaID
	const prefs = "/notification-preferences"
	const installation = "fixture-android-installation"
	id := func(n int) string { return fmt.Sprintf("98000000-0000-4000-8000-%012x", n) }
	api := func(method, path string, body any, user string, status int) *httptest.ResponseRecorder {
		t.Helper()
		return do(method, path, body, user, nil, status)
	}
	preference := func(path, user string) notificationPreferences {
		t.Helper()
		var result notificationPreferences
		decodeSchedulingResponse(t, api("GET", path+prefs, nil, user, 200), &result)
		return result
	}
	setPreferences := func(path, user string, income bool, mode string, types ...string) {
		t.Helper()
		api("PUT", path+prefs, notificationPreferenceInput{&income, mode, types}, user, 200)
	}
	list := func(user string) []notification {
		t.Helper()
		var items []notification
		decodeSchedulingResponse(t, api("GET", inbox, nil, user, 200), &items)
		return items
	}
	related := func(key, recordID string, count int) notification {
		t.Helper()
		items := slices.DeleteFunc(list(key), func(item notification) bool { return item.RecordID != recordID })
		if len(items) != count {
			t.Fatalf("record %s has %d alerts, want %d", recordID, len(items), count)
		}
		if count == 0 {
			return notification{}
		}
		return items[0]
	}
	record := func(property string, operation int) (incomeReceipt, incomeDraft) {
		t.Helper()
		draft := incomeDraft{OperationID: id(operation), receiptValues: receiptValues{
			Amount: "198.50", Currency: "DOP", ReceivedDate: "2026-12-17", Reference: fmt.Sprintf("Notification deposit %d", operation),
		}}
		var receipt incomeReceipt
		decodeSchedulingResponse(t, api("POST", property+"/income-receipts", draft, manager, 201), &receipt)
		return receipt, draft
	}
	dispatch := func(sender notificationSender, want bool) {
		t.Helper()
		got, err := sendNextNotification(ctx, db, sender)
		if err != nil || got != want {
			t.Fatalf("notification dispatch = %v, %v, want %v", got, err, want)
		}
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}

	api("GET", inbox, nil, "", 401)
	api("GET", inbox, nil, worker, 403)
	api("GET", casa+prefs, nil, manager, 403)
	api("GET", casa+prefs, nil, otherOwner, 404)
	api("PUT", casa+prefs, map[string]any{"incomeEnabled": true, "serviceMode": "selected"}, owner, 400)
	for _, property := range []string{casa, villa} {
		if selected := preference(property, owner); !selected.IncomeEnabled || selected.ServiceMode != "none" || len(selected.ServiceTypes) != 0 {
			t.Fatalf("unexpected default preferences: %+v", selected)
		}
	}

	deviceBody := map[string]string{"installationId": installation}
	api("PUT", device, deviceBody, owner, 204)
	receipt, original := record(casa, 1)
	api("POST", casa+"/income-receipts", original, manager, 200)
	item := related(owner, receipt.ID, 1)
	if item.Kind != "income_received" || item.PropertyID != casaID || item.ReadAt != nil {
		t.Fatalf("incorrect income alert: %+v", item)
	}
	related(otherOwner, receipt.ID, 0)
	api("GET", inbox+"/"+item.ID, nil, otherOwner, 404)
	api("PUT", inbox+"/"+item.ID+"/read", nil, otherOwner, 404)
	api("PUT", inbox+"/"+item.ID+"/read", nil, owner, 204)
	read := related(owner, receipt.ID, 1)
	api("PUT", inbox+"/"+item.ID+"/read", nil, owner, 204)
	if read.ReadAt == nil || !reflect.DeepEqual(related(owner, receipt.ID, 1).ReadAt, read.ReadAt) {
		t.Fatal("reading the inbox item was not idempotent")
	}
	original.OperationID, original.ExpectedVersion, original.Amount, original.Reason = id(2), 1, "192.50", "Adjusted deposit"
	api("POST", "/api/v1/income-receipts/"+receipt.ID+"/corrections", original, manager, 201)
	related(owner, receipt.ID, 1)
	var calls int
	stub := testNotificationSender(func(_ context.Context, recipient, alert string) error {
		calls++
		if recipient != installation || alert != item.ID {
			t.Fatalf("received push payload for the wrong notification: %q %q", recipient, alert)
		}
		if calls == 1 {
			return &fcmSendError{status: 503, retryAfter: 2 * time.Minute}
		}
		return nil
	})
	dispatch(stub, true)
	dispatch(stub, false)
	var attempts int
	var paused bool
	if err := db.QueryRow(ctx, `SELECT attempts,next_attempt_at>now()+interval '1 minute'
		FROM notification_push_outbox WHERE notification_id=$1`, item.ID).Scan(&attempts, &paused); err != nil || attempts != 1 || !paused {
		t.Fatalf("transient delivery was not retained for retry: %d %v %v", attempts, paused, err)
	}
	related(owner, receipt.ID, 1)
	exec("UPDATE notification_push_outbox SET next_attempt_at=now()")
	dispatch(stub, true)
	dispatch(stub, false)
	if calls != 2 {
		t.Fatalf("got %d provider requests", calls)
	}

	silenced := testNotificationSender(func(context.Context, string, string) error {
		t.Error("an ineligible registration reached the provider")
		return nil
	})
	record(casa, 3)
	api("DELETE", device, nil, owner, 204)
	dispatch(silenced, false)
	api("PUT", device, deviceBody, owner, 204)
	record(casa, 4)
	alternateOwnerSession := freshOwnerSession()
	api("PUT", device, deviceBody, alternateOwnerSession, 204)
	dispatch(silenced, false)
	record(casa, 5)
	exec("UPDATE sessions SET expires_at=now() WHERE token_hash=$1", tokenHash(alternateOwnerSession))
	dispatch(silenced, true)
	dispatch(silenced, false)
	api("DELETE", "/api/v1/session", nil, alternateOwnerSession, 204)
	api("PUT", device, deviceBody, owner, 204)
	record(casa, 6)
	api("DELETE", "/api/v1/session", nil, owner, 204)
	dispatch(silenced, false)
	owner = freshOwnerSession()
	api("PUT", device, deviceBody, owner, 204)
	firstReceipt, _ := record(casa, 50)
	first := related(owner, firstReceipt.ID, 1)
	started := make(chan string, 1)
	release := make(chan struct{})
	dispatched := make(chan error, 1)
	go func() {
		ok, err := sendNextNotification(ctx, db, testNotificationSender(func(ctx context.Context, _ string, id string) error {
			started <- id
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}))
		if !ok && err == nil {
			err = errors.New("no delivery claimed by first dispatcher")
		}
		dispatched <- err
	}()
	select {
	case claimed := <-started:
		if claimed != first.ID {
			t.Fatalf("claimed %s, want %s", claimed, first.ID)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("notification delivery did not reach the provider")
	}
	persistedDuringSend, _ := record(casa, 51)
	related(owner, persistedDuringSend.ID, 1)
	dispatch(silenced, false)
	close(release)
	if err := <-dispatched; err != nil {
		t.Fatal(err)
	}
	dispatch(testNotificationSender(func(context.Context, string, string) error { return errUnregisteredDevice }), true)
	dispatch(silenced, false)

	setPreferences(casa, owner, false, "selected", "repair")
	setPreferences(villa, owner, true, "all")
	absent, _ := record(casa, 7)
	recorded, _ := record(villa, 8)
	related(owner, absent.ID, 0)
	related(owner, recorded.ID, 1)
	related(otherOwner, recorded.ID, 1)

	var workers []struct{ ID, Name string }
	decodeSchedulingResponse(t, api("GET", casa+"/workers", nil, manager, 200), &workers)
	for i, service := range []string{"repair", "inspection", "repair"} {
		var template checklistVersion
		decodeSchedulingResponse(t, api("POST", "/api/v1/checklist-templates", map[string]any{
			"title": "Alert test " + id(i+20), "serviceType": service, "steps": []checklistStep{{Title: "Verify service", RequiredEvidence: []string{"photo"}}},
		}, manager, 201), &template)
		job := getScheduledJob(t, api("POST", "/api/v1/jobs", map[string]any{
			"title": "Alert service " + id(i+20), "propertyId": casaID, "workerId": workers[0].ID, "checklistVersionId": template.ID,
			"accessStart": "2027-01-02T13:00:00Z", "accessEnd": "2027-01-02T15:00:00Z", "scheduledAt": "2027-01-02T14:00:00Z",
		}, manager, 201))
		related(owner, job.ID, 0)
		path := "/api/v1/jobs/" + job.ID + "/work"
		if i == 2 {
			api("POST", path, operationInput{ID: id(40), Attempt: 1, Kind: "block", Note: "Access unavailable"}, worker, 200)
			api("POST", path, operationInput{ID: id(41), Attempt: 1, Kind: "exception", Note: "Close without verification"}, manager, 200)
		} else {
			do("PUT", path+"/evidence/"+id(90+i)+"?attempt=1&step=0", evidenceJPEG(t, color.White), worker, nil, 200)
			step := 0
			complete := operationInput{ID: id(30 + i), Attempt: 1, Kind: "step", Step: &step}
			api("POST", path, complete, worker, 200)
			api("POST", path, complete, worker, 200)
		}
		if i == 0 {
			if item := related(owner, job.ID, 1); item.Kind != "service_completed" {
				t.Fatalf("incorrect completion alert: %+v", item)
			}
		} else {
			related(owner, job.ID, 0)
		}
		related(otherOwner, job.ID, 0)
	}
	if !slices.Contains(preference(casa, owner).AvailableServiceTypes, "inspection") {
		t.Fatal("the property's scheduled service types are unavailable in preferences")
	}
	var requests []spendingRequest
	decodeSchedulingResponse(t, api("GET", "/api/v1/spending-requests", nil, owner, 200), &requests)
	if !slices.ContainsFunc(requests, func(request spendingRequest) bool { return request.Status == "pending" }) {
		t.Fatal("notification preferences hid pending spending decisions")
	}
}

type testNotificationSender func(context.Context, string, string) error

func (send testNotificationSender) send(ctx context.Context, installationID, notificationID string) error {
	return send(ctx, installationID, notificationID)
}

func TestFCMPushPayload(t *testing.T) {
	notifications := make(chan map[string]json.RawMessage, 1)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct{ Message map[string]json.RawMessage }
		if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&input) != nil {
			t.Error("expected an FCM send request")
		}
		notifications <- input.Message
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"error":{"details":[{"errorCode":"UNREGISTERED"}]}}`)
	}))
	defer provider.Close()
	const id = "98000000-0000-4000-8000-000000000001"
	sender := fcmSender{provider.Client(), provider.URL}
	if err := sender.send(t.Context(), "android-id", id); !errors.Is(err, errUnregisteredDevice) {
		t.Fatalf("provider error = %v", err)
	}
	message := <-notifications
	if len(message) != 3 || string(message["fid"]) != `"android-id"` ||
		string(message["data"]) != `{"notificationId":"`+id+`"}` || message["android"] == nil {
		t.Fatalf("unexpected information in push payload: %v", message)
	}
}
