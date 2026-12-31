package main

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

type listingCommand struct {
	Action    string           `json:"action"`
	Revision  int64            `json:"revision"`
	Content   b.ListingContent `json:"content"`
	UnitID    string           `json:"unitId"`
	Operation string           `json:"operation"`
	Receipt   string           `json:"receipt"`
	Listing   string           `json:"listingId"`
	Room      string           `json:"externalUnitId"`
	State     string           `json:"state"`
	Checked   bool             `json:"checked"`
	// A choice is valid only for the latest exact value read on the channel.
	Observed map[string]string `json:"observed"`
	Choices  map[string]string `json:"choices"`
}

type listingEditor struct {
	b.ListingRevision
	Shared      *b.ListingContent `json:"shared,omitempty"`
	Source      map[string]string `json:"source"`
	Problems    map[string]string `json:"problems"`
	Allowed     []string          `json:"allowed"`
	Future      int               `json:"future"`
	Warning     string            `json:"warning,omitempty"`
	scope       hostScope
	target, key string
}

func (a *app) propertyListing(w http.ResponseWriter, r *http.Request, u user) {
	w.Header().Set("Cache-Control", "private, no-store")
	q := r.URL.Query()
	v := listingEditor{scope: hostScope{admin: u.ID, property: q.Get("propertyId")}, target: q.Get("target")}
	if u.Role != "manager" || r.Header.Get("X-Reve-Profile") != u.ID || !validID(v.scope.property) {
		missing(w)
		return
	}
	var in listingCommand
	post := r.Method == http.MethodPost
	// Direct drafts can contain four 4 KB translations and their original
	// text for each supported language. Other channels retain their limit.
	limit := int64(64 << 10)
	if v.target == "native" || v.target == "direct" {
		limit = 1 << 20
	}
	if post && !readJSONLimit(w, r, &in, limit) {
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		props, err := bookingProperties(ctx, tx, u.ID)
		if err != nil {
			return err
		}
		if !slices.Contains(props, v.scope.property) {
			return pgx.ErrNoRows
		}
		// Serialize first saves as well as competing updates to the same draft.
		if post {
			if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", "listing:"+v.scope.property); err != nil {
				return err
			}
		}
		if err = v.load(ctx, tx, props); err != nil {
			return err
		}
		if post {
			if in.Revision != v.Revision {
				return workConflict("The draft changed. Compare the latest revision before saving.")
			}
			if err = v.change(ctx, tx, props, in); err != nil {
				return err
			}
			if err = v.record(ctx, tx, in.Action); err != nil {
				return err
			}
		}
		v.Problems = v.validate()
		return nil
	})
	writeRecord(w, v, err)
}

