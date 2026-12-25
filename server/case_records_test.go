package main

import (
	"encoding/json"
	"image/color"
	"strings"
	"testing"
	"time"

	b "github.com/reve-llc/reve/server/integration"
)

type recordsFixture struct {
	*reservationFixture
	path string
	view caseRecordView
	k    caseView
}

func recordFixture(t *testing.T, property string) *recordsFixture {
	f := &recordsFixture{reservationFixture: newReservationFixture(t)}
	f.do = workspaceTestRequester(t, (&app{db: f.db, objects: &testStore{}}).handler())
	c := caseCommand{Action: "open", ConnectionID: f.id, PropertyID: property, UnitID: f.unit, Kind: "guest", Category: "cleaning", Severity: "major", Responsible: "host", Note: "Kitchen needs attention"}
	m := f.incoming("records")
	m.File = []byte(emailPDF)
	if property == villaID {
		c.ConnectionID, c.UnitID = f.other, f.calendar(villaID).Units[0].ID
		c.Kind, c.Category, c.Note = "host", "damage", "Broken glass"
		m.ConnectionID, m.UnitID, m.Body = f.other, c.UnitID, "Window broken"
		f.request(f.other, villaID, f.manager, bookingPolicyChange{Action: "enable_simulator"}, 200)
	}
	c.ThreadID = f.receive(m)
	f.k = f.recordCase(caseView{}, 701, c, 200)
	f.path = casePath + "/" + f.k.ID
	f.read()
	return f
}

func (f *recordsFixture) read() {
	f.t.Helper()
	decodeSchedulingResponse(f.t, f.do("GET", f.path+"/records", nil, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200), &f.view)
}
func (f *recordsFixture) command(i int, action string) caseRecordCommand {
	return caseRecordCommand{ID: reservationID(i), Revision: f.view.Revision, CaseRevision: f.view.CaseRevision, Action: action}
}
func (f *recordsFixture) apply(in caseRecordCommand, status int) {
	f.t.Helper()
	res := f.do("POST", f.path+"/records", in, f.manager, map[string]string{"X-Reve-Profile": f.admin}, status)
	if status == 200 {
		decodeSchedulingResponse(f.t, res, &f.view)
	}
}
func (f *recordsFixture) source(kind string) caseSource {
	f.t.Helper()
	for _, s := range f.view.Sources {
		if s.Kind == kind {
			return s
		}
	}
	f.t.Fatalf("missing %s: %+v", kind, f.view.Sources)
	return caseSource{}
}
func (f *recordsFixture) link(i int, kind, id string) {
	f.t.Helper()
	in := f.command(i, "link")
	in.Kind, in.Source = kind, id
	f.apply(in, 200)
	f.apply(in, 200)
}
func (f *recordsFixture) exec(sql string, args ...any) {
	f.t.Helper()
	_, err := f.db.Exec(f.t.Context(), sql, args...)
	f.check(err)
}

