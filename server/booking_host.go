package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

type hostScope struct {
	// Only the setup directory uses the previously loaded account snapshot.
	// Actions must recheck and lock their own account.
	directory                                                 *bookingConnection
	dispatch                                                  *channel.HostWrite
	admin, connection, mapping, property, unit, listing, room string
	account                                                   b.BookingAccount
	simulated                                                 bool
	profile                                                   channel.Profile
}

type hostView struct {
	InboxPolicy  bool                                 `json:"inboxPolicy,omitempty"`
	Agoda        *agodaView                           `json:"agoda,omitempty"`
	Nights       []lodgingNight                       `json:"nights,omitempty"`
	Lodging      *channel.ExpediaAccess               `json:"lodging,omitempty"`
	Rental       *rentalView                          `json:"rental,omitempty"`
	Damage       map[string]channel.VrboDamage        `json:"damage,omitempty"`
	Room         *channel.BookingRoomAccess           `json:"room,omitempty"`
	Requirements map[b.Operation]channel.Requirement  `json:"requirements,omitempty"`
	Mapping      string                               `json:"mapping"`
	Features     []channel.Feature                    `json:"features"`
	Methods      map[b.Operation][]b.ConnectionMethod `json:"methods"`
	Approval     bool                                 `json:"approval"`
	History      []hostAction                         `json:"history"`
	Stays        []hostStay                           `json:"stays"`
	Threads      []hostThread                         `json:"threads"`
}

type hostAction struct {
	Bridge   bool              `json:"bridge,omitempty"`
	ID       string            `json:"id"`
	Feature  int               `json:"feature"`
	Fields   map[string]string `json:"fields"`
	Prepared time.Time         `json:"prepared"`
	Started  *time.Time        `json:"started"`
	Checked  *time.Time        `json:"checked"`
	Outcome  string            `json:"outcome"`
	Receipt  string            `json:"receipt"`
}

type hostCommand struct {
	inbox      bool
	Quote      string            `json:"quote"`
	Currency   string            `json:"currency"`
	Allocation string            `json:"allocation"`
	Thread     string            `json:"thread"`
	Action     string            `json:"action"`
	ID         string            `json:"id"`
	Mapping    string            `json:"mapping"`
	Feature    int               `json:"feature"`
	Fields     map[string]string `json:"fields"`
	Listing    string            `json:"listing"`
	Receipt    string            `json:"receipt"`
	UID        string            `json:"uid"`
	Reference  string            `json:"reference"`
}

func (a *app) bookingHost(w http.ResponseWriter, r *http.Request, u user) {
	w.Header().Set("Cache-Control", "private, no-store")
	h := hostScope{admin: u.ID, connection: r.PathValue("id"), property: r.URL.Query().Get("propertyId"), unit: r.URL.Query().Get("unitId")}
	key := r.URL.Query().Get("listingKey")
	if u.Role != "manager" || !validID(h.connection) || !validID(h.property) || !validID(h.unit) || !validID(key) {
		missing(w)
		return
	}
	if r.Header.Get("X-Reve-Profile") != u.ID {
		writeError(w, 409, "Reload the current workspace.")
		return
	}
	var in hostCommand
	post := r.Method == http.MethodPost
	if post && !readJSONLimit(w, r, &in, 32<<10) {
		return
	}
	ctx := r.Context()
	var v hostView
	deliver := post && in.Action == "check"
	if post && in.Action == "dispatch" {
		h.dispatch = &channel.HostWrite{}
	}
	run := func(tx pgx.Tx) error {
		v = hostView{}
		props, err := bookingProperties(ctx, tx, h.admin)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `SELECT c.channel,c.external_id,c.simulated,m.id,l.listing_id,l.external_unit_id FROM booking_connections c
            JOIN booking_listings l ON l.connection_id=c.id JOIN booking_mappings m ON m.listing_key=l.id
            JOIN booking_units u ON u.id=m.unit_id WHERE `+managedBookingConnection+` AND c.id=$3
            AND l.id=$4 AND l.state='confirmed' AND m.ended_at IS NULL AND u.property_id=$5 AND u.id=$6
            FOR UPDATE OF c,u`, h.admin, props, h.connection, key, h.property, h.unit).Scan(&h.account.Channel, &h.account.ExternalID, &h.simulated, &h.mapping, &h.listing, &h.room)
		if err != nil {
			return err
		}
		if !h.simulated && bookingSource(h.admin, h.account).mappingProblem(h.listing, h.room, h.mapping, h.property, h.unit) != "" {
			return pgx.ErrNoRows
		}
		h.profile, _ = channel.Lookup(h.account.Channel)
		if !h.profile.Guided() {
			return pgx.ErrNoRows
		}
		if err = h.access(ctx, tx, &v); err != nil {
			return err
		}
		if post {
			if in.Mapping != h.mapping {
				return pgx.ErrNoRows
			}
			if deliver {
				err = h.deliverHostAction(ctx, tx, v, in)
			} else {
				err = h.apply(ctx, tx, v, in)
			}
			if err != nil {
				return err
			}
		}
		var rooms []string
		if v.Lodging != nil && v.Lodging.Type != "" {
			rooms = bookingSource(h.admin, h.account).roomMappings(h.listing, v.Lodging.Type)
		} else if v.Agoda != nil && v.Agoda.Mapped {
			rooms = []string{h.mapping}
		}
		if len(rooms) > 0 {
			v.Nights, err = h.lodgingNights(ctx, tx, rooms, r.URL.Query().Get("night"))
			if err != nil {
				return err
			}
		}
		return h.load(ctx, tx, &v)
	}
	err := pgx.BeginFunc(ctx, a.db, run)
	if err == nil && h.dispatch != nil {
		deliver = true
		err = pgx.BeginFunc(ctx, a.db, run)
	}
	writeRecord(w, v, err)
}

