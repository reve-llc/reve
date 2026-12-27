package main

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/reconciliation"
)

func (f *bookFixture) statementView() []statementStay {
	f.t.Helper()
	var v struct{ Stays []statementStay }
	decodeSchedulingResponse(f.t, f.do("GET", "/api/v1/booking/finance", nil, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200), &v)
	return v.Stays
}

func (f *bookFixture) statementLine(s statementStay, ref, kind string, amount int64) financeCommand {
	owner := f.ownerID
	if s.Property == villaID {
		owner = f.otherOwner
	}
	return financeCommand{Action: "booking.line", Note: "Private evidence " + ref, Booking: &bookingAllocation{StayID: s.ID, Mapping: s.Mapping, Revision: s.Revision, Kind: kind, Stage: "earned"},
		Record: b.Transaction{Reference: ref, Amount: amount, Currency: "USD", Date: "2027-05-05"}, Parts: []reconciliation.Split{{Owner: owner, Percent: 10000}}}
}

func (f *bookFixture) checkedLine(s statementStay, ref, kind string, amount int64) payoutPortion {
	f.t.Helper()
	line := f.send(f.statementLine(s, ref, kind, amount), 200)
	return payoutPortion{Share: f.one("SELECT id FROM booking_financial_shares WHERE line_id=$1", line), Amount: amount}
}

func TestStatementPermissions(t *testing.T) {
	for _, ch := range []b.Channel{b.Airbnb, b.BookingCom, b.Vrbo, b.Expedia, b.Agoda} {
		t.Run(string(ch), func(t *testing.T) {
			h := newHostForChannel(t, casaID, "Source account", ch)
			for _, event := range []struct{ origin, text string }{{"test", "Reve forwarding test"}, {"verified", providerConfirmation(h.account.Account)}} {
				raw := fixtureEmail(event.origin, event.text, "")
				h.do("POST", "/api/v1/booking/email/"+h.account.ID, raw, h.mail.Bearer, relayEnvelope(h.account, h.mail.Address, event.origin, raw), 202)
			}
			f := &bookFixture{reservationFixture: &reservationFixture{policyFixture: &policyFixture{syncFixture: h.syncFixture, manager: h.manager, owner: workspaceTestSignIn(t, h.do, h.password)("ines@example.test")}}}
			f.ownerID = f.one("SELECT id FROM users WHERE email='ines@example.test'")
			f.termsFor(casaID, f.ownerID, f.owner, "USD", "2027-01-01", 1000)
			if len(f.statementView()) != 0 {
				t.Fatal("ungranted financial access")
			}
			grant := func(ops ...b.Operation) {
				h.binding.Statements = map[string]statementGrant{h.mapping: {Consent: "Verified statement grant", Operations: ops}}
				h.bind()
			}
			grant(b.OpFinancialLines)
			stays := f.statementView()
			if len(stays) != 1 || !stays[0].Production || stays[0].Direct || stays[0].Payout {
				t.Fatal(stays)
			}
			s := stays[0]
			bad := f.statementLine(s, "STALE", "gross", 20000)
			bad.Booking.Revision++
			f.send(bad, 409)
			bad.Booking.Revision = s.Revision
			bad.Booking.Mapping = reservationID(7401)
			f.send(bad, 409)
			bad.Booking.Mapping = s.Mapping
			bad.Note = ""
			f.send(bad, 409)
			principal := f.checkedLine(s, "RENT", "gross", 20000)
			denied := financeCommand{Action: "booking.payout", Booking: &bookingAllocation{Portions: []payoutPortion{principal}}, Record: b.Transaction{Reference: "DENIED", Date: "2027-05-06", Currency: "USD", Amount: 20000}}
			f.send(denied, 409)
			grant(b.OpFinancialLines, b.OpPayouts)
			p := f.payout("NET", 17500, principal, f.checkedLine(s, "FEE", "fee", -500), f.checkedLine(s, "COMMISSION", "commission", -2000))
			grant(b.OpFinancialLines)
			f.confirm(p, nil, 409)
			if strings.Contains(f.do("GET", "/api/v1/booking/finance", nil, h.manager, h.headers, 200).Body.String(), "NET") {
				t.Fatal("payout detail visible after revocation")
			}
			grant(b.OpFinancialLines, b.OpPayouts)
			f.confirm(p, nil, 200)
			item := f.bank("NET", 17500)
			f.match(item, p, 409)
			grant(b.OpFinancialLines, b.OpPayouts, b.OpSettlements)
			f.match(item, p, 200)
			f.expect("SELECT count(*) FROM finance_journal", 3)
			f.balanced()
			grant()
			f.send(f.statementLine(s, "BLOCKED", "refund", -100), 409)
			out := f.do("GET", "/api/v1/booking/finance", nil, h.manager, h.headers, 200).Body.String()
			if strings.Contains(out, s.ID) || strings.Contains(out, "NET") || strings.Contains(out, "Private") {
				t.Fatal(out)
			}
		})
	}
}

