package main

import (
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

type approvalRule struct {
	ID         string `json:"id" db:"id"`
	PropertyID string `json:"propertyId" db:"property_id"`
	Currency   string `json:"currency" db:"currency"`
	Category   string `json:"category,omitempty" db:"category"`
	Limit      string `json:"limit" db:"amount_limit"`
}

type approvalRuleDraft struct {
	Currency string `json:"currency"`
	Category string `json:"category"`
	Limit    string `json:"limit"`
}

type approvalEvaluation struct {
	RuleID   string `json:"ruleId"`
	Category string `json:"category,omitempty"`
	Limit    string `json:"limit"`
	Outcome  string `json:"outcome"`
}

func approvalPropertyID(w http.ResponseWriter, r *http.Request, account user) (string, bool) {
	if account.Role != "owner" {
		writeError(w, http.StatusForbidden, "Only a property owner can manage automatic approvals.")
		return "", false
	}
	return checkedPathID(w, r)
}

func (a *app) listApprovalRules(w http.ResponseWriter, r *http.Request, account user) {
	propertyID, ok := approvalPropertyID(w, r, account)
	if !ok {
		return
	}
	var rules []approvalRule
	err := a.db.QueryRow(r.Context(), `SELECT COALESCE(jsonb_agg(jsonb_build_object(
		'id',rule.id,'propertyId',rule.property_id,'currency',rule.currency,'category',rule.category,'limit',rule.amount_limit::text
	) ORDER BY rule.currency, rule.category_key) FILTER (WHERE rule.id IS NOT NULL), '[]'::jsonb)
	FROM property_members m
	LEFT JOIN spending_approval_rules rule ON rule.property_id=m.property_id
	WHERE m.user_id=$1 AND m.property_id=$2 GROUP BY m.property_id`, account.ID, propertyID).Scan(&rules)
	writeRecord(w, rules, err)
}

func (a *app) saveApprovalRule(w http.ResponseWriter, r *http.Request, account user) {
	propertyID, ok := approvalPropertyID(w, r, account)
	if !ok {
		return
	}
	var draft approvalRuleDraft
	if !readJSON(w, r, &draft) {
		return
	}
	draft.Category = strings.Join(strings.Fields(draft.Category), " ")
	if len(draft.Category) > 80 {
		writeError(w, http.StatusBadRequest, "Use up to 80 bytes for the category.")
		return
	}
	limit, currency, valid := normalizeSpendingAmount(draft.Limit, draft.Currency)
	if !valid {
		writeError(w, http.StatusBadRequest, "Enter a positive limit with the decimal places allowed for its currency.")
		return
	}
	rows, err := a.db.Query(r.Context(), `INSERT INTO spending_approval_rules(property_id,currency,category,amount_limit,configured_by)
		SELECT m.property_id,$3,$4,$5::text::numeric,m.user_id FROM property_members m WHERE m.user_id=$1 AND m.property_id=$2
		ON CONFLICT (property_id,currency,category_key) DO UPDATE
			SET category=EXCLUDED.category,amount_limit=EXCLUDED.amount_limit,configured_by=EXCLUDED.configured_by
		RETURNING id,property_id,currency,category,amount_limit::text`, account.ID, propertyID, currency, draft.Category, limit)
	if err != nil {
		writeRecord(w, nil, err)
		return
	}
	rule, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[approvalRule])
	writeRecord(w, rule, err)
}

func (a *app) deleteApprovalRule(w http.ResponseWriter, r *http.Request, account user) {
	propertyID, ok := approvalPropertyID(w, r, account)
	if !ok {
		return
	}
	ruleID := r.PathValue("ruleId")
	if !validID(ruleID) {
		missing(w)
		return
	}
	removed, err := a.db.Exec(r.Context(), `DELETE FROM spending_approval_rules
		WHERE property_id=$2 AND id=$3
		AND EXISTS(SELECT FROM property_members m WHERE m.user_id=$1 AND m.property_id=$2)`, account.ID, propertyID, ruleID)
	if err != nil {
		writeRecord(w, nil, err)
		return
	}
	if removed.RowsAffected() == 0 {
		missing(w)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
