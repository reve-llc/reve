package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	maxSupplyRows     = 32
	maxSupplyQuantity = 10000
)

type supplyItem struct {
	Name            string `json:"name"`
	Quantity        int    `json:"quantity"`
	StorageLocation string `json:"storageLocation,omitempty"`
}

type supplyPickup struct {
	Delivered   []int     `json:"delivered,omitempty"`
	Picked      []int     `json:"picked"`
	ConfirmedAt time.Time `json:"confirmedAt"`
}

type workerClaim struct {
	InventoryLinked bool           `json:"inventoryLinked,omitempty"`
	DeliveryAllowed bool           `json:"deliveryAllowed,omitempty"`
	Tracked         bool           `json:"tracked,omitempty"`
	Linked          bool           `json:"linked,omitempty"`
	AssignedHere    bool           `json:"assignedHere,omitempty"`
	StorageShort    bool           `json:"storageShort,omitempty"`
	BlocksReadiness bool           `json:"blocksReadiness,omitempty"`
	Purchased       []int          `json:"purchased,omitempty"`
	Picked          []int          `json:"picked,omitempty"`
	Delivered       []int          `json:"delivered,omitempty"`
	ProblemPhotoID  string         `json:"problemPhotoId,omitempty"`
	SpendingStatus  string         `json:"spendingStatus,omitempty"`
	Purchase        *jobPurchase   `json:"purchase,omitempty"`
	Reimbursement   *reimbursement `json:"reimbursement,omitempty"`

	ID                string       `json:"id"`
	Kind              string       `json:"kind"`
	Items             []supplyItem `json:"items"`
	Note              string       `json:"note"`
	Worker            string       `json:"worker"`
	CreatedAt         time.Time    `json:"createdAt"`
	Resolution        string       `json:"resolution,omitempty"`
	ResolutionNote    string       `json:"resolutionNote,omitempty"`
	ResolvedBy        string       `json:"resolvedBy,omitempty"`
	ResolvedAt        *time.Time   `json:"resolvedAt,omitempty"`
	SpendingRequestID string       `json:"spendingRequestId,omitempty"`
	FollowUpJobID     string       `json:"followUpJobId,omitempty"`
}

type jobPurchase struct {
	Eligible []bool `json:"eligible"`
	Currency string `json:"currency"`
	Limit    string `json:"limit"`
	Status   string `json:"status"`
}

type reimbursement struct {
	Amount      string     `json:"amount"`
	Currency    string     `json:"currency"`
	ReceiptID   string     `json:"receiptId"`
	Quantities  []int      `json:"quantities"`
	SubmittedAt time.Time  `json:"submittedAt"`
	ReviewedAt  *time.Time `json:"reviewedAt,omitempty"`
	PaidAt      *time.Time `json:"paidAt,omitempty"`
}

type jobSupplies struct {
	Mode string `json:"mode"`

	Pickup *supplyPickup `json:"pickup,omitempty"`
	Claims []workerClaim `json:"claims"`
}

type supplyAction struct {
	ID              string       `json:"operationId"`
	BlocksReadiness bool         `json:"blocksReadiness,omitempty"`
	Kind            string       `json:"kind"`
	Picked          []*int       `json:"picked,omitempty"`
	Items           []supplyItem `json:"items,omitempty"`
	Note            string       `json:"note,omitempty"`
	ClaimID         string       `json:"claimId,omitempty"`
}

func normalizeSupplies(items []supplyItem, needsLocation bool) bool {
	if len(items) > maxSupplyRows {
		return false
	}
	for i := range items {
		item := &items[i]
		item.Name = strings.TrimSpace(item.Name)
		item.StorageLocation = strings.TrimSpace(item.StorageLocation)
		if item.Name == "" || len(item.Name) > 120 || item.Quantity < 1 || item.Quantity > maxSupplyQuantity {
			return false
		}
		if needsLocation && (item.StorageLocation == "" || len(item.StorageLocation) > 160) ||
			!needsLocation && item.StorageLocation != "" {
			return false
		}
	}
	return true
}

