package main

import (
	"image/color"
	"strings"
	"testing"
	"time"
)

type operationsFixture struct {
	*syncFixture
	path, id, property, manager, worker, inspector string
	rules                                          reservationRules
}

func newOperationsFixture(t *testing.T, property, mode string) *operationsFixture {
	f := &operationsFixture{syncFixture: newSyncFixture(t), property: property}
	f.id = f.connect(property, "Synthetic suite")
	f.configure(mode, "inspect@example.test")
	return f
}

func (f *operationsFixture) configure(mode, inspector string) {
	t, property := f.t, f.property
	ctx := t.Context()
	f.do = workspaceTestRequester(t, (&app{db: f.db, objects: &testStore{}}).handler())
	login := workspaceTestSignIn(t, f.do, f.password)
	f.manager = login("manager@example.test")
	f.path = "/api/v1/booking/accounts/" + f.id + "/operations?propertyId=" + property
	invite, err := issueInvitation(ctx, f.db, inspector, "inspector", property, nil)
	f.check(err)
	f.do("POST", "/api/v1/invitations/accept", map[string]string{"token": invite.Token, "password": f.password, "name": "Inspector"}, "", nil, 204)
	f.inspector = login(inspector)
	var workerID, email, name string
	f.check(f.db.QueryRow(ctx, `SELECT u.id,u.email,p.name FROM users u JOIN property_members m ON u.id=m.user_id JOIN properties p ON p.id=m.property_id WHERE u.role='worker' AND m.property_id=$1`, property).Scan(&workerID, &email, &name))
	f.worker = login(email)
	f.rules = reservationRules{Mode: mode, EveryDays: 1, Standards: "Check the kitchen", CheckoutAccess: "concierge", CheckinMode: "staffed", Services: map[string]serviceRule{}}
	f.check(f.db.QueryRow(ctx, `SELECT id FROM users WHERE role='inspector' AND email=$1`, inspector).Scan(&f.rules.Inspector))
	for i, service := range turnoverServices {
		rule := serviceRule{staffing: staffing{WorkerID: workerID}, Minutes: 45, At: []string{"15:00", "10:00", "11:00", "13:00", "09:00"}[i]}
		if service != "inspection" {
			var template checklistVersion
			decodeSchedulingResponse(t, f.do("POST", "/api/v1/checklist-templates", map[string]any{"title": name + " " + service, "serviceType": service, "steps": []checklistStep{{Title: "Verify", RequiredEvidence: []string{"photo"}}}}, f.manager, nil, 201), &template)
			rule.TemplateID = template.TemplateID
		}
		f.rules.Services[service] = rule
	}
	f.exec(`INSERT INTO property_automation(manager_id,property_id,settings) VALUES($1,$2,'{"zone":"America/Santo_Domingo"}')`, f.admin, property)
	f.request(operationRequest{Action: "save", Rules: f.rules}, 200)
}

func (f *operationsFixture) exec(sql string, args ...any) {
	f.t.Helper()
	_, err := f.db.Exec(f.t.Context(), sql, args...)
	f.check(err)
}

func (f *operationsFixture) request(body any, status int) operationView {
	f.t.Helper()
	var result operationView
	method := "POST"
	if body == nil {
		method = "GET"
	}
	res := f.do(method, f.path, body, f.manager, map[string]string{"X-Reve-Profile": f.admin}, status)
	if status == 200 {
		decodeSchedulingResponse(f.t, res, &result)
	}
	return result
}

func (f *operationsFixture) stay(identity, arrival, departure string) {
	f.exec(`INSERT INTO booking_sync_stays(connection_id,unit_id,identity,kind,revision,arrival,departure,state)
  SELECT $1,id,$2,'reservation.read',1,$3,$4,'confirmed' FROM booking_units WHERE property_id=$5`, f.id, identity, arrival, departure, f.property)
}

