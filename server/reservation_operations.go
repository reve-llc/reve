package main

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

type serviceRule struct {
	staffing
	At      string `json:"at"`
	Minutes int    `json:"minutes"`
}

type reservationRules struct {
	Mode           string                 `json:"mode"`
	CheckinMode    string                 `json:"checkinMode"`
	CheckoutAccess string                 `json:"checkoutAccess"`
	Inspector      string                 `json:"inspector"`
	Standards      string                 `json:"standards"`
	EveryDays      int                    `json:"everyDays"`
	Services       map[string]serviceRule `json:"services"`
}

type reservationScope struct {
	Manager, Connection, Property string
}

type operationView struct {
	Revision int64            `json:"revision"`
	Zone     string           `json:"zone"`
	Rules    reservationRules `json:"rules"`
	People   []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Role string `json:"role"`
	} `json:"people"`
	Decisions []jobDecision `json:"decisions"`
}

type jobDecision struct {
	Event      string   `json:"event"`
	Unit       string   `json:"unit"`
	Arrival    string   `json:"arrival"`
	Departure  string   `json:"departure"`
	Kind       string   `json:"kind"`
	Outcome    string   `json:"outcome"`
	Changes    []string `json:"changes"`
	Exceptions []string `json:"exceptions"`
}

type operationRequest struct {
	Action   string           `json:"action"`
	Revision int64            `json:"revision"`
	Event    string           `json:"event"`
	Rules    reservationRules `json:"rules"`
}

