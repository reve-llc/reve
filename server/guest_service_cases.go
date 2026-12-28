package main

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

func (k guestCase) serviceStay(ctx context.Context, tx pgx.Tx) (int64, string, error) {
	var revision int64
	var reference string
	err := tx.QueryRow(ctx, `SELECT revision,substr(identity,6) FROM booking_sync_stays s
        WHERE id=$1 AND connection_id=$2 AND unit_id=$3 AND kind='reservation.read'
        AND EXISTS(SELECT FROM booking_current_sources e WHERE e.mapping_id=$4 AND e.stay_id=s.id AND e.kind='reservation.read') FOR SHARE OF s`,
		k.StayID, k.ConnectionID, k.UnitID, k.Mapping).Scan(&revision, &reference)
	return revision, reference, err
}

// The action has already happened outside Reve. Keep checking the original
// assignment and Vrbo grant, without authorizing a new submission.
func (k guestCase) receiptRestriction(ctx context.Context, tx pgx.Tx, p bookingPolicy) (string, error) {
	if k.State != "open" {
		return "", nil
	}
	_, reference, err := k.serviceStay(ctx, tx)
	if err != nil {
		return "", err
	}
	if k.Kind == "host" && p.service.account.Channel == b.Vrbo {
		r := p.service.rental()
		d := r.Damage[reference]
		if !bookingText(r.Owner) || !d.Filing || !bookingText(d.Arrangement) || k.Requested > d.Limit || k.Currency != d.Currency {
			return "Verify Vrbo access and deposit terms for the original claim.", nil
		}
	}
	return "", nil
}

// Production never inherits a pilot deadline. The Admin records the cutoff
// shown for this stay and must verify the terms again after an amendment.
func (k guestCase) serviceDeadline(ctx context.Context, tx pgx.Tx, p bookingPolicy) (time.Time, string, error) {
	until := k.SubmitUntil
	if k.StayID == "" {
		return until, "Prepare the exact stay, eligibility and provider deadline.", nil
	}
	revision, reference, err := k.serviceStay(ctx, tx)
	if err != nil {
		return until, "", err
	}
	if revision != k.StayRevision {
		return until, "The stay changed. Prepare the case again.", nil
	}
	if k.Kind == "host" {
		var prior bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_host_actions WHERE mapping_id=$1 AND stay_id=$2 AND feature=32
            AND started_at IS NOT NULL AND (checked_at IS NULL OR outcome='verified')
            UNION ALL SELECT FROM guest_cases c WHERE c.stay_id=$2 AND c.id<>$3 AND c.kind='host' AND (c.category=$4 OR $5)
            AND (c.external_id IS NOT NULL OR EXISTS(SELECT FROM guest_case_events e JOIN booking_proposals a ON a.id=e.proposal_id
                WHERE e.case_id=c.id AND a.operation='claim.submit' AND a.outcome='manual')))`,
			k.Mapping, k.StayID, k.ID, k.Category, k.Channel == "vrbo").Scan(&prior)
		if err != nil {
			return until, "", err
		}
		if prior {
			return until, "Check the prior submission for this stay.", nil
		}
		if p.service.account.Channel == b.Vrbo {
			if k.Category != "damage" && k.Category != "damage_deposit" || k.Requested <= 0 {
				return until, "Check this claim with Vrbo support. Only eligible deposit recovery is available here.", nil
			}
			fields := map[string]string{"reference": reference, "amount": fmt.Sprintf("%d.%02d", k.Requested/100, k.Requested%100),
				"currency": k.Currency, "deadline": until.Format(time.RFC3339)}
			if err = p.service.checkRentalStart(ctx, tx, channel.Feature{Number: 32, Operations: []b.Operation{b.OpSubmitClaim}}, fields); err != nil {
				if reason, ok := err.(*workFault); ok {
					return until, reason.Error(), nil
				}
				return until, "", err
			}
		}
	}
	return until, "", nil
}

func (k guestCase) uniqueChannelCase(ctx context.Context, tx pgx.Tx, reference string) error {
	var used bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM guest_cases WHERE connection_id=$1 AND external_id=$2)`, k.ConnectionID, reference).Scan(&used); err != nil {
		return err
	}
	if used {
		return workConflict("Open the existing channel case.")
	}
	return nil
}

func (k *guestCase) verifyCaseReceipt(ctx context.Context, tx pgx.Tx, p bookingPolicy, a bookingProposal, in caseCommand) (bool, error) {
	var intent caseIntent
	if err := json.Unmarshal(a.Request, &intent); err != nil {
		return false, err
	}
	if a.Method != manualService || intent.CaseID != k.ID || intent.Revision+1 != k.Revision || !bookingText(in.External) ||
		a.Operation != b.OpSubmitClaim && k.ExternalID != in.External {
		return false, workConflict("Check the original case and channel reference.")
	}
	if err := p.serviceReceipt(ctx, tx, a.ID, in.Listing, in.Room, in.Receipt); err != nil {
		return false, err
	}
	switch a.Operation {
	case b.OpSubmitClaim:
		if err := k.uniqueChannelCase(ctx, tx, in.External); err != nil {
			return false, err
		}
		k.State, k.ExternalID, k.RespondUntil = "submitted", in.External, in.Deadline
	case b.OpEscalateClaim:
		k.State = "escalated"
	}
	_, err := tx.Exec(ctx, `INSERT INTO guest_case_receipts(operation_id,case_id,operation,external_id) VALUES($1,$2,$3,$4)`, a.ID, k.ID, a.Operation, in.External)
	return err == nil, err
}
