package main

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

type providerCalendar struct {
	Connection string `json:"connection"`
	Provider   string `json:"provider"`
	Key        string `json:"key"`
	Unit       string `json:"unitId"`
	Property   string `json:"propertyId"`
	Listing    string `json:"listingId"`
	Room       string `json:"externalUnitId"`
	Label      string `json:"label"`
}
type reservationCalendar struct {
	Providers []providerCalendar    `json:"providers,omitempty"`
	Name      string                `json:"name"`
	Units     []reservationUnit     `json:"units"`
	Stays     []calendarStay        `json:"stays"`
	Admin     bool                  `json:"admin"`
	Accounts  []reservationAccount  `json:"accounts,omitempty"`
	Inquiries []calendarInquiry     `json:"inquiries,omitempty"`
	Decisions []reservationDecision `json:"decisions,omitempty"`
}

type reservationUnit struct {
	Production bool   `json:"production"`
	ID         string `json:"id"`
	Name       string `json:"name"`
}

type reservationAccount struct {
	Native    bool                         `json:"native,omitempty"`
	ID        string                       `json:"id"`
	Name      string                       `json:"name"`
	Units     []string                     `json:"units"`
	Simulator bool                         `json:"simulator"`
	Direct    bool                         `json:"direct,omitempty"`
	Routes    map[b.Operation]bookingRoute `json:"routes"`
}

type calendarStay struct {
	ID           string          `json:"id"`
	UnitID       string          `json:"unitId"`
	Channel      string          `json:"channel"`
	Kind         string          `json:"kind"`
	State        string          `json:"state"`
	Revision     int64           `json:"revision"`
	Arrival      string          `json:"arrival"`
	Departure    string          `json:"departure"`
	Upcoming     bool            `json:"upcoming"`
	Conflict     bool            `json:"conflict"`
	ConnectionID *string         `json:"connectionId,omitempty"`
	Reference    *string         `json:"reference,omitempty"`
	History      json.RawMessage `json:"history"`
}

type calendarInquiry struct {
	Direct *struct {
		Guests   int    `json:"guests"`
		Amount   int64  `json:"amount"`
		Currency string `json:"currency"`
	} `json:"direct,omitempty"`
	Conversation *string         `json:"conversation,omitempty"`
	ID           string          `json:"id"`
	ConnectionID string          `json:"connectionId"`
	UnitID       string          `json:"unitId"`
	Reference    string          `json:"reference"`
	Thread       string          `json:"thread"`
	Guest        string          `json:"guest"`
	Arrival      string          `json:"arrival"`
	Departure    string          `json:"departure"`
	State        string          `json:"state"`
	Revision     int64           `json:"revision"`
	ExpiresAt    *time.Time      `json:"expiresAt,omitempty"`
	StayID       *string         `json:"stayId,omitempty"`
	History      json.RawMessage `json:"history"`
}

type reservationDecision struct {
	ID           string             `json:"id"`
	ConnectionID string             `json:"connectionId"`
	Request      reservationCommand `json:"request"`
	Outcome      string             `json:"outcome"`
	Reason       string             `json:"reason"`
}

func (a *app) reservations(w http.ResponseWriter, r *http.Request, u user) {
	w.Header().Set("Cache-Control", "private, no-store")
	mutate := r.Method == http.MethodPost
	if u.Role != "manager" && (mutate || u.Role != "owner") {
		writeError(w, http.StatusForbidden, "This profile cannot perform that reservation action.")
		return
	}
	if r.Header.Get("X-Reve-Profile") != u.ID {
		writeError(w, http.StatusConflict, "Reload your current workspace.")
		return
	}
	property, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	var in reservationChange
	if mutate && !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	view := reservationCalendar{Admin: u.Role == "manager"}
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		if mutate {
			return in.apply(ctx, tx, u.ID, property)
		}
		return view.load(ctx, tx, u.ID, property)
	})
	if mutate {
		writeRecord(w, map[string]bool{"saved": true}, err)
	} else {
		writeRecord(w, view, err)
	}
}