func twoNativeStatements(t *testing.T) (*bookFixture, statementStay, statementStay) {
	d := newDirectFixture(t, nil)
	f := &bookFixture{reservationFixture: d.reservationFixture}
	f.elena = workspaceTestSignIn(t, f.do, f.password)("elena@example.test")
	f.otherOwner = f.one("SELECT id FROM users WHERE email='elena@example.test'")
	for i, property := range []string{casaID, villaID} {
		d.sample.ID = reservationID(7300 + i)
		d.native(property)
		trip := d.trip("", d.sample)
		f.do("POST", reservationPath(property), reservationChange{Action: "decide", ID: trip.ID, ConnectionID: d.id, Command: reservationCommand{Kind: "accept"}}, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200)
		d.nativeListing(property, listingCommand{Action: "unlist", Revision: 2, Checked: true}, 200)
	}
	t.Setenv("REVE_DIRECT_BOOKINGS", "")
	f.termsFor(casaID, f.ownerID, f.owner, "USD", "2027-01-01", 1000)
	f.termsFor(villaID, f.otherOwner, f.elena, "USD", "2027-01-01", 2000)
	v := f.statementView()
	if len(v) != 2 || !v[0].Direct || !v[1].Direct {
		t.Fatal(v)
	}
	if v[0].Property == villaID {
		v[0], v[1] = v[1], v[0]
	}
	return f, v[0], v[1]
}

func TestStatementGrouped(t *testing.T) {
	f, casa, villa := twoNativeStatements(t)
	f.send(f.statementLine(casa, "LOW", "direct", 9750), 409)
	f.send(f.statementLine(casa, "BAD", "gross", 97500), 409)
	c := f.checkedLine(casa, "CASA", "direct", 97500)
	f.send(f.statementLine(casa, "DUPLICATE", "direct", 97500), 409)
	v := f.checkedLine(villa, "VILLA", "direct", 97500)
	wrong := f.statementLine(casa, "BAD", "commission", -500)
	wrong.Record.Currency = "DOP"
	f.send(wrong, 409)
	p := f.payout("GROUP", 190000, c, f.checkedLine(casa, "COMMISSION", "commission", -2500), v, f.checkedLine(villa, "PARTIAL", "refund", -2500))
	f.send(f.statementLine(villa, "TOO MUCH", "refund", -95001), 409)
	f.confirm(p, nil, 200)
	first := f.bank("PART", 50000)
	f.match(first, p, 200)
	f.match(first, p, 409)
	f.expect("SELECT sum(outstanding) FROM booking_money WHERE stage='payout'", 140000)
	f.match(f.bank("REST", 140000), p, 200)
	f.expect("SELECT count(*) FROM booking_statement_checks", 4)
	f.expect("SELECT count(*) FROM finance_journal", 5)
	f.expect("SELECT sum(owner_delta) FROM finance_journal WHERE owner_id=$1", 85250, f.ownerID)
	f.expect("SELECT sum(owner_delta) FROM finance_journal WHERE owner_id=$1", 75500, f.otherOwner)
	f.expect("SELECT count(*) FROM booking_money WHERE stage='payout' AND outstanding<>0", 0)
	f.balanced()
	for _, x := range []struct{ key, id, own, other string }{{f.owner, f.ownerID, casa.ID, villa.ID}, {f.elena, f.otherOwner, villa.ID, casa.ID}} {
		headers := map[string]string{"X-Reve-Profile": x.id}
		for _, path := range []string{"/api/v1/booking/finance", stayPath + "/" + x.own} {
			out := f.do("GET", path, nil, x.key, headers, 200).Body.String()
			if !strings.Contains(out, x.own) || strings.Contains(out, x.other) || strings.Contains(out, "GROUP") || strings.Contains(out, "Private") || strings.Contains(out, "Sample") || strings.Contains(out, "190000") {
				t.Fatal(out)
			}
		}
		f.do("GET", stayPath+"/"+x.other, nil, x.key, headers, 404)
	}
	worker := workspaceTestSignIn(t, f.do, f.password)("mateo@example.test")
	f.do("GET", "/api/v1/booking/finance", nil, worker, map[string]string{"X-Reve-Profile": f.one("SELECT id FROM users WHERE email='mateo@example.test'")}, 404)
}

func TestStatementClients(t *testing.T) {
	if os.Getenv("REVE_STATEMENT_CLIENTS") != "1" {
		t.Skip("set REVE_STATEMENT_CLIENTS after building React")
	}
	f, casa, villa := twoNativeStatements(t)
	item := f.bank("GROUP", 190000)
	srv := httptest.NewServer((&app{db: f.db, webDir: "../web/dist", localHTTP: true}).handler())
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "../scripts/owner-browser/statements.mjs", srv.URL, casa.ID, villa.ID, item)
	cmd.Stdin = strings.NewReader(f.password)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Chrome statements %s: %s", err, out)
	}
	f.expect("SELECT count(*) FROM booking_statement_checks", 4)
	f.expect("SELECT count(*) FROM finance_journal", 4)
	f.balanced()
}

