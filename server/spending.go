package main

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/text/currency"
)

type spendingRequest struct {
	WorkerPurchase     bool                `json:"workerPurchase,omitempty" db:"worker_purchase"`
	ID                 string              `json:"id" db:"id"`
	PropertyID         string              `json:"propertyId" db:"property_id"`
	PropertyName       string              `json:"propertyName" db:"property_name"`
	JobID              string              `json:"jobId,omitempty" db:"job_id"`
	JobTitle           string              `json:"jobTitle,omitempty" db:"job_title"`
	SourceClaimID      string              `json:"sourceClaimId,omitempty" db:"source_claim_id"`
	Category           string              `json:"category" db:"category"`
	Amount             string              `json:"amount" db:"amount"`
	Currency           string              `json:"currency" db:"currency"`
	Reason             string              `json:"reason" db:"reason"`
	Quote              string              `json:"quote,omitempty" db:"quote"`
	Status             string              `json:"status" db:"status"`
	History            []spendingEvent     `json:"history" db:"history"`
	ApprovalEvaluation *approvalEvaluation `json:"approvalEvaluation,omitempty" db:"approval_evaluation"`
}

type spendingEvent struct {
	Kind    string    `json:"kind"`
	ActorID string    `json:"actorId"`
	Actor   string    `json:"actor"`
	Note    string    `json:"note,omitempty"`
	At      time.Time `json:"at"`
}

type spendingDraft struct {
	// Only the inventory transaction can bind an issue to purchased stock.
	stockTask      string
	WorkerPurchase bool   `json:"workerPurchase,omitempty"`
	OperationID    string `json:"operationId"`
	PropertyID     string `json:"propertyId"`
	JobID          string `json:"jobId"`
	SourceClaimID  string `json:"sourceClaimId"`
	Category       string `json:"category"`
	Amount         string `json:"amount"`
	Currency       string `json:"currency"`
	Reason         string `json:"reason"`
	Quote          string `json:"quote"`
}

type spendingDecision struct {
	OperationID string `json:"operationId"`
	Decision    string `json:"decision"`
	Note        string `json:"note"`
}

var spendingDecimal = regexp.MustCompile(`^[0-9]{1,14}(\.[0-9]{1,4})?$`)

// Keep proposals and future approval caps exact, with one decimal representation per currency.
func normalizeSpendingAmount(amount, code string) (string, string, bool) {
	unit, err := currency.ParseISO(strings.ToUpper(strings.TrimSpace(code)))
	if err != nil || unit.String() == "XXX" {
		return "", "", false
	}
	amount = strings.TrimSpace(amount)
	if !spendingDecimal.MatchString(amount) || strings.Trim(amount, "0.") == "" {
		return "", "", false
	}
	whole, fraction, _ := strings.Cut(amount, ".")
	decimals, _ := currency.Standard.Rounding(unit)
	if len(fraction) > decimals {
		return "", "", false
	}
	whole = strings.TrimLeft(whole, "0")
	if whole == "" {
		whole = "0"
	}
	if decimals > 0 {
		whole += "." + fraction + strings.Repeat("0", decimals-len(fraction))
	}
	return whole, unit.String(), true
}

func (draft *spendingDraft) normalize() string {
	draft.OperationID = strings.ToLower(draft.OperationID)
	draft.PropertyID = strings.ToLower(draft.PropertyID)
	draft.JobID = strings.ToLower(draft.JobID)
	draft.SourceClaimID = strings.ToLower(draft.SourceClaimID)
	if draft.WorkerPurchase && draft.SourceClaimID == "" {
		return "Choose the supply claim for this worker purchase."
	}
	draft.Category = strings.Join(strings.Fields(draft.Category), " ")
	draft.Reason = strings.TrimSpace(draft.Reason)
	draft.Quote = strings.TrimSpace(draft.Quote)
	if !validID(draft.OperationID) || !validID(draft.PropertyID) ||
		(draft.JobID != "" && !validID(draft.JobID)) || (draft.SourceClaimID != "" && !validID(draft.SourceClaimID)) {
		return "Choose a valid property, job, and source claim."
	}
	if draft.Category == "" || len(draft.Category) > 80 || draft.Reason == "" ||
		len(draft.Reason) > 2000 || len(draft.Quote) > 2000 {
		return "Enter a category and reason. Use up to 80 bytes for the category and 2,000 each for the reason and quote."
	}
	var valid bool
	draft.Amount, draft.Currency, valid = normalizeSpendingAmount(draft.Amount, draft.Currency)
	if !valid {
		return "Enter a positive amount with the decimal places allowed for its currency."
	}
	return ""
}

