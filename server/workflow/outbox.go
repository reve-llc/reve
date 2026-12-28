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
				// Check the local date at submission, even if a sweep crosses
				// midnight. Resolve ambiguous attempts under their original ID.
				if attempts == 0 {
					var eligible bool
					if err := tx.QueryRow(ctx, `SELECT EXISTS(
                        SELECT FROM finance_bills b JOIN finance_terms t ON t.id=b.agreement
                        JOIN property_members admin ON admin.property_id=b.property_id AND admin.user_id=b.manager
                        JOIN property_members own ON own.property_id=b.property_id AND own.user_id=t.owner_id
                        LEFT JOIN finance_rules r ON r.id=b.authorization_id
                        WHERE b.id=$1 AND b.state='scheduled' AND b.owner_approved AND b.simulated
                        AND NOT EXISTS(SELECT FROM finance_terms newer WHERE newer.property_id=t.property_id
                        AND newer.currency=t.currency AND newer.owner_id=t.owner_id AND newer.confirmed_at IS NOT NULL
                        AND newer.effective>t.effective AND newer.effective<=b.due)
                        AND (r.id IS NULL OR (r.mode='automatic' AND (statement_timestamp() AT TIME ZONE 'America/Santo_Domingo')::date
                        BETWEEN (r.settings->>'start')::date AND (r.settings->>'end')::date
                        AND NOT EXISTS(SELECT FROM finance_rules x WHERE x.manager=r.manager AND x.account=r.account
                        AND x.property_id=r.property_id AND x.workflow=r.workflow AND x.version>r.version))))`, op).Scan(&eligible); err != nil {
						return err
					}
					if !eligible {
						if _, err := tx.Exec(ctx, `UPDATE finance_bills SET state='needs review',simulated=false WHERE id=$1`, op); err != nil {
							return err
						}
						if _, err := tx.Exec(ctx, `UPDATE finance_outbox SET completed=now(),checkpoint='held' WHERE operation=$1`, op); err != nil {
							return err
						}
						_, err := tx.Exec(ctx, `INSERT INTO finance_events(operation,event,outcome) VALUES($1,$1,'Held before submission · review authorization, access or agreement')`, op)
						return err
					}
				}
				i := integration.Instruction{ID: op}
				if err := tx.QueryRow(ctx, `UPDATE finance_bills SET state='submitted' WHERE id=$1 AND state IN ('scheduled','submitted') AND owner_approved AND authorization_id IS NOT NULL AND simulated RETURNING beneficiary,currency,cost`, op).Scan(&i.Beneficiary, &i.Currency, &i.Amount); err != nil {
					return err
				}
				result, err = integration.Submit(ctx, p, i)
			} else {
				sub := integration.Submission{ID: op}
				if err := tx.QueryRow(ctx, `SELECT jsonb_agg(l ORDER BY l.id,l.account) FROM finance_lines l JOIN finance_journal j ON j.id=l.id
 JOIN finance_outbox o ON o.operation=$1
 WHERE (o.journal_item IS NULL AND l.operation=$1) OR (o.journal_item=j.item AND l.operation=o.journal_operation)`, op).Scan(&sub.Payload); err != nil {
					return err
				}
				result, err = a.Journal(ctx, sub)
			}
			terminal := result.State == "accepted" && kind == "accounting" || kind == "payment" &&
				(result.State == "settled" || result.State == "rejected" || result.State == "reversed" || result.State == "cancelled")
			done := err == nil && terminal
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
