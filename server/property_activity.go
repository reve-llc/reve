package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
)

type receiptValues struct {
	Amount       string `json:"amount"`
	Currency     string `json:"currency"`
	ReceivedDate string `json:"receivedDate"`
	Reference    string `json:"reference"`
}

type incomeReceipt struct {
	ID           string `json:"id"`
	PropertyID   string `json:"propertyId"`
	PropertyName string `json:"propertyName"`
	receiptValues
	Version int              `json:"version"`
	History []incomeRevision `json:"history"`
}

type incomeRevision struct {
	receiptValues
	Version    int       `json:"version"`
	ActorID    string    `json:"actorId"`
	Actor      string    `json:"actor"`
	Reason     string    `json:"reason,omitempty"`
	RecordedAt time.Time `json:"recordedAt"`
}

type incomeDraft struct {
	receiptValues
	OperationID     string `json:"operationId"`
	ExpectedVersion int    `json:"expectedVersion"`
	Reason          string `json:"reason"`
}

func (draft *incomeDraft) normalize(correction bool) string {
	draft.OperationID = strings.ToLower(draft.OperationID)
	if !validID(draft.OperationID) {
		return "Use a valid operation identifier."
	}
	var valid bool
	draft.Amount, draft.Currency, valid = normalizeSpendingAmount(draft.Amount, draft.Currency)
	if !valid {
		return "Enter a positive amount with the decimal places allowed for its currency."
	}
	date, err := time.Parse(time.DateOnly, draft.ReceivedDate)
	if err != nil || date.Year() == 0 || date.Format(time.DateOnly) != draft.ReceivedDate {
		return "Enter a received date in YYYY-MM-DD format."
	}
	draft.Reference = strings.TrimSpace(draft.Reference)
	if draft.Reference == "" || len(draft.Reference) > 200 || strings.ContainsFunc(draft.Reference, unicode.IsControl) {
		return "Enter a reference of up to 200 bytes on one line."
	}
	draft.Reason = strings.TrimSpace(draft.Reason)
	if correction {
		if draft.ExpectedVersion < 1 || draft.Reason == "" || len(draft.Reason) > 2000 || strings.ContainsRune(draft.Reason, 0) {
			return "Use the current receipt version and enter a correction reason of up to 2,000 bytes."
		}
	} else if draft.ExpectedVersion != 0 || draft.Reason != "" {
		return "Record an original receipt before submitting a correction."
	}
	return ""
}

func queryIncomeReceipt(ctx context.Context, db jobQueryer, account user, id string) (incomeReceipt, error) {
	var result incomeReceipt
	rows, err := db.Query(ctx, `SELECT r.id,p.id,p.name,
		jsonb_agg(jsonb_build_object(
			'version',v.version,'amount',v.amount::text,'currency',v.currency,'receivedDate',to_char(v.received_date,'YYYY-MM-DD'),
			'reference',v.reference,'actorId',v.actor_id,'actor',u.name,'reason',v.reason,'recordedAt',v.recorded_at
		) ORDER BY v.version)
		FROM income_receipts r JOIN properties p ON p.id=r.property_id
		JOIN income_receipt_revisions v ON v.receipt_id=r.id JOIN users u ON u.id=v.actor_id
		WHERE r.id=$3 AND $2 IN ('manager','owner') AND `+propertyMember+` GROUP BY r.id,p.id`, account.ID, account.Role, id)
	if err != nil {
		return result, err
	}
	result, err = pgx.CollectExactlyOneRow(rows, func(row pgx.CollectableRow) (incomeReceipt, error) {
		var receipt incomeReceipt
		err := row.Scan(&receipt.ID, &receipt.PropertyID, &receipt.PropertyName, &receipt.History)
		return receipt, err
	})
	if err == nil {
		latest := result.History[len(result.History)-1]
		result.receiptValues, result.Version = latest.receiptValues, latest.Version
	}
	return result, err
}

func (a *app) getIncomeReceipt(w http.ResponseWriter, r *http.Request, account user) {
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	receipt, err := queryIncomeReceipt(r.Context(), a.db, account, id)
	writeRecord(w, receipt, err)
}

func (a *app) propertyActivity(w http.ResponseWriter, r *http.Request, account user) {
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	var result json.RawMessage
	err := a.db.QueryRow(r.Context(), `SELECT COALESCE((
		SELECT jsonb_agg(activity.entry ORDER BY activity.occurred_at DESC,activity.entry->>'id')
		FROM (
			SELECT (v.received_date::timestamp AT TIME ZONE 'UTC') AS occurred_at,jsonb_build_object(
				'kind','income_received','id',r.id,'amount',v.amount::text,'currency',v.currency,
				'receivedDate',to_char(v.received_date,'YYYY-MM-DD'),'reference',v.reference,'version',v.version
			) AS entry
			FROM income_receipts r
			CROSS JOIN LATERAL (SELECT version,amount,currency,received_date,reference
				FROM income_receipt_revisions WHERE receipt_id=r.id ORDER BY version DESC LIMIT 1) v
			WHERE r.property_id=p.id
			UNION ALL
			SELECT work.completed_at,jsonb_build_object(
				'kind','service_completed','id',j.id,'title',j.title,'serviceType',COALESCE(t.service_type,'task'),'completedAt',work.completed_at
			) AS entry
			FROM jobs j JOIN job_work work ON work.job_id=j.id
			JOIN job_plans plan ON plan.job_id=j.id LEFT JOIN checklist_versions v ON v.id=plan.checklist_version_id
			LEFT JOIN checklist_templates t ON t.id=v.template_id
			WHERE j.property_id=p.id AND work.state='completed'
		) activity
	), '[]'::jsonb) FROM properties p WHERE p.id=$3 AND $2 IN ('manager','owner') AND `+propertyMember,
		account.ID, account.Role, id).Scan(&result)
	writeRecord(w, result, err)
}