func (input *supplyAction) valid() bool {
	input.ID = strings.ToLower(input.ID)
	input.ClaimID = strings.ToLower(input.ClaimID)
	input.Note = strings.TrimSpace(input.Note)
	if !validID(input.ID) || len(input.Note) > 2000 {
		return false
	}
	switch input.Kind {
	case "pickup", "delivery", "claim_pickup", "claim_delivery":
		needsClaim := strings.HasPrefix(input.Kind, "claim_")
		if len(input.Picked) == 0 || len(input.Picked) > maxSupplyRows || input.Items != nil ||
			input.Note != "" || (needsClaim && !validID(input.ClaimID)) || (!needsClaim && input.ClaimID != "") ||
			(input.Kind != "pickup" && input.BlocksReadiness) {
			return false
		}
		for _, value := range input.Picked {
			if value == nil || *value < 0 || *value > maxSupplyQuantity {
				return false
			}
		}
		return true
	case "supplies":
		return input.Picked == nil && len(input.Items) > 0 && input.ClaimID == "" && normalizeSupplies(input.Items, false)
	case "service", "repair":
		return input.Picked == nil && input.Items == nil && input.Note != "" && input.ClaimID == "" &&
			(input.Kind == "repair" || !input.BlocksReadiness)
	case "repair_complete", "storage_short", "review_receipt", "record_repayment":
		return input.Picked == nil && input.Items == nil && input.Note == "" && validID(input.ClaimID) && !input.BlocksReadiness
	case "resolve":
		return input.Picked == nil && input.Items == nil && input.Note != "" && validID(input.ClaimID) && !input.BlocksReadiness
	default:
		return false
	}
}

