package main

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

func (cfg bookingSourceConfig) agodaRoom(mapping, property, room string) channel.AgodaAccess {
	a := cfg.Agoda[mapping]
	if a.Property != property || a.Room != room || !channel.BookingID.MatchString(property) || !channel.BookingID.MatchString(room) {
		return channel.AgodaAccess{}
	}
	a.API = slices.DeleteFunc(slices.Clone(a.API), func(scope b.Operation) bool { return !slices.Contains(cfg.Approval.Scopes, scope) })
	if !a.ValidPlans() {
		a.Plans = nil
	}
	return a
}

// Supply writes and receipt checks can be enabled without a reservation feed.
// Each cap must be authorized together with its prerequisites on the same room.
func (cfg bookingSourceConfig) agodaAPI() []b.Capability {
	p := cfg.Approval
	if !p.Free || !bookingText(p.Program) || !bookingText(p.HostConsent) {
		return nil
	}
	rooms := make([]channel.AgodaAccess, 0, len(p.Mappings))
	for _, id := range p.Mappings {
		if !validID(id) {
			return nil
		}
		a := cfg.Agoda[id]
		rooms = append(rooms, cfg.agodaRoom(id, a.Property, a.Room))
	}
	// Guest reads alone cannot authorize synchronization. Keep setup and
	// saved grants aligned with the prerequisite checked on every read.
	if !slices.ContainsFunc(rooms, func(a channel.AgodaAccess) bool { return a.Allows(b.OfficialAPI, b.OpSync) }) {
		return nil
	}
	var caps []b.Capability
	for _, op := range []b.Operation{b.OpSync, b.OpReservations, b.OpChanges, b.OpNotifications, b.OpOperationStatus, b.OpBlock, b.OpUpdateRates, b.OpSendMessage, b.OpSendAutomatedMessage, b.OpMessages, b.OpInquiries, b.OpConversations, b.OpAttachment} {
		if slices.ContainsFunc(rooms, func(a channel.AgodaAccess) bool { return a.Allows(b.OfficialAPI, op) }) {
			caps = append(caps, b.Capability{Operation: op, Available: true, RequiredGrant: string(op)})
		}
	}
	return caps
}

// Pin the booking before accepting a webhook behind a gap and recheck it
// when applying that event. Neither email nor iCal needs a supply grant.
func (s bookingStream) pinAgoda(ctx context.Context, tx pgx.Tx, m b.PropertyMapping, e bookingObservation) error {
	if s.Connector != "production" || e.Reference == "" {
		return nil
	}
	var admin, mapping, unit string
	if err := tx.QueryRow(ctx, `SELECT c.manager_id,m.id,m.unit_id FROM booking_connections c JOIN booking_listings l ON l.connection_id=c.id
		JOIN booking_mappings m ON m.listing_key=l.id WHERE c.id=$1 AND l.listing_id=$2 AND l.external_unit_id=$3
		AND m.ended_at IS NULL AND l.state='confirmed'`, s.ConnectionID, e.ListingID, e.ExternalUnitID).Scan(&admin, &mapping, &unit); err != nil {
		return err
	}
	cfg := bookingSource(admin, s.Account)
	a := cfg.agodaRoom(mapping, e.ListingID, e.ExternalUnitID)
	if !a.Allows(s.Method, s.Kind) || s.Kind == b.OpReservations && e.RecordID != e.Reference {
		return pgx.ErrNoRows
	}
	if s.Method == b.OfficialAPI {
		if e.Agoda == nil || !slices.Contains(a.Plans, *e.Agoda) || !slices.Contains(cfg.Approval.Mappings, mapping) {
			return pgx.ErrNoRows
		}
		if s.Webhook {
			if !a.Allows(s.Method, b.OpNotifications) {
				return pgx.ErrNoRows
			}
			if err := s.requireWebhook(ctx, tx); err != nil {
				return err
			}
		}
	}
	// A remapped record still needs valid room and plan evidence. Keep it
	// in review and never pin the old booking to the replacement unit.
	if m.State == "retired" {
		return nil
	}
	if unit != m.UnitID {
		return pgx.ErrNoRows
	}
	tag, err := tx.Exec(ctx, `INSERT INTO booking_agoda_rooms AS r(connection_id,reference,mapping_id,plan)
		VALUES($1,$2,$3,$4) ON CONFLICT(connection_id,reference) DO UPDATE SET plan=coalesce(r.plan,excluded.plan)
		WHERE r.mapping_id=excluded.mapping_id AND (r.plan IS NULL OR excluded.plan IS NULL OR r.plan=excluded.plan)`, s.ConnectionID, e.Reference, mapping, e.Agoda)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return workConflict("Check the original Agoda booking ID, room and rate plan.")
	}
	return nil
}