func (h hostScope) access(ctx context.Context, tx pgx.Tx, v *hostView) error {
	v.Mapping = h.mapping
	if !h.simulated {
		_, v.InboxPolicy = bookingSource(h.admin, h.account).GuestReplies[h.mapping]
	}
	v.Features = h.profile.Guide.Features()
	if !h.simulated {
		for i := range v.Features {
			f := &v.Features[i]
			switch f.Number {
			case 18:
				f.Name = "Request or new reservation"
				f.Operations = append(f.Operations, b.OpCreateReservation)
				f.Fields = append(f.Fields, "amount", "currency")
			case 19:
				f.Name = "Check-in, no-show or checkout"
				f.Operations = []b.Operation{b.OpModifyReservation}
				f.Fields = []string{"reference", "status"}
				f.Instruction += " Verify the new status in the original reservation before recording the result."
			case 20:
				f.Fields = append(f.Fields, "amount", "currency", "deadline")
			}
		}
	}
	if h.account.Channel == b.Expedia && !h.simulated {
		a := bookingSource(h.admin, h.account).lodging(h.mapping, h.listing, h.room)
		v.Lodging = &a
	}
	if h.account.Channel == b.Agoda && !h.simulated {
		a := bookingSource(h.admin, h.account).agodaRoom(h.mapping, h.listing, h.room)
		v.Agoda = &agodaView{access: a, Plans: a.Plans, Manual: a.Manual, Messaging: a.Messaging, Mapped: a.Room != ""}
	}
	if h.account.Channel != b.Airbnb {
		v.Requirements = map[b.Operation]channel.Requirement{}
		for _, f := range v.Features {
			for _, op := range f.Operations {
				v.Requirements[op] = h.profile.Requirement(op)
			}
		}
	}
	if h.account.Channel == b.Vrbo && !h.simulated {
		r := h.rental()
		v.Rental = &rentalView{Owner: r.Owner != "", Calendar: r.Calendar, Inbox: r.Inbox, Manual: r.Manual, Manager: bookingText(r.Manager)}
	}
	if h.account.Channel == b.BookingCom {
		room := channel.BookingRoomAccess{}
		if !h.simulated {
			room = bookingSource(h.admin, h.account).roomAccess(h.mapping, h.listing, h.room)
		}
		room.RequestMessaging = room.PreBooking()
		v.Room = &room
	}
	return h.permissions(ctx, tx, v)
}