const spendingQuery = `SELECT request.id,p.id AS property_id,p.name AS property_name,
	COALESCE(j.id::text,'') AS job_id,COALESCE(j.title,'') AS job_title,
	COALESCE(claim.id::text,legacy.id::text,'') AS source_claim_id,
	request.worker_purchase,request.category,
    (CASE WHEN $2='owner' THEN coalesce(request.owner_charge,request.amount) ELSE request.amount END)::text AS amount,
    request.currency, CASE WHEN $2='owner' AND request.owner_charge>request.amount
        THEN request.reason || ' · Purchase ' || request.amount || ' plus markup ' || (request.owner_charge-request.amount) || ' ' || request.currency
        ELSE request.reason END AS reason,request.quote,
	COALESCE(decision.decision,'pending') AS status,
	CASE WHEN request.approval_rule_id IS NOT NULL THEN jsonb_strip_nulls(jsonb_build_object(
		'ruleId',request.approval_rule_id,'category',NULLIF(request.approval_rule_category,''),
		'limit',request.approval_rule_limit::text,
		'outcome',CASE WHEN decision.request_id IS NOT NULL AND decision.operation_id IS NULL THEN 'automatic' ELSE 'manual' END
	)) END AS approval_evaluation,
	jsonb_build_array(jsonb_build_object('kind','submitted','actorId',author.id,'actor',author.name,'at',request.requested_at)) ||
	CASE WHEN decision.request_id IS NULL THEN '[]'::jsonb ELSE jsonb_build_array(jsonb_build_object(
		'kind',CASE WHEN decision.operation_id IS NULL THEN 'automatically_approved' ELSE decision.decision END,
		'actorId',owner.id,'actor',owner.name,'note',decision.note,'at',decision.decided_at))
	END AS history
	FROM spending_requests request JOIN properties p ON p.id=request.property_id
	JOIN users author ON author.id=request.requested_by
	LEFT JOIN jobs j ON j.id=request.job_id
	LEFT JOIN worker_claims claim ON claim.id=request.fulfillment_claim_id AND $2='manager'
	LEFT JOIN worker_claims legacy ON legacy.spending_request_id=request.id AND NOT legacy.tracked AND $2='manager'
	LEFT JOIN spending_decisions decision ON decision.request_id=request.id
	LEFT JOIN users owner ON owner.id=decision.decided_by
	WHERE $2 IN ('manager','owner') AND ($2='manager' OR request.charge_terms IS NULL
        OR EXISTS(SELECT FROM finance_terms a WHERE a.id=request.charge_terms AND a.owner_id=$1)) AND ` + propertyMember

func collectSpending(ctx context.Context, db jobQueryer, filter string, args ...any) (spendingRequest, error) {
	rows, err := db.Query(ctx, spendingQuery+filter, args...)
	if err != nil {
		return spendingRequest{}, err
	}
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[spendingRequest])
}

func (a *app) listSpendingRequests(w http.ResponseWriter, r *http.Request, account user) {
	rows, err := a.db.Query(r.Context(), spendingQuery+
		` ORDER BY (decision.request_id IS NULL) DESC, request.requested_at DESC, request.id`, account.ID, account.Role)
	result, err := collect(rows, err, pgx.RowToStructByName[spendingRequest])
	writeRecord(w, result, err)
}

