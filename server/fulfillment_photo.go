package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type claimPhoto struct {
	supplyAction
	Amount   string
	Currency string
}

func parseClaimPhoto(r *http.Request) (claimPhoto, bool) {
	query := r.URL.Query()
	input := claimPhoto{supplyAction: supplyAction{
		ID: strings.ToLower(r.PathValue("operation")), Kind: query.Get("kind"),
		ClaimID:         strings.ToLower(query.Get("claimId")),
		BlocksReadiness: query.Get("blocksReadiness") == "true",
	}}
	switch input.Kind {
	case "repair":
		note, err := url.PathUnescape(r.Header.Get("X-Reve-Claim-Note"))
		input.Note = note
		return input, err == nil && input.valid()
	case "receipt":
		var valid bool
		input.Amount, input.Currency, valid = normalizeSpendingAmount(query.Get("amount"), query.Get("currency"))
		if !valid || input.BlocksReadiness || !validID(input.ID) || !validID(input.ClaimID) {
			return input, false
		}
		for _, value := range query["quantity"] {
			quantity, err := strconv.Atoi(value)
			if err != nil || quantity < 0 || quantity > maxSupplyQuantity {
				return input, false
			}
			input.Picked = append(input.Picked, &quantity)
		}
		return input, len(input.Picked) > 0 && len(input.Picked) <= maxSupplyRows
	default:
		return input, false
	}
}

