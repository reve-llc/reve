package main

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"
)

type fulfillmentClaim struct {
	Kind, SourceJob, Worker, Resolution, Spending, FollowUp string
	Tracked, StorageShort                                   bool
	Items                                                   []supplyItem
	Picked, Delivered, Purchased                            []int
}

func lockFulfillmentClaim(ctx context.Context, tx pgx.Tx, property, id string) (fulfillmentClaim, error) {
	var claim fulfillmentClaim
	var linked bool
	err := tx.QueryRow(ctx, `SELECT claim.kind,claim.job_id,claim.worker_id,COALESCE(claim.resolution,''),
		COALESCE(claim.spending_request_id::text,''),COALESCE(claim.follow_up_job_id::text,''),
		claim.tracked,claim.storage_short,claim.items,claim.picked,claim.delivered,reimbursement.quantities,EXISTS(SELECT FROM stock_claim_links WHERE stock_claim_links.claim=claim.id)
		FROM worker_claims claim LEFT JOIN worker_reimbursements reimbursement ON reimbursement.claim_id=claim.id
		WHERE claim.property_id=$1 AND claim.id=$2 FOR NO KEY UPDATE OF claim`, property, id).
		Scan(&claim.Kind, &claim.SourceJob, &claim.Worker, &claim.Resolution, &claim.Spending, &claim.FollowUp,
			&claim.Tracked, &claim.StorageShort, &claim.Items, &claim.Picked, &claim.Delivered, &claim.Purchased, &linked)
	if err == nil && linked {
		return claim, workConflict("This claim is handled in Supplies.")
	}
	return claim, err
}

func (claim fulfillmentClaim) assignedJob() string {
	if claim.FollowUp != "" {
		return claim.FollowUp
	}
	return claim.SourceJob
}

func quantities(values []*int, previous, limits []int) ([]int, error) {
	if len(values) != len(limits) {
		return nil, workConflict("Enter a quantity for every item.")
	}
	total := make([]int, len(limits))
	changed := false
	for i, value := range values {
		if previous != nil {
			total[i] = previous[i]
		}
		total[i] += *value
		if total[i] > limits[i] {
			return nil, workConflict("A quantity exceeds the amount available for this action.")
		}
		changed = changed || *value > 0
	}
	if !changed {
		return nil, workConflict("Enter a positive quantity for at least one item.")
	}
	return total, nil
}

func sumQuantities(count int, lists ...[]int) []int {
	result := make([]int, count)
	for _, list := range lists {
		for i, value := range list {
			result[i] += value
		}
	}
	return result
}

func confirmJobDelivery(ctx context.Context, tx pgx.Tx, job string, input supplyAction) error {
	var picked, delivered []int
	if err := tx.QueryRow(ctx, `SELECT picked,delivered FROM job_supply_pickups WHERE job_id=$1`, job).
		Scan(&picked, &delivered); err != nil {
		return err
	}
	total, err := quantities(input.Picked, delivered, picked)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE job_supply_pickups SET delivered=$2::jsonb WHERE job_id=$1`, job, total)
	return err
}

func requireDeliveryAccess(ctx context.Context, tx pgx.Tx, job, claim string) error {
	var blocked bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM job_entry_status WHERE job_id=$1 AND released_by IS NULL
		AND (delivery_claim_id IS NULL OR delivery_claim_id::text<>$2))`, job, claim).Scan(&blocked)
	if err == nil && blocked {
		return workConflict("Wait for the server to confirm that entry is released before confirming delivery.")
	}
	return err
}