func (a *app) reservationOperations(w http.ResponseWriter, r *http.Request, account user) {
	if !requireManager(w, account) {
		return
	}
	if r.Header.Get("X-Reve-Profile") != account.ID {
		writeError(w, 409, "Reload your current workspace to continue.")
		return
	}
	s := reservationScope{account.ID, r.PathValue("id"), r.URL.Query().Get("propertyId")}
	if !validID(s.Connection) || !validID(s.Property) {
		missing(w)
		return
	}
	var in operationRequest
	mutate := r.Method == http.MethodPost
	if mutate && !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	var v operationView
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		if err := s.load(ctx, tx, &v); err != nil {
			return err
		}
		if mutate {
			if in.Revision != v.Revision {
				return workConflict("The rules changed. Reload and review the new settings.")
			}
			if in.Action == "save" {
				if err := s.validate(ctx, tx, in.Rules); err != nil {
					return err
				}
				v.Rules = in.Rules
				err := tx.QueryRow(ctx, `INSERT INTO reservation_rules(connection_id,property_id,settings) VALUES ($1,$2,$3)
      ON CONFLICT(connection_id,property_id) DO UPDATE SET settings=excluded.settings,revision=reservation_rules.revision+1
      RETURNING revision`, s.Connection, s.Property, in.Rules).Scan(&v.Revision)
				if err != nil {
					return err
				}
				in.Event = ""
			} else if !validID(in.Event) || (in.Action != "apply" && in.Action != "dismiss") {
				return invalidSchedule("Choose a current proposal.")
			}
			if err := s.reconcile(ctx, tx, v, in, time.Now()); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(ctx, `SELECT coalesce(jsonb_agg(jsonb_build_object('id',u.id,'name',u.name,'role',u.role) ORDER BY u.name),'[]')
     FROM property_members m JOIN users u ON u.id=m.user_id WHERE m.property_id=$1 AND u.role IN ('worker','inspector')`, s.Property).Scan(&v.People); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT e.id,u.name,e.arrival::text,e.departure::text,e.kind,d.outcome,d.changes,d.exceptions
    FROM booking_reservation_events e JOIN booking_units u ON u.id=e.unit_id JOIN reservation_decisions d ON d.event_id=e.id
    WHERE e.connection_id=$1 AND e.property_id=$2 AND d.revision=$3 AND `+latestReservation+`
    ORDER BY d.outcome IN ('exception','proposed') DESC,e.recorded_at DESC`, s.Connection, s.Property, v.Revision)
		v.Decisions, err = collect(rows, err, pgx.RowToStructByPos[jobDecision])
		return err
	})
	writeRecord(w, v, err)
}

// Serialize the scheduler and the Admin's decision, including the check that
// the account is still visible and the property is still mapped.
func (s reservationScope) load(ctx context.Context, tx pgx.Tx, v *operationView) error {
	if err := lockSchedule(ctx, tx, s.Manager); err != nil {
		return err
	}
	props, err := bookingProperties(ctx, tx, s.Manager)
	if err != nil {
		return err
	}
	if !slices.Contains(props, s.Property) {
		return pgx.ErrNoRows
	}
	var provider b.Channel
	var simulated bool
	err = tx.QueryRow(ctx, `SELECT c.channel,c.simulated,coalesce(r.revision,0),coalesce(r.settings,'{"mode":"manual"}'),
    coalesce(nullif(a.settings->>'zone',''),p.zone,'UTC')
   FROM booking_connections c LEFT JOIN reservation_rules r ON r.connection_id=c.id AND r.property_id=$4
   LEFT JOIN property_automation a ON a.manager_id=c.manager_id AND a.property_id=$4
   LEFT JOIN job_profiles p ON p.manager_id=c.manager_id AND p.name=coalesce(a.profile,'Default')
   WHERE `+managedBookingConnection+` AND c.id=$3 AND EXISTS(SELECT FROM booking_listings l
    JOIN booking_mappings m ON m.listing_key=l.id AND m.ended_at IS NULL JOIN booking_units u ON u.id=m.unit_id
    WHERE l.connection_id=c.id AND l.state='confirmed' AND u.property_id=$4) FOR UPDATE OF c`,
		s.Manager, props, s.Connection, s.Property).Scan(&provider, &simulated, &v.Revision, &v.Rules, &v.Zone)
	if err != nil {
		return err
	}
	profile, _ := channel.Lookup(provider)
	if !simulated && provider != b.Direct && !profile.Guided() {
		return pgx.ErrNoRows
	}
	return nil
}

var turnoverServices = []string{guestCheckinService, guestCheckoutService, cleaningService, "inspection", "housekeeping"}

func (s reservationScope) validate(ctx context.Context, tx pgx.Tx, r reservationRules) error {
	if r.Mode == "manual" {
		return nil
	}
	if !slices.Contains([]string{"observation", "assisted", "automatic"}, r.Mode) || r.EveryDays < 0 || r.EveryDays > 365 || len(r.Services) > len(turnoverServices) {
		return invalidSchedule("Choose an automation mode and housekeeping interval between 0 and 365 days.")
	}
	if err := validateGuestOptions(guestCheckinService, "", r.CheckinMode); err != nil {
		return err
	}
	if err := validateGuestOptions(guestCheckoutService, r.CheckoutAccess, ""); err != nil {
		return err
	}
	people := map[string]string{}
	for _, service := range turnoverServices {
		if service == "housekeeping" && r.EveryDays == 0 {
			continue
		}
		rule := r.Services[service]
		if _, err := time.Parse("15:04", rule.At); err != nil || len(rule.At) != 5 || rule.Minutes < 1 || rule.Minutes > 1440 {
			return invalidSchedule("Choose a local time and an access window of up to 24 hours for every service.")
		}
		people[rule.WorkerID] = "worker"
		if service == "inspection" {
			continue
		}
		typ, err := templateService(ctx, tx, s.Manager, rule.TemplateID)
		if err != nil {
			return err
		}
		if typ != service && !(service == "housekeeping" && typ == cleaningService) {
			return invalidSchedule("Choose the matching service checklist.")
		}
	}
	if strings.TrimSpace(r.Standards) == "" || len(r.Standards) > 4000 {
		return invalidSchedule("Include inspection standards.")
	}
	if people[r.Inspector] != "" {
		return invalidSchedule("Choose a different Inspector.")
	}
	people[r.Inspector] = "inspector"
	for id, role := range people {
		if !validID(id) {
			return invalidSchedule("Choose property Workers and an Inspector.")
		}
		var member bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM property_members m JOIN users u ON u.id=m.user_id
      WHERE m.property_id=$1 AND u.id=$2 AND u.role=$3)`, s.Property, id, role).Scan(&member); err != nil {
			return err
		}
		if !member {
			return pgx.ErrNoRows
		}
	}
	return nil
}

