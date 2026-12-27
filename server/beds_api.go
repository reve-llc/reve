package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

type bedsReview struct {
	Delivery  string `json:"delivery"`
	Evidence  string `json:"evidence"`
	Reference string `json:"reference"`
	Receipt   string `json:"receipt"`
}

type bedsCommand struct {
	Review     *bedsReview   `json:"review,omitempty"`
	ID         string        `json:"id"`
	Action     string        `json:"action"`
	Version    int64         `json:"version"`
	Terms      string        `json:"terms"`
	Accepted   *bedsOffer    `json:"accepted"`
	Operations []b.Operation `json:"operations"`
}

type bedsView struct {
	bedsApproval
	Terms       string          `json:"terms,omitempty"`
	Offer       *bedsOffer      `json:"offer,omitempty"`
	Available   []b.Operation   `json:"available,omitempty"`
	Destination string          `json:"destination,omitempty"`
	HourlyLimit int             `json:"hourlyLimit,omitempty"`
	Status      json.RawMessage `json:"status"`
	History     json.RawMessage `json:"history"`
}

func (a *app) bedsSettings(w http.ResponseWriter, r *http.Request, u user) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, mapping, property := r.PathValue("id"), r.URL.Query().Get("mapping"), r.URL.Query().Get("propertyId")
	if u.Role != "manager" || !validID(id) || !validID(mapping) || !validID(property) {
		missing(w)
		return
	}
	if r.Header.Get("X-Reve-Profile") != u.ID {
		writeError(w, 409, "Reload the current workspace.")
		return
	}
	var in bedsCommand
	post := r.Method == http.MethodPost
	if post && !readJSONLimit(w, r, &in, 4096) {
		return
	}
	var v bedsView
	ctx := r.Context()
	var decisionErr error
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		props, err := bookingProperties(ctx, tx, u.ID)
		if err != nil {
			return err
		}
		if !slices.Contains(props, property) {
			return pgx.ErrNoRows
		}
		c, approval, err := lockBeds(ctx, tx, mapping)
		if err != nil {
			return err
		}
		if c.Admin != u.ID || c.Connection != id || c.Property != property {
			return pgx.ErrNoRows
		}
		var allowed bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_connections c WHERE `+managedBookingConnection+` AND c.id=$3)`, u.ID, props, id).Scan(&allowed)
		if err != nil {
			return err
		}
		if !allowed {
			return pgx.ErrNoRows
		}
		cfg, approval, err := currentBeds(ctx, tx, c, approval)
		if err != nil {
			return err
		}
		if cfg.Mapping != "" {
			v.Terms = hex.EncodeToString(cfg.digest())
			v.Offer, v.Available, v.HourlyLimit = &cfg.Offer, cfg.Scopes, cfg.HourlyLimit
			v.Destination = cfg.destination()
		}
		if post {
			// A stale request cannot roll back an automatic revocation.
			if !validID(in.ID) || in.Version != approval.Version || (in.Action == "review") != (in.Review != nil) {
				decisionErr = workConflict("Refresh the current approval and review the latest terms.")
				return nil
			}
			switch in.Action {
			case "review":
				if in.Accepted != nil || len(in.Operations) > 0 || in.Terms != "" {
					return invalidBooking("Record this check separately.")
				}
				err = c.review(ctx, tx, in.ID, *in.Review)
			case "enable":
				if approval.Enabled || v.Offer == nil || in.Accepted == nil || *in.Accepted != cfg.Offer || in.Terms != v.Terms || !cfg.routes(in.Operations) {
					decisionErr = workConflict("Review the current cost, permissions and selected routes before approving.")
					return nil
				}
				approval.Operations = in.Operations
				err = cfg.decide(ctx, tx, approval, u.ID, in.ID, "Admin approved the current terms and selected routes.", true)
			case "disable":
				if !approval.Enabled || in.Accepted != nil || len(in.Operations) > 0 || in.Terms != "" {
					decisionErr = workConflict("Refresh this assignment before disabling paid routes.")
					return nil
				}
				err = c.decide(ctx, tx, approval, u.ID, in.ID, "Disabled by Admin.", false)
			default:
				return invalidBooking("Choose enable, disable or review.")
			}
			if err != nil {
				return err
			}
			_, approval, err = lockBeds(ctx, tx, mapping)
			if err != nil {
				return err
			}
		}
		v.bedsApproval = approval
		if err = tx.QueryRow(ctx, `SELECT json_build_object(
    'scans',coalesce((SELECT json_agg(json_build_object('full',full_scan,'page',page,'failed',failed,'through',completed_through,'next',next_at) ORDER BY full_scan)
        FROM beds_scans WHERE mapping_id=$1 AND version=$2),'[]'),
    'stopped',coalesce((SELECT json_agg(d) FROM (
        SELECT id AS delivery,reference,arrival,departure,evidence,current_arrival AS start,current_departure AS finish,state
        FROM beds_review_candidates WHERE mapping_id=$1 ORDER BY evidence IS NULL,arrival,id LIMIT 20) d),'[]'),
    'closures',coalesce((SELECT json_agg(n) FROM (
        SELECT fields->>'arrival' AS night,fields ? 'bedsReceipt' AS confirmed FROM booking_host_actions
        WHERE mapping_id=$1 AND fields ? 'bedsVersion' AND checked_at IS NULL ORDER BY 1 LIMIT 20) n),'[]'),
    'pending',(SELECT count(*) FROM beds_deliveries WHERE mapping_id=$1 AND resolved_at IS NULL),
    'missing',(SELECT count(*) FROM beds_missing WHERE mapping_id=$1),
    'retryAt',(SELECT retry_at FROM beds_quota WHERE account=$3 AND retry_at>clock_timestamp()),
    'managerReceipts',(SELECT count(*) FROM booking_host_actions WHERE mapping_id=$1 AND fields ? 'bedsReceipt' AND checked_at IS NULL),
    'unverified',(SELECT count(*) FROM booking_host_actions WHERE mapping_id=$1 AND fields ? 'bedsVersion' AND checked_at IS NULL)
    )`, c.Mapping, approval.Version, cfg.BedsAccount).Scan(&v.Status); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT coalesce(json_agg(h),'[]') FROM (
   SELECT d.version,d.decided_at AS at,coalesce(u.name,'System') AS actor,d.enabled,d.reason,d.offer,d.operations
   FROM beds_decisions d LEFT JOIN users u ON u.id=d.actor WHERE d.mapping_id=$1 ORDER BY d.version DESC LIMIT 20) h`, mapping).Scan(&v.History)
	})
	if err == nil {
		err = decisionErr
	}
	writeRecord(w, v, err)
}

