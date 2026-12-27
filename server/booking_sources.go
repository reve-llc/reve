package main

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"slices"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

// A deployment binding attests that an operator verified this Admin's
// access to this provider account. The browser cannot supply a grant,
// select a poll endpoint or retrieve its credential.
type bookingSourceConfig struct {
	Statements   map[string]statementGrant   `json:"statements,omitempty"`
	GuestService map[string][]b.Operation    `json:"guestService,omitempty"`
	GuestReplies map[string]guestReplyPolicy `json:"guestReplies,omitempty"`
	Nightly      map[string]nightlyGrant     `json:"nightly,omitempty"`
	// A manual creation checklist is authorized per physical unit and property.
	ListingCreation  map[string]string                    `json:"listingCreation,omitempty"`
	ListingExport    *listingExportGrant                  `json:"listingExport,omitempty"`
	VerifiedListings []verifiedListing                    `json:"verifiedListings,omitempty"`
	Agoda            map[string]channel.AgodaAccess       `json:"agoda,omitempty"`
	Expedia          map[string]channel.ExpediaAccess     `json:"expedia,omitempty"`
	Vrbo             map[string]channel.VrboAccess        `json:"vrbo,omitempty"`
	BookingCom       map[string]channel.BookingRoomAccess `json:"bookingCom,omitempty"`
	AdminID          string                               `json:"adminId"`
	Account          b.BookingAccount                     `json:"account"`
	Calendar         bool                                 `json:"calendar"`
	EmailSender      string                               `json:"emailSender"`
	EmailDomain      string                               `json:"emailDomain"`
	EmailRelayKey    string                               `json:"emailRelayKey"`
	EmailScopes      []b.Operation                        `json:"emailScopes"`
	Approval         channel.APIApproval                  `json:"approval"`
	APIURL           string                               `json:"apiUrl"`
	APIToken         string                               `json:"apiToken"`
}

func bookingSource(admin string, account b.BookingAccount) bookingSourceConfig {
	var bindings []bookingSourceConfig
	if json.Unmarshal([]byte(os.Getenv("REVE_BOOKING_SOURCES")), &bindings) != nil {
		return bookingSourceConfig{}
	}
	var match bookingSourceConfig
	for _, cfg := range bindings {
		if cfg.AdminID == admin && cfg.Account == account {
			if match.AdminID != "" {
				return bookingSourceConfig{}
			}
			match = cfg
		}
	}
	return match
}