func (h hostScope) permissions(ctx context.Context, tx pgx.Tx, v *hostView) error {
	v.Methods = map[b.Operation][]b.ConnectionMethod{}
	if h.simulated {
		p, err := loadBookingPolicy(ctx, tx, h.admin, h.connection, h.property)
		if err != nil {
			return err
		}
		for op, route := range p.Routes {
			if route.Effective != "" {
				v.Methods[op] = []b.ConnectionMethod{route.Effective}
			}
		}
		return nil
	}
	if v.Lodging != nil && v.Lodging.Type == "" || v.Rental != nil && !v.Rental.Owner {
		return nil
	}
	cfg := bookingSource(h.admin, h.account)
	for _, method := range []b.ConnectionMethod{b.Calendar, b.Email, b.OfficialAPI} {
		caps := cfg.capabilities(method)
		if len(caps) == 0 {
			continue
		}
		// The account method alone does not establish an active route for
		// this assignment. Compare the exact private source or relay.
		switch method {
		case b.Calendar:
			if v.Lodging != nil && !v.Lodging.Calendar || v.Rental != nil && !v.Rental.Calendar {
				continue
			}
			var hash []byte
			err := tx.QueryRow(ctx, "SELECT source_hash FROM booking_calendars WHERE mapping_id=$1", h.mapping).Scan(&hash)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if raw := calendarSources()[h.mapping]; raw == "" || !bytes.Equal(hash, tokenHash(raw)) {
				continue
			}
		case b.Email:
			var sender, address string
			err := tx.QueryRow(ctx, "SELECT sender,address FROM booking_email_sources WHERE connection_id=$1", h.connection).Scan(&sender, &address)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			route := mailRoute{Sender: cfg.EmailSender, Domain: cfg.EmailDomain}
			if !route.accepts(sender, address) {
				continue
			}
		case b.OfficialAPI:
			if !slices.Contains(cfg.Approval.Mappings, h.mapping) {
				continue
			}
		}
		for _, cap := range caps {
			if method == b.OfficialAPI && cap.Operation != b.OpOperationStatus && slices.Contains(guestAPIOps, cap.Operation) && !cfg.guestAPIGrant(h.mapping, cap.Operation) {
				continue
			}
			if v.Agoda != nil && !v.Agoda.access.Allows(method, cap.Operation) {
				continue
			}
			if a := v.Lodging; a != nil {
				if method == b.Email && cap.Operation != b.OpSync && !slices.Contains(a.Email, cap.Operation) {
					continue
				}
				if method == b.OfficialAPI && (cap.Operation == b.OpUpdateRates || cap.Operation == b.OpSendMessage) && !slices.Contains(a.API, b.OpOperationStatus) {
					continue
				}
				if method == b.OfficialAPI && cap.Operation != b.OpSync && !slices.Contains(a.API, cap.Operation) {
					continue
				}
			}
			if v.Rental != nil && !v.Rental.Inbox && method == b.Email && cap.Operation != b.OpSync && cap.Operation != b.OpReservations {
				continue
			}
			if v.Room != nil && cap.Operation == b.OpUpdateRates && !cfg.bookingSupply(h.mapping, cap.Operation) {
				continue
			}
			if v.Room != nil && v.Room.Format != "ota-xml" && (cap.Operation == b.OpAcknowledge ||
				cap.Operation == b.OpOperationStatus && !cfg.guestAPIGrant(h.mapping, b.OpOperationStatus)) {
				continue
			}
			if h.directory != nil {
				// Setup only needs active sources to display manual service grants.
				// Never lock other accounts during an account save.
				if cap.Operation == b.OpSync && slices.ContainsFunc(h.directory.Methods, func(m b.ConnectionAccess) bool {
					return m.Method == method && m.Inspect(b.OpSync).Available &&
						(method != b.OfficialAPI || h.account.Channel == b.Agoda || m.Inspect(b.OpChanges).Available)
				}) {
					v.Methods[b.OpSync] = append(v.Methods[b.OpSync], method)
				}
				continue
			}
			err := requireBookingMethod(ctx, tx, h.connection, method, cap.Operation)
			var denied *b.CapabilityError
			if errors.Is(err, pgx.ErrNoRows) || errors.As(err, &denied) {
				continue
			}
			if err != nil {
				return err
			}
			if cap.Operation == b.OpNotifications {
				var enabled bool
				if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM booking_streams WHERE connection_id=$1 AND method='api' AND webhook_hash IS NOT NULL)", h.connection).Scan(&enabled); err != nil {
					return err
				}
				if !enabled {
					continue
				}
			}
			v.Methods[cap.Operation] = append(v.Methods[cap.Operation], method)
		}
	}
	return nil
}

