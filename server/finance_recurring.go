package main

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Each monthly occurrence revalidates membership, the date-effective agreement,
// the entire owner charge and the current standing authorization. A changed
// agreement pauses the series until an Admin reviews the new price.
func runRecurring(ctx context.Context, db *pgxpool.Pool, now time.Time) error {
	for range 32 {
		err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			f := financeWork{Context: ctx, Tx: tx}
			f.user.Role = "manager"
			f.Action = "bill"
			var template, version string
			err := tx.QueryRow(ctx, `SELECT r.template,b.manager,b.property_id,t.owner_id,b.agreement,b.account,b.supplier,b.beneficiary,b.category,b.currency,
 b.cost,r.next_due::text,b.invoice||'/'||r.next_due::text
 FROM finance_recurring r JOIN finance_bills b ON b.id=r.template JOIN finance_terms t ON t.id=b.agreement
 WHERE NOT r.paused AND r.next_due<=r.ends AND r.next_due<=($1::timestamptz AT TIME ZONE 'America/Santo_Domingo')::date
 ORDER BY r.next_due,r.template LIMIT 1 FOR UPDATE OF r SKIP LOCKED`, now).Scan(&template, &f.user.ID, &f.Property, &f.Owner, &version, &f.Account, &f.Rule.Supplier, &f.Rule.Beneficiary, &f.Rule.Category, &f.Record.Currency, &f.Record.Amount, &f.Record.Date, &f.Record.Reference)
			if err != nil {
				return err
			}
			if err := f.lockBook(); err != nil {
				return err
			}
			if err := f.row(`INSERT INTO finance_operations(id,actor,action,fingerprint) SELECT gen_random_uuid(),$1,'recurring',fingerprint FROM finance_operations WHERE id=$2 RETURNING id`, f.user.ID, template).Scan(&f.Operation); err != nil {
				return err
			}
			current, _, err := f.terms(f.Property, f.Owner, f.Record.Currency, f.Record.Date)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) && !errors.Is(err, invalidFinance) {
				return err
			}
			if current != version || err != nil {
				if err := f.exec("UPDATE finance_recurring SET paused=true WHERE template=$1", template); err != nil {
					return err
				}
				return f.event(template, "", "Recurring invoice paused · check membership and terms")
			}
			if err := f.payment(); errors.Is(err, duplicateInvoice) {
				if err := f.exec("UPDATE finance_recurring SET paused=true WHERE template=$1", template); err != nil {
					return err
				}
				return f.event(template, "", "Recurring invoice paused · duplicate reference "+f.Record.Reference)
			} else if err != nil {
				return err
			}
			if err := f.event(template, "", "Generated monthly invoice "+f.Record.Reference); err != nil {
				return err
			}
			return f.exec("UPDATE finance_recurring SET next_due=next_due+interval '1 month' WHERE template=$1", template)
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	return nil
}
