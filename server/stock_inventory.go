package main

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func (s *stockSession) binRows() error {
	type bin struct {
		ID, Name, Item, Currency         string
		Available, Reserved, Min, Refill int
		Auto                             bool
		Limit                            int64
	}
	bins, err := stockQuery[bin](s, `SELECT b.id,r.name||' · '||i.name,b.item,b.currency,
 (SELECT coalesce(sum(available),0) FROM stock_lots WHERE bin=b.id),
 (SELECT coalesce(sum(quantity),0) FROM fulfillment_tasks WHERE bin=b.id AND stage='reserved'),
 minimum,refill,automatic,purchase_limit FROM stock_bins b JOIN storerooms r ON r.id=b.room JOIN stock_catalog i ON i.id=b.item WHERE r.company=$1 ORDER BY 2`, s.Company)
	if err != nil {
		return err
	}
	for _, b := range bins {
		auto := "Manual"
		if b.Auto {
			auto = "Automatic"
		}
		r := s.add("Storage", b.ID, b.Name, fmt.Sprintf("%d available · %d reserved · Minimum %d · %s refill %d · Limit %s %s", b.Available, b.Reserved, b.Min, auto, b.Refill, stockMoney(b.Limit), b.Currency))
		r.DetailParts = []stockPart{stockCount("Available", b.Available), stockCount("Reserved", b.Reserved), stockCount("Minimum", b.Min), stockLabel(auto), stockCount("Replenish by", b.Refill), stockPrice("Limit", b.Limit, b.Currency)}
		qty := quantity("quantity", "Quantity", 1, 10000)
		note := field("reason", "Reason", "")
		r.offer("receive", "Add stock", func() error {
			n := s.number("quantity")
			if n < 1 {
				return invalidStock
			}
			return s.exec("INSERT INTO stock_lots(bin,available) VALUES($1,$2)", b.ID, n)
		}, qty, note)
		if b.Available > 0 {
			qty.Max = min(10000, b.Available)
			r.offer("loss", "Record loss", func() error { return s.moveLots(b.ID, "") }, qty, note)
			var other []stockChoice
			for _, dest := range bins {
				if dest.Item == b.Item && dest.ID != b.ID {
					other = append(other, stockChoice{dest.ID, dest.Name})
				}
			}
			if len(other) > 0 {
				r.offer("transferStock", "Transfer stock", func() error { return s.moveLots(b.ID, s.Values["to"]) }, choose("to", "Destination", other, ""), qty, note)
			}
		}
	}
	return nil
}

type stockLot struct {
	ID, Bin   string
	Available int
}

func (s *stockSession) moveLots(bin, dest string) error {
	n := s.number("quantity")
	if n < 1 {
		return invalidStock
	}
	lots, err := stockQuery[stockLot](s, "SELECT id,bin,available FROM stock_lots WHERE bin=$1 AND available>0 ORDER BY acquired,id", bin)
	if err != nil {
		return err
	}
	for _, l := range lots {
		take := min(n, l.Available)
		if err = s.exec("UPDATE stock_lots SET available=available-$2 WHERE id=$1", l.ID, take); err != nil {
			return err
		}
		if dest != "" {
			if err = s.exec("INSERT INTO stock_lots(bin,available,purchased,acquired) SELECT $1,$2,purchased,acquired FROM stock_lots WHERE id=$3", dest, take, l.ID); err != nil {
				return err
			}
		}
		n -= take
		if n == 0 {
			return nil
		}
	}
	return invalidStock
}

