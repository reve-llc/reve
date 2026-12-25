package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/reve-llc/reve/server/agreement"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/payment"
	"github.com/reve-llc/reve/server/reconciliation"
)

type bookFixture struct {
	*reservationFixture
	n                              int
	casa, villa, elena, otherOwner string
}

func (f *bookFixture) send(c financeCommand, status int) string {
	f.t.Helper()
	f.n++
	c.Operation = reservationID(7900 + f.n)
	if c.Account == "" {
		c.Account = "PILOT-79"
	}
	for range 2 {
		f.do("POST", "/api/v1/finance", c, f.manager, map[string]string{"X-Reve-Profile": f.admin}, status)
	}
	return c.Operation
}
func (f *bookFixture) one(sql string, args ...any) string {
	f.t.Helper()
	var id string
	f.check(f.db.QueryRow(f.t.Context(), sql, args...).Scan(&id))
	return id
}

func (f *bookFixture) termsFor(property, owner, key, currency, date string, rate int64) string {
	version := f.send(financeCommand{Action: "propose", Property: property, Owner: owner, Start: date, Record: b.Transaction{Currency: currency}, Terms: agreement.Terms{Management: rate, Support: "Synthetic agreement"}}, 200)
	f.n++
	f.do("POST", "/api/v1/finance", financeCommand{Action: "confirm", Property: property, Operation: reservationID(7900 + f.n), ID: version}, key, nil, 200)
	return version
}

func newBookFixture(t *testing.T) *bookFixture {
	f := &bookFixture{reservationFixture: newReservationFixture(t)}
	for _, id := range []string{f.id, f.other} {
		f.stage(id, b.OfficialAPI, sampleObservation(1))
	}
	f.check(runBookingSync(t.Context(), f.db, time.Now()))
	f.configureAccounting()
	return f
}

func (f *bookFixture) configureAccounting() {
	t := f.t
	f.elena = workspaceTestSignIn(t, f.do, f.password)("elena@example.test")
	f.otherOwner = f.one("SELECT id FROM users WHERE email='elena@example.test'")
	for id, property := range map[string]string{f.id: casaID, f.other: villaID} {
		v := f.read(id, property)
		set := func(in bookingPolicyChange) {
			in.Revision = v.Revision
			decodeSchedulingResponse(t, f.request(id, property, f.manager, in, 200), &v)
		}
		if !v.Simulator {
			set(bookingPolicyChange{Action: "enable_simulator"})
		}
		for _, op := range []b.Operation{b.OpFinancialLines, b.OpPayouts, b.OpSettlements} {
			set(bookingPolicyChange{Action: "rule", Rule: bookingRule{Operation: op, Mode: "automatic", Method: b.Simulation}})
		}
	}
	f.casa = f.calendar(casaID).Stays[0].ID
	f.villa = f.calendar(villaID).Stays[0].ID
	f.termsFor(casaID, f.ownerID, f.owner, "USD", "2027-01-01", 1000)
	f.termsFor(villaID, f.otherOwner, f.elena, "USD", "2027-01-01", 2000)
}

func (f *bookFixture) line(stay, kind, currency string, amount int64) payoutPortion {
	f.t.Helper()
	owner := f.ownerID
	if stay == f.villa {
		owner = f.otherOwner
	}
	id := f.send(financeCommand{Action: "booking.line", Booking: &bookingAllocation{StayID: stay, Kind: kind, Stage: "earned"}, Record: b.Transaction{Reference: fmt.Sprintf("Pilot-%d", f.n), Date: "2027-05-05", Currency: currency, Amount: amount}, Parts: []reconciliation.Split{{Owner: owner, Percent: 10000}}}, 200)
	return payoutPortion{Share: f.one("SELECT id FROM booking_financial_shares WHERE line_id=$1", id), Amount: amount}
}
func (f *bookFixture) payout(ref string, amount int64, parts ...payoutPortion) string {
	f.t.Helper()
	return f.send(financeCommand{Action: "booking.payout", Booking: &bookingAllocation{Portions: parts}, Record: b.Transaction{Reference: ref, Date: "2027-05-06", Currency: "USD", Amount: amount}}, 200)
}
func (f *bookFixture) confirm(id string, fx *bookingFX, want int) {
	f.t.Helper()
	f.send(financeCommand{Action: "booking.confirm", ID: id, Booking: &bookingAllocation{Conversion: fx}}, want)
}
func (f *bookFixture) bank(ref string, amount int64) string {
	f.t.Helper()
	f.send(financeCommand{Action: "record", Record: b.Transaction{Reference: ref, Kind: "booking", Counterparty: "Synthetic", Date: "2027-05-07", Currency: "USD", Amount: amount}}, 200)
	return f.one("SELECT id FROM finance_items WHERE reference=$1", ref)
}
func (f *bookFixture) match(item, payout string, status int) {
	f.t.Helper()
	f.send(financeCommand{Action: "booking.match", ID: item, Booking: &bookingAllocation{PayoutID: payout}}, status)
}
func (f *bookFixture) balanced() {
	f.expect("SELECT count(*) FROM (SELECT id FROM finance_lines GROUP BY id HAVING sum(amount)<>0) q", 0)
	f.expect("SELECT count(*) FROM finance_items i WHERE posted AND amount<>(SELECT sum(bank) FROM finance_journal WHERE item=i.id)", 0)
	f.expect("SELECT count(*) FROM finance_outbox", 0)
}

