package main

import (
	"fmt"
	"strings"
)

type stockTask struct {
	ID, Bin, Target, Stage, Property, Place, Room string
	Item, Unit, Instructions, Photo               string
	Assignee, Worker, Due, Deadline               string
	Spending, Decision, Currency, Purchase        string
	Quantity                                      int
	Limit, Authorized, Cost                       int64
	Started, Combined, Eligible                   bool
	Staff                                         []stockChoice
}

func (s *stockSession) taskRows() error {
	if s.Operation == "" {
		notices, err := stockQuery[struct{ ID, Property, Alert string }](s, notificationsQueryForStock, s.actor.ID, s.Company)
		if err != nil {
			return err
		}
		for _, n := range notices {
			s.add("Supply alerts", n.ID, n.Property+" · "+n.Alert, "").TitleParts = []stockPart{stockText(n.Property), stockLabel(n.Alert)}
		}
	}

	tasks, err := stockQuery[stockTask](s, `SELECT w.id,b.id,coalesce(t.id::text,''),w.stage,coalesce(t.property,r.properties[1]),
 coalesce(p.name||' · '||t.location,'Restock '||r.name),r.name,i.name,i.unit,i.instructions,coalesce(i.photo::text,''),
 coalesce(w.assignee::text,''),coalesce(u.name,''),coalesce(to_char(t.effective_due AT TIME ZONE $4,'YYYY-MM-DD HH24:MI'),''),
 coalesce(t.deadline,''),coalesce(w.spending::text,''),coalesce(d.decision,'pending'),coalesce(buy.currency,b.currency),coalesce(l.purchased::text,''),
 w.quantity,b.purchase_limit,w.authorized,coalesce(buy.unit_cost,0),w.started,i.combined,
 EXISTS(SELECT FROM users a JOIN property_members m ON m.user_id=a.id WHERE a.id=$2 AND coalesce(a.login_id,a.id)=ANY(r.staff)
 AND m.property_id=ANY(r.properties) AND (t.property IS NULL OR t.property=m.property_id)),
 (SELECT jsonb_agg(DISTINCT jsonb_build_object('id',a.id,'name',a.name||' · '||CASE WHEN a.role='manager' THEN 'Admin' ELSE 'Worker' END)) FROM users a JOIN property_members m ON m.user_id=a.id WHERE a.role IN ('worker','manager') AND coalesce(a.login_id,a.id)=ANY(r.staff) AND m.property_id=ANY(r.properties) AND (t.property IS NULL OR t.property=m.property_id))
 FROM fulfillment_tasks w JOIN stock_bins b ON b.id=w.bin JOIN stock_catalog i ON i.id=b.item JOIN storerooms r ON r.id=b.room
 LEFT JOIN stock_schedule t ON t.id=w.target LEFT JOIN properties p ON p.id=t.property LEFT JOIN users u ON u.id=w.assignee
 LEFT JOIN stock_lots l ON l.id=w.lot LEFT JOIN stock_purchases buy ON buy.operation=l.purchased LEFT JOIN spending_decisions d ON d.request_id=w.spending
 WHERE r.company=$1 AND (w.stage IN ('buy','reserved','collected','in transit','delivered')) AND ($3 OR w.assignee IS NULL OR w.assignee=$2)
 ORDER BY t.effective_due NULLS LAST,w.created`, s.Company, s.actor.ID, s.admin, s.zone)
	if err != nil {
		return err
	}
	for _, t := range tasks {
		if !t.Eligible && !s.admin {
			continue
		}
		section := "Available work"
		if t.Assignee != "" {
			section = "Assigned work"
			if t.Assignee == s.actor.ID {
				section = "My work"
			}
		}
		stage := "Deliver · " + t.Stage
		if t.Stage == "buy" {
			stage = "Buy"
		} else if t.Stage == "delivered" {
			stage = "Place / Install"
		}
		if t.Deadline == "urgent" && t.Due == "" {
			t.Due = "Schedule arrival"
		}
		title := fmt.Sprintf("%s · %d %s (%s)", t.Place, t.Quantity, t.Item, t.Unit)
		parts := []stockPart{}
		for _, label := range strings.Split(stage, " · ") {
			parts = append(parts, stockLabel(label))
		}
		parts = append(parts, stockText(t.Room), stockText(t.Instructions))
		detail := stage + " · " + t.Room + " · " + t.Instructions
		if t.Worker != "" {
			detail += " · " + t.Worker
			parts = append(parts, stockText(t.Worker))
		}
		if t.Deadline != "" {
			parts = append(parts, stockTiming(t.Deadline, t.Due)...)
			detail += " · " + strings.TrimSpace(t.Deadline+" "+t.Due)
		}

		if t.Stage == "buy" {
			parts = append(parts, stockPrice("Limit", max(t.Limit, t.Authorized), t.Currency))
			detail += " · Limit " + stockMoney(max(t.Limit, t.Authorized)) + " " + t.Currency
		}
		if t.Stage == "reserved" && t.Cost > 0 {
			if t.Spending == "" {
				parts = append(parts, stockLabel("Admin spending request needed"))
				detail += " · Admin spending request needed"
			} else {
				parts = append(parts, stockLabel("Owner approval"), stockLabel(t.Decision))
				detail += " · Owner approval " + t.Decision
			}
		}
		r := s.add(section, t.ID, title, detail)
		r.DetailParts = parts
		place := stockText(t.Place)
		if t.Target == "" {
			place = stockPart{Label: "Restock", Text: t.Room}
		}
		r.TitleParts = []stockPart{place, {Number: fmt.Sprint(t.Quantity), Text: t.Item + " (" + t.Unit + ")"}}
		r.Photo = t.Photo
		qty := quantity("quantity", "Quantity", t.Quantity, t.Quantity)
		if t.Spending != "" && t.Stage != "delivered" {
			qty.Label = "Approved issue · keep together"
		}
		assign := func(actor string) error {
			if err := s.split(t, s.number("quantity")); err != nil {
				return err
			}
			if err := s.exec("UPDATE fulfillment_tasks SET assignee=$2,started=false WHERE id=$1", t.ID, actor); err != nil {
				return err
			}
			return s.notify(t, "stock_assigned", actor)
		}
		if s.admin {
			if len(t.Staff) > 0 {
				r.offer("assign", "Assign or reassign", func() error { return assign(s.Values["actor"]) }, choose("actor", "Responsible person", t.Staff, ""), qty)
			}
			if t.Stage == "buy" {
				r.offer("authorize", "Approve purchase limit", func() error {
					n, err := stockAmount(s.Values["limit"], t.Currency)
					if err != nil || n <= 0 {
						return invalidStock
					}
					return s.exec("UPDATE fulfillment_tasks SET authorized=$2 WHERE id=$1", t.ID, n)
				}, field("limit", "Total limit · "+t.Currency, ""), field("reason", "Approval note", ""))
			}
			if t.Stage == "reserved" && t.Cost > 0 && (t.Spending == "" || t.Decision == "declined") {
				r.offer("spending", "Request Owner approval · "+stockMoney(t.Cost*int64(t.Quantity))+" "+t.Currency, func() error {
					n := s.number("quantity")
					if err := s.split(t, n); err != nil {
						return err
					}
					draft := spendingDraft{stockTask: t.ID, PropertyID: t.Property, OperationID: s.Operation, Amount: stockMoney(t.Cost * int64(n)), Currency: t.Currency, Category: "Supplies", Reason: fmt.Sprintf("Storage issue · %d %s · %s", n, t.Item, t.Place)}
					if msg := draft.normalize(); msg != "" {
						return workConflict(msg)
					}
					var result spendingRequest
					var replay bool
					if err := submitSpending(s.Context, s.tx, s.actor, draft, &result, &replay); err != nil {
						return err
					}
					if replay {
						return invalidStock
					}
					return s.exec("UPDATE fulfillment_tasks SET spending=$2 WHERE id=$1", t.ID, result.ID)
				}, qty)
			}
		}
		if !t.Eligible {
			continue
		}
		if t.Assignee == "" {
			r.offer("claim", "Claim", func() error { return assign(s.actor.ID) }, qty)
			continue
		}
		if t.Assignee != s.actor.ID {
			continue
		}
		if !t.Started {
			r.offer("start", "Start work", func() error { return s.exec("UPDATE fulfillment_tasks SET started=true WHERE id=$1", t.ID) })
		} else {
			switch t.Stage {
			case "buy":
				methods, err := stockQuery[stockChoice](s, `SELECT id,'Card · '||reference||' •••• '||last_four FROM company_cards WHERE company=$1 AND person=$2 AND active
 UNION ALL SELECT id,'Pocket money · '||currency FROM cash_accounts WHERE company=$1 AND person=$2 AND currency=$3`, s.Company, s.actor.loginID, t.Currency)
				if err != nil {
					return err
				}
				if len(methods) > 0 && max(t.Limit, t.Authorized) > 0 {
					r.offer("purchase", "Record purchase", func() error { return s.purchase(t) }, qty, field("vendor", "Vendor", ""), field("cost", "Cost per unit · "+t.Currency, ""), choose("method", "Company payment", methods, ""), photoField("Receipt"))
				} else {
					r.DetailParts = append(r.DetailParts, stockLabel("Ask Admin for a payment method or authorization."))
					r.Detail += " · Ask Admin for a payment method or authorization."
				}
			case "reserved":
				if t.Cost == 0 || t.Decision == "approved" {
					r.offer("collect", "Collect", func() error { return s.advance(t, "collected") }, qty)
				}
			case "collected":
				r.offer("depart", "In transit", func() error { return s.advance(t, "in transit") }, qty)
			case "in transit":
				label, next := "Confirm delivery", "delivered"
				if t.Combined {
					label, next = "Deliver and place", "installed"
				}
				r.offer("deliver", label, func() error { return s.advance(t, next) }, qty)
			case "delivered":
				r.offer("place", "Confirm placement", func() error { return s.advance(t, "installed") }, qty)
			}
			if t.Stage == "collected" || t.Stage == "in transit" {
				r.offer("return", "Return to storage", func() error { return s.advance(t, "returned") }, qty, field("reason", "Reason", ""))
			}
		}
		if t.Stage == "buy" {
			r.offer("cancel", "Cancel purchase", func() error { return s.exec("UPDATE fulfillment_tasks SET stage='cancelled' WHERE id=$1", t.ID) }, field("reason", "Reason", ""))
		}
		r.offer("handoff", "Release for handoff", func() error {
			if err := s.exec("UPDATE fulfillment_tasks SET assignee=NULL,started=false WHERE id=$1", t.ID); err != nil {
				return err
			}
			return s.notify(t, "stock_handoff", s.actor.ID)
		})
	}
	if s.admin {
		type expense struct {
			ID, Title, Person, Card, Receipt, Currency, Reference string
			Total                                                 int64
		}
		expenses, err := stockQuery[expense](s, `SELECT p.operation,p.vendor||' · '||i.name||' × '||p.quantity,
 u.name,coalesce(c.reference||' •••• '||c.last_four,''),
 p.receipt,p.currency,coalesce(sm.reference,''),p.quantity*p.unit_cost FROM stock_purchases p LEFT JOIN stock_matches sm ON sm.purchase=p.operation JOIN stock_movements m ON m.operation=p.operation JOIN users u ON u.id=m.actor JOIN stock_bins b ON b.id=p.bin JOIN stock_catalog i ON i.id=b.item LEFT JOIN company_cards c ON c.id=p.card WHERE m.company=$1 ORDER BY m.revision DESC LIMIT 100`, s.Company)
		if err != nil {
			return err
		}
		for _, e := range expenses {
			method := stockText(e.Card)
			if e.Card == "" {
				method = stockLabel("Pocket money")
				e.Card = "Pocket money"
			}
			r := s.add("Company expenses", e.ID, e.Title, e.Person+" · "+e.Card+" · "+stockMoney(e.Total)+" "+e.Currency+" · "+e.ID)
			r.DetailParts = []stockPart{stockText(e.Person), method, stockPrice("", e.Total, e.Currency), stockText(e.ID)}
			r.Photo = e.Receipt
			if e.Reference != "" {
				r.DetailParts = append(r.DetailParts, stockPart{Label: "Matched", Text: e.Reference})
				r.Detail += " · Matched " + e.Reference
				continue
			}
			r.offer("match", "Reconcile company payment", func() error {
				total, err := stockAmount(s.Values["amount"], e.Currency)
				if err != nil || total != e.Total {
					return workConflict("The payment must match the original receipt total.")
				}
				ref := strings.ToUpper(s.Values["reference"])
				if err = s.exec("SELECT pg_advisory_xact_lock(hashtextextended(upper($1), 511))", ref); err != nil {
					return err
				}
				var exists bool
				if err = s.row("SELECT EXISTS(SELECT FROM finance_items f JOIN property_members pm ON pm.user_id=f.manager JOIN stock_sites site ON site.property=pm.property_id WHERE upper(f.reference)=$1 AND site.company=$2)", ref, s.Company).Scan(&exists); err != nil {
					return err
				}
				if exists {
					return workConflict("This reference already exists in Finance. Review the original payment.")
				}
				return s.exec("INSERT INTO stock_matches VALUES($1,$2,$3,$4)", e.ID, s.Operation, s.Company, ref)
			}, field("reference", "Unique payment reference", ""), field("amount", "Payment total · "+e.Currency, ""))
		}
	}
	return nil
}

