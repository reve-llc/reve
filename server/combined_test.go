package main

import (
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestCombinedWorkspace(t *testing.T) {
	db := workspaceTestDatabase(t)
	ctx := t.Context()
	password := token()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := seed(ctx, db, password); err != nil {
		t.Fatal(err)
	}
	handler := (&app{db: db, objects: &testStore{}, pushEnabled: true}).handler()
	do := workspaceTestRequester(t, handler)
	login := workspaceTestSignIn(t, do, password)
	const email = "mateo@example.test"
	first, second := login(email), login(email)
	get := func(key string) workspaceAccess {
		var access workspaceAccess
		if err := json.Unmarshal(do("GET", "/api/v1/workspace", nil, key, nil, 200).Body.Bytes(), &access); err != nil {
			t.Fatal(err)
		}
		return access
	}
	single := get(first)
	if len(single.Profiles) != 1 || slices.Contains(single.Sections, "finance") {
		t.Fatal(single)
	}
	for role, property := range map[string]string{"inspector": casaID, "manager": villaID, "owner": villaID} {
		invite, err := issueInvitation(ctx, db, email, role, property, nil)
		if err != nil {
			t.Fatal(err)
		}
		do("POST", "/api/v1/invitations/accept", map[string]string{"token": invite.Token, "password": password}, "", nil, 204)
	}
	all := get(second)
	if len(all.Profiles) != 4 || !slices.Contains(all.Sections, "findings") {
		t.Fatal(all)
	}
	ids := map[string]string{}
	for _, p := range all.Profiles {
		ids[p.Role] = p.ID
	}
	contextFor := func(role string) map[string]string {
		return map[string]string{"X-Reve-Context": ids[role], "X-Reve-Profile": ids[role]}
	}
	exec := func(sql string, args ...any) {
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO conversations(property_id,subject) VALUES($1,'House')", villaID)
	for kind, count := range map[string]int{"jobs": 2, "properties": 1, "conversations": 1, "spending-requests": 0} {
		res := do("GET", "/api/v1/workspace/"+kind, nil, first, nil, 200)
		var records []map[string]any
		if err := json.Unmarshal(res.Body.Bytes(), &records); err != nil || len(records) != count {
			t.Fatal(kind, res.Body.String(), err)
		}
	}
	do("GET", "/api/v1/jobs/"+casaJob, nil, first, contextFor("manager"), 404)
	do("GET", "/api/v1/jobs/"+villaJob, nil, second, contextFor("manager"), 200)
	do("GET", "/api/v1/jobs/"+villaJob, nil, second, nil, 404)
	do("GET", "/api/v1/finance", nil, first, contextFor("inspector"), 404)
	do("GET", "/api/v1/workspace", nil, login("ines@example.test"), contextFor("owner"), 403)
	// Sessions and overlapping requests must not move each other's acting profile.
	responses := make(chan int, 8)
	for i := range 8 {
		go func() {
			role, id := "manager", villaJob
			if i%2 == 0 {
				role, id = "worker", casaJob
			}
			r := httptest.NewRequest("GET", "/api/v1/jobs/"+id, nil)
			r.Header.Set("Authorization", "Bearer "+[]string{first, second}[i/2%2])
			r.Header.Set("X-Reve-Context", ids[role])
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			responses <- w.Code
		}()
	}
	for range 8 {
		if code := <-responses; code != 200 {
			t.Errorf("concurrent job read: %d", code)
		}
	}
	exec("INSERT INTO media(id,property_id,job_id,object_key,content_type) VALUES($1,$2,$3,'test','image/jpeg')", villaID, villaID, villaJob)
	do("GET", "/api/v1/media/"+villaID+"?workspaceProfile="+ids["manager"], nil, first, nil, 200)
	do("GET", "/api/v1/media/"+villaID, nil, second, contextFor("worker"), 404)
	do("PUT", "/api/v1/push-device", map[string]string{"installationId": "combined-owner-installation"}, first, contextFor("owner"), 204)
	if err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error { return notifyPropertyOwners(ctx, tx, villaID, "income_received", villaJob, "") }); err != nil {
		t.Fatal(err)
	}
	var recipient string
	if err := db.QueryRow(ctx, "SELECT recipient_id FROM notifications n JOIN notification_push_outbox o ON o.notification_id=n.id").Scan(&recipient); err != nil || recipient != ids["owner"] {
		t.Fatal("wrong push recipient", recipient, err)
	}
	do("GET", "/api/v1/notifications", nil, second, contextFor("worker"), 403)
	do("GET", "/api/v1/notifications", nil, second, contextFor("owner"), 200)
	const fav = "/api/v1/workspace/favorites"
	do("PUT", fav, map[string]any{"favorites": []string{"jobs", "jobs"}}, first, nil, 400)
	do("PUT", fav, map[string]any{"favorites": []string{"finance", "jobs"}}, first, nil, 200)
	if !slices.Equal(get(second).Favorites, []string{"finance", "jobs"}) {
		t.Fatal("favorites lost")
	}
	policy := func(home, operation string, allow bool) {
		exec("INSERT INTO review_policy_events(property_id,operation,allowed,reason) VALUES ($1,$2,$3,'pilot test')", home, operation, allow)
	}
	admin := login("manager@example.test")
	check := inspectionChange{Operation: casaID, Job: casaJob, Action: "assign", Inspector: ids["inspector"], Note: "Check latch"}
	do("POST", "/api/v1/inspections", check, admin, nil, 404)
	policy(casaID, "inspection", true)
	do("POST", "/api/v1/inspections", check, admin, nil, 200)
	policy(casaID, "inspection", false)
	finding := inspectionChange{ID: casaID, Operation: villaID, Action: "passed", Note: "Checked"}
	do("POST", "/api/v1/inspections", finding, first, contextFor("inspector"), 409)
	policy(casaID, "inspection", true)
	do("POST", "/api/v1/inspections", finding, first, contextFor("inspector"), 200)
	do("POST", "/api/v1/inspections", finding, second, contextFor("inspector"), 200)
	exec("INSERT INTO spending_requests(id,property_id,requested_by,operation_id,category,amount,currency,reason) VALUES($1,$2,$3,$4,'Repair',100,'USD','Latch')", villaID, villaID, ids["manager"], casaID)
	decision := spendingDecision{OperationID: villaJob, Decision: "approved"}
	path := "/api/v1/spending-requests/" + villaID + "/decision"
	policy(casaID, "approval", true)
	do("POST", path, decision, second, contextFor("owner"), 409)
	policy(villaID, "approval", true)
	do("POST", path, decision, first, contextFor("owner"), 200)
	// An older pending request on an Admin-only property outranks an Owner decision.
	exec("INSERT INTO property_members VALUES($1,$2)", casaID, ids["manager"])
	exec(`INSERT INTO spending_requests(id,property_id,requested_by,operation_id,category,amount,currency,reason,requested_at)
		VALUES($1,$1,$2,$3,'Repair',50,'USD','Handle',now()-interval '1 day')`, casaID, ids["manager"], villaID)
	exec("INSERT INTO conversations(property_id,job_id,subject) VALUES($1,$2,'Entry')", casaID, casaJob)
	exec(`INSERT INTO chat_messages(conversation_id,author_id,operation_id,body)
		SELECT id,$1,$2,'Check the latch' FROM conversations WHERE property_id=$3`, ids["manager"], villaJob, villaID)
	exec(`INSERT INTO worker_claims(job_id,property_id,worker_id,kind,items,note)
		VALUES($1,$2,$3,'service','[]','Fix handle')`, casaJob, casaID, ids["worker"])
	for _, key := range []string{admin, first} {
		var conversations []conversation
		decodeSchedulingResponse(t, do("GET", "/api/v1/workspace/conversations", nil, key, nil, 200), &conversations)
		if len(conversations) != 2 || conversations[0].PropertyID != villaID {
			t.Errorf("latest conversation should come first: %+v", conversations)
		}
		var requests []spendingRequest
		decodeSchedulingResponse(t, do("GET", "/api/v1/workspace/spending-requests", nil, key, nil, 200), &requests)
		if len(requests) != 2 || requests[0].ID != casaID {
			t.Errorf("pending request should come first: %+v", requests)
		}
		var jobs []job
		decodeSchedulingResponse(t, do("GET", "/api/v1/workspace/jobs", nil, key, nil, 200), &jobs)
		if len(jobs) != 2 || jobs[0].ID != casaJob || jobs[0].OpenClaims != 1 {
			t.Errorf("missing claim count: %+v", jobs)
		}
	}
	var allowed bool
	if err := db.QueryRow(ctx, "SELECT independent_review($1,'reimbursement',$2,$3)", villaID, ids["manager"], ids["worker"]).Scan(&allowed); err != nil || allowed {
		t.Fatal("exception leaked across operations", err)
	}
	exec("DELETE FROM property_members WHERE user_id=$1 OR user_id=$2", ids["manager"], ids["owner"])
	do("GET", "/api/v1/jobs/"+villaJob, nil, first, contextFor("manager"), 403)
	if slices.Contains(get(second).Favorites, "finance") || strings.Contains(do("GET", "/api/v1/workspace/jobs", nil, first, nil, 200).Body.String(), villaID) {
		t.Fatal("revoked membership remained visible")
	}
}
