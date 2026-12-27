package main

import (
	"bytes"
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

func (v hostView) lodgingInbox() bool {
	return v.Lodging == nil && v.Agoda == nil || len(v.Methods[b.OpMessages]) > 0
}

func (v hostView) threadAccess(op b.Operation) bool {
	return v.Lodging == nil && v.Agoda == nil || len(v.guestMethods(op)) > 0
}

func (h hostScope) startRoomAction(ctx context.Context, tx pgx.Tx, v hostView, in hostCommand, f channel.Feature, fields map[string]string) error {
	var manual []b.Operation
	if a := v.Agoda; a != nil {
		manual = a.Manual
		if !a.Mapped || len(v.Methods[b.OpSync]) == 0 {
			return workConflict("Verify the Agoda property, room and account access first.")
		}
		if plan := fields["ratePlan"]; plan != "" && !slices.ContainsFunc(a.Plans, func(p channel.AgodaPlan) bool {
			return p.ID == plan && (fields["currency"] == "" || fields["currency"] == p.Currency)
		}) {
			return workConflict("Check the room, rate plan and currency in Agoda YCS.")
		}
	} else {
		manual = v.Lodging.Manual
		a := v.Lodging
		if a.Type == "" || fields["roomType"] != "" && fields["roomType"] != a.Type || len(v.Methods[b.OpSync]) == 0 {
			return workConflict("Verify the Expedia allocation and account access first.")
		}
		if fields["ratePlan"] != "" && !slices.ContainsFunc(a.Plans, func(p channel.ExpediaPlan) bool {
			return p.Valid() && p.ID == fields["ratePlan"] && p.Model == fields["pricingModel"] && p.Occupancy == fields["occupancy"] && (fields["currency"] == "" || p.Currency == fields["currency"])
		}) {
			return workConflict("Check this allocation’s plan, pricing model, occupancy and currency in Partner Central.")
		}
	}
	if fields["thread"] != "" {
		var allowed bool
		if err := tx.QueryRow(ctx, `SELECT CASE WHEN reference='' THEN $3::boolean ELSE $4::boolean END
			FROM guest_threads WHERE host_mapping=$1 AND external_id=$2 FOR UPDATE`, h.mapping, fields["thread"],
			v.threadAccess(b.OpInquiries), v.threadAccess(b.OpConversations)).Scan(&allowed); err != nil {
			return err
		}
		if !allowed {
			return workConflict("Check the original thread and messaging permission.")
		}
	}
	if f.Number >= 25 && f.Number <= 27 {
		var duplicate bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_host_actions WHERE mapping_id=$1 AND feature BETWEEN 25 AND 27
			AND fields->>'thread'=$2 AND started_at IS NOT NULL AND (checked_at IS NULL OR
				(outcome='verified' AND (fields->>'draft'=$3 OR fields->>'media'=$4))))`,
			h.mapping, fields["thread"], fields["draft"], fields["media"]).Scan(&duplicate); err != nil {
			return err
		}
		if duplicate {
			return workConflict("Verify delivery in the original traveler thread before sending again.")
		}
	}
	if in.Action == "dispatch" {
		return h.reserveHostAction(ctx, tx, v, in, fields)
	}
	ops := f.Operations
	switch f.Number {
	case 11:
		ops = []b.Operation{"listing." + b.Operation(fields["sales"])}
	case 14:
		ops = []b.Operation{"availability." + b.Operation(fields["inventory"])}
	case 18:
		ops = []b.Operation{"reservation." + b.Operation(fields["decision"])}
	}
	for _, op := range ops {
		if op != b.OpOperationStatus && !slices.Contains(manual, op) {
			return workConflict("Verify manual permission for " + string(op) + " with the owner.")
		}
	}
	return nil
}

func (h hostScope) reserveHostAction(ctx context.Context, tx pgx.Tx, v hostView, in hostCommand, fields map[string]string) error {
	w := h.dispatch
	w.ID, w.Account, w.Property = in.ID, h.account.ExternalID, h.listing
	if v.Agoda != nil {
		w.Room = h.room
	} else {
		w.Type, w.Allocation = v.Lodging.Type, h.room
	}
	switch in.Feature {
	case 14:
		if v.Agoda == nil || fields["inventory"] != "block" || fields["quantity"] != "0" {
			return workConflict("Verify room releases manually in Agoda YCS.")
		}
		w.Operation, w.Quantity = b.OpBlock, new(int)
		w.Arrival, w.Departure = fields["arrival"], fields["departure"]
	case 15:
		w.Operation = b.OpUpdateRates
		if v.Agoda != nil {
			w.AgodaPlan = &channel.AgodaPlan{ID: fields["ratePlan"], Currency: fields["currency"]}
		} else {
			w.Plan = &channel.ExpediaPlan{ID: fields["ratePlan"], Currency: fields["currency"], Model: fields["pricingModel"], Occupancy: fields["occupancy"]}
		}
		w.Amount, _ = b.Money(fields["amount"])
		w.Arrival, w.Departure = fields["arrival"], fields["departure"]
	case 25:
		if v.InboxPolicy {
			return workConflict("Use Guest inbox for this mapping’s approved reply mode.")
		}
		w.Operation, w.Thread, w.Text = b.OpSendMessage, fields["thread"], fields["draft"]
		if err := tx.QueryRow(ctx, `SELECT t.reference,t.participant FROM guest_threads t JOIN booking_host_actions a ON a.thread_id=t.id
			WHERE a.id=$1 AND t.host_mapping=$2 AND EXISTS(SELECT FROM booking_current_sources s WHERE s.mapping_id=t.host_mapping
			AND s.kind='reservation.read' AND s.reference=t.reference)`, in.ID, h.mapping).Scan(&w.Reference, &w.Participant); err != nil {
			return err
		}
	default:
		return pgx.ErrNoRows
	}
	if !slices.Contains(v.Methods[w.Operation], b.OfficialAPI) || !slices.Contains(v.Methods[b.OpOperationStatus], b.OfficialAPI) {
		return workConflict("Verify permission for the write and for receipt checks. Use the partner portal if unavailable.")
	}
	cfg := bookingSource(h.admin, h.account)
	_, err := tx.Exec(ctx, "UPDATE booking_host_actions SET bridge_hash=$2,request_hash=$3 WHERE id=$1", in.ID, tokenHash(cfg.APIURL), w.Hash())
	return err
}

// Dispatch only after the reservation commits. A crash leaves a status
// lookup, never a queued resend. Hold the connection lock through the one
// bounded call so a concurrent revoke cannot race the final grant check.
func (h hostScope) deliverHostAction(ctx context.Context, tx pgx.Tx, v hostView, in hostCommand) error {
	if v.Lodging == nil && v.Agoda == nil || !slices.Contains(v.Methods[b.OpOperationStatus], b.OfficialAPI) {
		return workConflict("Check the result in the partner portal. Status access is unavailable.")
	}
	w := channel.HostWrite{ID: in.ID}
	var endpoint, hash []byte
	var complete bool
	var fields map[string]string
	if err := tx.QueryRow(ctx, `SELECT bridge_hash,request_hash,checked_at IS NOT NULL,fields FROM booking_host_actions WHERE id=$1
		AND mapping_id=$2 AND feature=$3 AND night_field IS NULL AND reply_policy IS NULL AND bridge_hash IS NOT NULL AND started_at IS NOT NULL FOR UPDATE`,
		in.ID, h.mapping, in.Feature).Scan(&endpoint, &hash, &complete, &fields); err != nil {
		return err
	}
	if complete {
		return nil
	}
	w.Operation = b.OpUpdateRates
	if in.Feature == 14 {
		w.Operation = b.OpBlock
	}
	if in.Feature == 25 {
		if err := v.checkAgodaThread(ctx, tx, h.mapping, in, fields); err != nil {
			return err
		}
		g, err := h.guideGuest(ctx, tx, v, fields["thread"])
		if err != nil {
			return err
		}
		if in.Action != "check" && (v.InboxPolicy || g.Ambiguous || g.Participant != h.dispatch.Participant) {
			return workConflict("Recheck the guest before replying.")
		}
		w.Operation = b.OpSendMessage
	}
	cfg := bookingSource(h.admin, h.account)
	if !bytes.Equal(endpoint, tokenHash(cfg.APIURL)) {
		return workConflict("The adapter changed. Check the original receipt in the partner portal.")
	}
	check := in.Action == "check"
	if !check {
		w = *h.dispatch
		if w.Operation == b.OpSendMessage {
			var valid bool
			err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM guest_threads WHERE host_mapping=$1 AND external_id=$2 AND reference=$3
				AND NOT purged AND NOT ambiguous AND retain_until>now() AND reply_until>now() FOR UPDATE)`, h.mapping, w.Thread, w.Reference).Scan(&valid)
			if err != nil {
				return err
			}
			if !valid || !v.threadAccess(b.OpConversations) {
				return workConflict("Recheck the traveler and messaging permission before proceeding.")
			}
		}
		if !slices.Contains(v.Methods[w.Operation], b.OfficialAPI) || !bytes.Equal(hash, w.Hash()) ||
			v.Lodging != nil && (w.Type != v.Lodging.Type || w.Plan != nil && !v.Lodging.Plan(*w.Plan)) ||
			v.Agoda != nil && (w.Room != h.room || w.AgodaPlan != nil && !slices.Contains(v.Agoda.Plans, *w.AgodaPlan)) {
			return workConflict("Check current permissions and the original preparation.")
		}
	}
	receipt := w.Submit(ctx, calendarClient, cfg.APIURL, cfg.APIToken, check, hash)
	if !bookingText(receipt) {
		return nil
	}
	_, err := tx.Exec(ctx, "UPDATE booking_host_actions SET outcome='verified',receipt=$2,checked_at=clock_timestamp() WHERE id=$1", in.ID, receipt)
	if err == nil && in.Feature == 14 {
		return refreshUnitProtection(ctx, tx, h.unit)
	}
	return err
}

// The connection lock serializes the host guide with calendar sends. Two
// separate allocations can still publish the same plan on one listing.
func (h hostScope) checkPlanPending(ctx context.Context, tx pgx.Tx, plan, start, end string) error {
	var pending bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_host_actions a JOIN booking_mappings m ON m.id=a.mapping_id
            JOIN booking_listings l ON l.id=m.listing_key WHERE l.connection_id=$1 AND l.listing_id=$2 AND a.feature=15
            AND coalesce(a.fields->>'ratePlan','standard')=$3 AND a.started_at IS NOT NULL AND a.checked_at IS NULL
            AND a.fields->>'arrival'<$5 AND a.fields->>'departure'>$4)`, h.connection, h.listing, plan, start, end).Scan(&pending); err != nil {
		return err
	}
	if pending {
		return workConflict("Verify the previous rate change for this plan first.")
	}
	return nil
}
