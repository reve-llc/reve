package main

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

// The operator records the approved mode and UTC daily limit per mapping.
// No policy means that Reve can prepare local drafts only.
type guestReplyPolicy struct {
	Mode       string `json:"mode"`
	DailyLimit int    `json:"dailyLimit"`
}

type guestRoute struct {
	guestReplyPolicy
	Method string `json:"method"`
	Reason string `json:"-"`
}

func (g productionGuest) route(ctx context.Context, tx pgx.Tx, exclude string) (guestRoute, error) {
	cfg := bookingSource(g.admin, g.account)
	policy := cfg.GuestReplies[g.mapping]
	local := guestRoute{guestReplyPolicy: guestReplyPolicy{Mode: "manual"}, Method: "channel inbox"}
	draft := func(reason string) (guestRoute, error) {
		return guestRoute{guestReplyPolicy: guestReplyPolicy{Mode: "draft"}, Method: "local", Reason: reason}, nil
	}
	if g.Ambiguous {
		return draft("Reply held. Verify the original recipient in the channel inbox and check the channel again.")
	}
	if !time.Now().Before(g.ReplyUntil) || !time.Now().Before(g.RetainUntil) {
		return draft("Check the recipient and reply deadline in the original inbox.")
	}
	if g.access.Room != nil && g.StayID == "" && !g.access.Room.RequestMessaging {
		return draft("Pre-booking replies are held. Check request-to-book messaging in the Booking.com Extranet.")
	}
	if g.access.Agoda != nil && g.access.Agoda.access.Thread(g.ExternalID).State != "read_write" {
		return draft("Read only. Check the conversation in Agoda YCS.")
	}
	if policy.Mode == "observation" {
		return guestRoute{guestReplyPolicy: policy, Method: "local", Reason: "Observation records a preview only."}, nil
	}
	allowed := func(op b.Operation) bool {
		return slices.Contains(g.access.Methods[op], b.OfficialAPI) && cfg.guestAPIGrant(g.mapping, op)
	}
	if (policy.Mode != "automatic" && policy.Mode != "assisted") || !allowed(b.OpSendMessage) || !allowed(b.OpOperationStatus) ||
		!slices.Contains(g.methods(false), b.OfficialAPI) || !bookingText(g.Participant) || !g.ExplicitWindow ||
		!bytes.Equal(g.Endpoint, tokenHash(cfg.APIURL)) || g.Reference != "" && g.StayID == "" ||
		(g.access.Agoda != nil || g.access.Lodging != nil) && g.StayID == "" ||
		policy.Mode == "automatic" && (!allowed(b.OpSendAutomatedMessage) || policy.DailyLimit <= 0) {
		if g.access.Rental != nil && !slices.Contains(g.access.Rental.Manual, b.OpSendMessage) ||
			g.access.Lodging != nil && !slices.Contains(g.access.Lodging.Manual, b.OpSendMessage) ||
			g.access.Agoda != nil && !slices.Contains(g.access.Agoda.Manual, b.OpSendMessage) {
			return draft("Check the owner's manual reply permission in the channel inbox.")
		}
		local.Reason = "No authorized API reply. Check the original conversation and send manually only if permitted."
		return local, nil
	}
	if policy.Mode == "automatic" {
		var used int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM booking_host_actions WHERE mapping_id=$1
			AND reply_policy->>'mode'='automatic' AND started_at>=date_trunc('day',now(),'UTC') AND id::text<>$2`, g.mapping, exclude).Scan(&used); err != nil {
			return guestRoute{}, err
		}
		if used >= policy.DailyLimit {
			return draft("The UTC daily automatic reply limit has been reached.")
		}
	}
	return guestRoute{guestReplyPolicy: policy, Method: "api"}, nil
}

func (g productionGuest) recipientHash() []byte {
	return tokenHash(g.ExternalID + "\x00" + g.Guest + "\x00" + g.Participant + "\x00" + g.Reference + "\x00" + string(g.Endpoint) + "\x00" + g.ReplyUntil.UTC().Format(time.RFC3339Nano))
}

func (g productionGuest) write(id, body string) channel.HostWrite {
	w := channel.HostWrite{ID: id, Operation: b.OpSendMessage, Account: g.account.ExternalID, Property: g.listing,
		Room: g.room, Thread: g.ExternalID, Reference: g.Reference, Participant: g.Participant, Text: body}
	if g.access.Lodging != nil {
		w.Type, w.Allocation, w.Room = g.access.Lodging.Type, g.room, ""
	}
	return w
}

func (g productionGuest) reply(ctx context.Context, tx pgx.Tx, action string, in guestReply, send **channel.HostWrite) error {
	if !validID(in.ID) || in.File != nil || in.Fault != "" {
		return invalidBooking("Use a stable operation ID and text only for this conversation.")
	}
	var saved guestRoute
	var body string
	var recipient, endpoint, request []byte
	var started, done bool
	err := tx.QueryRow(ctx, `SELECT reply_policy,fields->>'draft',recipient_hash,bridge_hash,request_hash,started_at IS NOT NULL,checked_at IS NOT NULL
		FROM booking_host_actions WHERE id=$1 AND mapping_id=$2 AND thread_id=$3 AND actor=$4 AND feature=25
		AND reply_policy IS NOT NULL FOR UPDATE`, in.ID, g.mapping, g.ID, g.admin).Scan(&saved, &body, &recipient, &endpoint, &request, &started, &done)
	exists := err == nil
	if err != nil && (!errors.Is(err, pgx.ErrNoRows) || action != "propose") {
		return err
	}
	if action == "propose" && exists && body != in.Body {
		return workConflict("This operation belongs to a different reply.")
	}
	cmd := hostCommand{inbox: true, ID: in.ID, Feature: 25, Mapping: g.mapping, Thread: in.Thread, Allocation: in.Allocation, Listing: in.Listing, Receipt: in.Receipt}
	if action == "verified" || action == "unchanged" {
		if saved.Mode != "manual" || endpoint != nil || in.Thread != g.ExternalID || in.Allocation != g.room {
			return invalidBooking("Confirm the original manual action, room and conversation.")
		}
		cmd.Action = action
		return g.apply(ctx, tx, g.access, cmd)
	}
	if *send == nil && (done || started && (action == "propose" || action == "approve") || exists && action == "propose") {
		return nil
	}
	switch action {
	case "decline":
		cmd.Action = "discarded"
		return g.apply(ctx, tx, g.access, cmd)
	case "reconcile":
		if !started || endpoint == nil {
			return pgx.ErrNoRows
		}
		return g.submit(ctx, tx, g.write(in.ID, ""), endpoint, request, nil)
	}
	current, err := g.route(ctx, tx, in.ID)
	if err != nil {
		return err
	}
	if !exists {
		if !guestText(in.Body) || in.Mode != current.Mode {
			return workConflict("Check the reply text and refresh the current approval mode.")
		}
		body, saved, recipient = in.Body, current, g.recipientHash()
		tag, err := tx.Exec(ctx, `INSERT INTO booking_host_actions(id,mapping_id,thread_id,actor,feature,fields,reply_policy,recipient_hash)
			VALUES($1,$2,$3,$4,25,$5,$6,$7) ON CONFLICT DO NOTHING`, in.ID, g.mapping, g.ID, g.admin,
			map[string]string{"thread": g.ExternalID, "draft": body}, saved, recipient)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return workConflict("Use a different operation ID.")
		}
		if saved.Mode != "automatic" {
			return nil
		}
	}
	if !bytes.Equal(g.recipientHash(), recipient) || current.guestReplyPolicy != saved.guestReplyPolicy || current.Method != saved.Method {
		return workConflict("The participant, deadline or permission changed. Review the current conversation.")
	}
	if action == "decide" && saved.Mode == "manual" {
		cmd.Action = "start"
		return g.apply(ctx, tx, g.access, cmd)
	}
	if !(action == "approve" && saved.Mode == "assisted" || action == "propose" && saved.Mode == "automatic") {
		return workConflict("Check the saved reply mode before proceeding.")
	}
	w := g.write(in.ID, body)
	if *send != nil {
		if !started || done || !bytes.Equal(w.Hash(), (*send).Hash()) {
			return workConflict("Check the original reply receipt.")
		}
		return g.submit(ctx, tx, w, endpoint, request, send)
	}
	if err := checkGuestDuplicate(ctx, tx, g.mapping, g.ExternalID, body); err != nil {
		return err
	}
	// Commit the operation before any I/O. Only this request holds the
	// in-memory dispatch. Every retry is a read or an explicit status check.
	*send = &w
	_, err = tx.Exec(ctx, `UPDATE booking_host_actions SET started_at=clock_timestamp(),bridge_hash=$2,request_hash=$3 WHERE id=$1`,
		w.ID, g.Endpoint, w.Hash())
	return err
}

func checkGuestDuplicate(ctx context.Context, tx pgx.Tx, mapping, thread, body string) error {
	var pending bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_host_actions WHERE mapping_id=$1 AND feature BETWEEN 25 AND 27
		AND fields->>'thread'=$2 AND started_at IS NOT NULL AND (checked_at IS NULL OR
		(outcome='verified' AND fields->>'draft'=$3 AND $3<>'')))`, mapping, thread, body).Scan(&pending); err != nil {
		return err
	}
	if pending {
		return workConflict("Check the previous delivery in the original conversation before replying.")
	}
	return nil
}

func (g productionGuest) submit(ctx context.Context, tx pgx.Tx, w channel.HostWrite, endpoint, hash []byte, send **channel.HostWrite) error {
	check := send == nil
	cfg := bookingSource(g.admin, g.account)
	if !slices.Contains(g.access.Methods[b.OpOperationStatus], b.OfficialAPI) || !cfg.guestAPIGrant(g.mapping, b.OpOperationStatus) ||
		!bytes.Equal(endpoint, tokenHash(cfg.APIURL)) || !check && !bytes.Equal(hash, w.Hash()) {
		return workConflict("Check the original operation and adapter status permission before retrying.")
	}
	if !check {
		// Consume the dispatch before I/O. No subsequent failure, including
		// a transaction rollback, can prove the adapter did not receive it.
		*send = nil
	}
	receipt := w.Submit(ctx, calendarClient, cfg.APIURL, cfg.APIToken, check, hash)
	if !bookingText(receipt) {
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE booking_host_actions SET checked_at=clock_timestamp(),outcome='verified',receipt=$2 WHERE id=$1`, w.ID, receipt)
	return err
}