func TestStatementDirectCase(t *testing.T) {
	f, casa, _ := twoNativeStatements(t)
	const amount int64 = 2500
	id := f.one("SELECT connection_id FROM booking_sync_stays WHERE id=$1", casa.ID)
	unit := f.one("SELECT unit_id FROM booking_sync_stays WHERE id=$1", casa.ID)
	c := f.recordCase(caseView{}, 7601, caseCommand{Action: "open", ConnectionID: id, PropertyID: casaID, UnitID: unit, Kind: "guest", Category: "cleaning", Severity: "major", Responsible: "host", Note: "Late service"}, 200)
	c = f.recordCase(c, 7602, caseCommand{Action: "prepare", StayID: casa.ID, Remedy: "partial_refund", Currency: "USD", Amount: new(amount)}, 200)
	c = f.recordCase(c, 7603, caseCommand{Action: "resolve", Note: "Agreed refund", Amount: new(amount)}, 200)
	r := recordsFixture{reservationFixture: f.reservationFixture, k: c, path: casePath + "/" + c.ID}
	r.read()
	match := r.command(7604, "match")
	match.Amount, match.Currency, match.Reference = amount, "USD", "Simulated receipt"
	r.apply(match, 200)
	r.apply(match, 200)
	f.expect("SELECT count(*) FROM guest_case_matches", 1)
	f.expect("SELECT count(*) FROM finance_journal", 0)
	f.checkedLine(casa, "RENT", "direct", 97500)
	cmd := f.statementLine(casa, "REFUND", "refund", -amount)
	cmd.Booking.CaseMatch = match.ID
	f.send(cmd, 200)
	cmd.Record.Reference = "DUPLICATE"
	f.send(cmd, 409)
	f.expect("SELECT count(*) FROM booking_money WHERE case_id=$1", 1, c.ID)
}

func TestStatementComplaint(t *testing.T) {
	h := newHostFixture(t, casaID, "Complaint")
	h.send("reservation", hostBooking)
	f := &bookFixture{reservationFixture: &reservationFixture{policyFixture: &policyFixture{syncFixture: h.syncFixture, manager: h.manager}, unit: h.account.Listings[0].UnitID}}
	f.ownerID = f.one("SELECT id FROM users WHERE email='ines@example.test'")
	h.binding.GuestService = map[string][]b.Operation{h.mapping: {b.OpClaims, b.OpClaimStatus}}
	grant := statementGrant{Consent: "Approved", Operations: []b.Operation{b.OpFinancialLines, b.OpPayouts}}
	h.binding.Statements = map[string]statementGrant{h.mapping: grant}
	h.bind()
	s := f.statementView()[0]
	until := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	const amount int64 = 1250
	c := f.recordCase(caseView{}, 7701, caseCommand{Action: "open", ConnectionID: h.account.ID, Mapping: h.mapping, PropertyID: casaID, UnitID: f.unit, Kind: "guest", Category: "cleaning", Severity: "major", Responsible: "host", Note: "Missed service", External: "COMPLAINT", Deadline: &until}, 200)
	c = f.recordCase(c, 7702, caseCommand{Action: "prepare", StayID: s.ID, Remedy: "partial_refund", Currency: "USD", Amount: new(amount), Basis: "Verified on statement", Deadline: &until}, 200)
	c = f.recordCase(c, 7703, caseCommand{Action: "decision", External: "COMPLAINT", Receipt: "VERIFIED", Listing: "listing", Room: "room", Note: "Confirmed in channel", Amount: new(amount)}, 200)
	c = f.recordCase(c, 7704, caseCommand{Action: "resolve", Note: "Record the adjustment", Amount: new(amount)}, 200)
	r := recordsFixture{reservationFixture: f.reservationFixture, k: c, path: casePath + "/" + c.ID}
	r.read()
	if r.view.CanMatch {
		t.Fatal("claim access granted settlement")
	}
	match := r.command(7705, "match")
	match.Amount, match.Currency, match.Reference = amount, "USD", "Test refund"
	r.apply(match, 409)
	grant.Operations = append(grant.Operations, b.OpSettlements)
	h.binding.Statements[h.mapping] = grant
	h.bind()
	r.read()
	if !r.view.CanMatch {
		t.Fatal("missing settlement access")
	}
	r.apply(match, 200)
	f.checkedLine(s, "RENT", "gross", 20000)
	cmd := f.statementLine(s, "REFUND", "refund", -amount)
	cmd.Booking.CaseMatch = match.ID
	f.send(cmd, 200)
	f.expect("SELECT count(*) FROM booking_money WHERE case_id=$1", 1, c.ID)
	f.expect("SELECT count(*) FROM finance_journal", 0)
}
