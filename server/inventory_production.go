package main

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

// Deployment attestations for host dashboards without a room-level manual
// permission list. A calendar URL never supplies any of these permissions.
type nightlyGrant struct {
	Currency string        `json:"currency"`
	Manual   []b.Operation `json:"manual"`
	API      []b.Operation `json:"api"`
}

func (cfg bookingSourceConfig) bookingSupply(mapping string, op b.Operation) bool {
	a := cfg.BookingCom[mapping]
	access := cfg.Nightly[mapping]
	return a.Reservations() && a.Format == "ota-xml" && slices.Contains(a.Connections, "RATES_AVAILABILITY") &&
		slices.Contains(access.API, op) && slices.Contains(access.API, b.OpOperationStatus) &&
		slices.Contains(cfg.Approval.Scopes, op) && slices.Contains(cfg.Approval.Scopes, b.OpOperationStatus)
}

type nightlyPlan struct {
	ID        string `json:"id"`
	Currency  string `json:"currency"`
	Model     string `json:"model,omitempty"`
	Occupancy string `json:"occupancy,omitempty"`
	RoomType  string `json:"roomType,omitempty"`
}

func (p nightlyPlan) key() string {
	return strings.Join([]string{p.ID, p.Currency, p.Model, p.Occupancy, p.RoomType}, "/")
}

type nightlyField struct {
	Field     string      `json:"field"`
	Plan      nightlyPlan `json:"plan"`
	Read      bool        `json:"read"`
	Manual    bool        `json:"manual"`
	API       bool        `json:"api"`
	Verify    bool        `json:"verify"`
	Check     bool        `json:"check"`
	Proposed  string      `json:"proposed,omitempty"`
	Observed  string      `json:"observed,omitempty"`
	Confirmed string      `json:"confirmed,omitempty"`
	Latest    string      `json:"latest,omitempty"`
	Receipt   string      `json:"receipt,omitempty"`
	Pending   bool        `json:"pending"`
	Outcome   string      `json:"outcome,omitempty"`
	write     b.Operation
	feature   int
}

type nightlySupply struct {
	Restore   bool           `json:"restore,omitempty"`
	Listing   string         `json:"listing"`
	Room      string         `json:"room"`
	Dashboard string         `json:"dashboard"`
	Fields    []nightlyField `json:"fields"`
	scope     hostScope
	cfg       bookingSourceConfig
}

