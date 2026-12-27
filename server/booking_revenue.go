package main

import (
	"github.com/jackc/pgx/v5"
	"github.com/reve-llc/reve/server/agreement"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/reconciliation"
)

type bookingAllocation struct {
	Revision   int64           `json:"revision,omitempty"`
	Mapping    string          `json:"mapping,omitempty"`
	StayID     string          `json:"stayId"`
	Stage      string          `json:"stage"`
	Kind       string          `json:"kind"`
	CaseMatch  string          `json:"caseMatch"`
	PayoutID   string          `json:"payoutId"`
	Portions   []payoutPortion `json:"portions"`
	Conversion *bookingFX      `json:"conversion"`
}

type payoutPortion struct {
	Share  string `json:"share"`
	Amount int64  `json:"amount"`
}

type bookingFX struct {
	Numerator   int64  `json:"numerator"`
	Denominator int64  `json:"denominator"`
	Date        string `json:"date"`
	Evidence    string `json:"evidence"`
}

func bookingCurrency(currency string) bool { return currency == "USD" || currency == "DOP" }

func validBookingAmount(t b.Transaction) bool {
	return validDay(t.Date) && bookingCurrency(t.Currency) && t.Amount != 0 && t.Amount >= -agreement.Max && t.Amount <= agreement.Max && bookingText(t.Reference)
}

func (f *financeWork) financeGrant(connection, property string, op b.Operation) error {
	p, err := loadBookingPolicy(f.Context, f.Tx, f.user.ID, connection, property)
	if err != nil {
		return err
	}
	if !p.Simulator || p.Routes[op].Effective != b.Simulation {
		return financeProblem("Enable the simulator and select it for " + string(op) + " in Booking accounts.")
	}
	return nil
}

func (f *financeWork) bookingLine() error {
	a, t := f.Booking, f.Record
	if a == nil || !validID(a.StayID) || !validBookingAmount(t) || (a.Stage != "projected" && a.Stage != "confirmed" && a.Stage != "earned") {
		return invalidFinance
	}
	switch a.Kind {
	case "gross", "direct", "recovery":
		if t.Amount < 0 {
			return invalidFinance
		}
	case "fee", "commission", "invoice", "tax", "refund":
		if t.Amount > 0 {
			return invalidFinance
		}
	case "cancellation", "adjustment":
	default:
		return invalidFinance
	}
	stay, err := f.statementStay(a.StayID, b.OpFinancialLines)
	if err != nil {
		return err
	}
	if err = f.verifyLine(stay); err != nil {
		return err
	}
	connection, property, state := stay.connection, stay.Property, stay.State
	if a.Kind == "cancellation" && state != "cancelled" && state != "no_show" {
		return financeProblem("A cancellation needs a cancelled stay or a no-show.")
	}
	if a.Kind == "recovery" || a.CaseMatch != "" {
		if !stay.Settlement {
			return financeProblem("Check permission to match the settlement.")
		}
		if !validID(a.CaseMatch) || a.Stage != "earned" || a.Kind != "recovery" && a.Kind != "refund" {
			return invalidFinance
		}
		var verified bool
		err := f.row(`SELECT EXISTS(SELECT FROM guest_case_matches m JOIN guest_case_settlements k ON k.case_id=m.case_id
			WHERE m.id=$1 AND k.stay_id=$2 AND k.connection_id=$3 AND k.property_id=$4 AND m.currency=$5
			AND (CASE WHEN k.kind='host' THEN m.amount ELSE -m.amount END)=$6)`, a.CaseMatch, a.StayID, connection, property, t.Currency, t.Amount).Scan(&verified)
		if err != nil {
			return err
		}
		if !verified {
			return financeProblem("Verify the case match, stay, currency and signed amount.")
		}
	}
	parts, err := reconciliation.Allocate(t.Amount, f.Parts)
	if err != nil {
		return financeProblem(err.Error())
	}
	if err = f.exec(`INSERT INTO booking_financial_lines(id,stay_id,connection_id,property_id,stage,kind,day,currency,amount,reference,case_match)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,nullif($11,'')::uuid)`, f.Operation, a.StayID, connection, property, a.Stage, a.Kind, t.Date, t.Currency, t.Amount, reconciliation.Normalize(t.Reference), a.CaseMatch); err != nil {
		return err
	}
	if stay.Production {
		if err = f.exec(`INSERT INTO booking_statement_checks(line_id,mapping_id,stay_revision,authority,evidence) VALUES($1,$2,$3,$4,$5)`, f.Operation, stay.Mapping, stay.Revision, stay.authority, f.Note); err != nil {
			return err
		}
	}
	for _, part := range parts {
		if !f.member(property, part.Owner, "owner") || part.Property != "" && part.Property != property {
			return invalidFinance
		}
		if t.Amount < 0 {
			part.Amount = -part.Amount
		}
		if err = f.exec(`INSERT INTO booking_financial_shares(line_id,owner_id,amount) VALUES($1,$2,$3)`, f.Operation, part.Owner, part.Amount); err != nil {
			return err
		}
	}
	return f.event(f.Operation, "", "Simulated booking "+a.Stage)
}