func (f *operationsFixture) sweep(at string) {
	f.t.Helper()
	now, err := time.Parse(time.RFC3339, at)
	f.check(err)
	f.check(runReservationOperations(f.t.Context(), f.db, now))
}

const beforeStay = "2099-03-01T10:00:00Z"

func TestReservationOperations(t *testing.T) {
	f := newOperationsFixture(t, casaID, "automatic")
	f.exec(`INSERT INTO booking_inquiries(id,connection_id,unit_id,reference,thread_id,guest,arrival,departure,state)
 SELECT gen_random_uuid(),$1,id,'abc','thread','Synthetic','2099-05-01','2099-05-04','inquiry' FROM booking_units WHERE property_id=$2`, f.id, casaID)
	f.sweep(beforeStay)
	f.expect("SELECT count(*) FROM reservation_jobs", 0)
	f.stay("stay:abc", "2099-05-01", "2099-05-04")
	f.sweep(beforeStay)
	f.exec("UPDATE booking_sync_stays SET revision=revision+1")
	f.sweep(beforeStay)
	f.expect("SELECT count(*) FROM reservation_jobs", 6)
	f.expect("SELECT count(*) FROM reservation_jobs WHERE service='guest_checkin' AND scheduled_at='2099-05-01 19:00Z'", 1)
	f.expect("SELECT count(*) FROM notifications WHERE kind='schedule_changed'", 3)
	f.expect("SELECT count(*) FROM job_entry_status WHERE requirement='checkout' AND released_by IS NULL", 1)
	f.exec("INSERT INTO job_work(job_id,attempt,state,completed_steps,completed_at) SELECT job_id,1,'completed',1,now() FROM reservation_jobs WHERE service='guest_checkin'")
	f.exec(`INSERT INTO job_plans(job_id,access_start,access_end,scheduled_at,access_instructions,property_instructions,problem_spots,task_instructions)
 VALUES($1,'2099-05-05 17:00Z','2099-05-05 18:00Z','2099-05-05 17:00Z','','','{}','Other work')`, casaJob)
	f.exec("UPDATE booking_sync_stays SET revision=revision+1,departure='2099-05-05'")
	f.sweep(beforeStay)
	f.sweep(beforeStay)
	f.expect("SELECT count(*) FROM reservation_jobs WHERE scheduled_at::date='2099-05-05'", 2)
	f.expect("SELECT count(*) FROM reservation_jobs JOIN job_work USING(job_id) WHERE state='completed'", 1)
	view := f.request(nil, 200)
	if len(view.Decisions) != 1 || view.Decisions[0].Outcome != "exception" || !strings.Contains(strings.Join(view.Decisions[0].Exceptions, " "), "conflicting") {
		t.Fatalf("%+v", view.Decisions)
	}
	f.exec("UPDATE job_plans SET scheduled_at='2099-05-06 17:00Z',access_start='2099-05-06 17:00Z',access_end='2099-05-06 18:00Z' WHERE job_id=$1", casaJob)
	retry := operationRequest{Action: "apply", Event: view.Decisions[0].Event, Revision: view.Revision}
	f.request(retry, 200)
	f.request(retry, 409)
	f.expect("SELECT count(*) FROM reservation_jobs WHERE scheduled_at::date='2099-05-05'", 3)
	f.expect("SELECT count(*) FROM notifications WHERE kind='schedule_changed'", 6)
}