func TestCaseRecordsDamageAndRecovery(t *testing.T) {
	f := recordFixture(t, villaID)
	var worker string
	f.check(f.db.QueryRow(t.Context(), `SELECT worker_id FROM jobs WHERE id=$1`, villaJob).Scan(&worker))
	f.exec(`INSERT INTO inspections(id,job_id,assigned_by,inspector,standards,required) VALUES($1,$1,$2,$2,'Window',false)`, villaJob, f.admin)
	f.exec(`INSERT INTO inspection_events(operation,inspection,actor,action,severity,note,photo) VALUES($1,$1,$2,'maintenance','major','Glass', $3)`, villaJob, f.admin, evidenceJPEG(t, color.White))
	f.exec(`INSERT INTO worker_claims(id,property_id,job_id,worker_id,kind,items,note) VALUES($1,$2,$1,$3,'service','[]','Technician needed')`, villaJob, villaID, worker)
	f.exec(`INSERT INTO spending_approval_rules(property_id,currency,category,amount_limit,configured_by)
		SELECT $1,'USD','Repair',50,id FROM users WHERE email='elena@example.test'`, villaID)
	f.link(702, "message", f.source("message").ID)
	f.link(703, "inspection", villaJob)
	f.recordCase(f.k, 735, caseCommand{Action: "evidence", InspectionEvent: villaJob}, 409)
	f.read()
	if !f.source("inspection").Linked {
		t.Fatal("existing inspection evidence missing")
	}
	f.k = f.recordCase(f.k, 704, caseCommand{Action: "evidence", WorkerClaimID: villaJob}, 200)
	f.read()
	if !f.source("worker_claim").Linked {
		t.Fatal("worker link missing")
	}
	var template checklistVersion
	decodeSchedulingResponse(t, f.do("POST", "/api/v1/checklist-templates", map[string]any{"title": "Window", "serviceType": "repair", "steps": []checklistStep{{Title: "Replace glass", RequiredEvidence: []string{"photo"}}}}, f.manager, nil, 201), &template)
	in := f.command(705, "repair")
	in.Template, in.Worker, in.Title = template.ID, worker, "Repair window"
	in.Start = time.Now().UTC().Add(time.Hour)
	in.End = in.Start.Add(time.Hour)
	f.apply(in, 200)
	f.apply(in, 200)
	in.Title = "Different title"
	f.apply(in, 409)
	f.expect("SELECT count(*) FROM jobs WHERE title='Repair window'", 1)
	var id string
	for _, s := range f.view.Sources {
		if s.Kind == "job" && s.Linked {
			id = s.ID
		}
	}
	spend := f.command(706, "spend")
	spend.Kind, spend.Source, spend.Title, spend.Quote = "job", id, "Replace glass", "Pilot estimate"
	spend.Amount, spend.Currency = 10000, "USD"
	f.apply(spend, 200)
	f.apply(spend, 200)
	f.expect("SELECT count(*) FROM spending_requests WHERE amount=100 AND approval_rule_limit=50 AND job_id=$1", 1, id)
	f.expect("SELECT count(*) FROM spending_decisions", 0)
	f.expect("SELECT count(*) FROM worker_claims WHERE resolution IS NULL AND spending_request_id IS NULL", 1)
	f.expect("SELECT count(*) FROM worker_reimbursements", 0)
	f.expect("SELECT count(*) FROM guest_case_matches", 0)
	match := f.command(707, "match")
	match.Reference, match.Currency, match.Amount = "pilot-confirmation", "USD", 6000
	f.apply(match, 409)
	amount := int64(10000)
	f.k = f.recordCase(f.k, 708, caseCommand{Action: "prepare", Remedy: "recovery", Currency: "USD", Amount: &amount, Basis: "Separate rental agreement"}, 200)
	for _, op := range []b.Operation{b.OpSubmitClaim, b.OpEscalateClaim} {
		v := f.policyFixture.read(f.other, villaID)
		f.request(f.other, villaID, f.manager, bookingPolicyChange{Revision: v.Revision, Action: "rule", Rule: bookingRule{Operation: op, Method: b.Simulation, Mode: "automatic", DailyLimit: 1}}, 200)
	}
	f.k = f.recordCase(f.k, 736, caseCommand{Action: "submit", Note: "Inspect the broken window"}, 200)
	f.k = f.recordCase(f.k, 737, caseCommand{Action: "decision", Note: "Initial denial", Amount: new(int64)}, 200)
	f.k = f.recordCase(f.k, 738, caseCommand{Action: "dispute", Note: "Review the photo"}, 200)
	f.k = f.recordCase(f.k, 739, caseCommand{Action: "escalate", Note: "Check repair quote"}, 200)
	if f.k.State != "escalated" {
		t.Fatal(f.k.State)
	}
	f.expect("SELECT count(*) FROM guest_case_receipts WHERE case_id=$1", 2, f.k.ID)
	f.k = f.recordCase(f.k, 709, caseCommand{Action: "resolve", Note: "Damage confirmed", Amount: &amount}, 200)
	f.apply(match, 409)
	f.read()
	f.expect("SELECT count(*) FROM guest_case_settlements WHERE approved=10000 AND matched=0 AND outstanding=10000", 1)
	match.CaseRevision = f.view.CaseRevision
	f.apply(match, 200)
	f.apply(match, 200)
	f.expect("SELECT count(*) FROM guest_case_matches", 1)
	f.expect("SELECT count(*) FROM guest_case_settlements WHERE reference='case:'||case_id AND requested=10000 AND approved=10000 AND matched=6000 AND outstanding=4000", 1)
	f.expect("SELECT count(*) FROM guest_cases WHERE settlement='partial'", 1)
	if !strings.Contains(string(f.view.Settlement), f.k.ID) {
		t.Fatal(string(f.view.Settlement))
	}
	match.ID, match.Revision, match.Amount = reservationID(710), f.view.Revision, 4000
	f.apply(match, 409)
	match.Reference, match.Currency = "second", "DOP"
	f.apply(match, 409)
	match.Currency, match.Amount = "USD", 4001
	f.apply(match, 409)
	match.Amount = 4000
	f.apply(match, 200)
	f.expect("SELECT count(*) FROM guest_cases WHERE settlement='settled'", 1)
	f.expect("SELECT count(*) FROM worker_claims WHERE resolution IS NULL AND spending_request_id IS NULL", 1)
	f.expect("SELECT count(*) FROM worker_reimbursements", 0)
	f.expect("SELECT count(*) FROM finance_journal", 0)
}

