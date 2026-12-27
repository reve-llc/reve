package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

type guestRule struct {
	ID       string        `json:"id"`
	Workflow string        `json:"workflow"`
	Version  int64         `json:"version"`
	Settings guestSettings `json:"settings"`
}

type guestSettings struct {
	Approved  bool     `json:"approved"`
	Mode      string   `json:"mode"`
	Template  string   `json:"template"`
	Variables []string `json:"variables"`
	At        string   `json:"at"`
	Days      int      `json:"days"`
	Minutes   int      `json:"minutes"`
}

var guestVariable = regexp.MustCompile(`\{\{([a-z]+)\}\}`)

func (r *guestRule) validate() error {
	s := &r.Settings
	if !slices.Contains([]string{"inquiry", "confirmation", "arrival", "departure", "follow_up"}, r.Workflow) ||
		!slices.Contains([]string{"manual", "observation", "assisted", "automatic"}, s.Mode) || s.Minutes < 1 || s.Minutes > 10080 {
		return invalidBooking("Choose a trigger, approval mode and a response time of 1 to 10080 minutes.")
	}
	if r.Workflow == "inquiry" || r.Workflow == "confirmation" {
		if s.At != "" || s.Days != 0 {
			return invalidBooking("Inquiries and confirmations use the event time.")
		}
	} else if clock, err := time.Parse("15:04", s.At); err != nil || clock.Format("15:04") != s.At || s.Days < -30 || s.Days > 30 || r.Workflow == "follow_up" && s.Days < 0 {
		return invalidBooking("Choose a property-local time and a day offset within 30 days. Follow-up starts at departure.")
	}
	if !guestText(s.Template) || strings.ContainsAny(guestVariable.ReplaceAllString(s.Template, ""), "{}") {
		return invalidBooking("Enter a template up to 4000 bytes. Use double braces around each variable.")
	}
	s.Variables = []string{}
	for _, match := range guestVariable.FindAllStringSubmatch(s.Template, -1) {
		if !slices.Contains([]string{"guest", "property", "unit", "reference", "arrival", "departure"}, match[1]) {
			return invalidBooking("Use only guest, property, unit, reference, arrival or departure.")
		}
		if !slices.Contains(s.Variables, match[1]) {
			s.Variables = append(s.Variables, match[1])
		}
	}
	return nil
}

const currentGuestRules = `SELECT DISTINCT ON(workflow) id,workflow,version,settings FROM guest_rules
    WHERE connection_id=$1 AND property_id=$2 ORDER BY workflow,version DESC`

func guestRules(ctx context.Context, tx pgx.Tx, p bookingPolicy) ([]guestRule, error) {
	rows, err := tx.Query(ctx, currentGuestRules, p.connection, p.property)
	return collect(rows, err, pgx.RowToStructByPos[guestRule])
}

func guestZone(ctx context.Context, tx pgx.Tx, p bookingPolicy) (*time.Location, error) {
	fallback := "UTC"
	if p.Native {
		fallback = "America/Santo_Domingo"
	}
	var zone string
	err := tx.QueryRow(ctx, `SELECT coalesce(nullif(a.settings->>'zone',''),j.zone,$3)
        FROM properties b LEFT JOIN property_automation a ON a.manager_id=$1 AND a.property_id=b.id
        LEFT JOIN job_profiles j ON j.manager_id=$1 AND j.name=coalesce(a.profile,'Default') WHERE b.id=$2`, p.admin, p.property, fallback).Scan(&zone)
	if err != nil {
		return nil, err
	}
	return time.LoadLocation(zone)
}

// Use the first event as the stable identity, never the modification
// revision. Moving checkout may move a reminder but cannot resend it.
type guestContext struct {
	guestThread
	InquiryAt, ConfirmedAt        *time.Time
	StayEvent, Arrival, Departure string
}

func messageContext(ctx context.Context, tx pgx.Tx, t guestThread) (guestContext, error) {
	c := guestContext{guestThread: t}
	err := tx.QueryRow(ctx, `SELECT least(i.recorded_at,m.sent_at),
        coalesce(e.id::text,''),e.recorded_at,coalesce(s.arrival::text,q.arrival::text,''),coalesce(s.departure::text,q.departure::text,'')
        FROM guest_threads t LEFT JOIN booking_inquiries q ON q.id=nullif($2,'')::uuid
        LEFT JOIN booking_inquiries source ON source.connection_id=t.connection_id
            AND source.unit_id=t.unit_id AND source.thread_id=t.external_id
        LEFT JOIN booking_inquiry_events i ON i.inquiry_id=source.id AND i.revision=1
        LEFT JOIN LATERAL (SELECT sent_at FROM guest_messages WHERE thread_id=t.id AND source<>'reply' ORDER BY sent_at,id LIMIT 1) m ON true
        LEFT JOIN booking_sync_stays s ON s.id=nullif($3,'')::uuid
        LEFT JOIN LATERAL (SELECT id,recorded_at FROM booking_reservation_events WHERE stay_id=s.id ORDER BY revision LIMIT 1) e ON true
        WHERE t.id=$1`, t.ID, t.InquiryID, t.StayID).Scan(&c.InquiryAt, &c.StayEvent, &c.ConfirmedAt, &c.Arrival, &c.Departure)
	if err == nil && t.Native {
		// Use the published name from first contact. Internal unit names and
		// reservation identifiers are not guest template variables.
		c.Unit, c.Reference = "", ""
		err = tx.QueryRow(ctx, "SELECT listing_title FROM direct_trips WHERE inquiry_id=$1", t.InquiryID).Scan(&c.Property)
	}
	return c, err
}