func TestReservationOperationsOfflineCancellation(t *testing.T) {
	f := newOperationsFixture(t, casaID, "automatic")
	f.stay("stay:abc", "2099-05-01", "2099-05-04")
	f.sweep(beforeStay)
	f.exec(`INSERT INTO job_work(job_id,attempt,state,completed_steps,completed_at) SELECT job_id,1,'completed',1,now() FROM reservation_jobs WHERE service='guest_checkin'`)
	f.exec(`INSERT INTO worker_claims(job_id,property_id,worker_id,kind,items,note)
 SELECT job_id,$1,worker_id,'service','[]','Record' FROM reservation_jobs WHERE service='guest_checkin'`, casaID)
	f.exec(`INSERT INTO spending_requests(property_id,job_id,requested_by,operation_id,category,amount,currency,reason)
    SELECT $1,job_id,$2,gen_random_uuid(),'Service',20,'USD','Arrival' FROM reservation_jobs WHERE service='guest_checkin'`, casaID, f.admin)
	f.exec("UPDATE booking_sync_stays SET revision=revision+1,state='cancelled'")
	f.sweep("2099-05-02T14:00:00Z")
	f.expect("SELECT count(*) FROM jobs WHERE withdrawn_at IS NOT NULL", 4)
	f.expect("SELECT count(*) FROM worker_claims", 1)
	f.expect("SELECT count(*) FROM spending_requests WHERE amount=20", 1)
	var id, checkout string
	f.check(f.db.QueryRow(t.Context(), "SELECT job_id FROM reservation_jobs WHERE service='housekeeping' AND occurrence=1").Scan(&id))
	f.check(f.db.QueryRow(t.Context(), "SELECT job_id FROM reservation_jobs WHERE service='guest_checkout'").Scan(&checkout))
	f.do("GET", "/api/v1/jobs/"+checkout, nil, f.worker, nil, 404)
	path := "/api/v1/jobs/" + id
	f.do("POST", path+"/visit", map[string]string{"operationId": casaJob, "kind": "arrival", "at": "2099-05-02T13:05:00Z"}, f.worker, nil, 200)
	f.do("PUT", path+"/work/evidence/"+villaJob+"?attempt=1&step=0&advance=true", evidenceJPEG(t, color.White), f.worker, nil, 200)
	f.sweep("2099-05-03T14:00:00Z")
	f.expect("SELECT count(*) FROM job_work_evidence", 1)
	f.expect("SELECT count(*) FROM job_work WHERE state='completed'", 2)
}

func TestReservationOperationModes(t *testing.T) {
	f := newOperationsFixture(t, villaID, "observation")
	f.stay("stay:abc", "2099-05-01", "2099-05-04")
	f.sweep(beforeStay)
	v := f.request(nil, 200)
	if len(v.Decisions) != 1 || v.Decisions[0].Outcome != "observed" || len(v.Decisions[0].Changes) != 6 {
		t.Fatal(v)
	}
	f.request(operationRequest{Action: "apply", Revision: v.Revision, Event: v.Decisions[0].Event}, 409)
	f.rules.Mode = "manual"
	f.request(operationRequest{Action: "save", Revision: v.Revision, Rules: f.rules}, 200)
	f.sweep(beforeStay)
	f.rules.Mode = "assisted"
	v = f.request(operationRequest{Action: "save", Revision: 2, Rules: f.rules}, 200)
	f.expect("SELECT count(*) FROM reservation_jobs", 0)
	f.expect("SELECT count(*) FROM notifications WHERE recipient_id<>$1", 0, f.admin)
	stale := operationRequest{Action: "apply", Revision: v.Revision, Event: v.Decisions[0].Event}
	f.exec("UPDATE booking_sync_stays SET revision=revision+1,arrival='2099-05-02'")
	f.request(stale, 409)
	f.sweep(beforeStay)
	v = f.request(nil, 200)
	f.request(operationRequest{Action: "apply", Revision: v.Revision, Event: v.Decisions[0].Event}, 200)
	f.expect("SELECT count(*) FROM reservation_jobs", 5)
	f.do("GET", f.path, nil, f.worker, nil, 403)
	f.do("GET", f.path, nil, f.manager, nil, 409)
}

