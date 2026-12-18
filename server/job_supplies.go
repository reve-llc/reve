package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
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
	Picked      []int     `json:"picked"`
	ConfirmedAt time.Time `json:"confirmedAt"`
}

type workerClaim struct {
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

type jobSupplies struct {
	Pickup *supplyPickup `json:"pickup,omitempty"`
	Claims []workerClaim `json:"claims"`
}

type supplyAction struct {
	ID      string       `json:"operationId"`
	Kind    string       `json:"kind"`
	Picked  []*int       `json:"picked,omitempty"`
	Items   []supplyItem `json:"items,omitempty"`
	Note    string       `json:"note,omitempty"`
	ClaimID string       `json:"claimId,omitempty"`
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
	case "pickup":
		if len(input.Picked) == 0 || len(input.Picked) > maxSupplyRows || input.Items != nil ||
			input.Note != "" || input.ClaimID != "" {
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
	case "service":
		return input.Picked == nil && input.Items == nil && input.Note != "" && input.ClaimID == ""
	case "resolve":
		return input.Picked == nil && input.Items == nil && input.Note != "" && validID(input.ClaimID)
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
	if (input.Kind == "resolve" && account.Role != "manager") ||
		(input.Kind != "resolve" && account.Role != "worker") {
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
			WHERE `+jobVisible+` AND j.id=$3 FOR UPDATE OF j`, account.ID, account.Role, id).Scan(&property, &pickList)
		if err != nil {
			return err
		}
		result, err := tx.Exec(ctx, `INSERT INTO job_supply_operations(actor_id,operation_id,job_id,fingerprint)
			VALUES ($1,$2,$3,$4) ON CONFLICT (actor_id,operation_id) DO NOTHING`,
			account.ID, input.ID, id, fingerprint[:])
		if err != nil {
			return err
		}
		if result.RowsAffected() == 0 {
			var job string
			var prior []byte
			err := tx.QueryRow(ctx, `SELECT job_id,fingerprint FROM job_supply_operations
				WHERE actor_id=$1 AND operation_id=$2`, account.ID, input.ID).Scan(&job, &prior)
			if err == nil && (job != id || !bytes.Equal(prior, fingerprint[:])) {
				return workConflict("This operation ID was already used for a different supply or claim action.")
			}
			return err
		}

		switch input.Kind {
		case "pickup":
			return confirmPickup(ctx, tx, id, property, account.ID, pickList, input.Picked)
		case "supplies", "service":
			return createWorkerClaim(ctx, tx, id, property, account.ID, input.Kind, input.Items, input.Note)
		default:
			if err := lockWorkerClaim(ctx, tx, account.ID, property, input.ClaimID, &id); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE worker_claims
				SET resolution='resolved',resolution_note=$2,resolved_by=$3,resolved_at=now() WHERE id=$1`,
				input.ClaimID, input.Note, account.ID)
			return err
		}
	})
	a.respondWork(w, r, account, id, err)
}

func confirmPickup(ctx context.Context, tx pgx.Tx, job, property, worker string, pickList []supplyItem, provided []*int) error {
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
		return createWorkerClaim(ctx, tx, job, property, worker, "supplies", shortages, "Shortage reported during pickup.")
	}
	return nil
}

func createWorkerClaim(ctx context.Context, tx pgx.Tx, job, property, worker, kind string, items []supplyItem, note string) error {
	if items == nil {
		items = []supplyItem{}
	}
	_, err := tx.Exec(ctx, `INSERT INTO worker_claims(job_id,property_id,worker_id,kind,items,note)
		VALUES ($1,$2,$3,$4,$5::jsonb,$6)`, job, property, worker, kind, items, note)
	return err
}

// Claim conversions and direct resolution lock the same row before creating an outcome.
func lockWorkerClaim(ctx context.Context, tx pgx.Tx, manager, property, id string, sourceJob *string) error {
	var resolution *string
	err := tx.QueryRow(ctx, `SELECT claim.resolution
		FROM worker_claims claim JOIN property_members member ON member.property_id=claim.property_id AND member.user_id=$1
		WHERE claim.property_id=$2 AND claim.id=$3 AND ($4::uuid IS NULL OR claim.job_id=$4)
		FOR UPDATE OF claim`, manager, property, id, sourceJob).Scan(&resolution)
	if err == nil && resolution != nil {
		return workConflict("This claim already has a resolution.")
	}
	return err
}
