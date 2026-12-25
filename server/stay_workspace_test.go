package main

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/reconciliation"
)

const stayPath = "/api/v1/booking/stays"

func TestStayWorkspaceScopeAndDisclosure(t *testing.T) {
	f := recordFixture(t, casaID)
	accept := f.startRequest(800, "records")
	f.act(802, "propose", accept, 200)
	stay := f.calendar(casaID).Stays[0].ID
	f.k = f.recordCase(f.k, 803, caseCommand{Action: "prepare", StayID: stay, Remedy: "service", Currency: "USD", Amount: new(int64)}, 200)
	f.read()
	photo := reservationID(804)
	f.exec(`INSERT INTO media(id,property_id,job_id,object_key,content_type) VALUES($1,$2,$3,'clean.jpg','image/jpeg')`, photo, casaID, casaJob)
	f.link(805, "media", photo)
	f.link(806, "job", casaJob)
	path := stayPath + "/" + stay
	get := func(url, key, profile string, status int) string {
		return f.do("GET", url, nil, key, map[string]string{"X-Reve-Profile": profile}, status).Body.String()
	}
	admin := get(path, f.manager, f.admin, 200)
	for _, want := range []string{f.k.ThreadID, "Guest records", photo, stay, casaJob, "confirmed"} {
		if !strings.Contains(admin, want) {
			t.Fatalf("missing %q: %s", want, admin)
		}
	}
	if !strings.Contains(get(stayPath+"?jobId="+casaJob, f.manager, f.admin, 200), stay) {
		t.Fatal("missing backlink")
	}
	owner := get(path, f.owner, f.ownerID, 200)
	for _, secret := range []string{f.k.ThreadID, "records", photo, f.id, f.k.Summary} {
		if strings.Contains(owner, secret) {
			t.Fatal(owner)
		}
	}
	if strings.Contains(get(stayPath+"?q=records", f.owner, f.ownerID, 200), stay) {
		t.Fatal("private search")
	}
	if !strings.Contains(get(stayPath+"?q=records", f.manager, f.admin, 200), stay) {
		t.Fatal("admin search")
	}
	share := f.command(807, "share")
	share.Source, share.Kind, share.Audience = photo, "media", "owner"
	f.apply(share, 200)
	if !strings.Contains(get(path, f.owner, f.ownerID, 200), photo) {
		t.Fatal("shared evidence missing")
	}
	login := workspaceTestSignIn(t, f.do, f.password)
	villa := login("elena@example.test")
	var elena string
	f.check(f.db.QueryRow(t.Context(), "SELECT id FROM users WHERE email='elena@example.test'").Scan(&elena))
	get(path, villa, elena, 404)
	get(path, f.owner, elena, 409)
	f.do("GET", path, nil, login("mateo@example.test"), nil, 403)
	invite, err := issueInvitation(t.Context(), f.db, "inspect@example.test", "inspector", casaID, nil)
	f.check(err)
	f.do("POST", "/api/v1/invitations/accept", map[string]string{"token": invite.Token, "password": f.password, "name": "Inspector"}, "", nil, 204)
	f.do("GET", path, nil, login("inspect@example.test"), nil, 404)
	get(stayPath+"?propertyId="+casaID, villa, elena, 404)
	if strings.Contains(get(stayPath+"?q=Casa", villa, elena, 200), stay) {
		t.Fatal("foreign property search")
	}
	if strings.Contains(get(stayPath+"?jobId="+casaJob, villa, elena, 200), stay) {
		t.Fatal("foreign job")
	}
	get(f.path+"/shared/media/"+photo, villa, elena, 404)
	f.exec("DELETE FROM property_members WHERE user_id=$1 AND property_id=$2", f.ownerID, casaID)
	get(path, f.owner, f.ownerID, 404)
	get(f.path+"/shared/media/"+photo, f.owner, f.ownerID, 404)
}

func TestStayWorkspaceReceipts(t *testing.T) {
	rows := []bookingMoneyRow{
		{ItemID: "group", StayID: "casa", Stage: "received", Amount: 20000, Currency: "USD", Kind: "gross"},
		{ItemID: "group", StayID: "casa", Stage: "received", Amount: -2000, Currency: "USD", Kind: "commission"},
		{ItemID: "group", StayID: "villa", Stage: "received", Amount: 15000, Currency: "USD", Kind: "gross"},
		{ItemID: "group", StayID: "villa", Stage: "received", Amount: -1500, Currency: "USD", Kind: "commission"},
		{ItemID: "group", StayID: "villa", Stage: "received", Amount: -2500, Currency: "USD", Kind: "refund"},
		{StayID: "casa", Stage: "payout", Amount: 16000, Outstanding: 6000, Currency: "USD"},
		{StayID: "casa", Stage: "payout", Amount: math.MaxInt64, Currency: "DOP"},
	}
	stays := []staySummary{{ID: "casa"}, {ID: "villa"}}
	groups := stayReceipts(stays, rows)
	if len(groups) != 1 || groups[0].Received != "290.00 USD" || groups[0].Shares[0].Amount != "180.00 USD" || groups[0].Shares[1].Amount != "110.00 USD" {
		t.Fatal(groups)
	}
	scoped, _ := json.Marshal(stayReceipts(stays[:1], rows))
	if !strings.Contains(string(scoped), "180.00 USD") || strings.Contains(string(scoped), "villa") {
		t.Fatal(string(scoped))
	}
	stages := stayStages("casa", rows)
	if len(stages) != 3 || stages[0].Outstanding != "60.00 USD" || stages[1].Total != "92233720368547758.07 DOP" || stages[2].Total != "180.00 USD" {
		t.Fatal(stages)
	}
}

