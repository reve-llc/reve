package main

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

type bookingProperty struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Units []struct {
		Production bool   `json:"production"`
		ID         string `json:"id"`
		Name       string `json:"name"`
	} `json:"units"`
}

type bookingListing struct {
	GuestService  []integration.Operation        `json:"guestService,omitempty"`
	Gaps          []integration.ConnectionMethod `json:"gaps,omitempty"`
	MappingID     string                         `json:"mappingId"`
	Matched       bool                           `json:"matched"`
	Check         string                         `json:"check,omitempty"`
	FirstEmail    *time.Time                     `json:"firstEmail"`
	FirstCalendar *time.Time                     `json:"firstCalendar"`

	integration.PropertyMapping
	Key              string   `json:"key"`
	Title            string   `json:"title"`
	UnitName         string   `json:"unitName"`
	Amenities        []string `json:"amenities"`
	ReviewPropertyID string   `json:"reviewPropertyId"`
}

type bookingConnection struct {
	Setup     bookingSetup `json:"setup"`
	HostGuide bool         `json:"hostGuide"`
	integration.BookingConnection
	Mode     string           `json:"mode"`
	Revision int64            `json:"revision"`
	Listings []bookingListing `json:"listings"`
	Waiting  []bookingWait    `json:"waiting"`
}

type bookingWait struct {
	ListingID      string                       `json:"listingId"`
	ExternalUnitID string                       `json:"externalUnitId"`
	Count          int                          `json:"count"`
	Method         integration.ConnectionMethod `json:"method"`
}

type bookingDirectory struct {
	Preview     *remapPreview       `json:"preview,omitempty"`
	Properties  []bookingProperty   `json:"properties"`
	Connections []bookingConnection `json:"connections"`
}

type bookingChange struct {
	PreviewID      string `json:"previewId,omitempty"`
	preview        *remapPreview
	matched        bool
	fromCreation   bool
	Mode           string                       `json:"mode,omitempty"`
	Action         string                       `json:"action"`
	Account        integration.BookingAccount   `json:"account"`
	ConnectionID   string                       `json:"connectionId"`
	Revision       int64                        `json:"revision"`
	Method         integration.ConnectionMethod `json:"method"`
	PropertyID     string                       `json:"propertyId"`
	ListingID      string                       `json:"listingId"`
	ExternalUnitID string                       `json:"externalUnitId"`
	Title          string                       `json:"title"`
	UnitName       string                       `json:"unitName"`
	Amenities      []string                     `json:"amenities"`
	Key            string                       `json:"key"`
	UnitID         string                       `json:"unitId"`
	NewUnit        string                       `json:"newUnit"`
}

func (a *app) bookingAccounts(w http.ResponseWriter, r *http.Request, account user) {
	if account.Role != "manager" {
		writeError(w, http.StatusForbidden, "Only Admins can manage booking accounts.")
		return
	}
	if r.Header.Get("X-Reve-Profile") != account.ID {
		writeError(w, http.StatusConflict, "Reload your current workspace to continue.")
		return
	}
	var change bookingChange
	mutate := r.Method == http.MethodPost
	if mutate && !readJSON(w, r, &change) {
		return
	}
	ctx := r.Context()
	var view bookingDirectory
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		properties, err := bookingProperties(ctx, tx, account.ID)
		if err != nil {
			return err
		}
		if mutate {
			if change.Action == "preview" {
				view.Preview = &remapPreview{}
				change.preview = view.Preview
			}
			if err := change.apply(ctx, tx, account.ID, properties); err != nil {
				return err
			}
		}
		return view.load(ctx, tx, account.ID, properties)
	})
	var denied *integration.CapabilityError
	if errors.As(err, &denied) {
		err = workConflict(denied.Error())
	}
	writeRecord(w, view, err)
}