func TestBookingMoneyGrouped(t *testing.T) {
	f := newBookFixture(t)
	for _, stage := range []string{"projected", "confirmed"} {
		f.send(financeCommand{Action: "booking.line", Booking: &bookingAllocation{StayID: f.casa, Kind: "gross", Stage: stage}, Record: b.Transaction{Date: "2027-05-01", Reference: "estimate", Currency: "USD", Amount: 20000}, Parts: []reconciliation.Split{{Owner: f.ownerID, Percent: 10000}}}, 200)
	}
	p := f.payout("GROUP", 29000, f.line(f.casa, "gross", "USD", 20000), f.line(f.casa, "commission", "USD", -2000),
		f.line(f.villa, "gross", "USD", 15000), f.line(f.villa, "commission", "USD", -1500), f.line(f.villa, "refund", "USD", -2500))
	f.expect("SELECT count(*) FROM finance_items", 0)
	f.confirm(p, nil, 200)
	f.expect("SELECT count(*) FROM finance_journal", 0)
	item := f.bank("GROUP", 29000)
	f.match(item, p, 200)
	f.match(item, p, 409)
	f.expect("SELECT count(*) FROM finance_journal", 5)
	f.expect("SELECT sum(bank) FROM finance_journal WHERE property_id=$1", 18000, casaID)
	f.expect("SELECT sum(bank) FROM finance_journal WHERE property_id=$1", 11000, villaID)
	f.expect("SELECT sum(owner_delta) FROM finance_journal WHERE owner_id=$1", 16000, f.ownerID)
	f.expect("SELECT sum(owner_delta) FROM finance_journal WHERE owner_id=$1", 8000, f.otherOwner)
	f.expect("SELECT count(*) FROM booking_money WHERE stage='payout' AND outstanding<>0", 0)
	f.balanced()
	const api = "/api/v1/booking/finance"
	for _, x := range []struct{ key, id, other string }{{f.owner, f.ownerID, villaID}, {f.elena, f.otherOwner, casaID}} {
		out := f.do("GET", api, nil, x.key, map[string]string{"X-Reve-Profile": x.id}, 200).Body.String()
		for _, bad := range []string{"GROUP", "29000", x.other, "PILOT-79", "reference"} {
			if strings.Contains(out, bad) {
				t.Fatal(out)
			}
		}
		if !strings.Contains(out, "received") {
			t.Fatal(out)
		}
	}
	f.do("GET", api, nil, f.owner, map[string]string{"X-Reve-Profile": f.otherOwner}, 409)
	f.do("GET", api, nil, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200)
}

func TestBookingMoneySplitAndLimits(t *testing.T) {
	f := newBookFixture(t)
	line := f.line(f.casa, "gross", "USD", 19000)
	line.Amount = 16000
	p := f.payout("FIRST", 16000, line)
	f.confirm(p, nil, 200)
	first := f.bank("PARTIAL", 10000)
	f.match(first, p, 200)
	f.expect("SELECT sum(outstanding) FROM booking_money WHERE stage='payout'", 6000)
	f.match(f.bank("REMAINDER", 6000), p, 200)
	f.expect("SELECT sum(outstanding) FROM booking_money WHERE stage='payout'", 0)
	line.Amount = 3000
	p = f.payout("SECOND", 3000, line)
	f.confirm(p, nil, 200)
	f.send(financeCommand{Action: "rule", Workflow: "booking", Mode: "automatic", Rule: payment.Rule{Currency: "USD", Limit: 3000}, Property: casaID}, 200)
	f.bank("SECOND", 3000)
	f.expect("SELECT count(*) FROM booking_receipts WHERE automatic", 1)
	f.expect("SELECT sum(fee) FROM finance_journal", 1900)
	p = f.payout("CAP", 3200, f.line(f.casa, "direct", "USD", 3200))
	f.confirm(p, nil, 200)
	f.bank("CAP", 3200)
	f.expect("SELECT count(*) FROM finance_items WHERE NOT posted AND review LIKE '%automatic limit%'", 1)
	f.balanced()
}