func (a *app) getSpendingRequest(w http.ResponseWriter, r *http.Request, account user) {
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	result, err := collectSpending(r.Context(), a.db, ` AND request.id=$3`, account.ID, account.Role, id)
	writeRecord(w, result, err)
}

func (a *app) createSpendingRequest(w http.ResponseWriter, r *http.Request, account user) {
	if account.Role != "manager" {
		writeError(w, http.StatusForbidden, "Only a manager can submit a spending request.")
		return
	}
	var draft spendingDraft
	if !readJSON(w, r, &draft) {
		return
	}
	if message := draft.normalize(); message != "" {
		writeError(w, http.StatusBadRequest, message)
		return
	}

	ctx := r.Context()
	var result spendingRequest
	var replay bool
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		return submitSpending(ctx, tx, account, draft, &result, &replay)
	})

	if replay {
		writeRecord(w, result, err)
		return
	}
	writeCreated(w, result, err)
}

// Callers normalize the draft first. A case can commit the request and
// its reference atomically, using the same approval caps and agreements.
func submitSpending(ctx context.Context, tx pgx.Tx, account user, draft spendingDraft, result *spendingRequest, replay *bool) error {
	if draft.SourceClaimID != "" {
		var sourceJob string
		var tracked bool
		err := tx.QueryRow(ctx, `SELECT claim.job_id,claim.tracked FROM worker_claims claim
				JOIN property_members m ON m.property_id=claim.property_id AND m.user_id=$1
				WHERE claim.property_id=$2 AND claim.id=$3`, account.ID, draft.PropertyID, draft.SourceClaimID).Scan(&sourceJob, &tracked)
		if err != nil {
			return err
		}
		if draft.JobID != "" && draft.JobID != sourceJob {
			return pgx.ErrNoRows
		}
		if draft.WorkerPurchase && !tracked {
			return workConflict("Only a tracked supply claim can authorize a worker purchase.")
		}
		draft.JobID = sourceJob
	}
	var id string
	var automatic bool
	err := tx.QueryRow(ctx, `INSERT INTO spending_requests(
			property_id,job_id,requested_by,operation_id,category,amount,currency,reason,quote,
			approval_rule_id,approval_rule_category,approval_rule_limit,approval_rule_owner,worker_purchase,fulfillment_claim_id,charge_terms,owner_charge)
			SELECT m.property_id,$3,$1,$4,$5,$6::text::numeric,$7,$8,$9,
				rule.id,rule.category,rule.amount_limit,rule.configured_by,$10,
				(SELECT id FROM worker_claims WHERE id=$11 AND tracked),CASE WHEN NOT terms.terminated THEN terms.id END,
                CASE WHEN NOT terms.terminated THEN $6::text::numeric + round($6::text::numeric * terms.rate/10000,2) END
            FROM property_members m
            LEFT JOIN LATERAL (
                SELECT a.id,(a.terms->>'terminated')::boolean terminated,CASE WHEN (a.terms->'exclusions') ? $5 OR
                    (coalesce(jsonb_array_length(nullif(a.terms->'categories','null')),0)>0 AND NOT (a.terms->'categories') ? $5)
                    THEN 0 ELSE (a.terms->>'markup')::numeric END rate
                FROM (
                    -- Retain each owner's latest version before preferring active agreements.
                    SELECT DISTINCT ON (a.owner_id) a.id,a.effective,a.terms
                    FROM finance_terms a JOIN property_members own ON own.property_id=a.property_id AND own.user_id=a.owner_id
                    WHERE a.property_id=m.property_id AND a.currency=$7 AND a.confirmed_at IS NOT NULL
                        AND a.effective <= (now() AT TIME ZONE 'America/Santo_Domingo')::date
                    ORDER BY a.owner_id,a.effective DESC
                ) a
                ORDER BY terminated,a.effective DESC,a.id LIMIT 1
            ) terms ON true
			LEFT JOIN LATERAL (
				SELECT id,category,amount_limit,configured_by FROM spending_approval_rules
				WHERE property_id=m.property_id AND currency=$7 AND category_key IN ('', lower($5))
				ORDER BY (category_key <> '') DESC LIMIT 1
			) rule ON NOT coalesce(terms.terminated,false)
			WHERE m.user_id=$1 AND m.property_id=$2
				AND ($3::uuid IS NULL OR EXISTS(SELECT FROM jobs j WHERE j.id=$3 AND j.property_id=m.property_id))
			ON CONFLICT (requested_by,operation_id) DO NOTHING RETURNING id,COALESCE(coalesce(owner_charge,amount) < approval_rule_limit AND (charge_terms IS NULL OR EXISTS(
                SELECT FROM finance_terms a WHERE a.id=charge_terms AND a.owner_id=approval_rule_owner
                AND NOT (a.terms->>'terminated')::boolean AND owner_charge*100 <= (a.terms->>'limit')::bigint)),false)`,
		account.ID, draft.PropertyID, optionalID(draft.JobID), draft.OperationID,
		draft.Category, draft.Amount, draft.Currency, draft.Reason, draft.Quote, draft.WorkerPurchase, optionalID(draft.SourceClaimID)).Scan(&id, &automatic)
	if errors.Is(err, pgx.ErrNoRows) {
		*result, err = collectSpending(ctx, tx, ` AND request.requested_by=$1 AND request.operation_id=$3`,
			account.ID, account.Role, draft.OperationID)
		if err == nil && !draft.matches(*result) {
			return workConflict("This operation ID was already used for a different spending request.")
		}
		*replay = err == nil
		return err
	}
	if err != nil {
		return err
	}
	if draft.SourceClaimID != "" {
		claim, err := lockFulfillmentClaim(ctx, tx, draft.PropertyID, draft.SourceClaimID)
		if err != nil {
			return err
		}
		if claim.Resolution != "" || claim.FollowUp != "" {
			return workConflict("This claim already has a resolution or a follow-up.")
		}
		if claim.Tracked {
			if err := linkFulfillmentSpending(ctx, tx, draft, claim, id); err != nil {
				return err
			}
		} else {
			if draft.WorkerPurchase {
				return workConflict("Only a tracked supply claim can authorize a worker purchase.")
			}
			if _, err := tx.Exec(ctx, `UPDATE worker_claims SET resolution='spending_request',spending_request_id=$2,
					resolved_by=$3,resolved_at=now() WHERE id=$1`, draft.SourceClaimID, id, account.ID); err != nil {
				return err
			}
		}
	}
	if draft.stockTask != "" {
		if _, err = tx.Exec(ctx, "INSERT INTO stock_permissions VALUES($1,$2)", id, draft.stockTask); err != nil {
			return err
		}
	}
	if automatic {
		if _, err = tx.Exec(ctx, `INSERT INTO spending_decisions(request_id,decided_by,decision)
				SELECT id,approval_rule_owner,'approved' FROM spending_requests s WHERE id=$1
                AND EXISTS(SELECT FROM property_members m WHERE m.user_id=s.approval_rule_owner AND m.property_id=s.property_id)
                AND independent_review(property_id,'approval',approval_rule_owner,requested_by)
                AND independent_stock_approval(s.id,s.property_id,s.approval_rule_owner)
                AND NOT EXISTS(SELECT FROM worker_claims c WHERE c.spending_request_id=s.id AND NOT independent_review(s.property_id,'approval',s.approval_rule_owner,c.worker_id))`, id); err != nil {
			return err
		}
	}
	*result, err = collectSpending(ctx, tx, ` AND request.id=$3`, account.ID, account.Role, id)
	return err
}

