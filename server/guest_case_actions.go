package main

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

var caseWrites = map[string]b.Operation{"submit": b.OpSubmitClaim, "respond": b.OpRespondToClaim, "escalate": b.OpEscalateClaim}

// Synthetic rules only. Freeze the version on intake. A linked claim uses
// property-local checkout midnight, including across daylight saving changes.
func (k guestCase) deadline(ctx context.Context, tx pgx.Tx, p bookingPolicy) (time.Time, string, error) {
	if p.service != nil {
		return k.serviceDeadline(ctx, tx, p)
	}
	var days int
	switch k.RuleVersion {
	case "airbnb-resolution-pilot-1":
		days = 14
	case "vrbo-deposit-pilot-1":
		days = 7
	case "general-pilot-1":
		days = 30
	default:
		return time.Time{}, "Unknown case rules. Request manual review.", nil
	}
	if k.StayID == "" {
		return k.CreatedAt.UTC().AddDate(0, 0, days), "", nil
	}
	var state string
	fallback := "UTC"
	if p.direct() {
		fallback = "America/Santo_Domingo"
	}
	var cutoff time.Time
	err := tx.QueryRow(ctx, `SELECT s.state,(s.departure+$4::int)::timestamp AT TIME ZONE
		coalesce(nullif(a.settings->>'zone',''),jp.zone,$7)
		FROM booking_sync_stays s LEFT JOIN property_automation a ON a.property_id=$5 AND a.manager_id=$6
		LEFT JOIN job_profiles jp ON jp.manager_id=a.manager_id AND jp.name=coalesce(a.profile,'Default')
		WHERE s.id=$1 AND s.connection_id=$2 AND s.unit_id=$3 AND s.kind='reservation.read' FOR SHARE OF s`,
		k.StayID, k.ConnectionID, k.UnitID, days, k.PropertyID, p.admin, fallback).Scan(&state, &cutoff)
	if err != nil {
		return cutoff, "", err
	}
	if (state == "cancelled" || state == "no_show") && k.Basis == "" && (k.Kind == "host" || k.Requested > 0) {
		return cutoff, "Document the financial basis for a cancelled stay or no-show.", nil
	}
	return cutoff, "", nil
}

