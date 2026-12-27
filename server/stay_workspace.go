package main

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// The list and every deep link start from current membership. Private
// conversation, case and allocation data retain their own source checks.
type stayWorkspace struct {
	Admin     bool          `json:"admin"`
	Simulated bool          `json:"simulated"`
	Stays     []staySummary `json:"stays"`
	Receipts  []stayReceipt `json:"receipts,omitempty"`
	Detail    *stayDetail   `json:"detail,omitempty"`
}

type staySummary struct {
	Production bool   `json:"production,omitempty"`
	ID         string `json:"id"`
	PropertyID string `json:"propertyId"`
	Property   string `json:"property"`
	Unit       string `json:"unit"`
	Channel    string `json:"channel"`
	Arrival    string `json:"arrival"`
	Departure  string `json:"departure"`
	State      string `json:"state"`
	Reference  string `json:"reference,omitempty"`
	Guest      string `json:"guest,omitempty"`
	Pending    bool   `json:"pending"`
}

type stayReceipt struct {
	Date     string      `json:"date"`
	Received string      `json:"received"`
	Shares   []stayShare `json:"shares"`
}

type stayShare struct {
	StayID string `json:"stayId"`
	Amount string `json:"amount"`
}

type stayDetail struct {
	History json.RawMessage `json:"history"`
	Jobs    json.RawMessage `json:"jobs"`
	Threads []string        `json:"threads,omitempty"`
	Cases   []stayCase      `json:"cases,omitempty"`
	Stages  []stayStage     `json:"stages,omitempty"`
}

type stayCase struct {
	ID         string            `json:"id"`
	Category   string            `json:"category"`
	Remedy     string            `json:"remedy"`
	State      string            `json:"state"`
	Settlement string            `json:"settlement"`
	Approved   string            `json:"approved,omitempty"`
	Photos     []sharedCasePhoto `json:"photos,omitempty"`
}

type stayStage struct {
	Label       string     `json:"label"`
	Total       string     `json:"total"`
	Outstanding string     `json:"outstanding,omitempty"`
	Net         string     `json:"net,omitempty"`
	Lines       []stayLine `json:"lines"`
}

type stayLine struct {
	Label     string `json:"label"`
	Amount    string `json:"amount"`
	Reference string `json:"reference,omitempty"`
	Fee       string `json:"fee,omitempty"`
	Net       string `json:"net,omitempty"`
	JournalID string `json:"journalId,omitempty"`
	CaseID    string `json:"caseId,omitempty"`
}