func (v *reservationCalendar) load(ctx context.Context, tx pgx.Tx, viewer, property string) error {
	err := tx.QueryRow(ctx, `SELECT p.name FROM properties p JOIN property_members m ON m.property_id=p.id
        WHERE p.id=$1 AND m.user_id=$2 FOR KEY SHARE OF m`, property, viewer).Scan(&v.Name)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT NOT simulated,id,name FROM booking_units WHERE property_id=$1 ORDER BY name,simulated`, property)
	v.Units, err = collect(rows, err, pgx.RowToStructByPos[reservationUnit])
	if err != nil {
		return err
	}
	// No guest identifiers, account keys or proposal payloads leave this
	// service for Owners or other Admins who do not control the connection.
	connections := []string{}
	if v.Admin {
		connections, err = v.loadAccounts(ctx, tx, viewer, property)
		if err != nil {
			return err
		}
	}
	rows, err = tx.Query(ctx, `SELECT s.id::text,s.unit_id,c.channel,s.kind,s.state,s.revision,s.arrival::text,s.departure::text,
        s.state='confirmed' AND s.arrival>(now() AT TIME ZONE COALESCE(NULLIF(a.settings->>'zone',''),profile.zone,'UTC'))::date,
        s.state NOT IN ('cancelled','no_show') AND EXISTS(SELECT FROM booking_calendar_stays other
            WHERE other.unit_id=s.unit_id AND other.id<>s.id AND other.state NOT IN ('cancelled','no_show')
            AND other.arrival<s.departure AND other.departure>s.arrival
            UNION ALL SELECT FROM booking_inventory_nights WHERE unit_id=s.unit_id AND night>=s.arrival AND night<s.departure
            AND (settings @> '{"maintenance":true}' OR settings @> '{"hold":true}')),
        CASE WHEN c.id=ANY($2::uuid[]) THEN c.id END,
        CASE WHEN c.id=ANY($2::uuid[]) AND s.kind='reservation.read' THEN substr(s.identity,6) END,
        COALESCE((SELECT json_agg(json_build_object('revision',e.revision,'kind',e.kind,'arrival',e.arrival,
            'departure',e.departure,'at',e.recorded_at) ORDER BY e.revision)
            FROM booking_reservation_events e WHERE e.stay_id=s.id),'[]')
        FROM booking_calendar_stays s JOIN booking_units u ON u.id=s.unit_id JOIN booking_connections c ON c.id=s.connection_id
        LEFT JOIN property_automation a ON a.property_id=u.property_id AND a.manager_id=c.manager_id
        LEFT JOIN job_profiles profile ON profile.manager_id=a.manager_id AND profile.name=COALESCE(a.profile,'Default')
        WHERE u.property_id=$1
        UNION ALL SELECT n.unit_id||'-'||night||'-'||flag.key,n.unit_id,'Reve · '||flag.label,
            'availability.read','blocked',n.revision,night::text,(night+1)::text,false,
            (n.settings @> '{"maintenance":true,"hold":true}' OR EXISTS(SELECT FROM booking_calendar_stays s
                WHERE s.unit_id=n.unit_id AND s.arrival<=n.night AND s.departure>n.night AND s.state NOT IN ('cancelled','no_show'))),
            NULL,NULL,'[]'::json
            FROM booking_inventory_nights n JOIN booking_units u ON u.id=n.unit_id
            CROSS JOIN (VALUES ('maintenance','Maintenance'),('hold','Temporary hold')) flag(key,label)
            WHERE u.property_id=$1 AND n.settings->>flag.key='true'
        ORDER BY 7,1`, property, connections)
	v.Stays, err = collect(rows, err, pgx.RowToStructByPos[calendarStay])
	if err != nil || !v.Admin {
		return err
	}
	rows, err = tx.Query(ctx, `SELECT (SELECT json_build_object('guests',d.guests,'amount',d.amount,'currency',d.currency)
            FROM direct_trips d WHERE d.inquiry_id=i.id),
        (SELECT t.id FROM guest_threads t WHERE t.connection_id=i.connection_id AND t.unit_id=i.unit_id
          AND t.external_id=i.thread_id AND t.reference=i.reference AND t.retain_until>now() AND NOT t.purged AND NOT t.ambiguous),
        i.id,i.connection_id,i.unit_id,i.reference,i.thread_id,i.guest,i.arrival::text,i.departure::text,
        CASE WHEN i.state='request' AND i.expires_at<=now() THEN 'expired' ELSE i.state END,i.revision,i.expires_at,i.stay_id,
        (SELECT json_agg(json_build_object('revision',e.revision,'kind',e.state,'at',e.recorded_at) ORDER BY e.revision)
            FROM booking_inquiry_events e WHERE e.inquiry_id=i.id)
        FROM booking_inquiries i JOIN booking_units u ON u.id=i.unit_id
        WHERE u.property_id=$1 AND i.connection_id=ANY($2::uuid[]) ORDER BY i.arrival,i.id`, property, connections)
	v.Inquiries, err = collect(rows, err, pgx.RowToStructByPos[calendarInquiry])
	if err != nil {
		return err
	}
	rows, err = tx.Query(ctx, `SELECT id,connection_id,request,outcome,reason FROM booking_proposals
        WHERE property_id=$1 AND connection_id=ANY($2::uuid[]) AND workflow='reservation'
        ORDER BY outcome IN ('manual','approval','pending') DESC,created_at DESC`, property, connections)
	v.Decisions, err = collect(rows, err, pgx.RowToStructByPos[reservationDecision])
	return err
}

func (v *reservationCalendar) loadAccounts(ctx context.Context, tx pgx.Tx, viewer, property string) ([]string, error) {
	properties, err := bookingProperties(ctx, tx, viewer)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT c.id,c.channel,l.id,u.id,u.property_id,l.listing_id,l.external_unit_id,c.external_id||' · '||l.title
        FROM booking_connections c JOIN booking_listings l ON l.connection_id=c.id
        JOIN booking_mappings m ON m.listing_key=l.id JOIN booking_units u ON u.id=m.unit_id
        WHERE `+managedBookingConnection+` AND NOT c.simulated AND c.channel<>'direct' AND m.ended_at IS NULL AND l.state='confirmed'
        AND u.property_id=$3 AND l.review_property_id=$3 ORDER BY c.channel,c.id,l.id`, viewer, properties, property)
	v.Providers, err = collect(rows, err, pgx.RowToStructByPos[providerCalendar])
	if err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `SELECT c.id,c.channel||' · '||c.external_id,array_agg(DISTINCT u.id::text) FROM booking_connections c
        JOIN booking_listings l ON l.connection_id=c.id AND l.state='confirmed'
        JOIN booking_mappings m ON m.listing_key=l.id AND m.ended_at IS NULL
        JOIN booking_units u ON u.id=m.unit_id AND u.property_id=$3
        WHERE `+localBookingConnection+` GROUP BY c.id ORDER BY c.id`, viewer, properties, property)
	v.Accounts, err = collect(rows, err, func(row pgx.CollectableRow) (reservationAccount, error) {
		var a reservationAccount
		err := row.Scan(&a.ID, &a.Name, &a.Units)
		return a, err
	})
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for i, a := range v.Accounts {
		p, err := loadBookingPolicy(ctx, tx, viewer, a.ID, property)
		if err != nil {
			return nil, err
		}
		v.Accounts[i].Routes = p.Routes
		v.Accounts[i].Simulator = p.Simulator
		v.Accounts[i].Direct = p.direct()
		v.Accounts[i].Native = p.Native
		ids = append(ids, a.ID)
	}
	return ids, nil
}
