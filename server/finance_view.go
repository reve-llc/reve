package main

import (
	"encoding/json"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/reve-llc/reve/server/integration"
)

// Return only the visible allocation to owners. In particular, never join
// through to the shared account number, statement amount or other splits.
func (a *app) financeView(w http.ResponseWriter, r *http.Request, u user) {
	ctx := r.Context()
	if id := r.URL.Query().Get("source"); id != "" {
		var original []byte
		if u.Role != "manager" || !validID(id) || a.db.QueryRow(ctx, `SELECT original FROM finance_sources s JOIN property_members m ON m.property_id=s.property_id AND m.user_id=s.manager WHERE s.manager=$1 AND s.id=$2`, u.ID, id).Scan(&original) != nil {
			missing(w)
			return
		}
		if name := r.URL.Query().Get("attachment"); name != "" {
			var linked bool
			if err := a.db.QueryRow(ctx, `SELECT coalesce(preview->'attachments' ? $3,false) FROM finance_sources WHERE id=$1 AND manager=$2`, id, u.ID, name).Scan(&linked); err != nil || !linked {
				missing(w)
				return
			}
			media, err := (integration.Files{}).Attachment(original, name)
			if err != nil {
				missing(w)
				return
			}
			original = media
		}
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Content-Disposition", "attachment")
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(original)
		return
	}
	queries := map[string]string{
		"statements": `SELECT s.*,c.currency,c.through,c.published_at FROM finance_statements s JOIN finance_closes c ON c.id=s.closing
 WHERE s.property_id IN(SELECT property_id FROM mine) AND ($2 OR s.owner_id=$1) ORDER BY c.through DESC`,
		"properties": `SELECT p.id,p.name,u.id owner,u.name owner_name FROM properties p JOIN property_members m ON m.property_id=p.id JOIN users u ON u.id=m.user_id AND u.role='owner' WHERE p.id IN (SELECT property_id FROM mine) AND ($2 OR u.id=$1)`,
		"terms":      `SELECT * FROM finance_terms WHERE property_id IN (SELECT property_id FROM mine) AND ($2 OR owner_id=$1) ORDER BY effective DESC`,
		"bills":      `SELECT b.id,CASE WHEN $2 THEN b.payment_ref END payment_ref,CASE WHEN $2 THEN b.account END account,b.property_id,b.supplier,b.category,b.invoice,b.currency,b.charge,b.cost,b.due,b.state,b.simulated,b.owner_approved,b.agreement FROM finance_bills b JOIN finance_terms a ON a.id=b.agreement WHERE b.property_id IN (SELECT property_id FROM mine) AND (CASE WHEN $2 THEN b.manager=$1 ELSE a.owner_id=$1 AND NOT b.simulated END) ORDER BY b.due`,
		"entries": `SELECT j.*,i.booked,CASE WHEN $2 OR NOT EXISTS(SELECT FROM booking_receipts WHERE item_id=i.id) THEN i.reference ELSE 'Simulated booking' END AS reference,i.kind,i.currency,p.name,
 (SELECT m.stay_id FROM booking_money m JOIN booking_connections c ON c.id=m.connection_id
    WHERE m.journal_id=j.id AND m.property_id=j.property_id AND (CASE WHEN $2 THEN c.manager_id=$1 ELSE m.owner_id=$1 END)) booking_stay_id,
 ARRAY(SELECT e.outcome FROM finance_events e WHERE e.event=j.id ORDER BY e.id) discussion
 FROM finance_journal j JOIN finance_items i ON i.id=j.item JOIN properties p ON p.id=j.property_id
 WHERE j.property_id IN (SELECT property_id FROM mine) AND ($2 OR j.owner_id=$1) ORDER BY i.booked DESC,j.id`,
	}
	if u.Role == "manager" {
		queries["timeline"] = propertyTimeline
		queries["mock"] = `SELECT record FROM finance_mock_records WHERE manager=$1 ORDER BY reference`
		queries["items"] = `SELECT i.*,coalesce(s.historical,false) historical FROM finance_visible_items i LEFT JOIN finance_sources s ON s.id=i.source WHERE i.manager=$1 ORDER BY posted,booked DESC`
		queries["members"] = `SELECT m.property_id,u.id,u.name,u.role FROM property_members m JOIN users u ON u.id=m.user_id WHERE m.property_id IN (SELECT property_id FROM mine) ORDER BY u.name`
		queries["sources"] = `SELECT id,property_id,account,historical,filename,coverage_start,coverage_end,preview,approved_at,
        (SELECT jsonb_object_agg(author,coalesce(profile::text,'external')) FROM finance_participants WHERE source=s.id) participants FROM finance_sources s WHERE manager=$1 AND property_id IN (SELECT property_id FROM mine) ORDER BY coverage_start`
		queries["rules"] = `SELECT * FROM finance_rules WHERE manager=$1 AND property_id IN (SELECT property_id FROM mine)
 AND NOT EXISTS(SELECT FROM jsonb_array_elements(CASE WHEN jsonb_typeof(settings->'parts')='array' THEN settings->'parts' ELSE '[]' END) part
 WHERE (part->>'property')::uuid NOT IN (SELECT property_id FROM mine)) ORDER BY version DESC`
		queries["lines"] = `SELECT * FROM finance_lines WHERE property_id IN (SELECT property_id FROM mine) ORDER BY booked,id`
		queries["events"] = `SELECT e.*,o.action,o.actor,r.version FROM finance_events e JOIN finance_operations o ON e.operation=o.id LEFT JOIN finance_rules r ON r.id=e.rule WHERE o.actor=$1
 AND NOT EXISTS(SELECT FROM finance_bills b WHERE b.id=e.event AND b.property_id NOT IN (SELECT property_id FROM mine))
 AND NOT EXISTS(SELECT FROM finance_sources s WHERE s.id=e.event AND s.property_id NOT IN (SELECT property_id FROM mine))
 AND NOT EXISTS(SELECT FROM finance_journal j WHERE j.id=e.event AND j.property_id NOT IN (SELECT property_id FROM mine))
 AND NOT EXISTS(SELECT FROM finance_items i WHERE i.id=e.event AND i.id NOT IN (SELECT id FROM finance_visible_items WHERE manager=$1))
 ORDER BY e.id DESC`
		queries["evidence"] = `SELECT s.property_id,s.currency,s.id,s.category,coalesce(w.amount,s.amount) amount,coalesce(d.decision,'pending') status,s.reason description FROM spending_requests s LEFT JOIN worker_reimbursements w ON w.authorization_id=s.id LEFT JOIN spending_decisions d ON d.request_id=s.id WHERE s.property_id IN (SELECT property_id FROM mine)
 UNION ALL SELECT i.property_id,r.currency,i.id,'income',r.amount,'received',r.reference FROM income_receipts i JOIN LATERAL(SELECT * FROM income_receipt_revisions WHERE receipt_id=i.id ORDER BY version DESC LIMIT 1) r ON true WHERE i.property_id IN (SELECT property_id FROM mine)`
	}
	result := map[string]json.RawMessage{}
	// A settlement updates the invoice and its journal in one commit. Read
	// both sides from the same snapshot even if that commit races this view.
	err := pgx.BeginTxFunc(ctx, a.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		for name, query := range queries {
			var data json.RawMessage
			err := tx.QueryRow(ctx, `WITH mine AS (SELECT property_id FROM property_members WHERE user_id=$1 AND $2::boolean IS NOT NULL) SELECT coalesce(jsonb_agg(q),'[]') FROM (`+query+`) q`, u.ID, u.Role == "manager").Scan(&data)
			if err != nil {
				return err
			}
			result[name] = data
		}
		return nil
	})
	writeRecord(w, result, err)
}
