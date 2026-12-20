package main

import (
	"context"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

type fulfillmentPolicy struct {
	Mode          string   `json:"mode"`
	Storage       string   `json:"storage,omitempty"`
	EligibleItems []string `json:"eligibleItems,omitempty"`
	Cap           string   `json:"cap,omitempty"`
	Currency      string   `json:"currency,omitempty"`
}

func supplyKey(name string) string {
	return strings.ToLower(strings.Join(strings.Fields(name), " "))
}

func (policy *fulfillmentPolicy) valid() bool {
	policy.Storage = strings.TrimSpace(policy.Storage)
	if len(policy.Storage) > 160 {
		return false
	}
	switch policy.Mode {
	case "storage_only":
		return len(policy.EligibleItems) == 0 && policy.Cap == "" && policy.Currency == ""
	case "capped_purchase":
		if len(policy.EligibleItems) < 1 || len(policy.EligibleItems) > maxSupplyRows {
			return false
		}
		for i, item := range policy.EligibleItems {
			policy.EligibleItems[i] = supplyKey(item)
			if policy.EligibleItems[i] == "" || len(policy.EligibleItems[i]) > 120 {
				return false
			}
		}
		slices.Sort(policy.EligibleItems)
		policy.EligibleItems = slices.Compact(policy.EligibleItems)
		var valid bool
		policy.Cap, policy.Currency, valid = normalizeSpendingAmount(policy.Cap, policy.Currency)
		return valid
	default:
		return false
	}
}

func workerPurchaseItems(ctx context.Context, tx pgx.Tx, property string, claim fulfillmentClaim, amount, currency string) ([]bool, error) {
	var policy fulfillmentPolicy
	err := tx.QueryRow(ctx, `SELECT fulfillment_policy FROM properties WHERE id=$1 FOR SHARE`, property).Scan(&policy)
	if err != nil {
		return nil, err
	}
	if !claim.Tracked || claim.Kind != "supplies" || !claim.StorageShort || claim.FollowUp != "" ||
		policy.Mode != "capped_purchase" || currency != policy.Currency {
		return nil, workConflict("Worker purchases require a confirmed storage shortage, an eligible supply claim, and the property's purchase currency.")
	}
	eligible := make([]bool, len(claim.Items))
	for i, item := range claim.Items {
		eligible[i] = slices.Contains(policy.EligibleItems, supplyKey(item.Name))
	}
	if !slices.Contains(eligible, true) {
		return nil, workConflict("The property does not allow workers to purchase any item in this claim.")
	}
	var withinCap bool
	err = tx.QueryRow(ctx, `SELECT $1::text::numeric <= $2::text::numeric`, amount, policy.Cap).Scan(&withinCap)
	if err == nil && !withinCap {
		return nil, workConflict("The proposed purchase exceeds this property's cap.")
	}
	return eligible, err
}