func (a *app) stayWorkspace(w http.ResponseWriter, r *http.Request, u user) {
	w.Header().Set("Cache-Control", "private, no-store")
	if u.Role != "manager" && u.Role != "owner" {
		writeError(w, 403, "Reservations are available to Admins and Owners.")
		return
	}
	if r.Header.Get("X-Reve-Profile") != u.ID {
		writeError(w, 409, "Reload the current workspace.")
		return
	}
	id, property, job := r.PathValue("id"), r.URL.Query().Get("propertyId"), r.URL.Query().Get("jobId")
	for _, key := range []string{id, property, job} {
		if key != "" && !validID(key) {
			missing(w)
			return
		}
	}
	ctx := r.Context()
	v := stayWorkspace{Simulated: true, Admin: u.Role == "manager"}
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT property_id FROM property_members WHERE user_id=$1 ORDER BY property_id FOR KEY SHARE`, u.ID)
		props, err := collect(rows, err, pgx.RowTo[string])
		if err != nil {
			return err
		}
		if property != "" && !slices.Contains(props, property) {
			return pgx.ErrNoRows
		}
		// The private search terms are computed only for accounts this
		// Admin controls. Owners cannot infer guest identities by searching.
		rows, err = tx.Query(ctx, `WITH accessible AS (
		SELECT NOT c.simulated AS production,s.id,p.id property_id,p.name property,u.name AS unit,c.channel,s.arrival::text,s.departure::text,s.state,
			CASE WHEN access.allowed THEN substr(s.identity,6) ELSE '' END AS reference,
			CASE WHEN access.allowed THEN coalesce(i.guest,'') ELSE '' END AS guest,
			EXISTS(SELECT FROM booking_sync_events e LEFT JOIN booking_outbox o ON o.event_id=e.id
				WHERE e.stay_id=s.id AND (e.result IN ('received','waiting','review') OR o.state IN ('queued','checking','review')))
			OR EXISTS(SELECT FROM booking_proposals q WHERE q.connection_id=c.id AND q.property_id=p.id
				AND q.workflow='reservation' AND q.outcome IN ('approval','pending') AND q.request->>'target'=s.id::text) AS pending
		FROM booking_sync_stays s JOIN booking_units u ON u.id=s.unit_id JOIN properties p ON p.id=u.property_id
		JOIN booking_connections c ON c.id=s.connection_id LEFT JOIN booking_inquiries i ON i.stay_id=s.id
		CROSS JOIN LATERAL (SELECT $3::boolean AND (c.simulated OR c.direct_quote_key IS NOT NULL)
			AND EXISTS(SELECT FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key
				WHERE m.unit_id=s.unit_id AND m.ended_at IS NULL AND l.state='confirmed' AND l.connection_id=c.id) AS allowed) access
		WHERE s.kind='reservation.read' AND p.id=ANY($2::uuid[]) AND (NOT $3 OR `+managedBookingConnection+`)
			AND ($4='' OR s.id=nullif($4,'')::uuid) AND ($5='' OR p.id=nullif($5,'')::uuid)
			AND ($6='' OR EXISTS(SELECT FROM jobs j WHERE j.id=nullif($6,'')::uuid AND j.property_id=p.id AND j.withdrawn_at IS NULL
				AND (EXISTS(SELECT FROM reservation_jobs r WHERE r.job_id=j.id AND r.stay_id=s.id)
				OR EXISTS(SELECT FROM guest_case_links l JOIN guest_cases k ON k.id=l.case_id
					WHERE l.kind='job' AND l.source_id=j.id AND k.stay_id=s.id AND k.property_id=p.id)))))
		SELECT * FROM accessible WHERE $7='' OR strpos(lower(concat_ws(' ',property,unit,channel,arrival,departure,state,reference,guest)),lower($7))>0
		ORDER BY arrival DESC,property,unit,id`, u.ID, props, v.Admin, id, property, job, strings.TrimSpace(r.URL.Query().Get("q")))
		v.Stays, err = collect(rows, err, pgx.RowToStructByPos[staySummary])
		if err != nil {
			return err
		}
		if id != "" && len(v.Stays) != 1 {
			return pgx.ErrNoRows
		}
		if len(v.Stays) == 0 {
			return nil
		}
		var allowed []statementStay
		if v.Admin {
			allowed, err = statementStays(ctx, tx, u.ID, props, id)
			if err != nil {
				return err
			}
		}
		money, err := bookingMoney(ctx, tx, u, allowed)
		if err != nil {
			return err
		}
		if id == "" {
			v.Receipts = stayReceipts(v.Stays, money)
			return nil
		}
		v.Detail = &stayDetail{Stages: stayStages(id, money)}
		return v.Detail.load(ctx, tx, u, v.Stays[0])
	})
	writeRecord(w, v, err)
}

func (d *stayDetail) load(ctx context.Context, tx pgx.Tx, u user, s staySummary) error {
	err := tx.QueryRow(ctx, `SELECT
		coalesce((SELECT json_agg(json_build_object('revision',revision,'kind',kind,'arrival',arrival,'departure',departure) ORDER BY revision DESC)
			FROM booking_reservation_events WHERE stay_id=$1 AND property_id=$2),'[]'),
		coalesce((SELECT json_agg(json_build_object('id',j.id,'title',j.title,'state',coalesce(w.state,'scheduled')) ORDER BY j.title,j.id)
			FROM jobs j LEFT JOIN job_work w ON w.job_id=j.id WHERE j.property_id=$2 AND j.withdrawn_at IS NULL AND j.id IN (
				SELECT job_id FROM reservation_jobs WHERE stay_id=$1
				UNION SELECT l.source_id FROM guest_case_links l JOIN guest_cases k ON k.id=l.case_id
				WHERE k.property_id=$2 AND k.stay_id=$1 AND l.kind='job')),'[]')`, s.ID, s.PropertyID).Scan(&d.History, &d.Jobs)
	if err != nil {
		return err
	}
	if u.Role == "manager" {
		threads, err := guestThreads(ctx, tx, u.ID, "", "")
		if err != nil {
			return err
		}
		for _, t := range threads {
			if t.StayID == s.ID && t.PropertyID == s.PropertyID && !t.Ambiguous {
				d.Threads = append(d.Threads, t.ID)
			}
		}
	}
	type source struct{ ID, Admin string }
	rows, err := tx.Query(ctx, `SELECT id,created_by FROM guest_cases WHERE stay_id=$1 AND property_id=$2 AND ($3='owner' OR created_by=$4) ORDER BY created_at,id`, s.ID, s.PropertyID, u.Role, u.ID)
	refs, err := collect(rows, err, pgx.RowToStructByPos[source])
	if err != nil {
		return err
	}
	for _, ref := range refs {
		k, p, err := loadGuestCase(ctx, tx, ref.Admin, ref.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if k.PropertyID != s.PropertyID || k.StayID != s.ID {
			continue
		}
		item := stayCase{ID: k.ID, State: k.State, Category: k.Category, Remedy: k.Remedy, Settlement: k.Settlement}
		if u.Role == "owner" {
			item.Photos, err = sharedCasePhotos(ctx, tx, k, p, "owner", "")
		} else {
			if k.Approved != nil {
				item.Approved = stayAmount(big.NewInt(*k.Approved), k.Currency)
			}
			var sources []caseSource
			sources, err = caseSources(ctx, tx, k, p, "")
			for _, source := range sources {
				if source.Linked && source.Shareable && source.File {
					item.Photos = append(item.Photos, sharedCasePhoto{source.Kind, source.ID})
				}
			}
		}
		if err != nil {
			return err
		}
		d.Cases = append(d.Cases, item)
	}
	return nil
}

// Format signed minor units once, without platform rounding or JavaScript
// precision loss. The pilot's USD and DOP both have two fraction digits.
func stayAmount(amount *big.Int, currency string) string {
	return new(big.Rat).SetFrac(amount, big.NewInt(100)).FloatString(2) + " " + currency
}

func stayStages(id string, money []bookingMoneyRow) []stayStage {
	var result []stayStage
	for _, stage := range []struct{ key, label string }{
		{"projected", "Projected revenue"}, {"confirmed", "Confirmed charges"}, {"earned", "Earned revenue"},
		{"proposed", "Proposed payout"}, {"payout", "Provider payout"}, {"received", "Bank receipts"},
	} {
		for _, currency := range []string{"USD", "DOP"} {
			var total, outstanding, net big.Int
			group := stayStage{Label: stage.label}
			for _, row := range money {
				if row.StayID != id || row.Stage != stage.key || row.Currency != currency {
					continue
				}
				total.Add(&total, big.NewInt(row.Amount))
				outstanding.Add(&outstanding, big.NewInt(row.Outstanding))
				label := strings.ReplaceAll(row.Kind, "_", " ")
				if row.ReversalOf != "" {
					label = "reversal of " + label
				}
				line := stayLine{Label: row.Date + " · " + label, Amount: stayAmount(big.NewInt(row.Amount), currency), Reference: row.Reference, JournalID: row.JournalID, CaseID: row.CaseID}
				if row.Stage == "received" {
					line.Fee = stayAmount(big.NewInt(row.Fee), currency)
					net.Add(&net, big.NewInt(row.OwnerDelta))
					line.Net = stayAmount(big.NewInt(row.OwnerDelta), currency)
				}
				group.Lines = append(group.Lines, line)
			}
			if len(group.Lines) > 0 {
				group.Total = stayAmount(&total, currency)
				if stage.key == "received" {
					group.Net = stayAmount(&net, currency)
				}
				if outstanding.Sign() != 0 {
					group.Outstanding = stayAmount(&outstanding, currency)
				}
				result = append(result, group)
			}
		}
	}
	return result
}

// Group only the visible receipt components, including corrections. Never
// read the gross bank item to derive a total or a list of other recipients.
func stayReceipts(stays []staySummary, money []bookingMoneyRow) []stayReceipt {
	visible := map[string]bool{}
	for _, s := range stays {
		visible[s.ID] = true
	}
	type receiptKey struct{ item, currency string }
	type group struct {
		date    string
		total   big.Int
		amounts map[string]*big.Int
	}
	var keys []receiptKey
	groups := map[receiptKey]*group{}
	for _, r := range money {
		if r.Stage != "received" || !visible[r.StayID] || r.ItemID == "" {
			continue
		}
		key := receiptKey{r.ItemID, r.Currency}
		g := groups[key]
		if g == nil {
			g = &group{date: r.Date, amounts: map[string]*big.Int{}}
			groups[key] = g
			keys = append(keys, key)
		}
		g.total.Add(&g.total, big.NewInt(r.Amount))
		if g.amounts[r.StayID] == nil {
			g.amounts[r.StayID] = new(big.Int)
		}
		g.amounts[r.StayID].Add(g.amounts[r.StayID], big.NewInt(r.Amount))
	}
	var receipts []stayReceipt
	for _, key := range keys {
		g := groups[key]
		bank := stayReceipt{Date: g.date, Received: stayAmount(&g.total, key.currency)}
		for _, s := range stays {
			if amount := g.amounts[s.ID]; amount != nil {
				bank.Shares = append(bank.Shares, stayShare{s.ID, stayAmount(amount, key.currency)})
			}
		}
		receipts = append(receipts, bank)
	}
	return receipts
}
