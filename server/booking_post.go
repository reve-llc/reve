package main

import (
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/reve-llc/reve/server/accounting"
	"github.com/reve-llc/reve/server/agreement"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/payment"
)

// The statement importer can post an exact confirmed payout only when
// every property authorizes that whole transfer. A failed check preserves
// the unposted bank row and never falls through to a generic receipt.
func (f *financeWork) autoPayout(item string, t b.Transaction) (bool, error) {
	var payout string
	var confirmed bool
	err := f.row(`SELECT p.id,c.payout_id IS NOT NULL FROM booking_payouts p
		LEFT JOIN booking_payout_confirmations c ON c.payout_id=p.id
		WHERE p.manager=$1 AND NOT EXISTS(SELECT FROM booking_payout_withdrawals WHERE payout_id=p.id) AND p.account=$2 AND p.reference=$3 AND p.currency=$4`, f.user.ID, f.Account, t.Reference, t.Currency).Scan(&payout, &confirmed)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return true, err
	}
	reason := "Awaiting payout confirmation"
	if confirmed {
		err = pgx.BeginFunc(f.Context, f.Tx, func(tx pgx.Tx) error {
			child := *f
			child.Tx = tx
			return child.matchPayout(item, payout, true)
		})
		if err == nil {
			return true, nil
		}
		var problem financeProblem
		switch {
		case errors.As(err, &problem):
			reason = problem.Error()
		case errors.Is(err, pgx.ErrNoRows):
			reason = "Check booking access, rule and agreement."
		default:
			return true, err
		}
	}
	if err = f.exec("UPDATE finance_items SET review=$1 WHERE id=$2", reason, item); err != nil {
		return true, err
	}
	return true, f.event(item, "", reason)
}

func (f *financeWork) matchPayout(item, payout string, automatic bool) error {
	if !validID(item) || !validID(payout) {
		return invalidFinance
	}
	var day, currency string
	var bank, total, deduction int64
	var exact bool
	err := f.row(`SELECT i.account,i.booked::text,i.currency,i.amount,i.deduction,p.amount,i.reference=p.reference
		FROM finance_visible_items i JOIN booking_payouts p ON p.account=i.account AND p.manager=i.manager AND p.currency=i.currency
		JOIN booking_payout_confirmations c ON c.payout_id=p.id LEFT JOIN finance_sources s ON s.id=i.source
		WHERE i.id=$1 AND p.id=$2 AND i.manager=$3 AND NOT i.posted AND i.kind IN ('booking','refund')
		AND NOT coalesce(s.historical,false) FOR UPDATE OF i`, item, payout, f.user.ID).Scan(&f.Account, &day, &currency, &bank, &deduction, &total, &exact)
	if err != nil {
		return err
	}
	if err = f.checkPeriod(day, currency); err != nil {
		return err
	}
	if automatic && (!exact || total != bank) {
		return financeProblem("Review a partial or mismatched payout.")
	}
	if automatic {
		var ambiguous bool
		err = f.row(`SELECT EXISTS(SELECT FROM income_receipts i
			JOIN LATERAL (SELECT reference,currency FROM income_receipt_revisions WHERE receipt_id=i.id ORDER BY version DESC LIMIT 1) r ON true
			JOIN property_members m ON m.property_id=i.property_id AND m.user_id=$1
			JOIN booking_payouts p ON p.id=$2 WHERE upper(trim(regexp_replace(r.reference,'[[:space:]]+',' ','g')))=p.reference AND r.currency=p.currency)`, f.user.ID, payout).Scan(&ambiguous)
		if err != nil {
			return err
		}
		if ambiguous {
			return financeProblem("Conflicting income receipt and payout. Verify the source manually.")
		}
	}
	parts, err := f.payoutParts(payout)
	if err != nil {
		return err
	}
	var remaining int64
	var deductions int64
	checked := map[string]bool{}
	for _, p := range parts {
		remaining += p.Remaining
		if p.Remaining < 0 {
			deductions -= p.Remaining
		}
		if err = f.financeGrant(p.Connection, p.Property, b.OpSettlements); err != nil {
			return err
		}
		if automatic && !checked[p.Property] {
			var rule payment.Rule
			var mode, id string
			if err = f.row(`SELECT id,mode,settings FROM finance_rules WHERE manager=$1 AND property_id=$2 AND account=$3 AND workflow='booking'
				ORDER BY version DESC LIMIT 1`, f.user.ID, p.Property, f.Account).Scan(&id, &mode, &rule); err != nil {
				return err
			}
			if mode != "automatic" || rule.Currency != currency || bank > rule.Limit || bank < -rule.Limit {
				return financeProblem("Review the booking rule, currency and automatic limit.")
			}
			if err = f.event(item, id, "Automatic booking match authorized"); err != nil {
				return err
			}
			checked[p.Property] = true
		}
	}
	if !withinPayout(bank, remaining) || (deduction != 0 && (bank != remaining || deductions != deduction)) {
		return financeProblem("Check the remaining payout and bank deductions.")
	}
	if err = f.exec(`INSERT INTO booking_receipts VALUES($1,$2,$3,$4)`, item, payout, f.Operation, automatic); err != nil {
		return err
	}
	// Apply partial receipts in the approved order. Reserve offsets for the
	// final receipt, which clears every remaining component exactly once.
	left := bank
	for _, p := range parts {
		value := p.Remaining
		if bank != remaining {
			if left > 0 && value > 0 {
				value = min(value, left)
			} else if left < 0 && value < 0 {
				value = max(value, left)
			} else {
				continue
			}
		}
		if value == 0 {
			continue
		}
		if err = f.postBookingPart(item, p, day, currency, value); err != nil {
			return err
		}
		left -= value
	}
	if left != 0 {
		return invalidFinance
	}
	if err = f.exec("UPDATE finance_items SET posted=true,review='Simulated booking matched' WHERE id=$1 AND NOT posted", item); err != nil {
		return err
	}
	return f.event(item, "", "Simulated booking receipt matched")
}

