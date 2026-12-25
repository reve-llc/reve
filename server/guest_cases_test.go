package main

import (
	"image/color"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

const casePath = "/api/v1/booking/cases"

func (f *reservationFixture) recordCase(k caseView, n int, in caseCommand, status int) caseView {
	f.t.Helper()
	in.Revision = k.Revision
	in.ID = reservationID(n)
	path := casePath
	if k.ID != "" {
		path += "/" + k.ID
	}
	res := f.do("POST", path, in, f.manager, map[string]string{"X-Reve-Profile": f.admin}, status)
	var v caseView
	if status == 200 {
		decodeSchedulingResponse(f.t, res, &v)
	}
	return v
}

func (f *reservationFixture) caseRoute(op b.Operation, mode string, limit int) {
	f.t.Helper()
	f.change(bookingPolicyChange{Action: "rule", Rule: bookingRule{Operation: op, Method: b.Simulation, Mode: mode, DailyLimit: limit}}, 200)
}

func TestGuestCaseComplaintAndDispute(t *testing.T) {
	f := newReservationFixture(t)
	f.caseRoute(b.OpClaims, "automatic", 0)
	id := f.receive(f.incoming("amenities"))
	open := caseCommand{Action: "open", ConnectionID: f.id, PropertyID: casaID, UnitID: f.unit, Kind: "guest", Category: "missing_amenities", Severity: "major", Responsible: "host", ThreadID: id, Note: "Missing kettle"}
	v := f.recordCase(caseView{}, 100, open, 200)
	f.recordCase(caseView{}, 100, open, 200)
	if v.ThreadID != id || v.State != "open" || v.Revision != 1 {
		t.Fatal(v)
	}
	amount := int64(2500)
	refund := caseCommand{Action: "prepare", Remedy: "partial_refund", Currency: "USD", Amount: &amount}
	f.recordCase(v, 101, refund, 409)
	accept := f.startRequest(102, "amenities")
	f.act(104, "propose", accept, 200)
	refund.StayID = f.thread(id, nil).StayID
	v = f.recordCase(v, 105, refund, 200)
	if v.Requested != 2500 || v.StayID == "" || v.Restriction != "" {
		t.Fatal(v)
	}
	statement := caseCommand{Action: "submit", Note: "Request compensation"}
	v = f.recordCase(v, 106, statement, 200)
	if v.State != "open" || !strings.Contains(string(v.History), "claim.submit") || v.Routes[b.OpClaims].Effective != b.Simulation {
		t.Fatal(v, string(v.History))
	}
	f.expect("SELECT count(*) FROM guest_case_receipts", 0)
	v = f.recordCase(v, 107, caseCommand{Action: "manual", Note: "Follow up by phone"}, 200)
	f.caseRoute(b.OpSubmitClaim, "automatic", 1)
	statement.Lost = true
	before := v
	v = f.recordCase(before, 108, statement, 200)
	f.recordCase(before, 108, statement, 200)
	if v.Pending == nil || v.Pending.Outcome != "pending" || v.State != "open" || v.ExternalID != "" {
		t.Fatal(v)
	}
	f.recordCase(v, 109, statement, 409)
	v = f.recordCase(v, 110, caseCommand{Action: "reconcile", ProposalID: v.Pending.ID}, 200)
	if v.State != "submitted" || v.ExternalID == "" || v.Pending != nil {
		t.Fatal(v)
	}
	f.expect("SELECT count(*) FROM guest_case_receipts", 1)
	f.caseRoute(b.OpRespondToClaim, "assisted", 0)
	v = f.recordCase(v, 111, caseCommand{Action: "respond", Note: "We replaced the kettle."}, 200)
	if v.Pending == nil || v.Pending.Outcome != "approval" {
		t.Fatal(v)
	}
	v = f.recordCase(v, 112, caseCommand{Action: "approve", ProposalID: v.Pending.ID}, 200)
	zero := int64(0)
	v = f.recordCase(v, 113, caseCommand{Action: "decision", Note: "Denied", Amount: &zero}, 200)
	v = f.recordCase(v, 114, caseCommand{Action: "dispute", Note: "Review the receipt"}, 200)
	v = f.recordCase(v, 115, caseCommand{Action: "escalate", Note: "Please reconsider"}, 200)
	if v.State != "disputed" || !strings.Contains(string(v.History), "claim.escalate") {
		t.Fatal(v)
	}
	f.caseRoute(b.OpEscalateClaim, "manual", 0)
	v = f.recordCase(v, 116, caseCommand{Action: "escalate", Note: "Receipt attached"}, 200)
	if v.Pending == nil || v.Pending.Outcome != "manual" {
		t.Fatal(v)
	}
	v = f.recordCase(v, 117, caseCommand{Action: "decide", ProposalID: v.Pending.ID}, 200)
	if v.State != "escalated" {
		t.Fatal(v)
	}
	v = f.recordCase(v, 118, caseCommand{Action: "resolve", Note: "Refund approved", Amount: &amount}, 200)
	if v.State != "resolved" || v.Settlement != "pending" || v.Approved == nil || *v.Approved != amount {
		t.Fatal(v)
	}
	f.expect("SELECT count(*) FROM guest_case_receipts", 3)
	f.expect("SELECT count(*) FROM worker_claims", 0)
	f.recordCase(v, 119, statement, 409)
}

func TestGuestCaseCutoffsAndPropertyScope(t *testing.T) {
	for _, fixture := range []struct {
		channel, category string
		days              int
	}{{"airbnb", "damage", 14}, {"vrbo", "damage_deposit", 7}} {
		t.Run(fixture.channel, func(t *testing.T) {
			f := newReservationFixture(t)
			ctx := t.Context()
			unit := f.calendar(villaID).Units[0].ID
			_, err := f.db.Exec(ctx, "UPDATE booking_connections SET channel=$1 WHERE id=$2", fixture.channel, f.other)
			f.check(err)
			f.request(f.other, villaID, f.manager, bookingPolicyChange{Action: "enable_simulator"}, 200)
			f.request(f.other, villaID, f.manager, bookingPolicyChange{Action: "rule", Revision: 1, Rule: bookingRule{Operation: b.OpSubmitClaim, Method: b.Simulation, Mode: "automatic", DailyLimit: 1}}, 200)
			open := caseCommand{Action: "open", ConnectionID: f.other, PropertyID: villaID, UnitID: unit, Kind: "host", Category: fixture.category, Severity: "critical", Responsible: "guest", Note: "Broken window"}
			v := f.recordCase(caseView{}, 200, open, 200)
			amount := int64(10000)
			v = f.recordCase(v, 201, caseCommand{Action: "prepare", Remedy: "recovery", Currency: "USD", Amount: &amount, Basis: "Separate documented rental agreement"}, 200)
			if !v.SubmitUntil.Equal(v.CreatedAt.AddDate(0, 0, fixture.days)) || v.Restriction == "" {
				t.Fatal(v)
			}
			photo := evidenceJPEG(t, color.White)
			for _, job := range []string{casaJob, villaJob} {
				_, err = f.db.Exec(ctx, `INSERT INTO inspections(id,job_id,assigned_by,inspector,standards,required) VALUES($1,$1,$2,$2,'Glass',false)`, job, f.admin)
				f.check(err)
				_, err = f.db.Exec(ctx, `INSERT INTO inspection_events(operation,inspection,actor,action,note,severity,photo) VALUES($1,$1,$2,'maintenance','Broken','major',$3)`, job, f.admin, photo)
				f.check(err)
			}
			f.recordCase(v, 202, caseCommand{Action: "evidence", InspectionEvent: casaJob}, 404)
			v = f.recordCase(v, 203, caseCommand{Action: "evidence", InspectionEvent: villaJob}, 200)
			if v.Restriction != "" {
				t.Fatal(v.Restriction)
			}
			path := casePath + "/" + v.ID
			f.do("GET", path+"/photos/"+villaJob, nil, f.manager, nil, 200)
			f.do("GET", path+"/photos/"+casaJob, nil, f.manager, nil, 404)
			f.do("GET", path+"/photos/"+villaJob, nil, f.owner, nil, 404)
			f.do("GET", path, nil, f.owner, nil, 404)
			f.check(pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error {
				k, p, err := loadGuestCase(ctx, tx, f.admin, v.ID)
				if err != nil {
					return err
				}
				for _, delta := range []time.Duration{-time.Nanosecond, 0, time.Nanosecond} {
					reason, err := k.restriction(ctx, tx, p, k.SubmitUntil.Add(delta))
					if err != nil {
						return err
					}
					if (reason == "") != (delta < 0) {
						t.Fatal(delta, reason)
					}
				}
				return nil
			}))
			_, err = f.db.Exec(ctx, `UPDATE guest_cases SET created_at=created_at-interval '20 days',submit_until=submit_until-interval '20 days' WHERE id=$1`, v.ID)
			f.check(err)
			v = f.recordCase(v, 204, caseCommand{Action: "submit", Note: "Damage recovery"}, 200)
			if v.State != "open" || !strings.Contains(string(v.History), "cutoff passed") || !strings.Contains(string(v.History), "escalated") {
				t.Fatal(string(v.History))
			}
			f.expect("SELECT count(*) FROM guest_case_receipts", 0)
			_, err = f.db.Exec(ctx, `DELETE FROM property_members WHERE user_id=$1 AND property_id=$2`, f.admin, villaID)
			f.check(err)
			f.do("GET", path+"/photos/"+villaJob, nil, f.manager, nil, 404)
			f.do("GET", path, nil, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 404)
		})
	}
}

