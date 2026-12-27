package main

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

type inventoryMoney struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

// Nil fields in an edit leave the previous value untouched. False and zero
// are explicit instructions to remove a restriction or fee.
type inventorySettings struct {
	Rate        *inventoryMoney `json:"rate,omitempty"`
	Fee         *inventoryMoney `json:"fee,omitempty"`
	Minimum     *int            `json:"minimum,omitempty"`
	Arrival     *bool           `json:"closedToArrival,omitempty"`
	Departure   *bool           `json:"closedToDeparture,omitempty"`
	Hold        *bool           `json:"hold,omitempty"`
	Maintenance *bool           `json:"maintenance,omitempty"`
}

func (s inventorySettings) validate() error {
	if s == (inventorySettings{}) {
		return invalidBooking("Select a night and a field to change.")
	}
	for _, v := range []*inventoryMoney{s.Rate, s.Fee} {
		if v != nil && (v.Currency != "USD" && v.Currency != "DOP" || v.Amount < 0 || v.Amount > 999999999999) {
			return invalidBooking("Use USD or DOP and up to 12 digits in minor units.")
		}
	}
	if s.Rate != nil && s.Rate.Amount == 0 || s.Minimum != nil && (*s.Minimum < 1 || *s.Minimum > 365) {
		return invalidBooking("Choose a positive rate and a minimum stay of 1 to 365 nights.")
	}
	return nil
}

type inventoryNight struct {
	Night          string             `json:"night"`
	Revision       int64              `json:"revision"`
	Settings       inventorySettings  `json:"settings"`
	Bookings       int                `json:"bookings"`
	Blocks         int                `json:"blocks"`
	Remaining      int                `json:"remaining"`
	Conflict       bool               `json:"conflict"`
	AvailableUnits int                `json:"availableUnits"`
	Channels       []inventoryChannel `json:"channels"`
	Protection     []string           `json:"protection,omitempty"`
}

type inventoryChannel struct {
	Native   bool             `json:"native,omitempty"`
	Supply   *nightlySupply   `json:"supply,omitempty"`
	Mapping  string           `json:"mappingId"`
	Name     string           `json:"name"`
	Unrouted bool             `json:"unrouted,omitempty"`
	Fields   []inventoryField `json:"fields"`
}

type inventoryField struct {
	Closure      string     `json:"closure,omitempty"`
	Verification string     `json:"verification,omitempty"`
	Key          string     `json:"field"`
	Desired      string     `json:"desired"`
	Observed     string     `json:"observed,omitempty"`
	Revision     int64      `json:"revision,omitempty"`
	At           *time.Time `json:"at,omitempty"`
	Status       string     `json:"status"`
	Reason       string     `json:"reason,omitempty"`
	Decision     string     `json:"decision,omitempty"`
	ReadReason   string     `json:"readReason,omitempty"`
}

type inventoryTarget struct {
	Manager, Property, Connection, Unit, Mapping, Name string
	Production, Native                                 bool
}

const inventoryTargets = `SELECT c.manager_id,u.property_id,c.id,u.id,m.id,
    c.channel||' · '||c.external_id||' · '||l.title||' · '||l.unit_name,NOT c.simulated,c.direct_quote_key IS NOT NULL
    FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key
    JOIN booking_connections c ON c.id=l.connection_id
    JOIN booking_units u ON u.id=m.unit_id
    WHERE m.ended_at IS NULL AND l.state='confirmed'`

// Lock in the same order as reservation writes. The mapping, route, unit
// inventory and any decision stay consistent through the mock receipt.
func (t inventoryTarget) lock(ctx context.Context, tx pgx.Tx) (bookingPolicy, error) {
	p := bookingPolicy{admin: t.Manager, connection: t.Connection, property: t.Property}
	if !t.Production || t.Native {
		var err error
		p, err = loadBookingPolicy(ctx, tx, t.Manager, t.Connection, t.Property)
		if err != nil {
			return p, err
		}
	}
	err := tx.QueryRow(ctx, `SELECT u.id FROM booking_units u JOIN booking_mappings m ON m.unit_id=u.id
        JOIN booking_listings l ON l.id=m.listing_key
        WHERE m.id=$1 AND m.ended_at IS NULL AND u.id=$2 AND u.property_id=$3
        AND l.connection_id=$4 AND l.state='confirmed' FOR UPDATE OF u`, t.Mapping, t.Unit, t.Property, t.Connection).Scan(&t.Unit)
	return p, err
}

