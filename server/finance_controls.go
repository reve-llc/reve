package main

import (
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/reve-llc/reve/server/integration"
)

// Serialize an Admin's changes, including rule versions and recurring bills.
func (f *financeWork) lockBook() error {
	_, err := f.Exec(f.Context, "SELECT pg_advisory_xact_lock(hashtextextended($1, 722))", f.user.ID)
	return err
}

func (f *financeWork) checkPeriod(day, currency string) error {
	// All Admins share the account cutoff. Acquire the lock in its own
	// statement so a waiting transaction reads a fresh committed snapshot.
	lock := "SELECT pg_advisory_xact_lock_shared(hashtextextended($1, 723))"
	if f.Action == "close" {
		lock = "SELECT pg_advisory_xact_lock(hashtextextended($1, 723))"
	}
	if _, err := f.Exec(f.Context, lock, f.Account); err != nil {
		return err
	}
	var closed bool
	if err := f.row(`SELECT EXISTS(SELECT FROM finance_closes WHERE account=$1 AND currency=$2 AND through>=$3)`, f.Account, currency, day).Scan(&closed); err != nil {
		return err
	}
	if closed {
		return financeProblem("This period is closed. Record an explicit adjustment in an open period.")
	}
	return nil
}

func (f *financeWork) closePeriod() error {
	if !validDay(f.End) || f.Note == "" || f.Account == "" {
		return invalidFinance
	}
	if err := f.checkPeriod(f.End, f.Record.Currency); err != nil {
		return err
	}
	// Include prior Admins' movements after a handover, but require the
	// publisher to manage every property behind the statement.
	if err := f.exec(`WITH items AS (
 SELECT * FROM finance_items WHERE account=$2 AND currency=$3 AND booked<=$4
 ), scope AS (
 SELECT s.property_id FROM items i JOIN finance_sources s ON s.id=i.source
 UNION SELECT j.property_id FROM items i JOIN finance_journal j ON j.item=i.id
 )
 SELECT 1 WHERE EXISTS(SELECT FROM items WHERE manager=$1)
 AND NOT EXISTS(SELECT FROM scope s WHERE NOT EXISTS(
 SELECT FROM property_members m WHERE m.user_id=$1 AND m.property_id=s.property_id))`, f.user.ID, f.Account, f.Record.Currency, f.End); err != nil {
		return err
	}
	var count, pending int
	var balance int64
	if err := f.row(`SELECT count(*),count(*) FILTER (WHERE NOT posted),coalesce(sum(amount),0)
 FROM finance_items WHERE account=$1 AND currency=$2 AND booked<=$3`, f.Account, f.Record.Currency, f.End).Scan(&count, &pending, &balance); err != nil {
		return err
	}
	if count == 0 || pending > 0 {
		return financeProblem("Post every statement row through the closing date before publishing.")
	}
	if balance != f.Record.Amount {
		return financeProblem("The supplied balance differs from the reconstructed account balance.")
	}
	var prior string
	if err := f.row(`SELECT coalesce(max(through)::text,'0001-01-01') FROM finance_closes WHERE account=$1 AND currency=$2`, f.Account, f.Record.Currency).Scan(&prior); err != nil {
		return err
	}
	if err := f.exec(`INSERT INTO finance_closes(id,manager,account,currency,through,balance,evidence) VALUES($1,$2,$3,$4,$5,$6,$7)`, f.Operation, f.user.ID, f.Account, f.Record.Currency, f.End, balance, f.Note); err != nil {
		return err
	}
	if err := f.exec(`INSERT INTO finance_statements(closing,property_id,owner_id,opening,movement,fees,entries)
 SELECT $1,j.property_id,j.owner_id,coalesce(sum(j.owner_delta) FILTER(WHERE i.booked<=$5),0),
 coalesce(sum(j.owner_delta) FILTER(WHERE i.booked>$5),0),coalesce(sum(j.fee) FILTER(WHERE i.booked>$5),0),
 coalesce(array_agg(j.id ORDER BY i.booked,j.id) FILTER(WHERE i.booked>$5),'{}')
 FROM finance_journal j JOIN finance_items i ON j.item=i.id
 WHERE i.account=$2 AND i.currency=$3 AND i.booked<=$4
 GROUP BY j.property_id,j.owner_id`, f.Operation, f.Account, f.Record.Currency, f.End, prior); err != nil {
		return err
	}
	return f.event(f.Operation, "", "Bank balance verified and statements published")
}

func (f *financeWork) simulate(bank integration.BankProvider) error {
	const account = "mock:bank"
	if _, err := f.Exec(f.Context, `INSERT INTO finance_mock_sync VALUES($1,$2,'') ON CONFLICT DO NOTHING`, f.user.ID, account); err != nil {
		return err
	}
	var cursor string
	if err := f.row(`SELECT cursor_value FROM finance_mock_sync WHERE manager=$1 AND account=$2 FOR UPDATE`, f.user.ID, account).Scan(&cursor); err != nil {
		return err
	}
	page, err := bank.Transactions(f.Context, account, cursor)
	if err != nil {
		return financeProblem("Simulator offline. Cursor preserved.")
	}
	for _, record := range page.Records {
		if _, err := f.Exec(f.Context, `INSERT INTO finance_mock_records VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, f.user.ID, account, record.Reference, record); err != nil {
			return err
		}
	}
	if err := f.exec(`UPDATE finance_mock_sync SET cursor_value=$3 WHERE manager=$1 AND account=$2`, f.user.ID, account, page.Cursor); err != nil {
		return err
	}
	return f.event(f.Operation, "", "Simulator page committed · "+page.Cursor)
}

// A receipt may support one current item. Replacing allocations on the same
// bank transaction preserves that association.
func (f *financeWork) claimReceipt(evidence, property, id, currency string, amount int64) error {
	if !validID(evidence) {
		return nil
	}
	var receipt string
	err := f.row("SELECT id FROM income_receipts WHERE id=$1", evidence).Scan(&receipt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return f.exec(`INSERT INTO finance_receipt_matches(receipt,item)
 SELECT i.id,$1 FROM income_receipts i JOIN LATERAL(SELECT * FROM income_receipt_revisions WHERE receipt_id=i.id ORDER BY version DESC LIMIT 1) r ON true
 WHERE i.id=$2 AND i.property_id=$3 AND r.currency=$4 AND r.amount*100=$5
 ON CONFLICT(receipt) DO UPDATE SET item=excluded.item WHERE finance_receipt_matches.item=excluded.item`, id, receipt, property, currency, amount)
}