// A proposal consumes only the nominated part of each earned component.
// Book-level serialization prevents concurrent proposals from overallocating.
func (f *financeWork) proposePayout() error {
	t, a := f.Record, f.Booking
	if !validBookingAmount(t) || !bookingText(f.Account) || a == nil || len(a.Portions) < 1 || len(a.Portions) > 100 {
		return invalidFinance
	}
	if err := f.exec(`INSERT INTO booking_payouts(id,manager,account,reference,day,currency,amount) VALUES($1,$2,$3,$4,$5,$6,$7)`,
		f.Operation, f.user.ID, f.Account, reconciliation.Normalize(t.Reference), t.Date, t.Currency, t.Amount); err != nil {
		return err
	}
	var total int64
	var foreign, production bool
	for i, v := range a.Portions {
		if !validID(v.Share) {
			return invalidFinance
		}
		var property, line, owner, currency string
		var remaining int64
		err := f.row(`SELECT property_id,s.line_id,m.owner_id,currency,outstanding FROM booking_money m JOIN booking_financial_shares s ON s.id=m.id WHERE m.id=$1 AND stage='earned'`, v.Share).Scan(&property, &line, &owner, &currency, &remaining)
		if err != nil {
			return err
		}
		if !f.member(property, owner, "owner") || !withinPayout(v.Amount, remaining) {
			return financeProblem("Check the remaining earned share and its owner.")
		}
		real, err := f.verifyPart(line, b.OpPayouts)
		if err != nil {
			return err
		}
		if i > 0 && production != real {
			return financeProblem("Keep demo stays and production statements in separate payouts.")
		}
		production = real
		if currency != t.Currency {
			foreign = true
		} else {
			total += v.Amount
		}
		if err = f.exec(`INSERT INTO booking_payout_parts(payout_id,share_id,amount,position) VALUES($1,$2,$3,$4)`, f.Operation, v.Share, v.Amount, i); err != nil {
			return err
		}
	}
	if !foreign && total != t.Amount {
		return financeProblem("The selected amounts must equal the payout.")
	}
	return f.event(f.Operation, "", "Simulated payout proposed")
}

func withinPayout(amount, remaining int64) bool {
	return amount > 0 && amount <= remaining || amount < 0 && amount >= remaining
}

type bookingPart struct {
	ID, Line, Property, Owner, Kind, Currency string
	Amount, Remaining                         int64
}

func (f *financeWork) payoutParts(id string) ([]bookingPart, error) {
	rows, err := f.Query(f.Context, `SELECT a.id,l.id,l.property_id,s.owner_id,l.kind,l.currency,a.amount,
		coalesce(x.amount,0)-coalesce((SELECT sum(j.bank)::bigint FROM booking_journal_links k JOIN finance_journal j ON j.id=k.journal_id WHERE k.part_id=a.id),0)
		FROM booking_payout_parts a JOIN booking_financial_shares s ON s.id=a.share_id
		JOIN booking_financial_lines l ON l.id=s.line_id LEFT JOIN booking_converted_parts x ON x.part_id=a.id
		WHERE a.payout_id=$1 ORDER BY a.position`, id)
	return collect(rows, err, pgx.RowToStructByPos[bookingPart])
}

func (f *financeWork) confirmPayout() error {
	if !validID(f.ID) || f.Booking == nil {
		return invalidFinance
	}
	var currency string
	var amount int64
	if err := f.row("SELECT currency,amount FROM booking_payouts WHERE id=$1 AND manager=$2 AND NOT EXISTS(SELECT FROM booking_payout_withdrawals WHERE payout_id=$1)", f.ID, f.user.ID).Scan(&currency, &amount); err != nil {
		return err
	}
	parts, err := f.payoutParts(f.ID)
	if err != nil {
		return err
	}
	fx := f.Booking.Conversion
	var total int64
	var foreign bool
	for _, p := range parts {
		if _, err = f.verifyPart(p.Line, b.OpPayouts); err != nil {
			return err
		}
		if !f.member(p.Property, p.Owner, "owner") {
			return invalidFinance
		}
		value := p.Amount
		if p.Currency != currency {
			foreign = true
			if fx == nil || fx.Numerator < 1 || fx.Denominator < 1 || fx.Numerator > 10000000 || fx.Denominator > 10000000 || !validDay(fx.Date) || !bookingText(fx.Evidence) {
				return financeProblem("Supply the conversion rate, date and supporting reference before confirming this mixed-currency payout.")
			}
			// Both pilot currencies have two decimals. Round each share
			// to the nearest minor unit, with ties away from zero.
			offset := fx.Denominator / 2
			if value < 0 {
				offset = -offset
			}
			value = (value*fx.Numerator + offset) / fx.Denominator
			if value == 0 || value > agreement.Max || value < -agreement.Max {
				return invalidFinance
			}
		}
		if err = f.exec("INSERT INTO booking_converted_parts VALUES($1,$2)", p.ID, value); err != nil {
			return err
		}
		total += value
	}
	if total != amount || (!foreign && fx != nil) {
		return financeProblem("Check converted component totals against the confirmed payout.")
	}
	if err = f.exec("INSERT INTO booking_payout_confirmations VALUES($1,$2,$3)", f.ID, f.Operation, fx); err != nil {
		return err
	}
	return f.event(f.ID, "", "Simulated provider payout confirmed")
}

// Withdraw only an unconfirmed proposal. Keep its source and operation
// history, including the reason, while releasing every reserved share.
func (f *financeWork) withdrawPayout() error {
	if !validID(f.ID) || !bookingText(f.Note) {
		return invalidFinance
	}
	properties, err := bookingProperties(f.Context, f.Tx, f.user.ID)
	if err != nil {
		return err
	}
	parts, err := f.payoutParts(f.ID)
	if err != nil {
		return err
	}
	for _, p := range parts {
		if _, err = f.verifyPart(p.Line, b.OpPayouts); err != nil {
			return err
		}
	}
	if err = f.exec(`INSERT INTO booking_payout_withdrawals SELECT p.id,$4 FROM booking_payouts p
		WHERE p.id=$3 AND NOT EXISTS(SELECT FROM booking_payout_confirmations WHERE payout_id=p.id)
		AND `+visiblePayout, f.user.ID, properties, f.ID, f.Operation); err != nil {
		return err
	}
	return f.event(f.ID, "", "Proposal withdrawn · "+f.Note)
}