type inventoryCommand struct {
	Mapping  string `json:"mappingId"`
	Night    string `json:"night"`
	Field    string `json:"field"`
	Value    string `json:"value"`
	Source   string `json:"source"`
	Revision int64  `json:"revision"`
}

type inventoryDifference struct {
	inventoryField
	Command   inventoryCommand
	Operation b.Operation
}

type inventoryObservation struct {
	Manual   bool      `json:"manual"`
	Managed  bool      `json:"managed"`
	Value    string    `json:"value"`
	Revision int64     `json:"revision"`
	At       time.Time `json:"at"`
}

type inventoryDecision struct {
	ID       string           `json:"id"`
	Request  inventoryCommand `json:"request"`
	Revision int64            `json:"revision"`
	Outcome  string           `json:"outcome"`
	Reason   string           `json:"reason"`
	Today    bool             `json:"today"`
}

type inventorySnapshot struct {
	inventoryNight
	Source      string
	Owned       bool
	Unrouted    bool
	SalesClosed bool
	Uncertain   string
	Retries     map[string]string
	Observed    map[string]inventoryObservation
	Decisions   map[string]inventoryDecision
}

// Use local dates throughout. An imported stay already occupies the originating
// listing. On the same account a second listing still needs its own closure.
func (t inventoryTarget) snapshot(ctx context.Context, tx pgx.Tx, day string) (inventorySnapshot, error) {
	var s inventorySnapshot
	var guarded bool
	s.Night = day
	err := tx.QueryRow(ctx, `SELECT COALESCE(n.revision,0),COALESCE(n.settings,'{}'),
        holds.bookings,holds.blocks,COALESCE(holds.source,''),COALESCE(holds.owned,false),COALESCE(holds.unrouted,false),
        (SELECT jsonb_object_agg(field,operation_id) FROM booking_inventory_retries WHERE mapping_id=$3 AND night=$2),
        (SELECT jsonb_object_agg(field,jsonb_build_object('value',value,'revision',revision,'at',observed_at,'managed',operation_id IS NOT NULL,'manual',verification_id IS NOT NULL))
            FROM booking_inventory_observations WHERE mapping_id=$3 AND night=$2),
        (SELECT jsonb_object_agg(field,d) FROM (
            SELECT DISTINCT ON (request->>'field') request->>'field' field,id,request,revision,outcome,reason,
                created_at>=date_trunc('day',now(),'UTC') today
            FROM booking_proposals WHERE workflow='inventory' AND request->>'mappingId'=$3::uuid::text
                AND request->>'night'=$2::date::text ORDER BY request->>'field',created_at DESC) d),
        EXISTS(SELECT FROM booking_guarded_dates WHERE unit_id=$1 AND arrival<=$2 AND departure>$2),
        EXISTS(SELECT FROM booking_listings l JOIN booking_mappings m ON m.listing_key=l.id
            WHERE m.id=$3 AND l.sales_state IN ('paused','unlisted','draft')),
        COALESCE((SELECT d.id::text FROM booking_inventory_deliveries d LEFT JOIN booking_inventory_observations o
            ON o.mapping_id=d.mapping_id AND o.night=d.night AND o.field='remaining' WHERE d.mapping_id=$3 AND d.night=$2
            AND (d.outcome='pending' OR (d.id,d.value) IS DISTINCT FROM (o.operation_id,o.value))),'')
        FROM (SELECT count(*) FILTER(WHERE s.kind='reservation.read') bookings,
            count(*) FILTER(WHERE s.kind='availability.read') blocks,
            string_agg(s.id||'/'||s.revision,',' ORDER BY s.id) source,
            bool_or(s.connection_id=$4 AND origin.here) owned,
            bool_or(s.connection_id=$4 AND origin.here IS NULL) unrouted
            FROM booking_calendar_stays s LEFT JOIN LATERAL (
                SELECT bool_or(r.mapping_id=$3) here
                FROM booking_sync_events e JOIN booking_streams b ON b.id=e.stream_id
                JOIN booking_record_routes r ON r.connection_id=b.connection_id AND r.kind=b.kind AND r.method=b.method AND r.external_id=e.record_key
                WHERE e.stay_id=s.id
            ) origin ON true WHERE s.unit_id=$1 AND s.arrival<=$2 AND s.departure>$2
                AND s.state NOT IN ('cancelled','no_show')) holds
        LEFT JOIN booking_inventory_nights n ON n.unit_id=$1 AND n.night=$2`, t.Unit, day, t.Mapping, t.Connection).
		Scan(&s.Revision, &s.Settings, &s.Bookings, &s.Blocks, &s.Source, &s.Owned, &s.Unrouted, &s.Retries, &s.Observed, &s.Decisions, &guarded, &s.SalesClosed, &s.Uncertain)
	if err != nil {
		return s, err
	}
	for _, flag := range []*bool{s.Settings.Hold, s.Settings.Maintenance} {
		if flag != nil && *flag {
			s.Blocks++
		}
	}
	if guarded && s.Blocks+s.Bookings == 0 {
		s.Blocks++
	}
	s.Remaining = max(0, 1-s.Bookings-s.Blocks)
	s.Conflict = s.Bookings+s.Blocks > 1
	return s, nil
}