var errIncomeReplay = errors.New("receipt operation already recorded")

func (a *app) createIncomeReceipt(w http.ResponseWriter, r *http.Request, account user) {
	a.saveIncomeReceipt(w, r, account, false)
}

func (a *app) correctIncomeReceipt(w http.ResponseWriter, r *http.Request, account user) {
	a.saveIncomeReceipt(w, r, account, true)
}

func (a *app) saveIncomeReceipt(w http.ResponseWriter, r *http.Request, account user, correction bool) {
	if account.Role != "manager" {
		writeError(w, http.StatusForbidden, "Only a manager can record or correct income.")
		return
	}
	targetID, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	targetID = strings.ToLower(targetID)
	var draft incomeDraft
	if !readJSON(w, r, &draft) {
		return
	}
	if message := draft.normalize(correction); message != "" {
		writeError(w, http.StatusBadRequest, message)
		return
	}

	ctx := r.Context()
	var result incomeReceipt
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		receiptID, propertyID := targetID, targetID
		if correction {
			// Serialize new versions of this receipt. An exact retry must be checked
			// before comparing the expected version, which may already have advanced.
			err := tx.QueryRow(ctx, `SELECT r.property_id FROM income_receipts r JOIN property_members m
				ON m.property_id=r.property_id AND m.user_id=$1 WHERE r.id=$2 FOR UPDATE OF r`,
				account.ID, receiptID).Scan(&propertyID)
			if err != nil {
				return err
			}
			var version int
			var replay bool
			if err := tx.QueryRow(ctx, `SELECT
				(SELECT max(version) FROM income_receipt_revisions WHERE receipt_id=$2),
				EXISTS (SELECT FROM income_receipt_revisions WHERE actor_id=$1 AND operation_id=$3)`,
				account.ID, receiptID, draft.OperationID).Scan(&version, &replay); err != nil {
				return err
			}
			if replay {
				return errIncomeReplay
			}
			if version != draft.ExpectedVersion {
				return workConflict("This receipt has changed. Reload it before making a correction.")
			}
		} else {
			if err := tx.QueryRow(ctx, `INSERT INTO income_receipts(property_id)
				SELECT property_id FROM property_members WHERE user_id=$1 AND property_id=$2 RETURNING id`,
				account.ID, propertyID).Scan(&receiptID); err != nil {
				return err
			}
		}

		added, err := tx.Exec(ctx, `INSERT INTO income_receipt_revisions(
			receipt_id,version,actor_id,operation_id,amount,currency,received_date,reference,reason
		) VALUES($1,$2,$3,$4,$5::text::numeric,$6,$7::text::date,$8,$9)
		ON CONFLICT (actor_id,operation_id) DO NOTHING`,
			receiptID, draft.ExpectedVersion+1, account.ID, draft.OperationID,
			draft.Amount, draft.Currency, draft.ReceivedDate, draft.Reference, draft.Reason)
		if err != nil {
			return err
		}
		if added.RowsAffected() == 0 {
			return errIncomeReplay
		}
		referenceKey := strings.ToLower(draft.Reference)
		claimed, err := tx.Exec(ctx, `INSERT INTO income_receipt_references(property_id,reference_key,receipt_id)
			VALUES($1,$2,$3) ON CONFLICT (property_id,reference_key) DO NOTHING`, propertyID, referenceKey, receiptID)
		if err != nil {
			return err
		}
		if claimed.RowsAffected() == 0 {
			var owner string
			if err := tx.QueryRow(ctx, `SELECT receipt_id FROM income_receipt_references
				WHERE property_id=$1 AND reference_key=$2`, propertyID, referenceKey).Scan(&owner); err != nil {
				return err
			}
			if owner != receiptID {
				return workConflict("An income receipt already uses this reference for the property.")
			}
		}
		if !correction {
			if err := notifyPropertyOwners(ctx, tx, propertyID, "income_received", receiptID, ""); err != nil {
				return err
			}
		}
		result, err = queryIncomeReceipt(ctx, tx, account, receiptID)
		return err
	})
	if errors.Is(err, errIncomeReplay) {
		result, err = a.replayIncomeReceipt(ctx, account, targetID, draft, correction)
		writeRecord(w, result, err)
		return
	}
	writeCreated(w, result, err)
}

func (a *app) replayIncomeReceipt(ctx context.Context, account user, targetID string, draft incomeDraft, correction bool) (incomeReceipt, error) {
	var id, propertyID, reason string
	var values receiptValues
	var version int
	err := a.db.QueryRow(ctx, `SELECT r.id,r.property_id,v.version,v.amount::text,v.currency,
		to_char(v.received_date,'YYYY-MM-DD'),v.reference,v.reason
		FROM income_receipt_revisions v JOIN income_receipts r ON r.id=v.receipt_id
		JOIN property_members m ON m.property_id=r.property_id AND m.user_id=$1
		WHERE v.actor_id=$1 AND v.operation_id=$2`, account.ID, draft.OperationID).
		Scan(&id, &propertyID, &version, &values.Amount, &values.Currency, &values.ReceivedDate, &values.Reference, &reason)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return incomeReceipt{}, err
	}
	target := propertyID
	if correction {
		target = id
	}
	if target != targetID || version != draft.ExpectedVersion+1 || values != draft.receiptValues || reason != draft.Reason {
		return incomeReceipt{}, workConflict("This operation ID was already used for a different income receipt change.")
	}
	return queryIncomeReceipt(ctx, a.db, account, id)
}