func TestBookingMoneyFXAndCorrection(t *testing.T) {
	f := newBookFixture(t)
	p := f.payout("FX", 10101, f.line(f.casa, "gross", "USD", 10000), f.line(f.casa, "adjustment", "DOP", 6030))
	f.confirm(p, nil, 409)
	f.expect("SELECT count(*) FROM booking_converted_parts", 0)
	f.confirm(p, &bookingFX{Numerator: 1, Denominator: 60, Date: "2027-05-06", Evidence: "Pilot rate"}, 200)
	item := f.bank("FX", 10101)
	f.match(item, p, 200)
	id := f.one("SELECT id FROM finance_journal WHERE category='rent'")
	old := f.one("SELECT agreement FROM finance_journal WHERE id=$1", id)
	f.send(financeCommand{Action: "correct", ID: item, Note: "Bypass"}, 409)
	_, err := f.db.Exec(t.Context(), "INSERT INTO property_members(property_id,user_id) VALUES($1,$2)", casaID, f.otherOwner)
	f.check(err)
	f.termsFor(casaID, f.otherOwner, f.elena, "USD", "2027-04-01", 1500)
	f.send(financeCommand{Action: "booking.correct", ID: id, Owner: f.otherOwner, Note: "Owner allocation correction"}, 200)
	f.expect("SELECT count(*) FROM finance_journal WHERE reversal_of=$1 AND agreement=$2 AND fee=-1000", 1, id, old)
	f.expect("SELECT sum(fee) FROM finance_journal", 1500)
	f.expect("SELECT count(*) FROM booking_money WHERE stage='payout' AND outstanding<>0", 0)
	f.balanced()
}

func TestBookingMoneyCancellationAndRecovery(t *testing.T) {
	f := newBookFixture(t)
	_, err := f.db.Exec(t.Context(), "UPDATE booking_sync_stays SET revision=revision+1,state='cancelled' WHERE id=$1", f.casa)
	f.check(err)
	p := f.payout("DIRECT", 17000, f.line(f.casa, "direct", "USD", 20000), f.line(f.casa, "invoice", "USD", -1000), f.line(f.casa, "tax", "USD", -500), f.line(f.casa, "cancellation", "USD", -1500))
	f.confirm(p, nil, 200)
	f.match(f.bank("DIRECT", 17000), p, 200)
	f.expect("SELECT sum(fee) FROM finance_journal", 2000)
	f.expect("SELECT sum(owner_delta) FROM finance_journal", 15000)
	f.balanced()
}

func TestBookingMoneyClaimSettlement(t *testing.T) {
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
	line.Record.Reference = "Repeated-refund"
	f.send(line, 409)
	p := f.payout("CLAIM", -amount, payoutPortion{Share: f.one("SELECT id FROM booking_financial_shares WHERE line_id=$1", id), Amount: -amount})
	f.confirm(p, nil, 200)
	f.match(f.bank("CLAIM", -amount), p, 200)
	f.expect("SELECT sum(owner_delta) FROM booking_money WHERE case_id=$1 AND stage='received'", -2500, c.ID)
	f.balanced()
}