func (s inventorySnapshot) differences(p bookingPolicy, mapping string) []inventoryDifference {
	var result []inventoryDifference
	add := func(key, value string, read, write b.Operation) {
		d := inventoryDifference{Operation: write, Command: inventoryCommand{Mapping: mapping, Night: s.Night, Field: key, Value: value, Source: "unit", Revision: s.Revision}}
		d.Key, d.Desired = key, value
		observed, known := s.Observed[key]
		decision := s.Decisions[key]
		r := p.Routes[write]
		if p.Routes[read].Effective == b.Simulation {
			if known {
				d.Observed, d.Revision, d.At = observed.Value, observed.Revision, &observed.At
			}
		} else {
			d.ReadReason = "Select the simulator for " + string(read) + " to read the mock channel."
		}
		// A change to another field must not re-propose an unchanged
		// decision. The latest decision for this field still owns its ID.
		if key != "remaining" && decision.Request.Value == value && decision.Request.Source == d.Command.Source {
			d.Command.Revision = decision.Request.Revision
		}
		if key == "remaining" && s.Source != "" {
			d.Command.Source = s.Source
		}
		switch {
		case value == "":
			if d.Observed == "" {
				return
			}
			d.Status, d.Reason = "channel_only", "No local value set."
		case key == "remaining" && s.Uncertain != "":
			d.Status, d.Reason, d.Decision = "pending", "Check the original operation. A replacement write is unsafe.", s.Uncertain
		case key == "remaining" && s.SalesClosed && value == "1":
			d.Status, d.Reason = "source", "Sales are closed for this listing. Keep the channel closed."
		case p.Native || key == "remaining" && p.direct():
			d.ReadReason = ""
			d.Status, d.Reason = "source", "Direct Reve uses this unit’s inventory."
		case key == "remaining" && s.Owned:
			d.Status = "source"
			d.Reason = "This listing already holds the night."
		case key == "remaining" && observed.Manual && observed.Value == "0" && value == "0":
			d.Status, d.Reason = "confirmed", "An Admin verified the closure on the channel."
		case key == "remaining" && observed.Manual && observed.Value == "0" && !observed.Managed && value == "1":
			d.Status, d.Reason = "conflict", "Verify all remaining holds and reopen this manually closed night on the channel."
		case key == "remaining" && known && observed.Value == "0" && !observed.Managed && d.Observed == "":
			// A write-only grant cannot turn an independent closure into
			// one we own, even when our desired value is also closed.
			d.Status, d.Reason = "unsynchronized", "Verify availability access and the origin of this night before changing it."
		case key == "remaining" && value == "1" && known && observed.Value == "0" && !observed.Managed:
			d.Status, d.Reason = "conflict", "Another channel closure remains. Review its origin before reopening."
		case known && observed.Value == value && (observed.Managed || observed.Manual || d.Observed != ""):
			d.Status = "confirmed"
		case key == "remaining" && value == "1" && !known:
			d.Status = "free"
			d.Reason = "No Reve closure to release."
		case p.connection != "" && len(p.Choices) == 0:
			d.Status, d.Reason = "unsynchronized", "Verify availability directly on the production channel."
		case !p.Simulator:
			d.Status, d.Reason = "unsynchronized", "Calendar feeds carry occupancy only. Enable the simulator for channel writes."
		case r.Effective != b.Simulation:
			d.Status, d.Reason = "unsynchronized", string(write)+" · "+r.Reason
		case decision.Revision == p.Revision && decision.Request == d.Command && decision.Outcome != "confirmed" && (decision.Outcome != "escalated" || decision.Today):
			d.Status, d.Reason, d.Decision = decision.Outcome, decision.Reason, decision.ID
		default:
			d.Status = "queued"
			if s.Retries[key] != "" {
				d.Reason = "The last attempt failed. Sync again or wait for automatic retry."
			}
		}
		if key == "remaining" && value == "0" {
			switch d.Status {
			case "confirmed", "source":
				d.Closure = "verified"
			case "unsynchronized", "observed":
				d.Closure = "unsupported"
			case "escalated", "declined":
				d.Closure = "failed"
			default:
				d.Closure = "pending"
			}
			if s.Retries[key] != "" && d.Status == "queued" {
				d.Closure = "failed"
			}
			if d.Closure != "verified" && !(observed.Value == "0" && !observed.Managed && !observed.Manual) {
				d.Verification = fmt.Sprintf("%x", tokenHash(fmt.Sprintf("%v/%s/%s", d.Command, d.Decision, s.Retries[key])))
			}
		}
		result = append(result, d)
	}
	op := b.OpBlock
	if s.Remaining == 1 {
		op = b.OpRelease
	}
	add("remaining", strconv.Itoa(s.Remaining), b.OpAvailability, op)
	if v := s.Settings.Rate; v != nil {
		add("rate", fmt.Sprintf("%s %d", v.Currency, v.Amount), b.OpRates, b.OpUpdateRates)
	} else {
		add("rate", "", b.OpRates, b.OpUpdateRates)
	}
	if v := s.Settings.Fee; v != nil {
		add("fee", fmt.Sprintf("%s %d", v.Currency, v.Amount), b.OpFees, b.OpUpdateFees)
	} else {
		add("fee", "", b.OpFees, b.OpUpdateFees)
	}
	if v := s.Settings.Minimum; v != nil {
		add("minimum", strconv.Itoa(*v), b.OpMinimumStay, b.OpUpdateMinimumStay)
	} else {
		add("minimum", "", b.OpMinimumStay, b.OpUpdateMinimumStay)
	}
	if v := s.Settings.Arrival; v != nil {
		add("closedToArrival", strconv.FormatBool(*v), b.OpRestrictions, b.OpUpdateRestrictions)
	} else {
		add("closedToArrival", "", b.OpRestrictions, b.OpUpdateRestrictions)
	}
	if v := s.Settings.Departure; v != nil {
		add("closedToDeparture", strconv.FormatBool(*v), b.OpRestrictions, b.OpUpdateRestrictions)
	} else {
		add("closedToDeparture", "", b.OpRestrictions, b.OpUpdateRestrictions)
	}
	return result
}