func TestStayWorkspaceStatementAndRefund(t *testing.T) {
	f := newBookFixture(t)
	const amount int64 = 2500
	c := f.recordCase(caseView{}, 801, caseCommand{Action: "open", ConnectionID: f.id, PropertyID: casaID, UnitID: f.unit, Kind: "guest", Category: "cleaning", Severity: "major", Responsible: "host", Note: "Pilot cleaning complaint"}, 200)
	c = f.recordCase(c, 802, caseCommand{Action: "prepare", StayID: f.casa, Remedy: "partial_refund", Currency: "USD", Amount: new(amount)}, 200)
	c = f.recordCase(c, 803, caseCommand{Action: "resolve", Note: "Verified adjustment", Amount: new(amount)}, 200)
	r := recordsFixture{reservationFixture: f.reservationFixture, k: c, path: casePath + "/" + c.ID}
	r.read()
	in := r.command(804, "match")
	in.Reference, in.Currency, in.Amount = "Case-Settlement", "USD", amount
	r.apply(in, 200)
	line := financeCommand{Action: "booking.line", Booking: &bookingAllocation{StayID: f.casa, Kind: "refund", Stage: "earned", CaseMatch: in.ID}, Record: b.Transaction{Date: "2027-05-06", Reference: "Guest-refund", Currency: "USD", Amount: -amount}, Parts: []reconciliation.Split{{Owner: f.ownerID, Percent: 10000}}}
	id := f.send(line, 200)
	refund := payoutPortion{Share: f.one("SELECT id FROM booking_financial_shares WHERE line_id=$1", id), Amount: -amount}
	p := f.payout("DEMO80", 29000, f.line(f.casa, "gross", "USD", 22500), f.line(f.casa, "commission", "USD", -2000), refund, f.line(f.villa, "gross", "USD", 11000))
	f.confirm(p, nil, 200)
	f.match(f.bank("BANK80", 29000), p, 200)
	for _, v := range []struct{ key, profile, receipt, stay, other string }{{f.manager, f.admin, "290.00 USD", f.casa, ""}, {f.owner, f.ownerID, "180.00 USD", f.casa, f.villa}, {f.elena, f.otherOwner, "110.00 USD", f.villa, f.casa}} {
		headers := map[string]string{"X-Reve-Profile": v.profile}
		var out stayWorkspace
		decodeSchedulingResponse(t, f.do("GET", stayPath, nil, v.key, headers, 200), &out)
		if len(out.Receipts) != 1 || out.Receipts[0].Received != v.receipt || len(out.Receipts[0].Shares) != len(out.Stays) {
			t.Fatalf("%+v", out)
		}
		stay := f.do("GET", stayPath+"/"+v.stay, nil, v.key, headers, 200).Body.String()
		book := f.do("GET", "/api/v1/finance", nil, v.key, headers, 200).Body.String()
		if !strings.Contains(book, `"booking_stay_id":"`+v.stay+`"`) {
			t.Fatal(book)
		}
		if v.stay == f.casa && (!strings.Contains(stay, `"caseId":"`+c.ID+`"`) || !strings.Contains(stay, "-25.00 USD") || !strings.Contains(stay, "partial_refund") || !strings.Contains(stay, "157.50 USD")) {
			t.Fatal(stay)
		}
		if v.other != "" {
			for _, secret := range []string{v.other, "Guest-refund", "Verified adjustment", "BANK80", "DEMO80", "Pilot cleaning complaint"} {
				if strings.Contains(stay+book, secret) {
					t.Fatalf("revealed %s", secret)
				}
			}
		}
	}

	// A correction must be traceable to the original refund, without
	// disclosing the new recipient or the private reason to the old one.
	r.exec("INSERT INTO property_members(property_id,user_id) VALUES($1,$2)", casaID, f.otherOwner)
	f.termsFor(casaID, f.otherOwner, f.elena, "USD", "2027-04-01", 1500)
	journal := f.one("SELECT journal_id FROM booking_money WHERE case_id=$1 AND stage='received'", c.ID)
	f.send(financeCommand{Action: "booking.correct", ID: journal, Owner: f.otherOwner, Note: "Private correction"}, 200)
	old := f.do("GET", stayPath+"/"+f.casa, nil, f.owner, map[string]string{"X-Reve-Profile": f.ownerID}, 200).Body.String()
	if !strings.Contains(old, "reversal of refund") || strings.Contains(old, f.otherOwner) || strings.Contains(old, "Private correction") {
		t.Fatal(old)
	}
}