func (k guestCase) restriction(ctx context.Context, tx pgx.Tx, p bookingPolicy, now time.Time) (string, error) {
	if k.ThreadID != "" {
		t, err := p.caseThread(ctx, tx, k.ThreadID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return "", err
		}
		if err != nil || t.Ambiguous || t.UnitID != k.UnitID || t.ConnectionID != k.ConnectionID || (k.StayID != "" && k.StayID != t.StayID) {
			return "Verify the conversation and stay. Record a manual follow-up if the thread expired.", nil
		}
	}
	switch k.State {
	case "open":
		until, reason, err := k.deadline(ctx, tx, p)
		if err != nil || reason != "" {
			return reason, err
		}
		if !until.Equal(k.SubmitUntil) {
			return "The stay changed. Prepare the request again.", nil
		}
		if !now.Before(until) {
			return "Submission cutoff passed. Record manual follow-up.", nil
		}
		if k.Kind == "host" && k.StayID == "" && k.Basis == "" {
			return "Link an eligible stay or document another basis.", nil
		}
		if (k.Category == "partial_refund" || k.Category == "full_refund") && k.Remedy != k.Category {
			return "Prepare the requested refund first.", nil
		}
		if k.Category == "damage_deposit" && k.Remedy != "recovery" {
			return "Prepare a deposit recovery amount.", nil
		}
		// A reservation alone does not establish a deposit arrangement.
		if k.RuleVersion == "vrbo-deposit-pilot-1" && !guestText(k.Basis) {
			return "Document the eligible deposit arrangement and limit before submitting.", nil
		}
		if k.Kind == "host" && (k.Category == "damage" || k.Category == "damage_deposit") {
			var ok bool
			err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM guest_case_links h JOIN inspection_events e ON h.source_id=e.operation AND h.kind='inspection'
				JOIN inspections i ON i.id=e.inspection JOIN jobs j ON j.id=i.job_id
				WHERE h.case_id=$1 AND j.property_id=$2 AND j.withdrawn_at IS NULL AND octet_length(e.photo)>0)`, k.ID, k.PropertyID).Scan(&ok)
			if err != nil {
				return "", err
			}
			if !ok {
				return "Attach a property inspection photo before submitting damage.", nil
			}
		}
	case "submitted":
		if k.RespondUntil == nil || !now.Before(*k.RespondUntil) {
			return "Response cutoff passed. Record manual follow-up.", nil
		}
	case "disputed":
		if k.DisputeUntil == nil || !now.Before(*k.DisputeUntil) {
			return "Escalation cutoff passed. Record manual follow-up.", nil
		}
	}
	return "", nil
}

func (k guestCase) pending(ctx context.Context, tx pgx.Tx) (*bookingProposal, error) {
	var a bookingProposal
	err := tx.QueryRow(ctx, `SELECT p.id,p.operation,p.method,p.mode,p.revision,p.request,p.outcome,p.reason
		FROM guest_case_events e JOIN booking_proposals p ON p.id=e.proposal_id
		WHERE e.case_id=$1 AND p.workflow='guest.case' AND p.outcome IN ('pending','approval','manual')
		ORDER BY e.revision DESC LIMIT 1`, k.ID).Scan(&a.ID, &a.Operation, &a.Method, &a.Mode, &a.Revision, &a.Request, &a.Outcome, &a.Reason)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &a, err
}

func (k *guestCase) prepare(ctx context.Context, tx pgx.Tx, p bookingPolicy, in caseCommand) error {
	if k.State != "open" && !(k.Received && k.State == "submitted") {
		return workConflict("Prepare an open case or a received complaint before its decision.")
	}
	if in.Amount == nil || *in.Amount < 0 || *in.Amount > 999999999999 || (in.Currency != "USD" && in.Currency != "DOP") ||
		!(*in.Amount == 0 && in.Remedy == "service" || *in.Amount > 0 &&
			(k.Kind == "host" && in.Remedy == "recovery" || k.Kind == "guest" && (in.Remedy == "partial_refund" || in.Remedy == "full_refund"))) {
		return invalidBooking("Choose a valid remedy, currency and amount in minor units.")
	}
	if in.StayID != "" {
		if !validID(in.StayID) {
			return pgx.ErrNoRows
		}
		if k.ThreadID != "" {
			t, err := p.caseThread(ctx, tx, k.ThreadID)
			if err != nil {
				return err
			}
			if t.Ambiguous || t.StayID != in.StayID {
				return workConflict("Choose the stay linked to this conversation.")
			}
		}
	}
	if *in.Amount > 0 && in.StayID == "" && p.Native {
		return workConflict("Link the Direct stay before preparing a refund or recovery.")
	}
	if *in.Amount > 0 && in.StayID == "" && in.Basis == "" {
		return workConflict("Link an eligible stay or document another financial basis.")
	}
	k.StayID, k.Basis, k.Remedy, k.Currency, k.Requested = in.StayID, in.Basis, in.Remedy, in.Currency, *in.Amount
	if p.service != nil {
		if !guestText(in.Basis) || k.StayID == "" {
			return invalidBooking("Link the exact stay and record eligibility.")
		}
		if !k.Received && in.Deadline == nil {
			return invalidBooking("Enter the verified submission deadline.")
		}
		if !k.Received {
			k.SubmitUntil = *in.Deadline
		}
		if err := tx.QueryRow(ctx, `SELECT revision FROM booking_sync_stays WHERE id=$1 AND connection_id=$2 AND unit_id=$3`, k.StayID, p.connection, k.UnitID).Scan(&k.StayRevision); err != nil {
			return err
		}
	}
	until, reason, err := k.deadline(ctx, tx, p)
	if err != nil {
		return err
	}
	if reason != "" {
		return workConflict(reason)
	}
	k.SubmitUntil = until
	return nil
}

func (k guestCase) evidence(ctx context.Context, tx pgx.Tx, in caseCommand) error {
	if (in.InspectionEvent == "") == (in.WorkerClaimID == "") {
		return invalidBooking("Choose one photo or worker claim.")
	}
	var id string
	if validID(in.InspectionEvent) || validID(in.WorkerClaimID) {
		var linked bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM guest_case_records WHERE case_id=$1
			AND action='link' AND ((kind='inspection' AND source_id=nullif($2,'')::uuid)
			OR (kind='worker_claim' AND source_id=nullif($3,'')::uuid)))`, k.ID, in.InspectionEvent, in.WorkerClaimID).Scan(&linked)
		if err != nil {
			return err
		}
		if linked {
			return workConflict("This source is already linked to the case.")
		}
	}
	if validID(in.InspectionEvent) {
		return tx.QueryRow(ctx, `SELECT e.operation FROM inspection_events e JOIN inspections i ON i.id=e.inspection JOIN jobs j ON j.id=i.job_id
			WHERE e.operation=$1 AND j.property_id=$2 AND j.withdrawn_at IS NULL AND octet_length(e.photo)>0 FOR SHARE OF j,e`, in.InspectionEvent, k.PropertyID).Scan(&id)
	}
	if validID(in.WorkerClaimID) {
		return tx.QueryRow(ctx, `SELECT w.id FROM worker_claims w JOIN jobs j ON j.id=w.job_id
			WHERE w.id=$1 AND w.property_id=$2 AND j.withdrawn_at IS NULL FOR SHARE OF j,w`, in.WorkerClaimID, k.PropertyID).Scan(&id)
	}
	return pgx.ErrNoRows
}