func TestCaseRecordsApprovalAndDisclosure(t *testing.T) {
	casaPhoto := reservationID(770)
	f := recordFixture(t, casaID)
	f.exec(`INSERT INTO media(id,property_id,job_id,object_key,content_type) VALUES($1,$2,$3,'clean.jpg','image/jpeg')`, casaPhoto, casaID, casaJob)
	f.exec(`INSERT INTO media(id,property_id,job_id,object_key,content_type,private_to_worker)
		SELECT id,property_id,id,'private.jpg','image/jpeg',worker_id FROM jobs WHERE id=$1`, casaJob)
	forged := f.command(720, "link")
	forged.Source, forged.Kind = villaJob, "job"
	f.apply(forged, 404)
	f.link(721, "job", casaJob)
	f.link(722, "media", casaPhoto)
	f.link(723, "media", casaJob)
	file := f.source("attachment")
	f.link(724, file.Kind, file.ID)
	f.do("GET", f.path+"/records/attachment/"+file.ID, nil, f.manager, nil, 200)
	share := f.command(725, "share")
	share.Source, share.Kind, share.Audience = casaJob, "media", "guest"
	f.apply(share, 409)
	share.Source = casaPhoto
	preview := f.path + "/preview/media/" + casaPhoto
	shared := f.path + "/shared/media/" + casaPhoto
	f.do("GET", preview, nil, f.manager, nil, 404)
	f.apply(share, 200)
	f.do("GET", preview, nil, f.manager, nil, 200)
	f.do("GET", shared, nil, f.owner, nil, 404)
	f.do("GET", f.path+"/preview/media/"+casaJob, nil, f.manager, nil, 404)
	var photos []sharedCasePhoto
	res := f.do("GET", f.path+"/preview", nil, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200)
	f.check(json.Unmarshal(res.Body.Bytes(), &photos))
	if len(photos) != 1 || photos[0].ID != casaPhoto || strings.Contains(res.Body.String(), "private") {
		t.Fatal(res.Body.String())
	}
	share.ID, share.Revision, share.Audience = reservationID(726), f.view.Revision, "owner"
	f.apply(share, 200)
	f.do("GET", shared, nil, f.owner, nil, 200)
	login := workspaceTestSignIn(t, f.do, f.password)
	for _, key := range []string{login("elena@example.test"), login("lucia@example.test")} {
		f.do("GET", shared, nil, key, nil, 404)
		f.do("GET", f.path+"/records/media/"+casaPhoto, nil, key, nil, 404)
		f.do("GET", preview, nil, key, nil, 404)
	}
	share.ID, share.Revision, share.Action = reservationID(727), f.view.Revision, "revoke"
	f.apply(share, 200)
	f.do("GET", shared, nil, f.owner, nil, 404)
	zero := int64(0)
	f.k = f.recordCase(f.k, 728, caseCommand{Action: "resolve", Note: "Verified cleaning", Amount: &zero}, 200)
	f.expect("SELECT count(*) FROM guest_cases WHERE state='resolved' AND settlement='none'", 1)
	f.exec("UPDATE guest_threads SET retain_until=now() WHERE id=$1", f.k.ThreadID)
	f.do("GET", preview, nil, f.manager, nil, 404)
	f.do("GET", f.path+"/records/attachment/"+file.ID, nil, f.manager, nil, 404)
	f.exec("UPDATE jobs SET withdrawn_at=now() WHERE id=$1", casaJob)
	f.do("GET", f.path+"/records/media/"+casaPhoto, nil, f.manager, nil, 404)
}

func TestCaseRecordsFinancialSources(t *testing.T) {
	f := recordFixture(t, casaID)
	for i, property := range []string{casaID, villaID} {
		id := reservationID(750 + i)
		f.exec("INSERT INTO income_receipts(id,property_id) VALUES($1,$2)", id, property)
		f.exec(`INSERT INTO income_receipt_revisions(receipt_id,version,actor_id,operation_id,amount,currency,received_date,reference,reason)
			VALUES($1,1,$2,$1,25,'USD',current_date,'Synthetic','')`, id, f.admin)
		f.exec("INSERT INTO finance_operations(id,actor,action,fingerprint) VALUES($1,$2,'simulation','x')", id, f.admin)
		f.exec(`INSERT INTO finance_items(id,manager,operation,account,reference,counterparty,booked,currency,amount,kind)
			VALUES($1,$2,$1,'mock:pilot',$3,'Synthetic',current_date,'USD',2500,'income')`, id, f.admin, id)
		f.exec(`INSERT INTO finance_journal(id,item,operation,property_id,owner_id,category,evidence,bank,deduction,rate,fee,owner_delta)
			SELECT $1,$1,$1,$2,u.id,'income','Synthetic',2500,0,0,0,2500 FROM users u
			JOIN property_members m ON m.user_id=u.id WHERE u.role='owner' AND m.property_id=$2`, id, property)
	}
	for i, kind := range []string{"journal", "receipt"} {
		forged := f.command(752+i, "link")
		forged.Kind, forged.Source = kind, reservationID(751)
		f.apply(forged, 404)
		f.link(754+i, kind, reservationID(750))
		in := f.command(756+i, "share")
		in.Kind, in.Source, in.Audience = kind, reservationID(750), "guest"
		f.apply(in, 409)
	}
	f.expect("SELECT count(*) FROM guest_case_links WHERE kind IN ('journal','receipt')", 2)
	f.expect("SELECT count(*) FROM guest_case_matches", 0)
	f.expect("SELECT count(*) FROM finance_journal", 2)
}