func (a *app) updateJobSupplies(w http.ResponseWriter, r *http.Request, account user) {
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	id = strings.ToLower(id)
	var input supplyAction
	if !readJSON(w, r, &input) {
		return
	}
	if !input.valid() {
		writeError(w, http.StatusBadRequest, "Enter valid quantities, supply items, or a reason for this action.")
		return
	}
	role := "worker"
	switch input.Kind {
	case "resolve", "storage_short", "review_receipt", "record_repayment":
		role = "manager"
	}
	if account.Role != role {
		writeError(w, http.StatusForbidden, "This action is unavailable in your workspace.")
		return
	}

	payload, _ := json.Marshal(input)
	fingerprint := sha256.Sum256(payload)
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		var property string
		var pickList []supplyItem
		err := tx.QueryRow(ctx, `SELECT p.id,COALESCE(plan.pick_list,'[]'::jsonb)
			FROM jobs j JOIN properties p ON p.id=j.property_id
			LEFT JOIN job_plans plan ON plan.job_id=j.id
			WHERE `+jobVisible+` AND j.id=$3 FOR NO KEY UPDATE OF j`, account.ID, account.Role, id).Scan(&property, &pickList)
		if err != nil {
			return err
		}
		replay, err := reserveSupplyOperation(ctx, tx, account.ID, id, input.ID, fingerprint[:], false)
		if err != nil || replay {
			return err
		}

		switch input.Kind {
		case "pickup":
			err = confirmPickup(ctx, tx, id, property, account.ID, pickList, input)
		case "delivery":
			if err := requireDeliveryAccess(ctx, tx, id, ""); err != nil {
				return err
			}
			err = confirmJobDelivery(ctx, tx, id, input)
		case "supplies", "service", "repair":
			for i, item := range input.Items {
				for _, planned := range pickList {
					if supplyKey(planned.Name) == supplyKey(item.Name) {
						input.Items[i].StorageLocation = planned.StorageLocation
						break
					}
				}
			}
			err = createWorkerClaim(ctx, tx, id, property, account.ID, input.Kind, input.Items, input.Note, false, input.BlocksReadiness, "")
		case "resolve":
			if err := lockWorkerClaim(ctx, tx, account.ID, property, input.ClaimID, &id); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE worker_claims
				SET resolution='resolved',resolution_note=$2,resolved_by=$3,resolved_at=now() WHERE id=$1`,
				input.ClaimID, input.Note, account.ID)
		default:
			return applyFulfillment(ctx, tx, account, id, property, input)
		}
		if err == nil && input.BlocksReadiness {
			err = blockForFulfillment(ctx, tx, account, id, input.ID)
		}
		return err
	})
	a.respondWork(w, r, account, id, err)
}

func confirmPickup(ctx context.Context, tx pgx.Tx, job, property, worker string, pickList []supplyItem, input supplyAction) error {
	provided := input.Picked
	if len(provided) != len(pickList) {
		return workConflict("Enter a picked quantity for every item on this job's pick list.")
	}
	picked := make([]int, len(provided))
	var shortages []supplyItem
	for index, item := range pickList {
		got := *provided[index]
		if got > item.Quantity {
			return workConflict("Picked quantities must be between zero and the required quantity.")
		}
		picked[index] = got
		if got < item.Quantity {
			item.Quantity -= got
			shortages = append(shortages, item)
		}
	}
	result, err := tx.Exec(ctx, `INSERT INTO job_supply_pickups(job_id,picked) VALUES ($1,$2::jsonb)
		ON CONFLICT (job_id) DO NOTHING`, job, picked)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return workConflict("Pickup quantities have already been confirmed for this job.")
	}
	if len(shortages) > 0 {
		return createWorkerClaim(ctx, tx, job, property, worker, "supplies", shortages, "Shortage reported during pickup.", true, input.BlocksReadiness, "")
	}
	if input.BlocksReadiness {
		return workConflict("Only a shortage can block readiness.")

	}
	return nil
}

func createWorkerClaim(ctx context.Context, tx pgx.Tx, job, property, worker, kind string, items []supplyItem, note string, storageShort, blocksReadiness bool, photo string) error {
	if items == nil {
		items = []supplyItem{}
	}
	_, err := tx.Exec(ctx, `INSERT INTO worker_claims(job_id,property_id,worker_id,kind,items,note,tracked,storage_short,blocks_readiness,problem_photo_id)
		VALUES ($1,$2,$3,$4,$5::jsonb,$6,$4<>'service',$7,$8,$9)`, job, property, worker, kind, items, note,
		storageShort, blocksReadiness, optionalID(photo))
	return err
}

// Claim conversions and direct resolution lock the same row before creating an outcome.
func lockWorkerClaim(ctx context.Context, tx pgx.Tx, manager, property, id string, sourceJob *string) error {
	var resolution *string
	var tracked bool
	err := tx.QueryRow(ctx, `SELECT claim.resolution,claim.tracked
		FROM worker_claims claim JOIN property_members member ON member.property_id=claim.property_id AND member.user_id=$1
		WHERE claim.property_id=$2 AND claim.id=$3 AND ($4::uuid IS NULL OR claim.job_id=$4)
		FOR NO KEY UPDATE OF claim`, manager, property, id, sourceJob).Scan(&resolution, &tracked)
	if err == nil && tracked {
		return workConflict("Confirm delivery or repair completion to close this claim.")
	}
	if err == nil && resolution != nil {
		return workConflict("This claim already has a resolution.")
	}
	return err
}

func reserveSupplyOperation(ctx context.Context, tx pgx.Tx, actor, job, operation string, fingerprint []byte, pending bool) (bool, error) {
	result, err := tx.Exec(ctx, `INSERT INTO job_supply_operations(actor_id,operation_id,job_id,fingerprint,accepted_at)
		VALUES ($1,$2,$3,$4,CASE WHEN NOT $5 THEN now() END) ON CONFLICT (actor_id,operation_id) DO NOTHING`,
		actor, operation, job, fingerprint, pending)
	if err != nil || result.RowsAffected() > 0 {
		return false, err
	}
	var existingJob string
	var prior []byte
	var accepted bool
	err = tx.QueryRow(ctx, `SELECT job_id,fingerprint,accepted_at IS NOT NULL FROM job_supply_operations
		WHERE actor_id=$1 AND operation_id=$2`, actor, operation).Scan(&existingJob, &prior, &accepted)
	if err == nil && (existingJob != job || !bytes.Equal(prior, fingerprint)) {
		return false, workConflict("This operation ID was already used for a different supply or claim action.")
	}
	return accepted, err
}

func (supplies *jobSupplies) applyPurchaseEligibility(policy fulfillmentPolicy) {
	for i := range supplies.Claims {
		claim := &supplies.Claims[i]
		if claim.Purchase == nil {
			continue
		}
		for j, authorized := range claim.Purchase.Eligible {
			claim.Purchase.Eligible[j] = authorized && slices.Contains(policy.EligibleItems, supplyKey(claim.Items[j].Name))
		}
		if claim.Purchase.Status == "authorized" && !slices.Contains(claim.Purchase.Eligible, true) {
			claim.Purchase.Status = "unavailable"
		}
	}
}

const jobSupplySnapshot = `jsonb_build_object(
	'mode',p.fulfillment_policy->>'mode',
	'pickup',(SELECT jsonb_build_object('picked',picked,'delivered',delivered,'confirmedAt',confirmed_at)
		FROM job_supply_pickups WHERE job_id=j.id),
	'claims',COALESCE((
		SELECT jsonb_agg(jsonb_build_object(
			'id',claim.id,'kind',claim.kind,'items',claim.items,'note',claim.note,'worker',worker.name,
			'createdAt',claim.created_at,'resolution',claim.resolution,'resolutionNote',claim.resolution_note,
			'resolvedBy',resolver.name,'resolvedAt',claim.resolved_at,
			'tracked',claim.tracked,'linked',claim.job_id<>j.id,
			'inventoryLinked',inventory.claim IS NOT NULL,
			'assignedHere',inventory.claim IS NULL AND j.id=COALESCE(claim.follow_up_job_id,claim.job_id),
			'deliveryAllowed',EXISTS(SELECT FROM job_entry_status g WHERE g.job_id=j.id AND g.delivery_claim_id=claim.id),
			'storageShort',claim.storage_short,'blocksReadiness',claim.blocks_readiness,
			'picked',claim.picked,'delivered',claim.delivered,'purchased',reimbursement.quantities,
			'problemPhotoId',CASE WHEN $2='manager' OR claim.worker_id=$1 THEN claim.problem_photo_id END,
			'followUpJobId',CASE WHEN $2='manager' THEN claim.follow_up_job_id END,
			'spendingRequestId',CASE WHEN $2='manager' THEN claim.spending_request_id END,
			'spendingStatus',CASE WHEN claim.tracked AND spending.id IS NOT NULL THEN COALESCE(decision.decision,'pending') END,
			'purchase',CASE WHEN spending.worker_purchase AND ($2='manager' OR claim.worker_id=$1) THEN
				jsonb_build_object('currency',spending.currency,'limit',spending.amount::text,'eligible',spending.purchase_eligible,
					'status',CASE WHEN decision.decision='approved' AND p.fulfillment_policy->>'mode'='capped_purchase'
						AND p.fulfillment_policy->>'currency'=spending.currency AND claim.follow_up_job_id IS NULL
						AND spending.amount <= (p.fulfillment_policy->>'cap')::numeric
						THEN 'authorized'
						WHEN decision.decision='approved' THEN 'unavailable' ELSE COALESCE(decision.decision,'pending') END)
				END,
			'reimbursement',CASE WHEN reimbursement.claim_id IS NOT NULL AND ($2='manager' OR claim.worker_id=$1) THEN jsonb_build_object(
				'amount',reimbursement.amount::text,'currency',spending.currency,'quantities',reimbursement.quantities,
				'receiptId',CASE WHEN $2='manager' OR claim.worker_id=$1 THEN reimbursement.receipt_media_id END,
				'submittedAt',reimbursement.submitted_at,'reviewedAt',reimbursement.reviewed_at,'paidAt',reimbursement.paid_at)
				END) ORDER BY claim.created_at,claim.id)
		FROM worker_claims claim JOIN users worker ON worker.id=claim.worker_id
		LEFT JOIN stock_claim_links inventory ON inventory.claim=claim.id
		LEFT JOIN users resolver ON resolver.id=claim.resolved_by
		LEFT JOIN spending_requests spending ON spending.id=claim.spending_request_id
		LEFT JOIN spending_decisions decision ON decision.request_id=spending.id
		LEFT JOIN worker_reimbursements reimbursement ON reimbursement.claim_id=claim.id
		WHERE ($2='manager' AND (claim.job_id=j.id OR claim.follow_up_job_id=j.id)) OR
			  ($2='worker' AND ((claim.job_id=j.id AND claim.worker_id=$1) OR
				(claim.tracked AND claim.follow_up_job_id=j.id)))
	),'[]'::jsonb))`