// Keep the controlling profile's property membership stable through routing
// and account changes, including imports without a current browser session.
func bookingProperties(ctx context.Context, tx pgx.Tx, manager string) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT property_id FROM property_members p
		JOIN users u ON u.id=p.user_id AND u.role='manager'
		WHERE p.user_id=$1 ORDER BY property_id FOR KEY SHARE OF p`, manager)
	properties, err := collect(rows, err, pgx.RowTo[string])
	if err == nil && len(properties) == 0 {
		return nil, pgx.ErrNoRows
	}
	return properties, err
}

// A method can affect every listing of an account. A manager who loses
// membership of even one linked property cannot administer that account.
// Pilot-only workflows must explicitly opt in to production support.
const visibleBookingConnection = `c.simulated AND ` + managedBookingConnection
const localBookingConnection = `(c.simulated OR c.direct_quote_key IS NOT NULL) AND ` + managedBookingConnection
const managedBookingConnection = `c.manager_id=$1 AND NOT EXISTS (
	SELECT FROM booking_listings l
	LEFT JOIN booking_mappings m ON m.listing_key=l.id AND m.ended_at IS NULL
	LEFT JOIN booking_units u ON u.id=m.unit_id
	WHERE l.connection_id=c.id AND
	(l.review_property_id<>ALL($2::uuid[]) OR u.property_id<>ALL($2::uuid[])))`

func (view *bookingDirectory) load(ctx context.Context, tx pgx.Tx, manager string, properties []string) error {
	rows, err := tx.Query(ctx, `SELECT p.id,p.name,ARRAY(
			SELECT json_build_object('id',u.id,'name',u.name,'production',NOT u.simulated)
			FROM booking_units u WHERE u.property_id=p.id ORDER BY u.name)
		FROM properties p WHERE p.id=ANY($1::uuid[]) ORDER BY p.name,p.id`, properties)
	view.Properties, err = collect(rows, err, pgx.RowToStructByPos[bookingProperty])
	if err != nil {
		return err
	}
	rows, err = tx.Query(ctx, `SELECT c.id,c.channel,c.external_id,c.revision,CASE WHEN c.simulated THEN 'synthetic' ELSE 'production' END,
		ARRAY(SELECT json_build_object('method',method,'connector',connector,
			'health',health,'revoked',revoked_at IS NOT NULL,'grants',grants)
			FROM booking_methods WHERE connection_id=c.id AND connector<>'beds24' ORDER BY method,connector),
		ARRAY(SELECT json_build_object('key',l.id,'listingId',l.listing_id,'externalUnitId',l.external_unit_id,
			'title',l.title,'unitName',l.unit_name,'amenities',l.amenities,'state',l.state,
			'reviewPropertyId',l.review_property_id,'propertyId',u.property_id,'unitId',u.id,
			'mappingId',m.id,'matched',m.matched,
			'firstEmail',(SELECT min(h.received_at) FROM booking_source_links h WHERE h.mapping_id=m.id
				AND h.method='email' AND h.result IN ('linked','applied')),
			'firstCalendar',(SELECT min(fetched_at) FROM booking_calendar_snapshots
				WHERE mapping_id=m.id AND health='current'))
			FROM booking_listings l
			LEFT JOIN booking_mappings m ON m.listing_key=l.id AND m.ended_at IS NULL
			LEFT JOIN booking_units u ON u.id=m.unit_id
			WHERE l.connection_id=c.id ORDER BY l.title,l.listing_id,l.external_unit_id),
		ARRAY(SELECT json_build_object('listingId',listing_id,'externalUnitId',external_unit_id,'count',count(*),'method',method)
			FROM (SELECT r.listing_id,r.external_unit_id,r.method FROM booking_record_routes r
				WHERE r.connection_id=c.id AND (r.mapping_id IS NULL OR EXISTS(
					SELECT FROM booking_sync_events e JOIN booking_streams s ON s.id=e.stream_id
					WHERE s.connection_id=r.connection_id AND s.method=r.method AND s.kind=r.kind
						AND e.record_key=r.external_id AND e.result='waiting'))
				UNION ALL SELECT listing_id,external_unit_id,'email' FROM booking_email_deliveries d
				JOIN booking_email_sources s USING(connection_id)
				WHERE connection_id=c.id AND outcome='review' AND listing_id IS NOT NULL
				AND (c.simulated OR c.channel<>'expedia' OR d.external_unit_id<>'?')
				AND d.sender=s.sender AND d.recipient=s.address AND original IS NOT NULL AND received_at>now()-interval '30 days') held
			GROUP BY listing_id,external_unit_id,method ORDER BY listing_id,external_unit_id,method)
		FROM booking_connections c WHERE `+managedBookingConnection+` ORDER BY c.channel,c.external_id`, manager, properties)
	view.Connections, err = collect(rows, err, func(row pgx.CollectableRow) (bookingConnection, error) {
		var c bookingConnection
		err := row.Scan(&c.ID, &c.Account.Channel, &c.Account.ExternalID, &c.Revision, &c.Mode, &c.Methods, &c.Listings, &c.Waiting)
		profile, _ := channel.Lookup(c.Account.Channel)
		c.HostGuide = profile.Guided()
		for i := range c.Methods {
			access := &c.Methods[i]
			access.Account = c.Account
			if c.Mode == "production" {
				access.Capabilities = bookingSource(manager, c.Account).capabilities(access.Method)
				if len(access.Capabilities) == 0 {
					access.Capabilities = []integration.Capability{}
					if !access.Revoked {
						access.Health = "operator approval missing"
					}
				}
			} else {
				access.Capabilities = simulatedBookingCapabilities(access.Method)
			}
			sync := access.Inspect(integration.OpSync)
			for j, cap := range access.Capabilities {
				effective := access.Inspect(cap.Operation)
				if effective.Available && !sync.Available {
					effective.Available = false
					effective.Limitation = sync.Limitation + " (" + sync.RequiredGrant + ")"
				}
				access.Capabilities[j] = effective
			}
		}
		for i := range c.Listings {
			c.Listings[i].Account = c.Account
		}
		return c, err
	})
	if err != nil {
		return err
	}
	for i := range view.Connections {
		connection := &view.Connections[i]
		for i := range connection.Methods {
			access := &connection.Methods[i]
			if connection.HostGuide && connection.Mode == "production" && access.Method == integration.OfficialAPI && !access.Revoked && len(access.Capabilities) > 0 {
				cfg := bookingSource(manager, connection.Account)
				if err := approvedAPI(ctx, tx, connection.ID, cfg); errors.Is(err, pgx.ErrNoRows) {
					access.Health = "mapping approval missing"
					access.Capabilities = []integration.Capability{}
				} else if err != nil {
					return err
				}
			}
			if access.Method != integration.Browser || access.Revoked {
				continue
			}
			policy, permitted := browserPolicy(connection.ID, connection.Account)
			var status browserState
			if err := status.load(ctx, tx, connection.ID, policy, permitted); err != nil {
				return err
			}
			if status.Health != "healthy" {
				access.Health = status.Health
				for j := range access.Capabilities {
					access.Capabilities[j].Available = false
					access.Capabilities[j].Limitation = status.Guidance
				}
			}
		}
		if err := connection.setup(ctx, tx, manager); err != nil {
			return err
		}
	}
	return nil
}

func invalidBooking(message string) error {
	return &workFault{http.StatusBadRequest, message}
}

func bookingText(value string) bool {
	return value != "" && len(value) <= 160 && strings.TrimSpace(value) == value && !strings.ContainsAny(value, "\x00\r\n")
}

func (in bookingChange) apply(ctx context.Context, tx pgx.Tx, manager string, properties []string) error {
	if in.Action == "publish_direct" {
		return in.publishDirect(ctx, tx, manager, properties)
	}
	if in.Action == "connect" {
		switch in.Account.Channel {
		case integration.BookingCom, integration.Airbnb, integration.Vrbo, integration.Expedia, integration.Agoda:
		default:
			return invalidBooking("Choose a supported booking channel.")
		}
		if !bookingText(in.Account.ExternalID) {
			return invalidBooking("Enter a channel account ID.")
		}
		if in.Mode != "" && in.Mode != "synthetic" && in.Mode != "production" {
			return invalidBooking("Choose a synthetic or production account.")
		}
		err := tx.QueryRow(ctx, `INSERT INTO booking_connections(manager_id,simulated,channel,external_id)
			VALUES ($1,$4,$2,$3) ON CONFLICT DO NOTHING RETURNING id`,
			manager, in.Account.Channel, in.Account.ExternalID, in.Mode != "production").Scan(&in.ConnectionID)
		if errors.Is(err, pgx.ErrNoRows) {
			return workConflict("This account is already connected. Use the existing account to manage methods.")
		}
		if err != nil {
			return err
		}
		return in.startSetup(ctx, tx, manager, properties)
	}
	if !validID(in.ConnectionID) {
		return pgx.ErrNoRows
	}
	var revision int64
	var simulated bool
	err := tx.QueryRow(ctx, `SELECT c.revision,c.channel,c.external_id,c.simulated FROM booking_connections c WHERE `+managedBookingConnection+`
		AND c.id=$3 FOR UPDATE`, manager, properties, in.ConnectionID).Scan(&revision, &in.Account.Channel, &in.Account.ExternalID, &simulated)
	if err != nil {
		return err
	}
	in.Mode = "synthetic"
	if !simulated {
		in.Mode = "production"
	}
	if in.Account.Channel == integration.Direct {
		return workConflict("Use Property listings to pause this direct listing.")
	}
	if in.Revision != revision {
		return workConflict("The account changed. Reload and review the latest mappings.")
	}
	if in.Action != "preview" {
		if _, err := tx.Exec(ctx, `UPDATE booking_connections SET revision=revision+1 WHERE id=$1`, in.ConnectionID); err != nil {
			return err
		}
	}
	switch in.Action {
	case "replay_mapping":
		return in.replayMapping(ctx, tx, manager)
	case "discover":
		return in.discover(ctx, tx, manager, properties)
	case "authorize":
		return in.startSetup(ctx, tx, manager, properties)
	case "revoke", "disconnect":
		tag, err := tx.Exec(ctx, `UPDATE booking_methods SET revoked_at=now(), health='revoked'
			WHERE connection_id=$1 AND ($2 OR method=$3) AND revoked_at IS NULL`,
			in.ConnectionID, in.Action == "disconnect", in.Method)
		if err == nil && tag.RowsAffected() == 0 {
			return workConflict("No matching active access remains.")
		}
		if err == nil && (in.Action == "disconnect" || in.Method == integration.Email) {
			_, err = tx.Exec(ctx, `DELETE FROM booking_email_sources WHERE connection_id=$1`, in.ConnectionID)
		}
		if err == nil {
			_, err = tx.Exec(ctx, `UPDATE booking_streams SET webhook_hash=NULL
				WHERE connection_id=$1 AND ($2 OR method=$3)`, in.ConnectionID, in.Action == "disconnect", in.Method)
		}
		if err == nil && !simulated {
			var connected bool
			err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_methods
				WHERE connection_id=$1 AND connector='production' AND revoked_at IS NULL)`, in.ConnectionID).Scan(&connected)
			if err == nil && (!connected || in.Method == integration.ChannelManager) {
				err = disableBeds(ctx, tx, manager, in.ConnectionID, "")
			}
		}
		if err == nil && in.Action == "disconnect" {
			err = revokeBookingPolicies(ctx, tx, in.ConnectionID, manager)
		}
		if err == nil && (in.Action == "disconnect" || in.Method == integration.Calendar) {
			_, err = tx.Exec(ctx, `UPDATE booking_calendars c SET source_hash=NULL,export_hash=NULL,refresh_after=NULL,
                problem='',generation=generation+1 FROM booking_mappings m JOIN booking_listings l ON m.listing_key=l.id
                WHERE c.mapping_id=m.id AND l.connection_id=$1`, in.ConnectionID)
		}
		if err == nil && (in.Action == "disconnect" || in.Method == integration.Browser) {
			err = retireBrowser(ctx, tx, in.ConnectionID)
		}
		return err
	case "identify", "import", "confirm", "preview":
		if !slices.Contains(properties, in.PropertyID) {
			return pgx.ErrNoRows
		}
		// A started manual action needs its original listing and mapping
		// until the Admin records a receipt or checks for no change.
		var pending bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key
            WHERE l.connection_id=$1 AND m.ended_at IS NULL
            AND (EXISTS(SELECT FROM booking_host_actions a WHERE a.mapping_id=m.id AND a.started_at IS NOT NULL AND a.checked_at IS NULL)
                OR EXISTS(SELECT FROM guest_reviews r JOIN booking_proposals a ON a.id=r.proposal
                    WHERE r.host_mapping=m.id AND a.outcome='manual')
                OR EXISTS(SELECT FROM guest_cases k JOIN guest_case_events e ON e.case_id=k.id
                    JOIN booking_proposals a ON a.id=e.proposal_id WHERE k.host_mapping=m.id AND a.outcome='manual')
                OR EXISTS(SELECT FROM booking_listing_heads WHERE target=m.id::text AND snapshot->>'requested'<>''))
            AND CASE WHEN $2 IN ('confirm','preview') THEN l.id::text=$3 AND m.unit_id::text<>$4
                ELSE l.listing_id=$5 AND l.external_unit_id=$6 AND l.review_property_id<>$7 END)`,
			in.ConnectionID, in.Action, strings.ToLower(in.Key), strings.ToLower(in.UnitID), in.ListingID, in.ExternalUnitID, in.PropertyID).Scan(&pending)
		if err != nil {
			return err
		}
		if pending {
			return workConflict("Check the pending host action before changing this listing’s assignment.")
		}
		if in.Action == "identify" || in.Action == "import" {
			return in.importListing(ctx, tx)
		}
		if !validID(in.Key) {
			return pgx.ErrNoRows
		}
		var current, mapping string
		err = tx.QueryRow(ctx, `SELECT l.listing_id,l.external_unit_id,coalesce(m.unit_id::text,''),coalesce(m.id::text,'') FROM booking_listings l
			LEFT JOIN booking_mappings m ON m.listing_key=l.id AND m.ended_at IS NULL WHERE l.connection_id=$1 AND l.id=$2`, in.ConnectionID, in.Key).Scan(&in.ListingID, &in.ExternalUnitID, &current, &mapping)
		if err != nil {
			return err
		}
		if in.Mode == "production" {
			if current != in.UnitID {
				mapping = ""
			}
			if issue := bookingSource(manager, in.Account).mappingProblem(in.ListingID, in.ExternalUnitID, mapping, in.PropertyID, in.UnitID); issue != "" {
				return workConflict(issue)
			}
		}
		previous, err := in.reviewRemap(ctx, tx)
		if err != nil || in.Action == "preview" {
			return err
		}
		if current == "" || previous != "" {
			if err := in.retireAssignment(ctx, tx, previous, manager); err != nil {
				return err
			}
		}
		return in.confirm(ctx, tx, manager)
	default:
		return invalidBooking("Choose a booking account action.")
	}
}

// Simulator permissions are never used as production grants.
func simulatedBookingCapabilities(method integration.ConnectionMethod) []integration.Capability {
	ops := []integration.Operation{integration.OpSync, integration.OpAcknowledge, integration.OpOperationStatus}
	switch method {
	case integration.Browser:
		ops = append(ops, integration.OpReservations, integration.OpSendMessage)
	case integration.OfficialAPI:
		ops = append(ops, integration.OpListings, integration.OpReservations, integration.OpAvailability, integration.OpMessages, integration.OpAttachment)
	case integration.Calendar:
		ops = append(ops, integration.OpAvailability)
	case integration.Email:
		ops = append(ops, integration.OpReservations, integration.OpMessages, integration.OpClaims, integration.OpPayouts, integration.OpAttachment)
	default:
		return nil
	}
	var capabilities []integration.Capability
	for _, op := range ops {
		capabilities = append(capabilities, integration.Capability{Operation: op, Available: true, RequiredGrant: string(op)})
	}
	return capabilities
}

func (in bookingChange) authorize(ctx context.Context, tx pgx.Tx, admin string) error {
	if in.Mode == "production" {
		return in.authorizeProduction(ctx, tx, admin)
	}
	if in.Method == integration.Browser {
		return invalidBooking("The Owner must authorize the browser from its pairing page.")
	}
	var grants []string
	for _, cap := range simulatedBookingCapabilities(in.Method) {
		grants = append(grants, cap.RequiredGrant)
	}
	if len(grants) == 0 {
		return invalidBooking("Choose a simulated API, calendar or email connection.")
	}
	_, err := tx.Exec(ctx, `INSERT INTO booking_methods(connection_id,method,connector,grants,health)
		VALUES ($1,$2,'simulator',$3,'healthy')
		ON CONFLICT(connection_id,method,connector) DO UPDATE
		SET grants=excluded.grants,health=excluded.health,revoked_at=NULL`, in.ConnectionID, in.Method, grants)
	return err
}

func requireBookingMethod(ctx context.Context, tx pgx.Tx, id string, method integration.ConnectionMethod, op integration.Operation) error {
	access := integration.ConnectionAccess{Method: method}
	var admin string
	err := tx.QueryRow(ctx, `SELECT c.channel,c.external_id,m.grants,m.health,m.revoked_at IS NOT NULL,c.manager_id,m.connector
		FROM booking_methods m JOIN booking_connections c ON c.id=m.connection_id
		WHERE c.id=$1 AND m.method=$2 AND m.connector=CASE WHEN c.simulated THEN 'simulator' ELSE 'production' END FOR SHARE`,
		id, method).Scan(&access.Account.Channel, &access.Account.ExternalID, &access.Grants, &access.Health, &access.Revoked, &admin, &access.Connector)
	if err != nil {
		return err
	}
	if access.Connector == "production" {
		cfg := bookingSource(admin, access.Account)
		access.Capabilities = cfg.capabilities(method)
		profile, _ := channel.Lookup(access.Account.Channel)
		if profile.Guided() && method == integration.OfficialAPI {
			if len(access.Capabilities) == 0 {
				return access.Require(integration.OpReservations)
			}
			if err := approvedAPI(ctx, tx, id, cfg); err != nil {
				return err
			}
			if err := access.Require(integration.OpChanges); err != nil && (access.Account.Channel != integration.Agoda || op == integration.OpReservations || op == integration.OpNotifications) {
				return err
			}
		}
	} else {
		access.Capabilities = simulatedBookingCapabilities(method)
	}
	if method == integration.Browser {
		if err := requireBrowserConsent(ctx, tx, id, access.Account); err != nil {
			return err
		}
	}
	if err := access.Require(integration.OpSync); err != nil {
		return err
	}
	return access.Require(op)
}

func (in bookingChange) importListing(ctx context.Context, tx pgx.Tx) error {
	if in.Mode == "production" && in.Account.Channel == integration.Expedia && !channel.BookingID.MatchString(in.ExternalUnitID) {
		return invalidBooking("Enter the verified Expedia allocation ID.")
	}
	if !bookingText(in.ListingID) || !bookingText(in.ExternalUnitID) || !bookingText(in.Title) || !bookingText(in.UnitName) || len(in.Amenities) > 50 {
		return invalidBooking("Check the listing, unit and amenities.")
	}
	if in.Amenities == nil {
		in.Amenities = []string{}
	}
	for _, amenity := range in.Amenities {
		if !bookingText(amenity) {
			return invalidBooking("Check the amenities.")
		}
	}
	op := integration.OpListings
	// A known feed or notification identifier can be entered locally.
	// Only catalog discovery requires the provider's listing.read grant.
	if in.Action == "identify" {
		op = integration.OpSync
	}
	if err := requireBookingMethod(ctx, tx, in.ConnectionID, in.Method, op); err != nil {
		var denied *integration.CapabilityError
		if errors.As(err, &denied) {
			return workConflict(denied.Error())
		}
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO booking_listings AS l
		(connection_id,listing_id,external_unit_id,title,unit_name,amenities,review_property_id,state)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'pending')
		ON CONFLICT(connection_id,listing_id,external_unit_id) DO UPDATE SET
		title=excluded.title,unit_name=excluded.unit_name,amenities=excluded.amenities,
		review_property_id=excluded.review_property_id,
		state=CASE WHEN l.review_property_id<>excluded.review_property_id THEN 'conflict' ELSE l.state END`,
		in.ConnectionID, in.ListingID, in.ExternalUnitID, in.Title, in.UnitName, in.Amenities, in.PropertyID)
	return err
}