func (v *listingEditor) load(ctx context.Context, tx pgx.Tx, props []string) error {
	h := &v.scope
	v.Verified = "unknown"
	v.Content = b.ListingContent{Fields: map[string]string{}, Photos: []string{}}
	v.Source = map[string]string{}
	v.Allowed = []string{}
	err := tx.QueryRow(ctx, `SELECT snapshot FROM booking_listing_heads WHERE admin_id=$1 AND property_id=$2 AND target=$3`, h.admin, h.property, v.target).Scan(&v.ListingRevision)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if v.target == "shared" {
		return nil
	}
	var shared b.ListingContent
	err = tx.QueryRow(ctx, `SELECT snapshot->'content' FROM booking_listing_heads WHERE admin_id=$1 AND property_id=$2 AND target='shared'`, h.admin, h.property).Scan(&shared)
	if err == nil {
		v.Shared = &shared
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}

	switch {
	case v.target == "direct" || v.target == "native":
		h.account = b.BookingAccount{Channel: b.Direct, ExternalID: directHandle(h.property, v.target == "native")}
		h.simulated = v.target == "direct"
		err = tx.QueryRow(ctx, `SELECT c.id FROM booking_connections c WHERE `+localBookingConnection+` AND c.channel='direct' AND c.external_id=$3 AND c.simulated=$4 FOR UPDATE`, h.admin, props, h.account.ExternalID, h.simulated).Scan(&h.connection)
		v.Allowed = []string{"publish", "edit", "pause", "resume", "unlist"}
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
	case strings.HasPrefix(v.target, "new."):
		parts := strings.Split(v.target, ".")
		if len(parts) != 3 || !validID(parts[1]) || !validID(parts[2]) || strings.ToLower(v.target) != v.target {
			return pgx.ErrNoRows
		}
		h.connection, h.unit = parts[1], parts[2]
		v.UnitID = h.unit
		err = tx.QueryRow(ctx, `SELECT c.channel,c.external_id,c.simulated FROM booking_connections c JOIN booking_units u ON u.simulated=c.simulated
			WHERE `+managedBookingConnection+` AND c.id=$3 AND c.channel<>'direct' AND u.id=$4 AND u.property_id=$5 FOR UPDATE OF c,u`, h.admin, props, h.connection, h.unit, h.property).Scan(&h.account.Channel, &h.account.ExternalID, &h.simulated)
		if err != nil {
			return err
		}
		return v.permissions(ctx, tx)
	case validID(v.target) && strings.ToLower(v.target) == v.target:
		h.mapping = v.target
	default:
		return pgx.ErrNoRows
	}
	var title string
	var amenities []string
	err = tx.QueryRow(ctx, `SELECT c.id,c.channel,c.external_id,c.simulated,l.id,l.listing_id,l.external_unit_id,m.id,u.id,l.sales_state,l.title,l.amenities
		FROM booking_connections c JOIN booking_listings l ON l.connection_id=c.id
		JOIN booking_mappings m ON m.listing_key=l.id JOIN booking_units u ON u.id=m.unit_id
		WHERE `+managedBookingConnection+` AND l.state='confirmed' AND m.ended_at IS NULL AND u.property_id=$3 AND l.review_property_id=$3
		AND CASE WHEN $4 IN ('direct','native') THEN c.id::text=$5 AND c.channel='direct' ELSE m.id::text=$4 AND c.channel<>'direct' END
		FOR UPDATE OF c,u`, h.admin, props, h.property, v.target, h.connection).Scan(&h.connection, &h.account.Channel, &h.account.ExternalID, &h.simulated, &v.key, &h.listing, &h.room, &h.mapping, &h.unit, &v.Verified, &title, &amenities)
	if err != nil {
		return err
	}
	v.UnitID, v.ListingID, v.ExternalUnitID = h.unit, h.listing, h.room
	err = tx.QueryRow(ctx, `SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1 AND unit_id=$2
		AND kind='reservation.read' AND state IN ('confirmed','active') AND departure>=current_date`, h.connection, h.unit).Scan(&v.Future)
	if err != nil {
		return err
	}
	if h.account.Channel == b.Direct {
		if !h.simulated {
			if !directSales(h.admin, h.property, h.unit) {
				v.Warning = "Direct sales approval revoked. Existing stays and messages remain available."
				v.Allowed = []string{"pause", "unlist"}
			}
			return nil
		}
		var active bool
		if err = tx.QueryRow(ctx, "SELECT simulator FROM booking_policy WHERE connection_id=$1 AND property_id=$2", h.connection, h.property).Scan(&active); err != nil {
			return err
		}
		if !active {
			v.Warning = "The simulator is off. Restore Direct access under Routing and costs before opening sales."
			v.Allowed = []string{"pause", "unlist"}
		}
		return nil
	}
	v.Source = map[string]string{"title": title, "amenities": strings.Join(amenities, ", ")}
	if v.Baseline == nil {
		v.Baseline = maps.Clone(v.Source)
	}
	return v.permissions(ctx, tx)
}