func TestReservationReadiness(t *testing.T) {
	f := newOperationsFixture(t, casaID, "automatic")
	f.stay("stay:next", "2099-05-04", "2099-05-06")
	f.sweep(beforeStay)
	f.stay("stay:first", "2099-05-01", "2099-05-04")
	f.sweep(beforeStay)
	var inspection string
	f.check(f.db.QueryRow(t.Context(), "SELECT inspection_id FROM reservation_jobs WHERE service='inspection' ORDER BY scheduled_at LIMIT 1").Scan(&inspection))
	path := "/api/v1/inspections"
	action := inspectionChange{ID: inspection, Operation: villaJob, Action: "passed", Note: "Checked", Photo: evidenceJPEG(t, color.White)}
	f.do("POST", path, action, f.inspector, nil, 409)
	f.exec(`INSERT INTO job_work(job_id,attempt,state,completed_steps,completed_at)
 SELECT job_id,1,'completed',1,now() FROM reservation_jobs WHERE service IN ('guest_checkout','cleaning') AND scheduled_at::date='2099-05-04'`)
	checkin := "SELECT count(*) FROM job_entry_status JOIN reservation_jobs USING(job_id) WHERE service='guest_checkin' AND released_by IS "
	f.expect(checkin+"NULL", 1)
	f.do("POST", path, action, f.inspector, nil, 200)
	f.expect(checkin+"NOT NULL", 1)
	f.exec("INSERT INTO property_members(property_id,user_id) SELECT $1,id FROM users WHERE email='lucia@example.test'", casaID)
	other := workspaceTestSignIn(t, f.do, f.password)("lucia@example.test")
	for _, actor := range []string{f.worker, other} {
		data := f.do("GET", path, nil, actor, nil, 200).Body.String()
		if strings.Contains(data, "Checked") != (actor == f.worker) {
			t.Fatal("unexpected inspection visibility")
		}
	}
}

func TestReservationMissingTurnoverBlocksArrival(t *testing.T) {
	for _, conflict := range []string{"15:00", "17:00"} {
		t.Run(conflict, func(t *testing.T) {
			f := newOperationsFixture(t, casaID, "automatic")
			f.stay("stay:earlier", "2099-04-28", "2099-05-01")
			f.stay("stay:next", "2099-05-04", "2099-05-06")
			f.sweep(beforeStay)
			f.exec(`INSERT INTO job_work(job_id,attempt,state,completed_steps,completed_at)
   SELECT job_id,1,'completed',1,now() FROM reservation_jobs WHERE service='cleaning' AND scheduled_at::date='2099-05-01'`)
			f.exec("UPDATE inspections SET state='passed'")
			f.exec(`INSERT INTO job_plans(job_id,access_start,access_end,scheduled_at,access_instructions,property_instructions,problem_spots,task_instructions)
   VALUES($1,$2,$2::timestamptz+interval '30 minutes',$2,'','','{}','Other work')`, casaJob, "2099-05-04 "+conflict+"Z")
			f.stay("stay:middle", "2099-05-01", "2099-05-04")
			f.sweep(beforeStay)
			var arrival string
			f.check(f.db.QueryRow(t.Context(), "SELECT job_id FROM reservation_jobs WHERE service='guest_checkin' AND scheduled_at::date='2099-05-04'").Scan(&arrival))
			job := getScheduledJob(t, f.do("GET", "/api/v1/jobs/"+arrival, nil, f.worker, nil, 200))
			if job.EntryGate == nil || job.EntryGate.State != "blocked" || job.EntryGate.PrerequisiteJobID != nil {
				t.Fatal(job.EntryGate)
			}
			f.exec("DELETE FROM job_plans WHERE job_id=$1", casaJob)
			v := f.request(nil, 200)
			f.request(operationRequest{Action: "apply", Revision: v.Revision, Event: v.Decisions[0].Event}, 200)
			f.expect("SELECT count(*) FROM job_entry_status WHERE job_id=$1 AND prerequisite_job_id IS NOT NULL AND released_by IS NULL", 1, arrival)
		})
	}
}