// Never return the operator's directory of thread IDs to the client.
type agodaView struct {
	access    channel.AgodaAccess
	Mapped    bool                `json:"mapped"`
	Plans     []channel.AgodaPlan `json:"ratePlans"`
	Messaging bool                `json:"messaging"`
	Manual    []b.Operation       `json:"manual"`
}

// The delivery list and direct downloads share the current mapping,
// conversation and file checks. Old file IDs cannot outlive these grants.
func agodaMailAccess(ctx context.Context, tx pgx.Tx, connection, admin string, route mailRoute) ([]string, []string, error) {
	var messages, files []string
	cfg := bookingSource(admin, route.Account)
	rows, err := tx.Query(ctx, `SELECT t.id,t.external_id,t.reference,m.id,l.listing_id,l.external_unit_id
		FROM guest_threads t JOIN booking_mappings m ON t.host_mapping=m.id AND m.unit_id=t.unit_id
		JOIN booking_listings l ON l.id=m.listing_key JOIN booking_email_sources s ON s.connection_id=l.connection_id
		WHERE t.connection_id=$1 AND l.connection_id=$1 AND NOT t.purged AND NOT t.ambiguous AND t.retain_until>now()
		AND l.state='confirmed' AND m.ended_at IS NULL AND s.sender=$2 AND split_part(s.address,'@',2)=$3`, connection, cfg.EmailSender, cfg.EmailDomain)
	type record struct{ ID, Thread, Reference, Mapping, Property, Room string }
	threads, err := collect(rows, err, pgx.RowToStructByPos[record])
	if err != nil || len(threads) == 0 {
		return nil, nil, err
	}
	allowed := map[b.Operation]bool{}
	for _, op := range []b.Operation{b.OpMessages, b.OpInquiries, b.OpConversations, b.OpAttachment} {
		err := requireBookingMethod(ctx, tx, connection, b.Email, op)
		var denied *b.CapabilityError
		if err != nil && !errors.As(err, &denied) {
			return nil, nil, err
		}
		allowed[op] = err == nil
	}
	for _, t := range threads {
		a := cfg.agodaRoom(t.Mapping, t.Property, t.Room)
		grant := a.Thread(t.Thread)
		kind := b.OpConversations
		if t.Reference == "" {
			kind = b.OpInquiries
		}
		if grant.State == "" || !allowed[b.OpMessages] || !allowed[kind] || !a.Allows(b.Email, kind) {
			continue
		}
		messages = append(messages, t.ID)
		if grant.Files && allowed[b.OpAttachment] && a.Allows(b.Email, b.OpAttachment) {
			files = append(files, t.ID)
		}
	}
	return messages, files, nil
}

func (v hostView) checkAgodaThread(ctx context.Context, tx pgx.Tx, mapping string, in hostCommand, fields map[string]string) error {
	if v.Agoda == nil || fields["thread"] == "" {
		return nil
	}
	grant := v.Agoda.access.Thread(fields["thread"])
	var allowed bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM guest_threads WHERE host_mapping=$1 AND external_id=$2
		AND NOT ambiguous AND NOT purged AND retain_until>now()
		AND CASE WHEN reference='' THEN $3::boolean ELSE $4::boolean END FOR UPDATE)`, mapping, fields["thread"], v.threadAccess(b.OpInquiries), v.threadAccess(b.OpConversations)).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed || grant.State == "" {
		return workConflict("Check messaging enrollment and the original conversation in Agoda YCS.")
	}
	if in.Feature == 26 && (!grant.Files || !slices.Contains(v.Methods[b.OpAttachment], b.Email)) {
		return workConflict("File access unavailable. Omit the file and notify the Admin.")
	}
	if (in.Action == "dispatch" || in.Action == "start") && in.Feature >= 25 && in.Feature <= 27 && grant.State != "read_write" {
		return workConflict("Reply held. Check whether the conversation is writable in Agoda YCS.")
	}
	return nil
}