func (cfg bookingSourceConfig) capabilities(method b.ConnectionMethod) []b.Capability {
	profile, _ := channel.Lookup(cfg.Account.Channel)
	var extra []b.Operation
	var read b.Operation
	switch method {
	case b.Calendar:
		if !cfg.Calendar {
			return nil
		}
		read = b.OpAvailability
	case b.Email:
		if !cfg.approvedRelay() {
			return nil
		}
		read = b.OpReservations
		if cfg.Account.Channel == b.Vrbo && slices.Contains(cfg.EmailScopes, b.OpMessages) && slices.Contains(cfg.EmailScopes, b.OpRequests) {
			extra = append(extra, b.OpRequests)
		}
		if profile.Guided() && slices.Contains(cfg.EmailScopes, b.OpMessages) && (slices.Contains(cfg.EmailScopes, b.OpInquiries) || slices.Contains(cfg.EmailScopes, b.OpConversations) || len(extra) > 0) {
			for _, op := range []b.Operation{b.OpMessages, b.OpInquiries, b.OpConversations, b.OpAttachment} {
				if slices.Contains(cfg.EmailScopes, op) {
					extra = append(extra, op)
				}
			}
		}
	case b.OfficialAPI:
		u, err := url.Parse(cfg.APIURL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" ||
			(u.Port() != "" && u.Port() != "443") || cfg.APIToken == "" {
			return nil
		}
		if cfg.Account.Channel == b.Agoda {
			return cfg.agodaAPI()
		}
		if profile.Guided() {
			if !cfg.Approval.Allows(b.OpReservations) || !bookingText(cfg.Approval.Program) || !bookingText(cfg.Approval.HostConsent) {
				return nil
			}
			for _, id := range cfg.Approval.Mappings {
				if !validID(id) {
					return nil
				}
			}
			if cfg.Account.Channel == b.BookingCom {
				for _, id := range cfg.Approval.Mappings {
					if !cfg.BookingCom[id].Reservations() {
						return nil
					}
				}
				for _, op := range []b.Operation{b.OpUpdateRates, b.OpOperationStatus} {
					if slices.ContainsFunc(cfg.Approval.Mappings, func(id string) bool { return cfg.bookingSupply(id, op) }) {
						extra = append(extra, op)
					}
				}
				if cfg.otaReceipts() {
					extra = append(extra, b.OpAcknowledge)
					if !slices.Contains(extra, b.OpOperationStatus) {
						extra = append(extra, b.OpOperationStatus)
					}
				}
			}
			if cfg.Account.Channel == b.Expedia {
				for _, op := range []b.Operation{b.OpOperationStatus, b.OpSendMessage, b.OpUpdateRates} {
					if cfg.lodgingScope(op) && cfg.lodgingScope(b.OpOperationStatus) {
						extra = append(extra, op)
					}
				}
			}
			for _, op := range guestAPIOps {
				if !slices.Contains(extra, op) && slices.ContainsFunc(cfg.Approval.Mappings, func(id string) bool {
					return cfg.guestAPIGrant(id, op)
				}) {
					extra = append(extra, op)
				}
			}
			extra = append(extra, b.OpChanges)
			if cfg.Approval.Allows(b.OpNotifications) && (cfg.Account.Channel != b.Expedia || cfg.lodgingScope(b.OpNotifications)) && (cfg.Account.Channel != b.Vrbo || cfg.managerWebhooks()) {
				extra = append(extra, b.OpNotifications)
			}
		}
		read = b.OpReservations
	default:
		return nil
	}
	caps := []b.Capability{
		{Operation: b.OpSync, Available: true, RequiredGrant: string(b.OpSync)},
		{Operation: read, Available: true, RequiredGrant: string(read)},
	}
	for _, op := range extra {
		caps = append(caps, b.Capability{Operation: op, Available: true, RequiredGrant: string(op)})
	}
	return caps
}

// An approval binds to historical mapping IDs. Reassignment requires a
// fresh approval. Never allow a scoped adapter to import into a new unit.
func approvedAPI(ctx context.Context, tx pgx.Tx, connection string, cfg bookingSourceConfig) error {
	rows, err := tx.Query(ctx, `SELECT m.id,l.listing_id,l.external_unit_id,l.review_property_id,m.unit_id FROM booking_mappings m
        JOIN booking_listings l ON l.id=m.listing_key WHERE m.id=ANY($1::uuid[]) AND m.ended_at IS NULL
        AND l.connection_id=$2 AND l.state='confirmed'`, cfg.Approval.Mappings, connection)
	if err != nil {
		return err
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var id, listing, room, property, unit string
		if err := rows.Scan(&id, &listing, &room, &property, &unit); err != nil {
			return err
		}
		if cfg.mappingProblem(listing, room, id, property, unit) != "" {
			return pgx.ErrNoRows
		}
		if cfg.Account.Channel == b.Vrbo {
			a := cfg.rentalAccess(id, listing, room)
			if !bookingText(a.Manager) || !a.AllowsManager(b.OpReservations) || !a.AllowsManager(b.OpChanges) {
				return pgx.ErrNoRows
			}
		}
		if cfg.Account.Channel == b.Agoda && cfg.agodaRoom(id, listing, room).Room == "" {
			return pgx.ErrNoRows
		}
		if cfg.Account.Channel == b.Expedia && !cfg.lodging(id, listing, room).Recovery() {
			return pgx.ErrNoRows
		}
		if cfg.Account.Channel == b.BookingCom && !cfg.roomAccess(id, listing, room).Reservations() {
			return pgx.ErrNoRows
		}
		count++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if count == 0 || count != len(cfg.Approval.Mappings) {
		return pgx.ErrNoRows
	}
	return nil
}

func (in bookingChange) authorizeProduction(ctx context.Context, tx pgx.Tx, admin string) error {
	cfg := bookingSource(admin, in.Account)
	caps := cfg.capabilities(in.Method)
	if len(caps) == 0 {
		return workConflict("No approved production source for this account and method. Check access with the operator.")
	}
	profile, _ := channel.Lookup(in.Account.Channel)
	if profile.Guided() && in.Method == b.OfficialAPI {
		if err := approvedAPI(ctx, tx, in.ConnectionID, cfg); err != nil {
			if err == pgx.ErrNoRows {
				return workConflict("Confirm the approved listing mappings before enabling the API.")
			}
			return err
		}
	}
	var grants []string
	for _, cap := range caps {
		grants = append(grants, cap.RequiredGrant)
	}
	_, err := tx.Exec(ctx, `INSERT INTO booking_methods(connection_id,method,connector,grants,health)
        VALUES ($1,$2,'production',$3,'healthy')
        ON CONFLICT(connection_id,method,connector) DO UPDATE
        SET grants=excluded.grants,health=excluded.health,revoked_at=NULL`, in.ConnectionID, in.Method, grants)
	if err != nil {
		return err
	}
	kind := b.OpReservations
	if in.Method == b.Calendar {
		kind = b.OpAvailability
	}
	if !slices.Contains(grants, string(kind)) {
		return nil
	}
	_, err = tx.Exec(ctx, `INSERT INTO booking_streams(connection_id,method,connector,kind,next_poll_at)
        VALUES ($1,$2,'production',$3,CASE WHEN $2='api' THEN now() END)
        ON CONFLICT(connection_id,method,connector,kind) DO NOTHING`, in.ConnectionID, in.Method, kind)
	return err
}