func TestBookingMoneyProposalAndSplitOwners(t *testing.T) {
	f := newBookFixture(t)
	_, err := f.db.Exec(t.Context(), "INSERT INTO property_members(property_id,user_id) VALUES($1,$2)", casaID, f.otherOwner)
	f.check(err)
	f.termsFor(casaID, f.otherOwner, f.elena, "USD", "2027-04-01", 1500)
	line := financeCommand{Action: "booking.line", Booking: &bookingAllocation{StayID: f.casa, Kind: "gross", Stage: "earned"}, Record: b.Transaction{Date: "2027-05-06", Reference: "stay", Currency: "USD", Amount: 10001}, Parts: []reconciliation.Split{{Owner: f.ownerID, Percent: 6000}, {Owner: f.otherOwner, Percent: 4000}}}
	id := f.send(line, 200)
	x := payoutPortion{Share: f.one("SELECT id FROM booking_financial_shares WHERE line_id=$1 AND owner_id=$2", id, f.ownerID), Amount: 6001}
	y := payoutPortion{Share: f.one("SELECT id FROM booking_financial_shares WHERE line_id=$1 AND owner_id=$2", id, f.otherOwner), Amount: 4000}
	proposed := f.payout("DRAFT", 10001, x, y)
	f.expect("SELECT sum(outstanding) FROM booking_money", 10001)
	f.expect("SELECT sum(outstanding) FROM booking_money WHERE stage='proposed'", 10001)
	f.send(financeCommand{Action: "booking.payout", Booking: &bookingAllocation{Portions: []payoutPortion{x}}, Record: b.Transaction{Reference: "Extra", Date: "2027-05-06", Currency: "USD", Amount: 6001}}, 409)
	f.send(financeCommand{Action: "booking.withdraw", ID: proposed, Note: "Wrong reference"}, 200)
	f.confirm(proposed, nil, 409)
	f.expect("SELECT sum(outstanding) FROM booking_money WHERE stage='earned'", 10001)
	p := f.payout("UPDATED", 10001, x, y)
	f.confirm(p, nil, 200)
	f.expect("SELECT sum(outstanding) FROM booking_money", 10001)
	f.match(f.bank("UPDATED", 10001), p, 200)
	f.expect("SELECT sum(outstanding) FROM booking_money", 0)
	f.expect("SELECT sum(fee) FROM booking_money", 1200)
	f.balanced()
}

func TestBookingMoneyReviewAndAccess(t *testing.T) {
	f := newBookFixture(t)
	p := f.payout("CONFLICT", 10000, f.line(f.casa, "gross", "USD", 10000))
	f.confirm(p, nil, 200)
	f.send(financeCommand{Action: "rule", Workflow: "booking", Mode: "automatic", Rule: payment.Rule{Currency: "USD", Limit: 10000}, Property: casaID}, 200)
	_, err := f.db.Exec(t.Context(), `WITH source AS (INSERT INTO income_receipts(property_id) VALUES($1) RETURNING id)
		INSERT INTO income_receipt_revisions(receipt_id,version,actor_id,operation_id,amount,currency,received_date,reference,reason)
		SELECT id,1,$2,gen_random_uuid(),100,'USD','2027-05-07','CONFLICT','' FROM source`, casaID, f.admin)
	f.check(err)
	id := f.bank("CONFLICT", 10000)
	f.expect("SELECT count(*) FROM finance_items WHERE review LIKE 'Conflicting%' AND NOT posted", 1)
	f.expect("SELECT count(*) FROM finance_journal", 0)
	f.match(id, p, 200)
	c := financeCommand{Action: "booking.line", Operation: reservationID(851)}
	f.do("POST", "/api/v1/finance", c, f.manager, nil, 409)
	f.do("POST", "/api/v1/finance", c, f.owner, map[string]string{"X-Reve-Profile": f.ownerID}, 404)
	_, err = f.db.Exec(t.Context(), "DELETE FROM property_members WHERE property_id=$1 AND user_id=$2", casaID, f.ownerID)
	f.check(err)
	result := f.do("GET", "/api/v1/booking/finance", nil, f.owner, map[string]string{"X-Reve-Profile": f.ownerID}, 200).Body.String()
	if strings.Contains(result, casaID) {
		t.Fatal(result)
	}
	f.balanced()
}

func TestBookingMoneyPartialFXReplays(t *testing.T) {
	f := newBookFixture(t)
	p := f.payout("CONVERT", 10005, f.line(f.casa, "gross", "DOP", 600300))
	f.confirm(p, &bookingFX{Numerator: 1, Denominator: 60, Date: "2027-05-06", Evidence: "Pilot rate"}, 200)
	first := f.bank("ONE", 5005)
	f.match(first, p, 200)
	f.match(first, p, 409)
	f.expect("SELECT sum(outstanding) FROM booking_money WHERE stage='payout'", 5000)
	f.match(f.bank("EXCESS", 5001), p, 409)
	f.match(f.bank("TWO", 5000), p, 200)
	f.expect("SELECT sum(fee) FROM finance_journal", 1001)
	f.expect("SELECT sum(outstanding) FROM booking_money WHERE stage='payout'", 0)
	f.balanced()
}