func (in bookingChange) confirm(ctx context.Context, tx pgx.Tx, manager string) error {
	existing := validID(in.UnitID) && in.NewUnit == ""
	if existing && !in.fromCreation {
		var pending bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_listing_heads WHERE target=$1 AND snapshot->>'requested'='create')`,
			"new."+strings.ToLower(in.ConnectionID+"."+in.UnitID)).Scan(&pending); err != nil {
			return err
		}
		if pending {
			return workConflict("Check the outstanding listing creation before assigning another listing.")
		}
	}
	create := in.UnitID == "" && bookingText(in.NewUnit)
	if !validID(in.Key) || (!existing && !create) {
		return invalidBooking("Choose a unit or name a new unit.")
	}
	tag, err := tx.Exec(ctx, `UPDATE booking_listings SET review_property_id=$1,state='confirmed'
		WHERE id=$2 AND connection_id=$3`, in.PropertyID, in.Key, in.ConnectionID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	if in.UnitID == "" {
		err = tx.QueryRow(ctx, `INSERT INTO booking_units(property_id,name,simulated) SELECT $1,$2,simulated FROM booking_connections WHERE id=$3
			ON CONFLICT DO NOTHING RETURNING id`, in.PropertyID, in.NewUnit, in.ConnectionID).Scan(&in.UnitID)
		if errors.Is(err, pgx.ErrNoRows) {
			return workConflict("A unit with this name exists. Choose it from the list.")
		}
	} else {
		err = tx.QueryRow(ctx, `SELECT id FROM booking_units WHERE property_id=$1 AND id=$2 AND simulated=(SELECT simulated FROM booking_connections WHERE id=$3)`,
			in.PropertyID, in.UnitID, in.ConnectionID).Scan(&in.UnitID)
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `SELECT id FROM booking_units WHERE id=$1 OR id IN (
		SELECT unit_id FROM booking_mappings WHERE listing_key=$2 AND ended_at IS NULL)
		ORDER BY id FOR UPDATE`, in.UnitID, in.Key); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `WITH previous AS (
			UPDATE booking_mappings SET ended_at=now()
			WHERE listing_key=$1 AND ended_at IS NULL AND unit_id<>$2 RETURNING id,unit_id
		)
		INSERT INTO booking_policy_history(connection_id,property_id,actor,action,detail)
		SELECT $3,$4,$5,'remap',jsonb_build_object('unitId',$2::uuid,'before',unit_id,'after',$2::uuid,
			'previousMapping',id,'listingKey',$1::uuid) FROM previous`, in.Key, in.UnitID, in.ConnectionID, in.PropertyID, manager); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO booking_mappings(listing_key,unit_id,confirmed_by,matched)
		VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING`, in.Key, in.UnitID, manager, in.matched)
	if err != nil {
		return err
	}
	return refreshUnitProtection(ctx, tx, in.UnitID)
}