func TestGuestCaseRecheckBeforeAward(t *testing.T) {
	for _, action := range []string{"cancel", "no_show"} {
		t.Run(action, func(t *testing.T) {
			f := newReservationFixture(t)
			f.caseRoute(b.OpSubmitClaim, "assisted", 0)
			create := newInquiry("stale")
			create.Kind = "create"
			create.Arrival, create.Departure = "2099-07-11", "2099-07-14"
			f.act(1, "propose", create, 200)
			stay := f.calendar(casaID).Stays[0]
			v := f.recordCase(caseView{}, 300, caseCommand{Action: "open", ConnectionID: f.id, PropertyID: casaID, UnitID: f.unit, Kind: "guest", Category: "cleaning", Severity: "minor", Responsible: "admin", Note: "Refund cleaning fee"}, 200)
			amount := int64(3000)
			request := caseCommand{Action: "prepare", Remedy: "partial_refund", Currency: "USD", Amount: &amount, StayID: stay.ID}
			v = f.recordCase(v, 301, request, 200)
			v = f.recordCase(v, 302, caseCommand{Action: "submit", Note: "Claim cleaning fee"}, 200)
			f.act(2, "propose", reservationCommand{Kind: action, Target: stay.ID, Revision: 1}, 200)
			v = f.recordCase(v, 303, caseCommand{Action: "approve", ProposalID: v.Pending.ID}, 200)
			f.expect("SELECT count(*) FROM guest_case_receipts", 0)
			award := caseCommand{Action: "resolve", Amount: &amount, Note: "Cleaning refund"}
			f.recordCase(v, 304, award, 409)
			f.expect("SELECT count(*) FROM guest_cases WHERE settlement='pending'", 0)
			request.Basis = "Separate advance payment for cleaning"
			v = f.recordCase(v, 305, request, 200)
			v = f.recordCase(v, 306, award, 200)
			if v.Settlement != "pending" || v.ExternalID != "" {
				t.Fatal(v)
			}
		})
	}
}

