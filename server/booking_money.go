package main

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/jackc/pgx/v5"
)

type bookingMoneyRow struct {
	ID          string `json:"id"`
	PropertyID  string `json:"propertyId"`
	StayID      string `json:"stayId"`
	OwnerID     string `json:"ownerId"`
	Stage       string `json:"stage"`
	Kind        string `json:"kind"`
	Date        string `json:"date"`
	Currency    string `json:"currency"`
	Amount      int64  `json:"amount"`
	Fee         int64  `json:"fee"`
	OwnerDelta  int64  `json:"ownerDelta"`
	Outstanding int64  `json:"outstanding"`
	CaseID      string `json:"caseId,omitempty"`
	PayoutID    string `json:"payoutId,omitempty"`
	ItemID      string `json:"itemId,omitempty"`
	JournalID   string `json:"journalId,omitempty"`
	AgreementID string `json:"agreementId,omitempty"`
	ReversalOf  string `json:"reversalOf,omitempty"`
	Reference   string `json:"reference,omitempty"`
}

// Never expose the grouped statement amount or external identifiers to an
// Owner. Scope each row again on every read, including historical reversals.
func bookingMoney(ctx context.Context, tx pgx.Tx, u user) ([]bookingMoneyRow, error) {
	if u.Role != "manager" && u.Role != "owner" {
		return nil, pgx.ErrNoRows
	}
	var properties []string
	if u.Role == "manager" {
		var err error
		properties, err = bookingProperties(ctx, tx, u.ID)
		if err != nil {
			return nil, err
		}
	}
	rows, err := tx.Query(ctx, `SELECT b.id,b.property_id,b.stay_id,b.owner_id,b.stage,b.kind,b.date::text,b.currency,
        b.amount,b.fee,b.owner_delta,b.outstanding,coalesce(b.case_id::text,''),coalesce(b.payout_id::text,''),
        coalesce(b.item_id::text,''),coalesce(b.journal_id::text,''),coalesce(b.agreement_id::text,''),
        coalesce(b.reversal_of::text,''),CASE WHEN $3='manager' THEN b.reference ELSE '' END
        FROM booking_money b JOIN booking_connections c ON c.id=b.connection_id
        JOIN property_members m ON m.property_id=b.property_id AND m.user_id=$1
        WHERE ($3='manager' AND `+visibleBookingConnection+` OR $3='owner' AND b.owner_id=$1)
        ORDER BY b.date,b.id`, u.ID, properties, u.Role)
	return collect(rows, err, pgx.RowToStructByPos[bookingMoneyRow])
}

// Payout totals include all properties in a transfer. Recheck access
// to every connected account before exposing the total or releasing funds.
const visiblePayout = `p.manager=$1 AND NOT EXISTS(SELECT FROM booking_payout_withdrawals WHERE payout_id=p.id)
    AND NOT EXISTS(SELECT FROM booking_payout_parts a JOIN booking_financial_shares s ON s.id=a.share_id
        JOIN booking_financial_lines l ON l.id=s.line_id WHERE a.payout_id=p.id
        AND (l.property_id<>ALL($2::uuid[]) OR NOT EXISTS(
            SELECT FROM booking_connections c WHERE c.id=l.connection_id AND ` + visibleBookingConnection + `)))`