func (f *financeWork) postBookingPart(item string, p bookingPart, day, currency string, value int64) error {
	version, terms, err := f.terms(p.Property, p.Owner, currency, day)
	if err != nil {
		return err
	}
	kind, category := "refund", p.Kind
	if category == "gross" || category == "direct" {
		kind, category = "booking", "rent"
	}
	v, err := accounting.Calculate(kind, category, value, 0, terms)
	if err != nil {
		return financeProblem(err.Error())
	}
	if kind == "booking" {
		// Round the cumulative gross under this agreement, including any
		// earlier partial receipts or split payouts of the same share.
		var prior int64
		if err = f.row(`SELECT coalesce(sum(j.bank),0) FROM booking_journal_links k JOIN finance_journal j ON j.id=k.journal_id
			JOIN booking_payout_parts a ON a.id=k.part_id WHERE a.share_id=(SELECT share_id FROM booking_payout_parts WHERE id=$1)
			AND j.agreement=$2`, p.ID, version).Scan(&prior); err != nil {
			return err
		}
		if prior < 0 || prior+value > agreement.Max {
			return invalidFinance
		}
		v.Fee = agreement.Fee(prior+value, v.Rate) - agreement.Fee(prior, v.Rate)
		v.OwnerDelta = value - v.Fee
	}
	if value < 0 {
		v.Deduction = -value
	}
	return f.exec(`WITH posted AS (
		INSERT INTO finance_journal(item,operation,property_id,owner_id,agreement,category,evidence,bank,deduction,rate,fee,owner_delta)
		VALUES($1,$2,$3,$4,$5,$6,'booking:'||$7::uuid,$8,$9,$10,$11,$12) RETURNING id)
		INSERT INTO booking_journal_links SELECT id,$7 FROM posted`, item, f.Operation, p.Property, p.Owner, version, category, p.ID, v.Bank, v.Deduction, v.Rate, v.Fee, v.OwnerDelta)
}

func (f *financeWork) correctBooking() error {
	if !validID(f.ID) || !validID(f.Owner) || !bookingText(f.Note) {
		return invalidFinance
	}
	var p bookingPart
	var item, day, currency string
	var bank int64
	err := f.row(`SELECT j.item,i.account,i.booked::text,i.currency,j.bank,k.part_id,l.connection_id,l.property_id,l.kind
		FROM finance_journal j JOIN booking_journal_links k ON k.journal_id=j.id
		JOIN finance_visible_items i ON i.id=j.item JOIN booking_payout_parts a ON a.id=k.part_id
		JOIN booking_financial_shares s ON s.id=a.share_id JOIN booking_financial_lines l ON l.id=s.line_id
		WHERE j.id=$1 AND i.manager=$2 AND j.reversal_of IS NULL AND NOT EXISTS(SELECT FROM finance_journal WHERE reversal_of=j.id)`,
		f.ID, f.user.ID).Scan(&item, &f.Account, &day, &currency, &bank, &p.ID, &p.Connection, &p.Property, &p.Kind)
	if err != nil {
		return err
	}
	if err = f.checkPeriod(day, currency); err != nil {
		return err
	}
	if err = f.financeGrant(p.Connection, p.Property, b.OpSettlements); err != nil {
		return err
	}
	if err = f.exec(`WITH reversed AS (
		INSERT INTO finance_journal(item,operation,property_id,owner_id,agreement,category,evidence,bank,deduction,rate,fee,owner_delta,reversal_of)
		SELECT item,$1,property_id,owner_id,agreement,category,evidence,-bank,-deduction,rate,-fee,-owner_delta,id FROM finance_journal WHERE id=$2 RETURNING id)
		INSERT INTO booking_journal_links SELECT id,$3 FROM reversed`, f.Operation, f.ID, p.ID); err != nil {
		return err
	}
	p.Owner = f.Owner
	if err = f.postBookingPart(item, p, day, currency, bank); err != nil {
		return err
	}
	return f.event(item, "", "Corrected booking allocation · "+f.Note)
}