// Reserve the oldest available lots before creating buy work. Counts replace
// observations. Never silently discard a quantity already in someone's custody.
func (s *stockSession) rebalance() error {
	type demand struct {
		ID, Item, Property string
		Needed             int
	}
	targets, err := stockQuery[demand](s, `SELECT t.id,t.item,t.property,t.expected-t.found FROM stock_schedule t JOIN stock_sites site ON site.property=t.property WHERE site.company=$1 AND site.enabled ORDER BY t.effective_due NULLS LAST,t.id`, s.Company)
	if err != nil {
		return err
	}
	for _, t := range targets {
		type task struct {
			ID, Stage, Lot string
			Quantity       int
			Started        bool
		}
		tasks, err := stockQuery[task](s, `SELECT id,stage,coalesce(lot::text,''),quantity,started FROM fulfillment_tasks WHERE target=$1 AND stage IN ('buy','reserved','collected','in transit','delivered') ORDER BY (stage='buy') DESC,(stage='reserved') DESC,started,created DESC`, t.ID)
		if err != nil {
			return err
		}
		need := max(0, t.Needed)
		for _, w := range tasks {
			need -= w.Quantity
		}
		for _, w := range tasks {
			if need >= 0 {
				break
			}
			if w.Stage != "buy" && w.Stage != "reserved" {
				return workConflict("Return or place the items already collected before correcting this count.")
			}
			release := min(-need, w.Quantity)
			if w.Lot != "" {
				if err = s.exec("UPDATE stock_lots SET available=available+$2 WHERE id=$1", w.Lot, release); err != nil {
					return err
				}
			}
			if err = s.exec(`UPDATE fulfillment_tasks SET stage=CASE WHEN quantity=$2 THEN 'cancelled' ELSE stage END,quantity=CASE WHEN quantity=$2 THEN quantity ELSE quantity-$2 END,spending=NULL,authorized=0 WHERE id=$1`, w.ID, release); err != nil {
				return err
			}
			need += release
		}
		if t.Needed <= 0 {
			if err = s.exec(`UPDATE worker_claims SET resolution='resolved',resolved_at=now(),resolved_by=$2,resolution_note='Confirmed in inventory' WHERE id IN (SELECT claim FROM stock_claim_links WHERE target=$1) AND resolution IS NULL`, t.ID, s.actor.ID); err != nil {
				return err
			}
		}
	}
	for _, t := range targets {
		if t.Needed <= 0 {
			continue
		}
		var remaining int
		if err = s.row(`SELECT $2::integer-coalesce(sum(quantity),0) FROM fulfillment_tasks WHERE target=$1 AND (stage IN ('reserved','collected','in transit','delivered') OR stage='buy' AND (started OR assignee IS NOT NULL OR authorized>0))`, t.ID, t.Needed).Scan(&remaining); err != nil {
			return err
		}
		remaining = max(remaining, 0)
		lots, err := stockQuery[stockLot](s, `SELECT l.id,l.bin,l.available FROM stock_lots l JOIN stock_bins b ON b.id=l.bin JOIN storerooms r ON r.id=b.room WHERE b.item=$1 AND $2=ANY(r.properties) AND l.available>0 ORDER BY acquired,l.id`, t.Item, t.Property)
		if err != nil {
			return err
		}
		for _, l := range lots {
			if remaining == 0 {
				break
			}
			n := min(l.Available, remaining)
			if err = s.exec("UPDATE stock_lots SET available=available-$2 WHERE id=$1", l.ID, n); err != nil {
				return err
			}
			if err = s.exec("INSERT INTO fulfillment_tasks(bin,target,lot,quantity,stage) VALUES($1,$2,$3,$4,'reserved')", l.Bin, t.ID, l.ID, n); err != nil {
				return err
			}
			remaining -= n
			if remaining == 0 {
				break
			}
		}
		// A handoff can leave multiple unclaimed slices. Consume or shrink
		// each one once before creating any additional purchase work.
		type buy struct {
			ID       string
			Quantity int
		}
		unclaimed, err := stockQuery[buy](s, "SELECT id,quantity FROM fulfillment_tasks WHERE target=$1 AND stage='buy' AND assignee IS NULL AND authorized=0 ORDER BY created,id", t.ID)
		if err != nil {
			return err
		}
		for _, w := range unclaimed {
			keep := min(w.Quantity, remaining)
			if keep != w.Quantity {
				if err = s.exec("UPDATE fulfillment_tasks SET quantity=$2,stage=CASE WHEN $2=0 THEN 'cancelled' ELSE 'buy' END WHERE id=$1", w.ID, keep); err != nil {
					return err
				}
			}
			remaining -= keep
		}
		if remaining > 0 {
			if err = s.exec(`INSERT INTO fulfillment_tasks(bin,target,quantity,stage) SELECT b.id,$1,$2,'buy' FROM stock_bins b JOIN storerooms r ON r.id=b.room WHERE b.item=$3 AND $4=ANY(r.properties) ORDER BY b.purchase_limit DESC,b.id LIMIT 1`, t.ID, remaining, t.Item, t.Property); err != nil {
				return err
			}
		}
	}
	return s.exec(`INSERT INTO fulfillment_tasks(bin,quantity,stage)
 SELECT b.id,b.refill,'buy' FROM stock_bins b JOIN storerooms r ON r.id=b.room
 WHERE r.company=$1 AND b.automatic AND b.refill>0 AND
 (SELECT coalesce(sum(available),0) FROM stock_lots WHERE bin=b.id)<b.minimum
 AND NOT EXISTS(SELECT FROM fulfillment_tasks WHERE bin=b.id AND target IS NULL AND stage='buy')`, s.Company)
}

func checkStockCompletion(ctx context.Context, tx pgx.Tx, job string, attempt int) error {
	var missing, blocked bool
	err := tx.QueryRow(ctx, `SELECT
 coalesce(bool_or(NOT EXISTS(SELECT FROM stock_counts c WHERE c.job=$1 AND c.target=t.id AND c.attempt=$2)),false),
 coalesce(bool_or(plan.checkin_mode IS NOT NULL AND t.hold AND t.expected>t.found AND t.exception IS NULL),false)
 FROM jobs j JOIN job_plans plan ON plan.job_id=j.id JOIN stock_sites site ON site.property=j.property_id
 JOIN stock_targets t ON t.property=site.property WHERE j.id=$1 AND site.enabled AND (plan.checkin_mode IS NOT NULL OR plan.checkout_access_method IS NOT NULL)`, job, attempt).Scan(&missing, &blocked)
	if err != nil {
		return err
	}
	if missing {
		return workConflict("Confirm the property stock count before finishing this visit.")
	}
	if blocked {
		return workConflict("Check-in is on hold. Place missing supplies or ask Admin to record an exception.")
	}
	return nil
}

func stockAlerts(ctx context.Context, db *pgxpool.Pool) error {
	_, err := db.Exec(ctx, `WITH added AS (INSERT INTO notifications(recipient_id,property_id,kind,record_id)
 SELECT m.user_id,a.property,a.kind,a.id FROM stock_alerts a JOIN property_members m ON m.property_id=a.property JOIN users u ON u.id=m.user_id WHERE u.role='manager' OR u.id=a.assignee ON CONFLICT DO NOTHING RETURNING id,recipient_id) `+enqueueNotificationPush)
	return err
}