const latestReservation = `NOT EXISTS (SELECT FROM booking_reservation_events newer WHERE newer.stay_id=e.stay_id AND newer.revision>e.revision)`

func runReservationOperations(ctx context.Context, db *pgxpool.Pool, now time.Time) error {
	rows, err := db.Query(ctx, `SELECT c.manager_id,r.connection_id,r.property_id FROM reservation_rules r JOIN booking_connections c ON c.id=r.connection_id
   WHERE r.settings->>'mode'<>'manual' AND EXISTS(SELECT FROM booking_reservation_events e
   WHERE e.property_id=r.property_id AND e.connection_id=r.connection_id AND `+latestReservation+`
   AND NOT EXISTS(SELECT FROM reservation_decisions d WHERE d.event_id=e.id AND d.revision=r.revision))`)
	targets, err := collect(rows, err, pgx.RowToStructByPos[reservationScope])
	if err != nil {
		return err
	}
	var failures []error
	for _, s := range targets {
		err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			var v operationView
			if err := s.load(ctx, tx, &v); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return nil
				}
				return err
			}
			return s.reconcile(ctx, tx, v, operationRequest{}, now)
		})
		if err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

type stayEvent struct {
	ID, Stay, Unit, State string
	Arrival, Departure    time.Time
	Outcome               string
}

func (s reservationScope) reconcile(ctx context.Context, tx pgx.Tx, v operationView, in operationRequest, now time.Time) error {
	if v.Rules.Mode == "manual" {
		if in.Event != "" {
			return workConflict("Scheduling is manual.")
		}
		return nil
	}
	zone, err := time.LoadLocation(v.Zone)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT e.id,e.stay_id,e.unit_id,e.state,e.arrival,e.departure,coalesce(d.outcome,'')
   FROM booking_reservation_events e JOIN booking_sync_stays b ON b.id=e.stay_id
   LEFT JOIN reservation_decisions d ON d.event_id=e.id AND d.revision=$3
   WHERE e.connection_id=$1 AND e.property_id=$2 AND `+latestReservation+`
     AND (($4='' AND d.id IS NULL) OR e.id=nullif($4,'')::uuid)
   ORDER BY e.state IN ('cancelled','no_show') DESC,e.arrival,e.id FOR UPDATE OF b`, s.Connection, s.Property, v.Revision, in.Event)
	events, err := collect(rows, err, pgx.RowToStructByPos[stayEvent])
	if err != nil {
		return err
	}
	if in.Event != "" {
		if len(events) != 1 || (events[0].Outcome != "proposed" && events[0].Outcome != "exception") {
			return workConflict("This stay or decision changed. Reload the latest proposal.")
		}
		if in.Action == "dismiss" {
			_, err := tx.Exec(ctx, `UPDATE reservation_decisions SET outcome='dismissed' WHERE event_id=$1 AND revision=$2`, in.Event, v.Revision)
			return err
		}
	}
	for _, event := range events {
		plan := reservationPlan{
			reservationScope: s, event: event, rules: v.Rules, now: now, zone: zone,
			apply:   v.Rules.Mode == "automatic" || in.Action == "apply",
			changes: []string{}, exceptions: []string{}, recipients: map[string]bool{},
		}
		if err := plan.run(ctx, tx, v.Revision); err != nil {
			return err
		}
	}
	return nil
}