// A slice with an Owner decision must stay at its exact approved cost.
// Split before requesting approval, or split placement after delivery.
func (s *stockSession) split(t stockTask, n int) error {
	if n <= 0 || n > t.Quantity {
		return invalidStock
	}
	if n == t.Quantity {
		return nil
	}
	if t.Spending != "" && t.Stage != "delivered" {
		return workConflict("Keep this approved issue together. Split quantities before requesting approval.")
	}
	if err := s.exec(`INSERT INTO fulfillment_tasks(bin,target,lot,quantity,stage)
 SELECT bin,target,lot,quantity-$2,stage FROM fulfillment_tasks WHERE id=$1`, t.ID, n); err != nil {
		return err
	}
	return s.exec("UPDATE fulfillment_tasks SET quantity=$2 WHERE id=$1", t.ID, n)
}
func (s *stockSession) advance(t stockTask, next string) error {
	n := s.number("quantity")
	if err := s.split(t, n); err != nil {
		return err
	}
	if next == "returned" {
		if err := s.exec("UPDATE stock_lots SET available=available+$2 WHERE id=(SELECT lot FROM fulfillment_tasks WHERE id=$1)", t.ID, n); err != nil {
			return err
		}
	}
	if t.Stage == "in transit" && next != "returned" && t.Cost > 0 {
		if err := s.allocate(t, n); err != nil {
			return err
		}
	}
	if next == "installed" {
		if err := s.exec("UPDATE stock_targets SET found=found+$2,exception=CASE WHEN found+$2<expected THEN exception END WHERE id=$1", t.Target, n); err != nil {
			return err
		}
	}
	if err := s.exec("UPDATE fulfillment_tasks SET stage=$2 WHERE id=$1", t.ID, next); err != nil {
		return err
	}
	if next == "delivered" {
		return s.notify(t, "stock_handoff", s.actor.ID)
	}
	return nil
}
func (s *stockSession) purchase(t stockTask) error {
	v := s.Values
	n := s.number("quantity")
	unit, err := stockAmount(v["cost"], t.Currency)
	if err != nil || unit <= 0 || n <= 0 {
		return invalidStock
	}
	total := unit * int64(n)
	if total > max(t.Limit, t.Authorized) {
		return workConflict("Ask Admin to approve the full purchase amount.")
	}
	if err = s.split(t, n); err != nil {
		return err
	}
	var cash bool
	if err = s.row("SELECT EXISTS(SELECT FROM cash_accounts WHERE id=$1)", v["method"]).Scan(&cash); err != nil {
		return err
	}
	if cash {
		var available int64
		if err = s.row("SELECT coalesce(sum(amount),0)::bigint FROM cash_ledger WHERE account=$1", v["method"]).Scan(&available); err != nil {
			return err
		}
		if available < total {
			return workConflict("There is not enough pocket money for this purchase.")
		}
		if err = s.ledger(v["method"], -total); err != nil {
			return err
		}
	}
	receipt, err := s.photo(true)
	if err != nil {
		return err
	}
	if err = s.exec(`INSERT INTO stock_purchases VALUES($1,$2,$3,$4,$5,$6,$7,CASE WHEN NOT $8 THEN $9::uuid END,CASE WHEN $8 THEN $9::uuid END)`, s.Operation, t.Bin, v["vendor"], receipt, n, unit, t.Currency, cash, v["method"]); err != nil {
		return err
	}
	var lot string
	available := 0
	stage := "reserved"
	if t.Target == "" {
		available = n
		stage = "installed"
	}
	if err = s.row("INSERT INTO stock_lots(bin,available,purchased) VALUES($1,$2,$3) RETURNING id", t.Bin, available, s.Operation).Scan(&lot); err != nil {
		return err
	}
	if err = s.exec("UPDATE fulfillment_tasks SET stage=$2,lot=$3,assignee=NULL,started=false WHERE id=$1", t.ID, stage, lot); err != nil {
		return err
	}
	return s.notify(t, "stock_handoff", s.actor.ID)
}