func applyFulfillment(ctx context.Context, tx pgx.Tx, account user, job, property string, input supplyAction) error {
	claim, err := lockFulfillmentClaim(ctx, tx, property, input.ClaimID)
	if err != nil {
		return err
	}
	if !claim.Tracked || (account.Role == "manager" && job != claim.SourceJob) {
		return pgx.ErrNoRows
	}
	switch input.Kind {
	case "review_receipt", "record_repayment":
		return recordReimbursement(ctx, tx, input.ClaimID, account.ID, input.Kind)
	case "storage_short":
		if claim.Kind == "supplies" && claim.Resolution == "" && claim.FollowUp == "" {
			_, err := tx.Exec(ctx, `UPDATE worker_claims SET storage_short=true WHERE id=$1`, input.ClaimID)
			return err
		}
		return workConflict("A storage shortage can only be recorded for an open, unassigned supply claim.")
	}
	if job != claim.assignedJob() {
		if job == claim.SourceJob && account.ID == claim.Worker {
			return workConflict("A different job is now assigned to fulfill this claim.")
		}
		return pgx.ErrNoRows
	}
	if claim.FollowUp == "" && account.ID != claim.Worker {
		return pgx.ErrNoRows
	}
	if claim.Resolution != "" {
		return workConflict("This claim is already complete.")
	}
	switch input.Kind {
	case "repair_complete":
		if claim.Kind != "repair" || claim.FollowUp == "" {
			return workConflict("Schedule the repair and assign a technician before confirming completion.")
		}
		if err := requireApprovedSpending(ctx, tx, claim.Spending); err != nil {
			return err
		}
		var complete bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM job_work WHERE job_id=$1 AND state='completed')`, job).Scan(&complete); err != nil {
			return err
		}
		if !complete {
			return workConflict("Complete the technician's checklist before confirming the repair.")
		}
		return closeFulfillment(ctx, tx, input.ClaimID, account.ID)
	case "claim_pickup":
		if claim.Kind != "supplies" || claim.FollowUp == "" {
			return workConflict("A manager must schedule storage replenishment before pickup.")
		}
		limits := make([]int, len(claim.Items))
		purchased := sumQuantities(len(limits), claim.Purchased)
		for i, item := range claim.Items {
			limits[i] = item.Quantity - purchased[i]
		}
		total, err := quantities(input.Picked, claim.Picked, limits)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE worker_claims SET picked=$2::jsonb WHERE id=$1`, input.ClaimID, total)
		return err
	case "claim_delivery":
		if claim.Kind != "supplies" {
			return workConflict("Only a supply claim can have a delivery.")
		}
		if err := requireDeliveryAccess(ctx, tx, job, input.ClaimID); err != nil {
			return err
		}
		available := sumQuantities(len(claim.Items), claim.Picked, claim.Purchased)
		total, err := quantities(input.Picked, claim.Delivered, available)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE worker_claims SET delivered=$2::jsonb WHERE id=$1`, input.ClaimID, total); err != nil {
			return err
		}
		for i, item := range claim.Items {
			if total[i] < item.Quantity {
				return nil
			}
		}
		return closeFulfillment(ctx, tx, input.ClaimID, account.ID)
	}
	return &workFault{http.StatusBadRequest, "Choose a valid fulfillment action."}
}

func closeFulfillment(ctx context.Context, tx pgx.Tx, claim, actor string) error {
	_, err := tx.Exec(ctx, `UPDATE worker_claims SET resolution='resolved',resolved_by=$2,resolved_at=now() WHERE id=$1`, claim, actor)
	return err
}

func requireApprovedSpending(ctx context.Context, tx pgx.Tx, spending string) error {
	if spending == "" {
		return nil
	}
	var approved bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM spending_decisions WHERE request_id=$1 AND decision='approved')`, spending).Scan(&approved)
	if err == nil && !approved {
		return workConflict("The linked spending proposal must be approved before this work can proceed.")
	}
	return err
}

func recordReimbursement(ctx context.Context, tx pgx.Tx, claim, manager, action string) error {
	var result int64
	if action == "review_receipt" {
		tag, err := tx.Exec(ctx, `UPDATE worker_reimbursements SET reviewed_by=$2,reviewed_at=now()
			WHERE claim_id=$1 AND reviewed_at IS NULL AND independent_review(property_id,'reimbursement',$2,worker_id)`, claim, manager)
		if err != nil {
			return err
		}
		result = tag.RowsAffected()
	} else {
		tag, err := tx.Exec(ctx, `UPDATE worker_reimbursements SET paid_by=$2,paid_at=now()
			WHERE claim_id=$1 AND reviewed_at IS NOT NULL AND paid_at IS NULL AND independent_review(property_id,'reimbursement',$2,worker_id)`, claim, manager)
		if err != nil {
			return err
		}
		result = tag.RowsAffected()
	}
	if result == 0 {
		return workConflict("The reimbursement is unavailable for this action. Reload the claim.")
	}
	return nil
}

func assignFulfillment(ctx context.Context, tx pgx.Tx, claim fulfillmentClaim, input scheduleJobRequest, followUp, service string) error {
	if service == guestCheckinService || service == guestCheckoutService {
		return workConflict("Choose a repair or replenishment checklist for this follow-up.")
	}
	if claim.Kind == "repair" && input.ScheduledAt == nil {
		return workConflict("Choose a scheduled visit time for the technician.")
	}
	if claim.Kind == "supplies" {
		var policy fulfillmentPolicy
		if err := tx.QueryRow(ctx, `SELECT fulfillment_policy FROM properties WHERE id=$1`, input.PropertyID).Scan(&policy); err != nil {
			return err
		}
		purchased := sumQuantities(len(claim.Items), claim.Purchased)
		for i, item := range claim.Items {
			if item.StorageLocation == "" && purchased[i] < item.Quantity {
				if policy.Storage == "" {
					return workConflict("Set a default storage location in the property's fulfillment settings first.")
				}
				claim.Items[i].StorageLocation = policy.Storage
			}
		}
	}
	// The linked claim supplies the work for this visit, independently of the chosen checklist.
	if _, err := tx.Exec(ctx, `UPDATE job_plans SET pick_list='[]'::jsonb WHERE job_id=$1`, followUp); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE worker_claims SET follow_up_job_id=$2,items=$3::jsonb WHERE id=$1`,
		input.SourceClaimID, followUp, claim.Items)
	return err
}