func (c bedsBinding) destination() string {
	return fmt.Sprintf("Account %d · Property %d · Room %d · Unit %d · Offer %d · Rate plan %s", c.BedsAccount, c.BedsProperty, c.BedsRoom, c.BedsUnit, c.BedsOffer, c.RatePlan)
}

func (c bedsBinding) review(ctx context.Context, tx pgx.Tx, id string, r bedsReview) error {
	if !validID(r.Delivery) || !validID(r.Evidence) || !bookingText(r.Reference) || !bookingText(r.Receipt) {
		return invalidBooking("Confirm the reference and provide the channel receipt.")
	}
	if _, err := tx.Exec(ctx, "SELECT id FROM booking_units WHERE id=$1 FOR UPDATE", c.Unit); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `WITH recorded AS (
        INSERT INTO beds_reviews(id,delivery_id,admin_id,event_id,receipt)
        SELECT $1,id,$2,evidence,$3 FROM beds_review_candidates
        WHERE mapping_id=$4 AND id=$5 AND evidence=$6 AND reference=$7 ON CONFLICT DO NOTHING RETURNING delivery_id
    ) UPDATE beds_deliveries SET resolved_at=clock_timestamp() FROM recorded WHERE id=delivery_id AND resolved_at IS NULL`,
		id, c.Admin, r.Receipt, c.Mapping, r.Delivery, r.Evidence, r.Reference)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return workConflict("Refresh and check the original reference against current evidence.")
	}
	return refreshUnitProtection(ctx, tx, c.Unit)
}