func (s *stockSession) allocate(t stockTask, n int) error {
	if err := requireApprovedSpending(s.Context, s.tx, t.Spending); err != nil {
		return err
	}
	if err := s.exec(`INSERT INTO finance_operations SELECT m.operation,r.requested_by,'stock',m.fingerprint,m.recorded FROM stock_movements m JOIN spending_requests r ON r.id=$2 WHERE m.operation=$1`, s.Operation, t.Spending); err != nil {
		return err
	}
	var item, day, currency string
	book := financeWork{Context: s.Context, Tx: s.tx}
	if err := s.row(`INSERT INTO finance_items(manager,operation,account,reference,counterparty,booked,currency,amount,kind,review)
 SELECT r.requested_by,$1,'Storage '||$3::text,upper(r.id::text),p.vendor,(now() AT TIME ZONE $4)::date,p.currency,-$5::bigint,'expense','Approved storage issue'
 FROM spending_requests r JOIN stock_purchases p ON p.operation=$6 WHERE r.id=$2 AND r.amount*100=$5 RETURNING id,booked::text,currency,account`, s.Operation, t.Spending, s.Company, s.zone, t.Cost*int64(n), t.Purchase).Scan(&item, &day, &currency, &book.Account); err != nil {
		return err
	}
	if err := book.checkPeriod(day, currency); err != nil {
		if problem, ok := err.(financeProblem); ok {
			return workConflict(problem.Error())
		}
		return err
	}
	return s.exec("INSERT INTO stock_issues VALUES($1,$2,$3,$4,$5)", s.Operation, t.Purchase, t.Spending, n, item)
}
func (s *stockSession) notify(t stockTask, kind, actor string) error {
	return s.exec(`WITH added AS (INSERT INTO notifications(recipient_id,property_id,kind,record_id)
 SELECT m.user_id,m.property_id,$2,$3 FROM property_members m JOIN users u ON u.id=m.user_id
 WHERE m.property_id=$1 AND (u.role='manager' OR u.id=$4) ON CONFLICT DO NOTHING RETURNING id,recipient_id) `+enqueueNotificationPush, t.Property, kind, s.Operation, actor)
}

const notificationsQueryForStock = `SELECT n.id,p.name,CASE n.kind
 WHEN 'stock_due' THEN 'Supplies due within 24 hours'
 WHEN 'stock_overdue' THEN 'Supplies overdue'
 WHEN 'stock_assigned' THEN 'Supplies assigned'
 ELSE 'Supply handoff' END FROM notifications n JOIN properties p ON p.id=n.property_id
 JOIN stock_sites site ON site.property=p.id WHERE n.recipient_id=$1 AND site.company=$2 AND n.kind LIKE 'stock_%'
 AND n.read_at IS NULL ORDER BY n.created_at DESC LIMIT 25`
