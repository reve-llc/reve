package main

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

var guestAPIOps = []b.Operation{b.OpMessages, b.OpInquiries, b.OpConversations, b.OpAttachment, b.OpSendMessage, b.OpSendAutomatedMessage, b.OpOperationStatus}

// Capabilities authorize the account. Narrow each operation again to the
// current assignment, including both halves of a send with status lookup.
func (cfg bookingSourceConfig) guestAPIGrant(mapping string, op b.Operation) bool {
	if !slices.Contains(cfg.Approval.Mappings, mapping) {
		return false
	}
	has := func(o b.Operation) bool {
		if !slices.Contains(cfg.Approval.Scopes, o) {
			return false
		}
		switch cfg.Account.Channel {
		case b.Airbnb:
			return true
		case b.BookingCom:
			a := cfg.BookingCom[mapping]
			return slices.Contains(a.Connections, "MESSAGING") && (o != b.OpInquiries || a.PreBooking())
		case b.Expedia:
			return slices.Contains(cfg.Expedia[mapping].API, o)
		case b.Agoda:
			return cfg.Agoda[mapping].Allows(b.OfficialAPI, o)
		case b.Vrbo:
			a := cfg.Vrbo[mapping]
			return a.Inbox && a.AllowsManager(o)
		}
		return false
	}
	if !has(op) {
		return false
	}
	switch op {
	case b.OpMessages, b.OpInquiries, b.OpConversations, b.OpAttachment:
		return has(b.OpMessages) && (has(b.OpInquiries) || has(b.OpConversations))
	case b.OpSendMessage, b.OpSendAutomatedMessage:
		return has(b.OpSendMessage) && has(b.OpOperationStatus)
	case b.OpOperationStatus:
		// Preserve receipt lookup if dispatch permission was removed.
		return has(b.OpMessages) || has(b.OpSendMessage) || cfg.GuestReplies[mapping].Mode != ""
	}
	return false
}

// A refresh consumes one page of authorized inbound guest messages. Callers
// hold the account and unit locks. A rejected page rolls back as a unit,
// including any new files, participant binding and cursor advancement.
func (h hostScope) refreshGuestSource(ctx context.Context, tx pgx.Tx, v hostView, id string) error {
	allowed := func(op b.Operation) bool { return slices.Contains(v.Methods[op], b.OfficialAPI) }
	denied := workConflict("Check channel access for this property, conversation and guest.")
	if h.simulated || !allowed(b.OpMessages) || !validID(id) {
		return denied
	}
	cfg := bookingSource(h.admin, h.account)
	request := channel.GuestRead{Channel: h.account.Channel, Account: h.account.ExternalID, Listing: h.listing, Room: h.room}
	var guest, reference, participant string
	err := tx.QueryRow(ctx, `SELECT external_id,guest,reference,participant,
        CASE WHEN source_endpoint=$5 THEN source_position ELSE 0 END
        FROM guest_threads WHERE id=$1 AND host_mapping=$2 AND unit_id=$3 AND connection_id=$4
        AND NOT ambiguous AND guest<>'' AND NOT purged AND retain_until>clock_timestamp() FOR UPDATE`,
		id, h.mapping, h.unit, h.connection, tokenHash(cfg.APIURL)).Scan(&request.Thread, &guest, &reference, &participant, &request.After)
	if err != nil {
		return err
	}
	kind := b.OpInquiries
	if reference != "" {
		kind = b.OpConversations
	}
	if !allowed(kind) || !cfg.guestAPIGrant(h.mapping, kind) {
		return denied
	}
	files := allowed(b.OpAttachment)
	if v.Agoda != nil {
		grant := v.Agoda.access.Thread(request.Thread)
		if grant.State == "" {
			return denied
		}
		files = files && grant.Files
	}
	page, err := request.Fetch(ctx, calendarClient, cfg.APIURL, cfg.APIToken, files)
	if err != nil {
		return workConflict("Could not verify the conversation page. Check the channel and try again.")
	}
	// Keep the last verified timeline readable. A rejected identity also
	// invalidates any send path using the previous participant binding.
	err = pgx.BeginFunc(ctx, tx, func(work pgx.Tx) error {
		if !emailKey.MatchString(page.Participant) || participant != "" && participant != page.Participant || page.Reference != reference {
			return checkMailRoute
		}
		return h.mergeGuestPage(ctx, work, id, guest, cfg.APIURL, page)
	})
	if errors.Is(err, checkMailRoute) {
		_, err = tx.Exec(ctx, "UPDATE guest_threads SET source_conflict=true WHERE id=$1", id)
	}
	return err
}

func (h hostScope) mergeGuestPage(ctx context.Context, tx pgx.Tx, id, guest, endpoint string, page channel.GuestPage) error {
	// An empty page provides no independent evidence of the guest's identity.
	if len(page.Messages) == 0 {
		// Finish only the previously verified stream. Leave identity conflicts intact.
		_, err := tx.Exec(ctx, `UPDATE guest_threads SET source_more=false
			WHERE id=$1 AND source_endpoint=$2 AND source_position=$3 AND participant=$4 AND source_more`,
			id, tokenHash(endpoint), page.After, page.Participant)
		return err
	}
	for _, item := range page.Messages {
		if !emailKey.MatchString(item.ID) || item.Author != guest || item.SentAt.IsZero() || item.ReplyUntil.IsZero() || item.RetainUntil.IsZero() {
			return checkMailRoute
		}
		m := guestIncoming{ConnectionID: h.connection, UnitID: h.unit, Thread: page.Thread, Reference: page.Reference, ExternalID: item.ID,
			Revision: item.Revision, Author: item.Author, SentAt: item.SentAt, ReplyUntil: item.ReplyUntil, RetainUntil: item.RetainUntil, Body: item.Body}
		var media []emailFile
		if item.File != nil {
			media = []emailFile{{Content: item.File}}
		}
		thread, _, err := m.merge(ctx, tx, "api", media)
		if err == nil && thread != id {
			return checkMailRoute
		}
		if err != nil {
			return err
		}
	}
	tag, err := tx.Exec(ctx, `UPDATE guest_threads SET participant=$2,source_position=$3,source_endpoint=$4,source_more=$5,source_conflict=false
        WHERE id=$1 AND NOT purged AND retain_until>clock_timestamp()`, id, page.Participant, page.Messages[len(page.Messages)-1].Position, tokenHash(endpoint), page.More)
	if err == nil && tag.RowsAffected() != 1 {
		return checkMailRoute
	}
	return err
}