func TestReservationProtectedWork(t *testing.T) {
	f := newOperationsFixture(t, casaID, "automatic")
	f.stay("stay:abc", "2099-05-01", "2099-05-04")
	f.sweep(beforeStay)
	f.exec(`UPDATE job_plans SET scheduled_at=scheduled_at+interval '5 minutes' WHERE job_id IN
   (SELECT job_id FROM reservation_jobs WHERE service='cleaning')`)
	f.exec(`INSERT INTO job_work(job_id,attempt,state,completed_steps)
    SELECT job_id,1,'in_progress',0 FROM reservation_jobs WHERE service='guest_checkout'`)
	f.exec("UPDATE booking_sync_stays SET departure='2099-05-05', revision=revision+1")
	f.sweep(beforeStay)
	v := f.request(nil, 200)
	issues := strings.Join(v.Decisions[0].Exceptions, " ")
	if !strings.Contains(issues, "manual override") || !strings.Contains(issues, "in progress") {
		t.Fatal(issues)
	}
	f.expect("SELECT count(*) FROM job_plans WHERE scheduled_at='2099-05-04 15:05Z'", 1)
	f.expect("SELECT count(*) FROM job_plans WHERE scheduled_at='2099-05-04 14:00Z'", 1)
	f.request(operationRequest{Action: "dismiss", Revision: v.Revision, Event: v.Decisions[0].Event}, 200)
	f.sweep(beforeStay)
	f.expect("SELECT count(*) FROM reservation_decisions WHERE outcome='dismissed'", 1)
}

func TestReservationManualArrivalKeepsTurnover(t *testing.T) {
	f := newOperationsFixture(t, casaID, "automatic")
	f.stay("stay:abc", "2099-05-01", "2099-05-04")
	f.sweep(beforeStay)
	var clean, version, inspection string
	f.check(f.db.QueryRow(t.Context(), "SELECT job_id FROM reservation_jobs WHERE service='cleaning'").Scan(&clean))
	f.check(f.db.QueryRow(t.Context(), "SELECT inspection_id FROM reservation_jobs WHERE service='inspection'").Scan(&inspection))
	rule := f.rules.Services[guestCheckinService]
	f.check(f.db.QueryRow(t.Context(), "SELECT id FROM checklist_versions WHERE template_id=$1", rule.TemplateID).Scan(&version))
	at := time.Date(2099, 5, 4, 19, 0, 0, 0, time.UTC)
	arrival := getScheduledJob(t, f.do("POST", "/api/v1/jobs", scheduleJobRequest{
		Title: "Manual check-in", PropertyID: casaID, WorkerID: rule.WorkerID, ChecklistVersionID: version,
		AccessStart: at, AccessEnd: at.Add(time.Hour), ScheduledAt: &at, CheckinMode: "staffed", PrerequisiteJobID: clean,
	}, f.manager, nil, 201))
	f.exec("UPDATE booking_sync_stays SET revision=revision+1,state='cancelled'")
	f.sweep(beforeStay)
	f.expect("SELECT count(*) FROM reservation_jobs r JOIN jobs j ON r.job_id=j.id WHERE j.withdrawn_at IS NULL AND service IN ('guest_checkout','cleaning','inspection')", 3)
	f.do("GET", "/api/v1/jobs/"+clean, nil, f.manager, nil, 200)
	f.expect("SELECT count(*) FROM job_entry_status WHERE job_id=$1 AND released_by IS NULL", 1, arrival.ID)
	f.exec(`INSERT INTO job_work(job_id,attempt,state,completed_steps,completed_at) SELECT job_id,1,'completed',1,now() FROM reservation_jobs WHERE service IN ('guest_checkout','cleaning')`)
	f.expect("SELECT count(*) FROM job_entry_status WHERE job_id=$1 AND released_by IS NULL", 1, arrival.ID)
	f.do("POST", "/api/v1/inspections", inspectionChange{ID: inspection, Operation: villaJob, Action: "passed", Note: "Checked", Photo: evidenceJPEG(t, color.White)}, f.inspector, nil, 200)
	f.expect("SELECT count(*) FROM job_entry_status WHERE job_id=$1 AND released_by='verification'", 1, arrival.ID)
}