func TestGuestCaseModesAndLimits(t *testing.T) {
	f := newReservationFixture(t)
	open := caseCommand{Action: "open", ConnectionID: f.id, PropertyID: casaID, UnitID: f.unit, Kind: "guest", Category: "access", Severity: "minor", Responsible: "admin", Note: "Access code delayed"}
	statement := caseCommand{Action: "submit", Note: "Check arrival instructions"}
	f.caseRoute(b.OpSubmitClaim, "observation", 0)
	first := f.recordCase(caseView{}, 400, open, 200)
	first = f.recordCase(first, 401, statement, 200)
	if first.State != "open" || first.Pending != nil || !strings.Contains(string(first.History), "observed") {
		t.Fatal(first.State)
	}
	f.caseRoute(b.OpSubmitClaim, "assisted", 0)
	first = f.recordCase(first, 402, statement, 200)
	f.caseRoute(b.OpSubmitClaim, "automatic", 1)
	first = f.recordCase(first, 403, caseCommand{Action: "approve", ProposalID: first.Pending.ID}, 200)
	if first.Pending != nil || first.State != "open" {
		t.Fatal(first.State)
	}
	f.expect("SELECT count(*) FROM guest_case_receipts", 0)
	first = f.recordCase(first, 404, statement, 200)
	second := f.recordCase(caseView{}, 405, open, 200)
	second = f.recordCase(second, 406, statement, 200)
	if first.State != "submitted" || second.State != "open" || !strings.Contains(string(second.History), "Daily automatic action limit reached") {
		t.Fatal(string(second.History))
	}
	f.expect("SELECT count(*) FROM guest_case_receipts", 1)
}