// A free read never authorizes a write. The checklist records a human
// handoff only. Re-evaluate enrollment and manual scopes again on readback.
func (v *listingEditor) permissions(ctx context.Context, tx pgx.Tx) error {
	h := v.scope
	cfg := bookingSource(h.admin, h.account)
	v.Warning = "Check the account connection and manual permissions. Drafts can still be saved."
	if h.mapping == "" || h.simulated {
		connected := false
		for _, m := range []b.ConnectionMethod{b.Calendar, b.Email, b.OfficialAPI} {
			err := requireBookingMethod(ctx, tx, h.connection, m, b.OpSync)
			if err == nil {
				connected = true
				break
			}
			var denied *b.CapabilityError
			if !errors.Is(err, pgx.ErrNoRows) && !errors.As(err, &denied) {
				return err
			}
		}
		if !connected {
			return nil
		}
		if h.mapping == "" {
			if !h.simulated && cfg.ListingCreation[h.unit] != h.property {
				return nil
			}
			var exists bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_listings l JOIN booking_mappings m ON m.listing_key=l.id
				WHERE l.connection_id=$1 AND m.unit_id=$2 AND m.ended_at IS NULL)`, h.connection, h.unit).Scan(&exists); err != nil {
				return err
			}
			if exists && v.Requested == "" {
				v.Warning = "This unit already has an assignment. Open its mapped listing."
				return nil
			}
			v.Allowed = []string{"create"}
			v.Warning = ""
			return nil
		}
	}
	var manual []b.Operation
	restricted := false
	if !h.simulated {
		if cfg.mappingProblem(h.listing, h.room, h.mapping, h.property, h.unit) != "" {
			return pgx.ErrNoRows
		}
		guide := hostView{}
		switch h.account.Channel {
		case b.Vrbo:
			r := h.rental()
			guide.Rental = &rentalView{Owner: r.Owner != "", Calendar: r.Calendar, Inbox: r.Inbox}
			manual, restricted = r.Manual, true
		case b.Expedia:
			a := cfg.lodging(h.mapping, h.listing, h.room)
			guide.Lodging = &a
			manual, restricted = a.Manual, true
		case b.Agoda:
			a := cfg.agodaRoom(h.mapping, h.listing, h.room)
			if a.Room == "" {
				return nil
			}
			guide.Agoda = &agodaView{access: a}
			manual, restricted = a.Manual, true
		}
		if err := h.permissions(ctx, tx, &guide); err != nil {
			return err
		}
		if len(guide.Methods[b.OpSync]) == 0 {
			return nil
		}
	}
	for _, action := range []string{"publish", "edit", "pause", "resume", "unlist"} {
		if restricted && (!slices.Contains(manual, b.Operation("listing."+action)) ||
			(action == "publish" || action == "edit") && !slices.Contains(manual, "listing.populate") ||
			action == "edit" && !slices.Contains(manual, b.OpListings)) {
			continue
		}
		v.Allowed = append(v.Allowed, action)
	}
	if len(v.Allowed) > 0 {
		v.Warning = ""
	}
	return nil
}

var listingFields = []string{"title", "description", "location", "capacity", "amenities", "policies", "nightly", "currency", "ratePlan"}

func (v listingEditor) validate() map[string]string {
	f := v.Content.Fields
	problems := map[string]string{}
	for _, key := range listingFields {
		if key != "ratePlan" && !guestText(f[key]) {
			problems[key] = "Required before publication."
		}
	}
	if !bookingText(f["title"]) {
		problems["title"] = "Enter a title up to 160 bytes."
	}
	n, _ := strconv.Atoi(f["capacity"])
	if n < 1 || n > 10 {
		problems["capacity"] = "Choose 1 to 10 guests."
	}
	if amount, err := b.Money(f["nightly"]); err != nil || amount < 1 || amount > 9999999999 {
		problems["nightly"] = "Use a positive nightly price with up to two decimals."
	}
	if f["currency"] != "USD" && f["currency"] != "DOP" {
		problems["currency"] = "Choose USD or DOP."
	}
	if v.target == "native" && !directSales(v.scope.admin, v.scope.property, v.UnitID) {
		problems["unitId"] = "Choose a production unit with operator approval."
	}
	if len(v.Content.Photos) == 0 {
		problems["photos"] = "Add a photo approved for publication."
	}
	h := v.scope
	if h.mapping != "" && h.account.Channel != b.Direct {
		cfg := bookingSource(h.admin, h.account)
		plan := f["ratePlan"]
		ok := channel.BookingID.MatchString(plan)
		switch h.account.Channel {
		case b.BookingCom:
			room := cfg.roomAccess(h.mapping, h.listing, h.room)
			if len(room.Plans) > 0 {
				ok = slices.ContainsFunc(room.Plans, func(p channel.RatePlan) bool { return p.ID == plan && p.Currency == f["currency"] })
			}
		case b.Expedia:
			if !h.simulated {
				ok = slices.ContainsFunc(cfg.lodging(h.mapping, h.listing, h.room).Plans, func(p channel.ExpediaPlan) bool { return p.Valid() && p.ID == plan && p.Currency == f["currency"] })
			}
		case b.Agoda:
			if !h.simulated {
				ok = slices.ContainsFunc(cfg.agodaRoom(h.mapping, h.listing, h.room).Plans, func(p channel.AgodaPlan) bool { return p.ID == plan && p.Currency == f["currency"] })
			}
		default:
			return problems
		}
		if !ok {
			problems["ratePlan"] = "Check the room plan and currency for this channel."
		}
	}
	return problems
}