func (a *app) bookingFinance(w http.ResponseWriter, r *http.Request, u user) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Header.Get("X-Reve-Profile") != u.ID {
		writeError(w, 409, "Reload your workspace.")
		return
	}
	var view struct {
		Simulated   bool              `json:"simulated"`
		Rows        []bookingMoneyRow `json:"rows"`
		Projections json.RawMessage   `json:"projections,omitempty"`
		Stays       json.RawMessage   `json:"stays,omitempty"`
		Payouts     json.RawMessage   `json:"payouts,omitempty"`
		Matches     json.RawMessage   `json:"matches,omitempty"`
	}
	view.Simulated = true
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		var err error
		view.Rows, err = bookingMoney(ctx, tx, u)
		if err != nil || u.Role != "manager" {
			return err
		}
		properties, err := bookingProperties(ctx, tx, u.ID)
		if err != nil {
			return err
		}
		// Quoted changes are separate from earned lines, sharing and payouts.
		// Scope each reservation to its connecting Admin and current assignment.
		if err = tx.QueryRow(ctx, `SELECT coalesce(jsonb_agg(q ORDER BY q.label,q."stayId",q.revision),'[]') FROM (
   SELECT b.stay_id AS "stayId",b.revision,b.kind,b.arrival,b.departure,b.quoted,b.currency,b.projected,b.delta,
       p.name||' · '||u.name||' · '||c.channel||' · '||substr(s.identity,6) AS label
   FROM booking_quote_changes b JOIN booking_connections c ON c.id=b.connection_id
   JOIN booking_sync_stays s ON s.id=b.stay_id AND s.connection_id=c.id
   JOIN booking_units u ON u.id=s.unit_id AND u.property_id=b.property_id
   JOIN properties p ON p.id=u.property_id
   WHERE `+visibleBookingConnection+` AND p.id=ANY($2::uuid[]) AND s.kind='reservation.read'
   AND EXISTS(SELECT FROM booking_listings l JOIN booking_mappings m ON m.listing_key=l.id
       WHERE l.connection_id=c.id AND l.state='confirmed' AND m.unit_id=u.id AND m.ended_at IS NULL)
   ) q`, u.ID, properties).Scan(&view.Projections); err != nil {
			return err
		}
		if err = tx.QueryRow(ctx, `SELECT coalesce(jsonb_agg(q),'[]') FROM (
			SELECT s.id,u.property_id AS "propertyId",p.name||' · '||u.name||' · '||c.channel||' · '||substr(s.identity,6) AS label
			FROM booking_sync_stays s JOIN booking_connections c ON c.id=s.connection_id
			JOIN booking_units u ON u.id=s.unit_id JOIN properties p ON p.id=u.property_id
			JOIN property_members m ON m.property_id=p.id AND m.user_id=c.manager_id
			WHERE s.kind='reservation.read' AND `+visibleBookingConnection+`
                AND EXISTS(SELECT FROM booking_listings l JOIN booking_mappings map ON map.listing_key=l.id
                    WHERE l.connection_id=c.id AND l.state='confirmed' AND map.unit_id=u.id AND map.ended_at IS NULL)
                ORDER BY s.arrival DESC) q`, u.ID, properties).Scan(&view.Stays); err != nil {
			return err
		}
		if err = tx.QueryRow(ctx, `SELECT coalesce(jsonb_agg(q),'[]') FROM (
			SELECT p.id,p.reference,p.account,p.currency,p.amount,c.conversion,c.operation IS NOT NULL AS confirmed,
				p.amount-coalesce((SELECT sum(i.amount) FROM booking_receipts r JOIN finance_items i ON i.id=r.item_id WHERE r.payout_id=p.id),0) AS outstanding
			FROM booking_payouts p LEFT JOIN booking_payout_confirmations c ON c.payout_id=p.id WHERE `+visiblePayout+`
			ORDER BY p.day DESC) q`, u.ID, properties).Scan(&view.Payouts); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT coalesce(jsonb_agg(q),'[]') FROM (
			SELECT m.id,m.reference,k.stay_id AS "stayId",m.currency,CASE WHEN k.kind='host' THEN m.amount ELSE -m.amount END AS amount
			FROM guest_case_matches m JOIN guest_case_settlements k ON k.case_id=m.case_id JOIN booking_connections c ON c.id=m.connection_id
			JOIN property_members pm ON pm.property_id=k.property_id AND pm.user_id=c.manager_id
			WHERE `+visibleBookingConnection+` AND k.stay_id IS NOT NULL AND NOT EXISTS (SELECT FROM booking_financial_lines WHERE case_match=m.id)) q`, u.ID, properties).Scan(&view.Matches)
	})
	writeRecord(w, view, err)
}
