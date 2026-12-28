package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type caseRecordCommand struct {
	ID           string    `json:"id"`
	Revision     int64     `json:"revision"`
	CaseRevision int64     `json:"caseRevision"`
	Action       string    `json:"action"`
	Kind         string    `json:"kind,omitempty"`
	Source       string    `json:"source,omitempty"`
	Audience     string    `json:"audience,omitempty"`
	Worker       string    `json:"worker,omitempty"`
	Template     string    `json:"template,omitempty"`
	Start        time.Time `json:"start,omitempty"`
	End          time.Time `json:"end,omitempty"`
	Title        string    `json:"title,omitempty"`
	Quote        string    `json:"quote,omitempty"`
	Amount       int64     `json:"amount,omitempty"`
	Currency     string    `json:"currency,omitempty"`
	Reference    string    `json:"reference,omitempty"`
}

type caseRecordView struct {
	CanShareWithGuest bool            `json:"canShareWithGuest"`
	CanMatch          bool            `json:"canMatch"`
	Revision          int64           `json:"revision"`
	CaseRevision      int64           `json:"caseRevision"`
	Property          string          `json:"property"`
	PropertyID        string          `json:"propertyId"`
	Thread            string          `json:"thread"`
	Simulator         bool            `json:"simulator"`
	Sources           []caseSource    `json:"sources"`
	Workers           json.RawMessage `json:"workers"`
	Templates         json.RawMessage `json:"templates"`
	History           json.RawMessage `json:"history"`
	Settlement        json.RawMessage `json:"settlement"`
}

// Matching a receipt never calls a bank. Production cases must resolve
// to a statement on this exact stay before a simulated match is recorded.
func (k guestCase) canMatch(ctx context.Context, tx pgx.Tx, p bookingPolicy) (bool, error) {
	if p.Simulator {
		return true, nil
	}
	if k.StayID == "" || !p.Native && p.service == nil {
		return false, nil
	}
	props, err := bookingProperties(ctx, tx, p.admin)
	if err != nil {
		return false, err
	}
	v, err := statementStays(ctx, tx, p.admin, props, k.StayID)
	if err != nil {
		return false, err
	}
	return len(v) == 1 && v[0].Settlement && v[0].Property == k.PropertyID && v[0].connection == k.ConnectionID &&
		(p.Native && v[0].Direct || k.Mapping == v[0].Mapping), nil
}

func (v *caseRecordView) load(ctx context.Context, tx pgx.Tx, k guestCase, p bookingPolicy) error {
	v.CaseRevision, v.Property, v.PropertyID, v.Simulator = k.Revision, k.Property, k.PropertyID, p.Simulator
	thread, err := recordThread(ctx, tx, k, p)
	if err != nil {
		return err
	}
	v.CanMatch, err = k.canMatch(ctx, tx, p)
	if err != nil {
		return err
	}
	v.Thread = thread
	v.CanShareWithGuest = k.canShareWithGuest(p, thread)
	v.Sources, err = caseSources(ctx, tx, k, p, thread)
	if err != nil {
		return err
	}
	return tx.QueryRow(ctx, `SELECT
		(SELECT coalesce(max(revision),0) FROM guest_case_records WHERE case_id=$1),
		(SELECT coalesce(json_agg(json_build_object('id',u.id,'name',u.name) ORDER BY u.name),'[]')
		 FROM users u JOIN property_members m ON m.user_id=u.id WHERE m.property_id=$2 AND u.role='worker'),
		(SELECT coalesce(json_agg(json_build_object('id',v.id,'name',t.title||' · v'||v.version) ORDER BY t.title),'[]')
		 FROM checklist_templates t CROSS JOIN LATERAL (SELECT id,version FROM checklist_versions WHERE template_id=t.id ORDER BY version DESC LIMIT 1) v
		 WHERE t.manager_id=$3 AND t.service_type IN ('repair','maintenance')),
		(SELECT coalesce(json_agg(json_build_object('revision',r.revision,'caseRevision',r.case_revision,'actor',a.name,
			'at',r.recorded_at,'action',r.action,'kind',r.kind,'source',r.source_id,'sourceRevision',r.source_revision,
			'audience',r.audience,'reference',m.reference,'currency',m.currency,'amount',m.amount) ORDER BY r.revision DESC),'[]')
		 FROM guest_case_records r JOIN users a ON a.id=r.actor LEFT JOIN guest_case_matches m ON m.id=r.id WHERE r.case_id=$1),
		(SELECT json_build_object('reference',reference,'kind',kind,'currency',currency,'requested',requested,
			'approved',approved,'matched',matched,'outstanding',outstanding) FROM guest_case_settlements WHERE case_id=$1)`,
		k.ID, k.PropertyID, p.admin).Scan(&v.Revision, &v.Workers, &v.Templates, &v.History, &v.Settlement)
}