func (h hostScope) load(ctx context.Context, tx pgx.Tx, v *hostView) error {
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_unit_protections WHERE unit_id=$1 AND recovered_at IS NULL)`, h.unit).Scan(&v.Approval); err != nil {
		return err
	}
	var readable, messages, writable, files, email []string
	if !h.simulated {
		guests, err := h.readableGuests(ctx, tx, *v, "", "")
		if err != nil {
			return err
		}
		for _, t := range guests {
			g := productionGuest{h, *v, t}
			readable = append(readable, t.ID)
			messages = append(messages, t.MessageIDs...)
			if slices.Contains(g.methods(false), b.Email) {
				email = append(email, t.ID)
			}
			if v.Agoda != nil && v.Agoda.access.Thread(t.ExternalID).State == "read_write" {
				writable = append(writable, t.ID)
			}
			if len(g.methods(true)) > 0 {
				files = append(files, t.ID)
			}
		}
	}
	rows, err := tx.Query(ctx, `SELECT a.bridge_hash IS NOT NULL,a.id,a.feature,a.fields,a.prepared_at,a.started_at,a.checked_at,coalesce(a.outcome,''),coalesce(a.receipt,'')
        FROM booking_host_actions a LEFT JOIN guest_threads t ON t.id=a.thread_id WHERE a.mapping_id=$1 AND a.night_field IS NULL
        AND a.reply_policy IS NULL AND (a.thread_id IS NULL OR (NOT t.purged AND t.retain_until>now() AND
			($2 OR t.id=ANY($3::uuid[]) AND ($4 OR a.feature<>26 OR t.id=ANY($5::uuid[])))))
        ORDER BY a.checked_at IS NULL DESC,a.prepared_at DESC`, h.mapping, h.simulated, readable, v.Agoda == nil, files)
	v.History, err = collect(rows, err, pgx.RowToStructByPos[hostAction])
	if !h.simulated {
		grants := h.serviceGrants(*v)
		v.History = slices.DeleteFunc(v.History, func(a hostAction) bool {
			return (a.Feature == 29 || a.Feature == 30) && !slices.Contains(grants, b.OpReviews) ||
				a.Feature >= 31 && a.Feature <= 33 && !slices.Contains(grants, b.OpClaims)
		})
	}
	if err != nil {
		return err
	}
	rows, err = tx.Query(ctx, `SELECT substr(b.identity,6),b.arrival::text,b.departure::text,b.state FROM booking_sync_stays b
        WHERE b.connection_id=$1 AND b.unit_id=$2 AND b.kind='reservation.read' AND b.identity LIKE 'stay:%'
        AND EXISTS(SELECT FROM booking_current_sources e WHERE e.mapping_id=$3 AND e.stay_id=b.id AND e.kind='reservation.read')
        ORDER BY b.arrival DESC,b.id`, h.connection, h.unit, h.mapping)
	if err != nil {
		return err
	}
	v.Stays, err = pgx.CollectRows(rows, pgx.RowToStructByPos[hostStay])
	if err != nil {
		return err
	}
	if v.Rental != nil {
		v.Damage = map[string]channel.VrboDamage{}
		r := h.rental()
		for _, stay := range v.Stays {
			if d, ok := r.Damage[stay.Reference]; ok {
				v.Damage[stay.Reference] = d
			}
		}
	}
	if !h.simulated && len(readable) == 0 {
		v.Threads = []hostThread{}
		return nil
	}
	// Revisions order a single notice. When distinct notices share a
	// timestamp, surface a pending decision before an earlier inquiry.
	rows, err = tx.Query(ctx, `SELECT t.id,t.reply_until>now() AND coalesce(t.id=ANY($7::uuid[]),false),
		coalesce(t.id=ANY($8::uuid[]),false),t.external_id,t.reference,coalesce(b.state,''),coalesce((
		SELECT stage FROM (
            SELECT DISTINCT ON (m.external_id) n.details->>'Stage' AS stage, m.sent_at
            FROM booking_email_notices n JOIN guest_messages m ON m.id=n.guest_message_id
            WHERE m.thread_id=t.id AND ($4 OR t.id=ANY($9::uuid[]) AND m.id=ANY($6::uuid[]))
            ORDER BY m.external_id,m.revision DESC
        ) latest WHERE stage IS NOT NULL
        ORDER BY sent_at DESC, CASE stage WHEN 'request' THEN 2 WHEN 'pre-approval' THEN 1 ELSE 0 END DESC
        LIMIT 1),''),ARRAY(SELECT g.body FROM guest_messages g
        WHERE g.thread_id=t.id AND ($4 OR g.id=ANY($6::uuid[])) AND g.source IN ('email','api') ORDER BY g.sent_at,g.id)
        FROM guest_threads t LEFT JOIN booking_sync_stays b ON b.connection_id=t.connection_id AND b.unit_id=t.unit_id
        AND b.identity='stay:'||t.reference AND b.kind='reservation.read' AND EXISTS(
            SELECT FROM booking_current_sources e WHERE e.mapping_id=$3 AND e.stay_id=b.id AND e.kind='reservation.read')
        WHERE t.connection_id=$1 AND t.unit_id=$2 AND ($4 OR t.id=ANY($5::uuid[])) AND NOT t.purged AND NOT t.ambiguous AND t.retain_until>now()
        AND ($4 OR t.host_mapping=$3)
        ORDER BY t.external_id`, h.connection, h.unit, h.mapping, h.simulated, readable, messages, writable, files, email)
	v.Threads, err = collect(rows, err, pgx.RowToStructByPos[hostThread])
	return err
}

type hostThread struct {
	ID        string   `json:"id"`
	Writable  bool     `json:"writable,omitempty"`
	Files     bool     `json:"files,omitempty"`
	Thread    string   `json:"thread"`
	Reference string   `json:"reference"`
	State     string   `json:"state"`
	Stage     string   `json:"stage,omitempty"`
	Messages  []string `json:"messages"`
}

type hostStay struct {
	Reference string `json:"reference"`
	Arrival   string `json:"arrival"`
	Departure string `json:"departure"`
	State     string `json:"state"`
}