type guestPlan struct {
	Event, Body, Reason string
	Due, Deadline       time.Time
	Hash, Recipient     [32]byte
}

func (r guestRule) plan(c guestContext, zone *time.Location) guestPlan {
	s := r.Settings
	var plan guestPlan
	if !s.Approved {
		return plan
	}
	if r.Workflow == "inquiry" {
		if c.InquiryAt == nil || c.StayID != "" || !slices.Contains([]string{"", "inquiry", "request"}, c.State) {
			return plan
		}
		// One pre-booking inquiry per thread across message and reservation imports.
		plan.Event, plan.Due = c.ID, *c.InquiryAt
	} else {
		if c.ConfirmedAt == nil || !slices.Contains([]string{"confirmed", "active", "completed"}, c.State) {
			return plan
		}
		plan.Event = c.StayEvent
		switch r.Workflow {
		case "confirmation":
			if c.State != "confirmed" {
				return guestPlan{}
			}
			plan.Due = *c.ConfirmedAt
		default:
			date := c.Departure
			if r.Workflow == "arrival" {
				if c.State != "confirmed" {
					return guestPlan{}
				}
				date = c.Arrival
			}
			if r.Workflow == "follow_up" && c.State != "completed" {
				return guestPlan{}
			}
			day, _ := time.Parse(time.DateOnly, date)
			wall := day.AddDate(0, 0, s.Days).Format(time.DateOnly) + " " + s.At
			plan.Due, _ = time.ParseInLocation("2006-01-02 15:04", wall, zone)
			if plan.Due.Format("2006-01-02 15:04") != wall {
				plan.Reason = "Choose a valid local time outside the daylight-saving gap."
			}
		}
	}
	plan.Deadline = plan.Due.Add(time.Duration(s.Minutes) * time.Minute)
	for _, limit := range []time.Time{c.ReplyUntil, c.RetainUntil} {
		if limit.Before(plan.Deadline) {
			plan.Deadline = limit
		}
	}
	values := map[string]string{"guest": c.Guest, "property": c.Property, "unit": c.Unit, "reference": c.Reference, "arrival": c.Arrival, "departure": c.Departure}
	plan.Body = guestVariable.ReplaceAllStringFunc(s.Template, func(token string) string {
		key := token[2 : len(token)-2]
		value := values[key]
		if value == "" {
			plan.Reason = "Missing " + key + ". Verify the conversation or approve a new template."
		}
		return value
	})
	if !guestText(plan.Body) && plan.Reason == "" {
		plan.Reason = "Shorten the template before sending."
	}
	if c.Ambiguous {
		plan.Reason = "Verify the recipient and conversation before replying."
	}
	if !plan.Deadline.After(plan.Due) {
		plan.Reason = "This schedule misses the provider window. Choose an earlier time or review manually."
	}
	// No rendered text or guest identifiers in the decision log.
	plan.Recipient = sha256.Sum256([]byte(fmt.Sprintf("%q", []string{c.ID, c.Guest, c.ExternalID})))
	plan.Hash = sha256.Sum256([]byte(fmt.Sprintf("%q", []string{r.ID, c.ID, c.Guest, c.UnitID, c.ExternalID, c.Reference, c.Arrival, c.Departure, plan.Body, plan.Event, plan.Due.UTC().String()})))
	return plan
}

// A workflow may narrow the connection's permission, never increase it.
func (r guestRule) route(p bookingPolicy) (bookingRoute, string) {
	route := p.Routes[b.OpSendMessage]
	if route.Effective == "" {
		return route, route.Reason
	}
	if route.Effective != b.Simulation && route.Effective != b.ChannelManager && !(p.Native && route.Effective == b.Native) {
		return route, "Choose a supported message.send method."
	}
	if route.Mode != r.Settings.Mode && route.Mode != "automatic" && r.Settings.Mode != "observation" {
		return route, "Review the message.send approval mode in Routing and costs."
	}
	route.Mode = r.Settings.Mode
	if route.Mode == "automatic" {
		auto := p.Routes[b.OpSendAutomatedMessage]
		if auto.Effective != route.Effective || auto.Mode != "automatic" {
			return route, "Authorize message.automate on the same method in automatic mode."
		}
		route.DailyLimit = min(route.DailyLimit, auto.DailyLimit)
	}
	return route, ""
}