// loadGuestCase holds the case lock until both the local action and its
// idempotency receipt commit. Check a replay before checking revisions.
func (in caseRecordCommand) apply(ctx context.Context, tx pgx.Tx, k guestCase, p bookingPolicy, u user) error {
	if !validID(in.ID) {
		return invalidBooking("Use a stable operation ID.")
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return err
	}
	fingerprint := sha256.Sum256(raw)
	var previous []byte
	var revision int64
	err = tx.QueryRow(ctx, `SELECT (SELECT fingerprint FROM guest_case_records WHERE id=$1 AND case_id=$2 AND actor=$3),
		coalesce(max(revision),0) FROM guest_case_records WHERE case_id=$2`, in.ID, k.ID, u.ID).Scan(&previous, &revision)
	if err != nil {
		return err
	}
	if previous != nil {
		if !bytes.Equal(previous, fingerprint[:]) {
			return workConflict("This operation already identifies a different case action.")
		}
		return nil
	}
	if k.Revision != in.CaseRevision || revision != in.Revision {
		return workConflict("The case or its records changed. Reload before continuing.")
	}
	var source caseSource
	var audience string
	switch in.Action {
	case "link", "share", "revoke", "spend":
		thread, err := recordThread(ctx, tx, k, p)
		if err != nil {
			return err
		}
		sources, err := caseSources(ctx, tx, k, p, thread)
		if err != nil {
			return err
		}
		for _, s := range sources {
			if s.ID == in.Source && s.Kind == in.Kind {
				source = s
				break
			}
		}
		if source.ID == "" {
			return pgx.ErrNoRows
		}
		if in.Action == "link" {
			if source.Linked {
				return workConflict("This source is already linked.")
			}
			break
		}
		if !source.Linked {
			return workConflict("Link this source first.")
		}
		if in.Action == "spend" {
			if source.Kind != "job" {
				return invalidBooking("Choose a linked job.")
			}
			source, err = in.spend(ctx, tx, k, u)
			if err != nil {
				return err
			}
			break
		}
		audience = in.Audience
		if audience != "owner" && audience != "guest" {
			return invalidBooking("Choose the guest or property Owners.")
		}
		if in.Action == "share" && (!source.Shareable || audience == "guest" && !k.canShareWithGuest(p, thread)) {
			return workConflict("Check photo permissions and the guest conversation.")
		}
		if (in.Action == "share") == source.shared(audience) {
			return workConflict("This disclosure already has that status.")
		}
	case "repair":
		source, err = in.repair(ctx, tx, k, u)
		if err != nil {
			return err
		}
	case "match":
		if allowed, err := k.canMatch(ctx, tx, p); err != nil {
			return err
		} else if !allowed {
			return workConflict("Check settlement access on the linked stay before matching.")
		}
		if !bookingText(in.Reference) || strings.TrimSpace(in.Reference) != in.Reference || in.Amount <= 0 || in.Amount > 999999999999 {
			return invalidBooking("Supply a synthetic receipt reference and a positive amount in minor units.")
		}
		source = caseSource{Kind: "settlement", ID: in.ID, Revision: k.Revision}
	default:
		return invalidBooking("Choose a case record action.")
	}
	tag, err := tx.Exec(ctx, `INSERT INTO guest_case_records(id,case_id,property_id,revision,case_revision,actor,
		action,kind,source_id,source_revision,audience,fingerprint) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		ON CONFLICT DO NOTHING`, in.ID, k.ID, k.PropertyID, revision+1, k.Revision, u.ID, in.Action, source.Kind, source.ID, source.Revision, audience, fingerprint[:])
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return workConflict("This operation or source is already recorded.")
	}
	if in.Action == "match" {
		return matchCaseSettlement(ctx, tx, k, in.ID, in.Reference, in.Currency, in.Amount)
	}
	return nil
}