func (a *app) uploadFulfillmentPhoto(w http.ResponseWriter, r *http.Request, account user) {
	job, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	job = strings.ToLower(job)
	if account.Role != "worker" {
		writeError(w, http.StatusForbidden, "Only assigned workers can submit claim photos.")
		return
	}
	input, valid := parseClaimPhoto(r)
	if !valid {
		writeError(w, http.StatusBadRequest, "Enter the repair description or valid purchase details for the photo.")
		return
	}
	ctx := r.Context()
	var property string
	if err := a.db.QueryRow(ctx, `SELECT p.id FROM jobs j JOIN properties p ON p.id=j.property_id
		WHERE `+jobVisible+` AND j.id=$3`, account.ID, account.Role, job).Scan(&property); err != nil {
		a.respondWork(w, r, account, job, err)
		return
	}
	if a.objects == nil {
		writeError(w, http.StatusServiceUnavailable, "Photo storage is unavailable. Try again later.")
		return
	}
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(2 * time.Minute))
	upload, err := readEvidence(w, r, operationInput{ID: input.ID, Kind: input.Kind})
	if err != nil {
		a.respondWork(w, r, account, job, err)
		return
	}
	defer func() {
		upload.file.Close()
		os.Remove(upload.file.Name())
	}()
	if upload.kind != "photo" {
		writeError(w, http.StatusUnsupportedMediaType, "Attach a JPEG or PNG photo.")
		return
	}

	fields, _ := json.Marshal(input)
	fingerprint := sha256.Sum256(append(upload.fingerprint[:], fields...))
	key := fmt.Sprintf("evidence/%s/%s/claims/%s/%x", job, account.ID, input.ID, fingerprint)
	// Validate before storing the object. Acceptance rechecks authorization in a
	// new transaction because a manager can change the policy during the upload.
	var replay bool
	check := func(tx pgx.Tx) (fulfillmentClaim, error) {
		var currentProperty string
		err := tx.QueryRow(ctx, `SELECT p.id FROM jobs j JOIN properties p ON p.id=j.property_id
			WHERE `+jobVisible+` AND j.id=$3 FOR NO KEY UPDATE OF j`, account.ID, account.Role, job).Scan(&currentProperty)
		if err != nil {
			return fulfillmentClaim{}, err
		}
		replay, err = reserveSupplyOperation(ctx, tx, account.ID, job, input.ID, fingerprint[:], true)
		if err != nil || replay || input.Kind == "repair" {
			return fulfillmentClaim{}, err
		}
		return validateReceipt(ctx, tx, account.ID, job, currentProperty, input)
	}
	// Reserve before object storage so interrupted and concurrent uploads of
	// the same operation refer to the same photo and cannot change its bytes.
	err = pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		_, err := check(tx)
		return err
	})
	if err != nil || replay {
		a.respondWork(w, r, account, job, err)
		return
	}

	storeCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if err := a.objects.put(storeCtx, key, upload.contentType, upload.file, upload.length); err != nil {
		a.respondWork(w, r, account, job, err)
		return
	}
	var superseded bool
	err = pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		claim, err := check(tx)
		if err != nil || replay {
			superseded = !replay && (claim.FollowUp != "" || claim.Resolution != "" || claim.Purchased != nil)
			return err
		}
		var mediaID string
		if err := tx.QueryRow(ctx, `INSERT INTO media(property_id,job_id,object_key,content_type,private_to_worker)
			VALUES ($1,$2,$3,$4,$5) RETURNING id`, property, job, key, upload.contentType, account.ID).Scan(&mediaID); err != nil {
			return err
		}
		if input.Kind == "repair" {
			err = createWorkerClaim(ctx, tx, job, property, account.ID, "repair", nil, input.Note, false, input.BlocksReadiness, mediaID)
			if err == nil && input.BlocksReadiness {
				err = blockForFulfillment(ctx, tx, account, job, input.ID)
			}
		} else {
			err = insertReimbursement(ctx, tx, property, account.ID, claim.Spending, mediaID, input)
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE job_supply_operations SET accepted_at=now() WHERE actor_id=$1 AND operation_id=$2`,
			account.ID, input.ID)
		return err
	})
	if superseded {
		a.discardSupersededUpload(ctx, key)
	}
	a.respondWork(w, r, account, job, err)
}

func insertReimbursement(ctx context.Context, tx pgx.Tx, property, worker, authorization, mediaID string, input claimPhoto) error {
	purchased := make([]int, len(input.Picked))
	for i, quantity := range input.Picked {
		purchased[i] = *quantity
	}
	_, err := tx.Exec(ctx, `INSERT INTO worker_reimbursements
		(authorization_id,claim_id,property_id,worker_id,receipt_media_id,amount,quantities)
		VALUES ($1,$2,$3,$4,$5,$6::text::numeric,$7::jsonb)`,
		authorization, input.ClaimID, property, worker, mediaID, input.Amount, purchased)
	return err
}

func validateReceipt(ctx context.Context, tx pgx.Tx, worker, job, property string, input claimPhoto) (fulfillmentClaim, error) {
	claim, err := lockFulfillmentClaim(ctx, tx, property, input.ClaimID)
	if err != nil {
		return claim, err
	}
	if claim.Worker != worker || claim.SourceJob != job {
		return claim, pgx.ErrNoRows
	}
	if claim.Resolution != "" || claim.Spending == "" || claim.Purchased != nil {
		return claim, workConflict("This claim has no available purchase authorization.")
	}
	var limit, currency string
	var covered bool
	var authorized []bool
	err = tx.QueryRow(ctx, `SELECT amount::text,currency,amount >= $2::text::numeric,purchase_eligible
		FROM spending_requests WHERE id=$1 AND worker_purchase`, claim.Spending, input.Amount).Scan(&limit, &currency, &covered, &authorized)
	if errors.Is(err, pgx.ErrNoRows) {
		return claim, workConflict("This claim's worker purchase authorization is no longer available.")
	}
	if err != nil {
		return claim, err
	}
	if !covered || input.Currency != currency {
		return claim, workConflict("The receipt amount and currency must match the purchase authorization limits.")
	}
	eligible, err := workerPurchaseItems(ctx, tx, property, claim, limit, currency)
	if err != nil {
		return claim, err
	}
	if err := requireApprovedSpending(ctx, tx, claim.Spending); err != nil {
		return claim, err
	}
	limits := make([]int, len(claim.Items))
	for i, item := range claim.Items {
		if eligible[i] && authorized[i] {
			limits[i] = item.Quantity
		}
	}
	_, err = quantities(input.Picked, nil, limits)
	return claim, err
}