func optionalID(id string) *string {
	if id == "" {
		return nil
	}
	return &id
}

func (draft spendingDraft) matches(saved spendingRequest) bool {
	return draft.PropertyID == saved.PropertyID && draft.JobID == saved.JobID &&
		draft.SourceClaimID == saved.SourceClaimID && draft.WorkerPurchase == saved.WorkerPurchase && draft.Category == saved.Category &&
		draft.Amount == saved.Amount && draft.Currency == saved.Currency && draft.Reason == saved.Reason && draft.Quote == saved.Quote
}

func (a *app) decideSpendingRequest(w http.ResponseWriter, r *http.Request, account user) {
	if account.Role != "owner" {
		writeError(w, http.StatusForbidden, "Only a property owner can decide a spending request.")
		return
	}
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	id = strings.ToLower(id)
	var input spendingDecision
	if !readJSON(w, r, &input) {
		return
	}
	input.OperationID = strings.ToLower(input.OperationID)
	input.Note = strings.TrimSpace(input.Note)
	if !validID(input.OperationID) || (input.Decision != "approved" && input.Decision != "declined") || len(input.Note) > 2000 {
		writeError(w, http.StatusBadRequest, "Choose approve or decline. Use up to 2,000 bytes for a decision note.")
		return
	}

	ctx := r.Context()
	var result spendingRequest
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		applied, err := tx.Exec(ctx, `INSERT INTO spending_decisions(request_id,decided_by,operation_id,decision,note)
			SELECT request.id,$1,$3,$4,$5 FROM spending_requests request
			JOIN property_members m ON m.property_id=request.property_id AND m.user_id=$1
			WHERE request.id=$2 AND independent_review(request.property_id,'approval',$1,request.requested_by)
            AND (request.charge_terms IS NULL OR EXISTS(SELECT FROM finance_terms a WHERE a.id=request.charge_terms AND a.owner_id=$1))
            AND independent_stock_approval(request.id,request.property_id,$1)
            AND NOT EXISTS(SELECT FROM worker_claims c WHERE c.spending_request_id=request.id AND NOT independent_review(request.property_id,'approval',$1,c.worker_id))
            ON CONFLICT DO NOTHING`, account.ID, id, input.OperationID, input.Decision, input.Note)
		if err != nil {
			return err
		}
		result, err = collectSpending(ctx, tx, ` AND request.id=$3`, account.ID, account.Role, id)
		if err != nil || applied.RowsAffected() > 0 {
			return err
		}
		if result.Status == "pending" {
			return workConflict("A different owner must decide this request.")
		}
		var operation, decision, note string
		err = tx.QueryRow(ctx, `SELECT operation_id,decision,note FROM spending_decisions
			WHERE request_id=$1 AND decided_by=$2 AND operation_id IS NOT NULL`, id, account.ID).Scan(&operation, &decision, &note)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if operation != input.OperationID || decision != input.Decision || note != input.Note {
			return workConflict("This request already has a decision or this operation ID was already used.")
		}
		return nil
	})
	writeRecord(w, result, err)
}

func linkFulfillmentSpending(ctx context.Context, tx pgx.Tx, draft spendingDraft, claim fulfillmentClaim, id string) error {
	if claim.Spending != "" {
		var declined bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM spending_decisions
			WHERE request_id=$1 AND decision='declined')`, claim.Spending).Scan(&declined); err != nil {
			return err
		}
		if !declined {
			return workConflict("This claim already has a pending or approved spending proposal.")
		}
	}
	if claim.Kind == "repair" && draft.Quote == "" {
		return workConflict("Include the technician's quote with the repair spending proposal.")
	}
	if draft.WorkerPurchase {
		eligible, err := workerPurchaseItems(ctx, tx, draft.PropertyID, claim, draft.Amount, draft.Currency)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE spending_requests SET purchase_eligible=$2::jsonb WHERE id=$1`, id, eligible); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `UPDATE worker_claims SET spending_request_id=$2 WHERE id=$1`, draft.SourceClaimID, id)
	return err
}