func (in caseRecordCommand) repair(ctx context.Context, tx pgx.Tx, k guestCase, u user) (caseSource, error) {
	input := scheduleJobRequest{Title: strings.TrimSpace(in.Title), PropertyID: k.PropertyID, WorkerID: in.Worker, ChecklistVersionID: in.Template,
		AccessStart: in.Start, AccessEnd: in.End, ScheduledAt: &in.Start}
	if input.Title == "" || len(input.Title) > 120 || !validID(in.Worker) || !validID(in.Template) {
		return caseSource{}, invalidBooking("Choose a property Worker, repair checklist and short job title.")
	}
	if _, msg := input.dueTime(); msg != "" {
		return caseSource{}, invalidBooking(msg)
	}
	var version int64
	err := tx.QueryRow(ctx, `SELECT v.version FROM checklist_versions v JOIN checklist_templates t ON t.id=v.template_id
		WHERE t.manager_id=$1 AND v.id=$2 AND t.service_type IN ('repair','maintenance') FOR SHARE OF v,t`, u.ID, in.Template).Scan(&version)
	if err != nil {
		return caseSource{}, err
	}
	id, _, err := createPlannedJob(ctx, tx, u.ID, input, nil)
	return caseSource{Kind: "job", ID: id, Revision: version}, err
}

func (in caseRecordCommand) spend(ctx context.Context, tx pgx.Tx, k guestCase, u user) (caseSource, error) {
	if in.Amount <= 0 || in.Amount > 999999999999 || (in.Currency != "USD" && in.Currency != "DOP") || strings.TrimSpace(in.Quote) == "" {
		return caseSource{}, invalidBooking("Choose USD or DOP and include the repair quote and positive amount.")
	}
	draft := spendingDraft{PropertyID: k.PropertyID, JobID: in.Source, OperationID: in.ID, Category: "Repair", Amount: fmt.Sprintf("%d.%02d", in.Amount/100, in.Amount%100), Currency: in.Currency, Reason: in.Title, Quote: in.Quote}
	if msg := draft.normalize(); msg != "" {
		return caseSource{}, invalidBooking(msg)
	}
	var result spendingRequest
	var replay bool
	if err := submitSpending(ctx, tx, u, draft, &result, &replay); err != nil {
		return caseSource{}, err
	}
	if replay {
		return caseSource{}, workConflict("Link the existing spending request instead.")
	}
	return caseSource{Kind: "spending", ID: result.ID, Revision: 1}, nil
}

// Only a confirmed synthetic receipt can reduce the outstanding amount.
// No bank deposit, payment, worker reimbursement or journal is inferred.
func matchCaseSettlement(ctx context.Context, tx pgx.Tx, k guestCase, id, reference, currency string, amount int64) error {
	var remaining int64
	err := tx.QueryRow(ctx, `SELECT outstanding FROM guest_case_settlements WHERE case_id=$1 AND currency=$2`, k.ID, currency).Scan(&remaining)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && (amount <= 0 || amount > remaining) {
		return workConflict("Verify the resolved case, currency and remaining amount.")
	}
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO guest_case_matches(id,case_id,connection_id,reference,currency,amount)
		VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, id, k.ID, k.ConnectionID, reference, currency, amount)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return workConflict("This receipt has already been matched.")
	}
	_, err = tx.Exec(ctx, `UPDATE guest_cases SET settlement=CASE WHEN $2::bigint=0 THEN 'settled' ELSE 'partial' END WHERE id=$1`, k.ID, remaining-amount)
	return err
}
