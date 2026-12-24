// Package workflow drains committed intents using the existing scheduler.
package workflow

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/reve-llc/reve/server/integration"
)

func Drain(ctx context.Context, db *pgxpool.Pool, now time.Time, p integration.PaymentProvider, a integration.AccountingProvider) error {
	for range 50 {
		err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			var op, kind string
			var attempts int
			err := tx.QueryRow(ctx, `SELECT operation,kind,attempts FROM finance_outbox WHERE completed IS NULL AND available<=$1 ORDER BY available,operation LIMIT 1 FOR UPDATE SKIP LOCKED`, now).Scan(&op, &kind, &attempts)
			if err != nil {
				return err
			}
			var result integration.Result
			if kind == "payment" {
				i := integration.Instruction{ID: op}
				if err := tx.QueryRow(ctx, `UPDATE finance_bills SET state='submitted' WHERE id=$1 AND state IN ('scheduled','submitted') AND owner_approved AND authorization_id IS NOT NULL AND simulated RETURNING beneficiary,currency,cost`, op).Scan(&i.Beneficiary, &i.Currency, &i.Amount); err != nil {
					return err
				}
				result, err = integration.Submit(ctx, p, i)
			} else {
				sub := integration.Submission{ID: op}
				if err := tx.QueryRow(ctx, `SELECT jsonb_agg(l) FROM finance_lines l WHERE operation=$1`, op).Scan(&sub.Payload); err != nil {
					return err
				}
				result, err = a.Journal(ctx, sub)
			}
			done := err == nil && result.State != "pending"
			outcome := result.State
			if err != nil {
				outcome = "Provider response unresolved"
			}
			if done && kind == "payment" {
				if _, err := tx.Exec(ctx, `UPDATE finance_bills SET state=$2,payment_ref=$3 WHERE id=$1`, op, result.State, result.Reference); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE finance_outbox SET attempts=attempts+1,available=$2,checkpoint=$3,completed=CASE WHEN $4 THEN now() END WHERE operation=$1`, op, now.Add(time.Minute<<min(attempts, 8)), result.Reference, done); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO finance_events(operation,event,outcome) VALUES($1,$1,$2)`, op, "Mock "+kind+" · "+outcome)
			return err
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