func (t inventoryTarget) supply(ctx context.Context, tx pgx.Tx, s inventorySnapshot) (nightlySupply, error) {
	var n nightlySupply
	h := hostScope{admin: t.Manager, connection: t.Connection, mapping: t.Mapping, property: t.Property, unit: t.Unit}
	if err := tx.QueryRow(ctx, `SELECT c.channel,c.external_id,l.listing_id,l.external_unit_id FROM booking_mappings m
        JOIN booking_listings l ON l.id=m.listing_key JOIN booking_connections c ON c.id=l.connection_id
        WHERE m.id=$1 AND l.review_property_id=$2 AND NOT c.simulated`, t.Mapping, t.Property).Scan(&h.account.Channel, &h.account.ExternalID, &h.listing, &h.room); err != nil {
		return n, err
	}
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_host_actions WHERE mapping_id=$1 AND night_field IS NOT NULL
        AND fields->>'arrival'=$2 AND checked_at IS NULL)`, h.mapping, s.Night).Scan(&n.Restore); err != nil {
		return n, err
	}
	h.profile, _ = channel.Lookup(h.account.Channel)
	cfg := bookingSource(h.admin, h.account)
	if !h.profile.Guided() || cfg.mappingProblem(h.listing, h.room, h.mapping, h.property, h.unit) != "" {
		return n, nil
	}
	n.scope, n.cfg, n.Listing, n.Room, n.Dashboard = h, cfg, h.listing, h.room, h.profile.Guide.Dashboard
	var v hostView
	if err := h.access(ctx, tx, &v); err != nil {
		return n, err
	}
	access := cfg.Nightly[h.mapping]
	var plans []nightlyPlan
	manual := access.Manual
	switch {
	case v.Room != nil:
		if v.Room.Capacity != 1 {
			return n, nil
		}
		for _, p := range v.Room.Plans {
			if channel.BookingID.MatchString(p.ID) && channel.BookingID.MatchString(p.Occupancy) {
				plans = append(plans, nightlyPlan{ID: p.ID, Currency: p.Currency, Occupancy: p.Occupancy})
			}
		}
	case v.Lodging != nil:
		manual = v.Lodging.Manual
		for _, p := range v.Lodging.Plans {
			if p.Valid() {
				plans = append(plans, nightlyPlan{ID: p.ID, Currency: p.Currency, Model: p.Model, Occupancy: p.Occupancy, RoomType: v.Lodging.Type})
			}
		}
	case v.Agoda != nil:
		manual = v.Agoda.Manual
		for _, p := range v.Agoda.Plans {
			plans = append(plans, nightlyPlan{ID: p.ID, Currency: p.Currency})
		}
	default:
		if v.Rental != nil {
			manual = v.Rental.Manual
		}
		plans = []nightlyPlan{{ID: "standard", Currency: access.Currency}}
	}
	connected := len(v.Methods[b.OpSync]) > 0
	allowed := func(op b.Operation) bool { return connected && slices.Contains(manual, op) }
	api := func(op b.Operation) bool {
		if v.Room != nil && !cfg.bookingSupply(h.mapping, op) {
			return false
		}
		return slices.Contains(v.Methods[op], b.OfficialAPI)
	}
	add := func(p nightlyPlan, key string, feature int, read, write b.Operation) {
		f := nightlyField{Field: key, Plan: p, feature: feature, write: write, Read: allowed(read), Manual: allowed(write), API: api(write) && api(b.OpOperationStatus)}
		if key == "remaining" {
			f.Read = false
			o := s.Observed[key]
			if s.Owned || s.Remaining == 1 && (s.SalesClosed || !o.Manual || o.Value != "0") || s.Remaining == 0 && o.Value == "0" {
				f.Manual, f.API = false, false
			}
		}
		n.Fields = append(n.Fields, f)
	}
	op := b.OpBlock
	if s.Remaining == 1 {
		op = b.OpRelease
	}
	add(nightlyPlan{}, "remaining", 14, b.OpAvailability, op)
	for i, p := range plans {
		if p.Currency != "USD" && p.Currency != "DOP" || slices.ContainsFunc(plans[:i], func(x nightlyPlan) bool { return x.key() == p.key() }) {
			continue
		}
		add(p, "rate", 15, b.OpRates, b.OpUpdateRates)
		add(p, "fee", 16, b.OpFees, b.OpUpdateFees)
		add(p, "minimum", 17, b.OpMinimumStay, b.OpUpdateMinimumStay)
		add(p, "closedToArrival", 17, b.OpRestrictions, b.OpUpdateRestrictions)
		add(p, "closedToDeparture", 17, b.OpRestrictions, b.OpUpdateRestrictions)
	}
	// The last proposal, observation and successful confirmation need not
	// be the same action. A negative readback preserves the prior receipt.
	rows, err := tx.Query(ctx, `SELECT id,night_field,fields->>'plan',fields->>'value',coalesce(observed_value,''),coalesce(outcome,''),coalesce(receipt,''),bridge_hash IS NOT NULL
        FROM booking_host_actions WHERE mapping_id=$1 AND night_field IS NOT NULL AND fields->>'arrival'=$2 ORDER BY prepared_at DESC,id`, h.mapping, s.Night)
	if err != nil {
		return n, err
	}
	defer rows.Close()
	n.Restore = false
	for rows.Next() {
		var id, key, plan, value, observed, outcome, receipt string
		var bridge bool
		if err = rows.Scan(&id, &key, &plan, &value, &observed, &outcome, &receipt, &bridge); err != nil {
			return n, err
		}
		found := false
		for i := range n.Fields {
			f := &n.Fields[i]
			if f.Field != key || f.Plan.key() != plan {
				continue
			}
			found = true
			if f.Latest == "" {
				f.Latest, f.Outcome, f.Pending, f.Check = id, outcome, outcome == "", bridge && api(b.OpOperationStatus)
				original := f.write
				if key == "remaining" {
					original = b.OpBlock
					if value == "1" {
						original = b.OpRelease
					}
				}
				f.Verify = allowed(original)
			}
			if f.Observed == "" && f.Read {
				f.Observed = observed
			}
			if f.Proposed == "" {
				f.Proposed = value
			}
			if f.Confirmed == "" && outcome == "verified" {
				f.Confirmed, f.Receipt = value, receipt
			}
		}
		if !found && outcome == "" {
			n.Restore = true
		}
	}
	return n, rows.Err()
}

// Only one field crosses the boundary per action. Money is integer minor
// units in the verified plan currency, including an explicit zero fee.
func (f nightlyField) validate(value string) error {
	switch f.Field {
	case "remaining":
		if value == "0" || value == "1" {
			return nil
		}
	case "rate", "fee":
		raw, ok := strings.CutPrefix(value, f.Plan.Currency+" ")
		amount, err := strconv.ParseInt(raw, 10, 64)
		if ok && err == nil && strconv.FormatInt(amount, 10) == raw && amount >= 0 && amount <= 999999999999 && (amount > 0 || f.Field == "fee") {
			return nil
		}
	case "minimum":
		if count, err := strconv.Atoi(value); err == nil && count >= 1 && count <= 365 && strconv.Itoa(count) == value {
			return nil
		}
	case "closedToArrival", "closedToDeparture":
		if value == "true" || value == "false" {
			return nil
		}
	}
	return invalidBooking("Check the selected field, amount, currency and rate plan.")
}

func (n nightlySupply) change(ctx context.Context, tx pgx.Tx, s inventorySnapshot, in inventoryChange, deliver bool) (bool, error) {
	for _, f := range n.Fields {
		if f.Plan == in.Plan && f.Field == in.Field && validID(in.ID) {
			return n.apply(ctx, tx, s, in, f, deliver)
		}
	}
	return false, workConflict("Check the current listing, plan, field and operation.")
}

func (n nightlySupply) apply(ctx context.Context, tx pgx.Tx, s inventorySnapshot, in inventoryChange, f nightlyField, deliver bool) (bool, error) {
	h := n.scope
	if deliver || in.Action == "check" {
		return false, n.deliver(ctx, tx, s, in, f, deliver)
	}
	if in.Action == "readback" {
		if !f.Pending || !f.Verify || f.Latest != in.ID || !bookingText(in.Evidence) || in.Listing != h.listing || in.Room != h.room {
			return false, workConflict("Verify the original action, listing, room and provider receipt.")
		}
		if err := f.validate(in.Value); err != nil {
			return false, err
		}
		outcome := "unchanged"
		if in.Value == f.Proposed {
			outcome = "verified"
		}
		return false, n.finish(ctx, tx, s, in.ID, f.Field, in.Value, in.Evidence, outcome)
	}
	if f.Pending || in.Latest != f.Latest || in.Revision != s.Revision {
		return false, workConflict("Check the outstanding action and refresh this field first.")
	}
	if err := f.validate(in.Value); err != nil {
		return false, err
	}
	if in.Action == "observe" {
		if !f.Read || !bookingText(in.Evidence) || in.Listing != h.listing || in.Room != h.room {
			return false, workConflict("Check the observation permission, listing and receipt.")
		}
	} else if in.Action == "manual" && !f.Manual || in.Action == "dispatch" && !f.API {
		return false, workConflict("This operation is unavailable. Check the permission for this field.")
	}
	if f.Field == "remaining" && in.Value != strconv.Itoa(s.Remaining) {
		return false, workConflict("Availability changed. Check all holds before continuing.")
	}
	// The older host guide may already have a multi-night action in flight.
	var pending bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_host_actions WHERE mapping_id=$1 AND feature=$2
        AND night_field IS NULL AND started_at IS NOT NULL AND checked_at IS NULL)`, h.mapping, f.feature).Scan(&pending); err != nil {
		return false, err
	}
	if pending {
		return false, workConflict("Check the outstanding host guide action first.")
	}
	day, _ := time.Parse(time.DateOnly, s.Night)
	if f.Field == "rate" {
		if err := h.checkPlanPending(ctx, tx, f.Plan.ID, s.Night, day.AddDate(0, 0, 1).Format(time.DateOnly)); err != nil {
			return false, err
		}
	}
	fields := map[string]string{"arrival": s.Night, "departure": day.AddDate(0, 0, 1).Format(time.DateOnly), "plan": f.Plan.key(), "ratePlan": f.Plan.ID, "value": in.Value, "operation": string(f.write)}
	var endpoint, hash []byte
	if in.Action == "dispatch" {
		endpoint = tokenHash(n.cfg.APIURL)
		hash = n.write(in.ID, f, fields).Hash()
	}
	if in.Action == "observe" {
		fields["value"] = ""
	}
	tag, err := tx.Exec(ctx, `INSERT INTO booking_host_actions(id,mapping_id,actor,feature,fields,night_field,started_at,bridge_hash,request_hash)
        VALUES($1,$2,$3,$4,$5,$6,clock_timestamp(),$7,$8) ON CONFLICT DO NOTHING`, in.ID, h.mapping, h.admin, f.feature, fields, f.Field, endpoint, hash)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() != 1 {
		return false, workConflict("This operation already exists. Refresh before continuing.")
	}
	if in.Action == "observe" {
		return false, n.finish(ctx, tx, s, in.ID, f.Field, in.Value, in.Evidence, "unchanged")
	}
	return in.Action == "dispatch", nil
}