// The case id is also the operation id for intake. Each subsequent change
// has a fresh id. Retries use the original payload, even after later edits.
func (k guestCase) apply(ctx context.Context, tx pgx.Tx, p bookingPolicy, in caseCommand) error {
	if (in.Note != "" && !guestText(in.Note)) || (in.Basis != "" && !guestText(in.Basis)) || (in.Action != "evidence" && (in.InspectionEvent != "" || in.WorkerClaimID != "")) {
		return invalidBooking("Check the note, basis and evidence.")
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return err
	}
	var replay bool
	err = tx.QueryRow(ctx, `SELECT case_id=$2 AND actor=$3 AND request=$4::jsonb FROM guest_case_events WHERE operation_id=$1`, in.ID, k.ID, p.admin, raw).Scan(&replay)
	if err == nil {
		if !replay {
			return workConflict("Choose a new operation ID.")
		}
		return nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if k.Revision != in.Revision || k.State == "resolved" {
		return workConflict("Reload this case and check the latest decision.")
	}
	pending, err := k.pending(ctx, tx)
	if err != nil {
		return err
	}
	if pending != nil && pending.ID != in.ProposalID {
		return workConflict("Finish the existing proposal before changing this case.")
	}
	if (pending == nil) != (in.ProposalID == "") {
		return workConflict("Check the pending proposal.")
	}
	outcome, reason, proposal := "recorded", "", ""
	if pending != nil || caseWrites[in.Action] != "" {
		outcome, reason, proposal, err = k.route(ctx, tx, p, in, pending)
		if err != nil {
			return err
		}
	} else {
		switch in.Action {
		case "open":
			if k.Revision != 0 {
				return workConflict("This case already exists.")
			}
			k.SubmitUntil, _, err = k.deadline(ctx, tx, p)
			if p.service != nil && in.External != "" {
				if in.Kind != "guest" || !bookingText(in.External) {
					return invalidBooking("Use a channel complaint reference on a guest case.")
				}
				if err = k.uniqueChannelCase(ctx, tx, in.External); err != nil {
					return err
				}
				k.State, k.ExternalID, k.RespondUntil = "submitted", in.External, in.Deadline
			}
		case "prepare":
			err = k.prepare(ctx, tx, p, in)
		case "evidence":
			err = k.evidence(ctx, tx, in)
		case "manual":
			if !guestText(in.Note) {
				return invalidBooking("Record the manual follow-up.")
			}
		case "decision", "resolve":
			if !guestText(in.Note) || in.Amount == nil || *in.Amount < 0 || *in.Amount > k.Requested {
				return invalidBooking("Record a decision and amount within the request.")
			}
			if in.Action == "decision" {
				if k.State != "submitted" && k.State != "escalated" {
					return workConflict("Verify submission before recording a provider decision.")
				}
				until := time.Now().UTC().Add(72 * time.Hour)
				k.State, k.DisputeUntil = "decided", &until
				if p.service != nil {
					if p.Routes[b.OpClaimStatus].Effective != manualService || in.External != k.ExternalID {
						return workConflict("Verify claim.status access and the original case reference.")
					}
					if err = p.serviceReceipt(ctx, tx, in.ID, in.Listing, in.Room, in.Receipt); err != nil {
						return err
					}
					k.DisputeUntil = in.Deadline
				}
			} else {
				// A local award cannot rely on a stay that became ineligible
				// after preparation. A verified submission keeps its own record.
				if *in.Amount > 0 && p.Native && k.StayID == "" {
					return workConflict("Link the Direct stay before recording an award.")
				}
				if *in.Amount > 0 && k.State == "open" {
					if reason, err := k.restriction(ctx, tx, p, time.Now()); err != nil {
						return err
					} else if reason != "" {
						return workConflict(reason)
					}
				}
				k.State = "resolved"
				if *in.Amount > 0 {
					k.Settlement = "pending"
				}
			}
			k.Approved = in.Amount
		case "dispute":
			if k.State != "decided" || !guestText(in.Note) {
				return workConflict("Explain the dispute after recording a provider decision.")
			}
			k.State = "disputed"
		default:
			return invalidBooking("Choose an available case action.")
		}
		if err != nil {
			return err
		}
	}
	tag, err := tx.Exec(ctx, `INSERT INTO guest_case_events(operation_id,case_id,revision,actor,action,request,outcome,reason,proposal_id,inspection_event,worker_claim_id)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,nullif($9,'')::uuid,nullif($10,'')::uuid,nullif($11,'')::uuid)
		ON CONFLICT DO NOTHING`, in.ID, k.ID, k.Revision+1, p.admin, in.Action, raw, outcome, reason, proposal, in.InspectionEvent, in.WorkerClaimID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return workConflict("The operation or evidence is already recorded.")
	}
	_, err = tx.Exec(ctx, `UPDATE guest_cases SET revision=revision+1,stay_id=nullif($2,'')::uuid,basis=$3,remedy=$4,currency=$5,
		requested=$6,approved=$7,state=$8,external_id=nullif($9,''),settlement=$10,submit_until=$11,respond_until=$12,dispute_until=$13,stay_revision=nullif($14,0) WHERE id=$1`,
		k.ID, k.StayID, k.Basis, k.Remedy, k.Currency, k.Requested, k.Approved, k.State, k.ExternalID, k.Settlement, k.SubmitUntil, k.RespondUntil, k.DisputeUntil, k.StayRevision)
	return err
}

type caseIntent struct {
	CaseID   string `json:"caseId"`
	Revision int64  `json:"revision"`
	Rule     string `json:"rule"`
	Note     string `json:"note"`
	Lost     bool   `json:"lost"`
}

func (k *guestCase) route(ctx context.Context, tx pgx.Tx, p bookingPolicy, in caseCommand, pending *bookingProposal) (string, string, string, error) {
	id, op, action := in.ID, caseWrites[in.Action], "propose"
	if pending != nil {
		id, op, action = pending.ID, pending.Operation, in.Action
		if action != "approve" && action != "decide" && action != "decline" && action != "reconcile" {
			return "", "", "", workConflict("Finish the pending operation first.")
		}
	} else if !guestText(in.Note) {
		return "", "", "", invalidBooking("Include a case statement.")
	}
	allowed := map[string]b.Operation{"open": b.OpSubmitClaim, "submitted": b.OpRespondToClaim, "disputed": b.OpEscalateClaim}
	if op == "" || allowed[k.State] != op {
		return "", "", "", workConflict("Check the current case state.")
	}
	if action != "decline" && action != "reconcile" {
		var reason string
		var err error
		if action == "decide" && p.service != nil {
			reason, err = k.receiptRestriction(ctx, tx, p)
		} else {
			reason, err = k.restriction(ctx, tx, p, time.Now())
		}
		if err != nil {
			return "", "", "", err
		}
		r := p.Routes[op]
		if p.service != nil {
			if r.Effective != manualService {
				return "", "", "", workConflict(r.Reason)
			}
			if reason != "" {
				return "", "", "", workConflict(reason)
			}
			if op == b.OpRespondToClaim && pending == nil {
				var duplicate bool
				if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM guest_case_events e JOIN booking_proposals a ON a.id=e.proposal_id
                    WHERE e.case_id=$1 AND a.operation='claim.respond' AND a.outcome='confirmed' AND a.request->>'note'=$2)`, k.ID, in.Note).Scan(&duplicate); err != nil {
					return "", "", "", err
				}
				if duplicate {
					return "", "", "", workConflict("The same response already has a receipt.")
				}
			}
		} else if reason == "" && r.Effective != b.Simulation {
			reason = string(op) + " unavailable. " + r.Reason + " Select the simulator or record a manual step."
		}
		if reason != "" {
			if pending != nil {
				if pending.Outcome == "pending" {
					return "", "", "", workConflict("Check the original receipt first.")
				}
				_, err = tx.Exec(ctx, `UPDATE booking_proposals SET outcome='escalated',reason=$2 WHERE id=$1`, id, reason)
				return "escalated", reason, id, err
			}
			r.Effective, r.Reason = "", reason
			p.Routes[op] = r
		}
	}
	request, err := json.Marshal(caseIntent{k.ID, k.Revision, k.RuleVersion, in.Note, in.Lost})
	if err != nil {
		return "", "", "", err
	}
	dispatch := k.dispatch
	if p.service != nil {
		dispatch = func(ctx context.Context, tx pgx.Tx, p bookingPolicy, a bookingProposal, check bool) (bool, error) {
			return k.verifyCaseReceipt(ctx, tx, p, a, in)
		}
	}
	err = p.act(ctx, tx, bookingIntent{Workflow: "guest.case", ID: id, Operation: op, Request: request}, action, dispatch)
	if err != nil {
		return "", "", "", err
	}
	var outcome, reason string
	err = tx.QueryRow(ctx, `SELECT outcome,reason FROM booking_proposals WHERE id=$1`, id).Scan(&outcome, &reason)
	return outcome, reason, id, err
}

func (k *guestCase) dispatch(ctx context.Context, tx pgx.Tx, p bookingPolicy, a bookingProposal, check bool) (bool, error) {
	var intent caseIntent
	if err := json.Unmarshal(a.Request, &intent); err != nil {
		return false, err
	}
	if intent.CaseID != k.ID || intent.Rule != k.RuleVersion || a.Method != b.Simulation {
		return false, workConflict("Verify the original case and method.")
	}
	if !check {
		_, err := tx.Exec(ctx, `INSERT INTO guest_case_receipts(operation_id,case_id,operation,external_id) VALUES($1,$2,$3,$4)`, a.ID, k.ID, a.Operation, "pilot-"+k.ID)
		if err != nil || intent.Lost {
			return false, err
		}
	}
	var ref string
	var received time.Time
	err := tx.QueryRow(ctx, `SELECT external_id,received_at FROM guest_case_receipts WHERE operation_id=$1 AND case_id=$2 AND operation=$3`, a.ID, k.ID, a.Operation).Scan(&ref, &received)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	switch a.Operation {
	case b.OpSubmitClaim:
		until := received.Add(48 * time.Hour)
		k.State, k.ExternalID, k.RespondUntil = "submitted", ref, &until
	case b.OpEscalateClaim:
		k.State = "escalated"
	}
	return true, nil
}
