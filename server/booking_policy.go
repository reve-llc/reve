package main

import (
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

type bookingOffer struct {
	Version  string `json:"version"`
	Currency string `json:"currency"`
	Amount   int64  `json:"amount"`
	Basis    string `json:"basis"`
}

type bookingRule struct {
	Operation  b.Operation        `json:"operation"`
	Method     b.ConnectionMethod `json:"method"`
	Mode       string             `json:"mode"`
	DailyLimit int                `json:"dailyLimit"`
}

type bookingChoice struct {
	b.ConnectionAccess
	Restriction string `json:"restriction"`
}

type bookingRoute struct {
	bookingRule
	Direction string             `json:"direction"`
	Effective b.ConnectionMethod `json:"effective"`
	Reason    string             `json:"reason"`
	Pending   bool               `json:"pending"`
}

type bookingPolicy struct {
	service                     *hostScope
	Native                      bool `json:"native,omitempty"`
	admin, connection, property string
	Revision                    int64                        `json:"revision"`
	Simulator                   bool                         `json:"simulator"`
	Accepted                    *bookingOffer                `json:"accepted"`
	Offer                       bookingOffer                 `json:"offer"`
	Choices                     []bookingChoice              `json:"choices"`
	Routes                      map[b.Operation]bookingRoute `json:"routes"`
}

// Hold the connection lock through the decision and the durable enqueue.
// A rule cannot authorize a different account or a formerly mapped property.
func loadBookingPolicy(ctx context.Context, tx pgx.Tx, admin, connection, property string) (bookingPolicy, error) {
	p := bookingPolicy{admin: admin, connection: connection, property: property}
	props, err := bookingProperties(ctx, tx, admin)
	if err != nil {
		return p, err
	}
	if !slices.Contains(props, property) {
		return p, pgx.ErrNoRows
	}
	var account b.BookingAccount
	err = tx.QueryRow(ctx, `SELECT c.channel,c.external_id,NOT c.simulated FROM booking_connections c WHERE `+localBookingConnection+`
		AND c.id=$3 AND EXISTS(SELECT FROM booking_listings l JOIN booking_mappings m ON m.listing_key=l.id
			JOIN booking_units u ON u.id=m.unit_id WHERE l.connection_id=c.id AND l.state='confirmed'
			AND m.ended_at IS NULL AND u.property_id=$4) FOR UPDATE`, admin, props, connection, property).Scan(&account.Channel, &account.ExternalID, &p.Native)
	if err != nil {
		return p, err
	}
	if !p.Native {
		err = tx.QueryRow(ctx, `SELECT version,currency,amount,basis FROM booking_offer WHERE method='channel_manager' FOR SHARE`).
			Scan(&p.Offer.Version, &p.Offer.Currency, &p.Offer.Amount, &p.Offer.Basis)
		if err != nil {
			return p, err
		}
	}
	err = tx.QueryRow(ctx, `SELECT revision,simulator,accepted FROM booking_policy WHERE connection_id=$1 AND property_id=$2`, connection, property).
		Scan(&p.Revision, &p.Simulator, &p.Accepted)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return p, err
	}
	if p.Native {
		p.Choices = []bookingChoice{nativeChoice(account)}
	} else if err = p.loadChoices(ctx, tx, account); err != nil {
		return p, err
	}
	rows, err := tx.Query(ctx, `SELECT operation,method,mode,daily_limit FROM booking_rules WHERE connection_id=$1 AND property_id=$2`, connection, property)
	rules, err := collect(rows, err, pgx.RowToStructByPos[bookingRule])
	if err != nil {
		return p, err
	}
	p.Routes = make(map[b.Operation]bookingRoute)
	for op, dir := range b.BookingOperations() {
		r := bookingRule{Operation: op, Mode: "manual"}
		if dir == "read" || op == b.OpAcknowledge {
			r.Mode = "automatic"
		}
		p.Routes[op] = bookingRoute{bookingRule: r, Direction: dir}
	}
	for _, r := range rules {
		route, ok := p.Routes[r.Operation]
		if ok {
			route.bookingRule = r
			p.Routes[r.Operation] = route
		}
	}
	// A switch must never make a new connector retry an old submission.
	// Acknowledgments always return to their source method.
	rows, err = tx.Query(ctx, `SELECT operation FROM booking_proposals WHERE connection_id=$1 AND property_id=$2 AND outcome='pending'
		UNION SELECT o.operation FROM booking_outbox o LEFT JOIN booking_sync_events e ON o.event_id=e.id
		LEFT JOIN booking_streams s ON s.id=e.stream_id
		WHERE (s.connection_id=$1 OR o.browser_id=$1) AND o.state<>'confirmed'
		AND NOT(o.browser_id IS NOT NULL AND o.state='review' AND o.attempts=0)`, connection, property)
	pending, err := collect(rows, err, pgx.RowTo[b.Operation])
	if err != nil {
		return p, err
	}
	for op, r := range p.Routes {
		r.Pending = slices.Contains(pending, op)
		r.Effective, r.Reason = p.resolve(r)
		p.Routes[op] = r
	}
	return p, nil
}

func (p *bookingPolicy) loadChoices(ctx context.Context, tx pgx.Tx, account b.BookingAccount) error {
	rows, err := tx.Query(ctx, `SELECT method,health,revoked_at IS NOT NULL,grants FROM booking_methods
		WHERE connection_id=$1 AND connector='simulator' FOR SHARE`, p.connection)
	access, err := collect(rows, err, func(row pgx.CollectableRow) (b.ConnectionAccess, error) {
		a := b.ConnectionAccess{Account: account, Connector: "simulator"}
		err := row.Scan(&a.Method, &a.Health, &a.Revoked, &a.Grants)
		return a, err
	})
	if err != nil {
		return err
	}
	// Automatic selection is ordered, free and read-only. Both mock
	// transports need explicit activation. They never make provider calls.
	for _, item := range []struct {
		method      b.ConnectionMethod
		restriction string
	}{
		{b.OfficialAPI, "Requires provider approval and listing grants. Pilot reads are simulated."},
		{b.DelegatedAPI, "Requires supported owner delegation. No delegated adapter is connected."},
		{b.Browser, "Requires provider permission, owner pairing and a recent heartbeat. Replies require an Admin decision."},
		{b.Calendar, "Occupancy only. Enable a private source for scheduled imports."},
		{b.Email, "Notifications only. Authorize a verified relay for delivery."},
		{b.Simulation, "Isolated synthetic provider. All supported writes stay in the pilot."},
		{b.ChannelManager, "Mock channel manager. Requires approval of the current price and explicit route selection. No real fees or deliveries."},
	} {
		a := b.ConnectionAccess{Account: account, Method: item.method, Connector: "simulator", Health: "disconnected"}
		for _, active := range access {
			if active.Method == item.method {
				a = active
			}
		}
		a.Capabilities = simulatedBookingCapabilities(item.method)
		switch item.method {
		case b.Browser:
			if a.Health == "healthy" && !a.Revoked {
				var fresh bool
				err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_browsers WHERE connection_id=$1 AND seen_at>now()-interval '2 minutes')`, p.connection).Scan(&fresh)
				if err != nil {
					return err
				}
				if !fresh {
					a.Health = "stale"
				} else if err = requireBookingMethod(ctx, tx, p.connection, b.Browser, b.OpSync); err != nil {
					var denied *b.CapabilityError
					if !errors.Is(err, pgx.ErrNoRows) && !errors.As(err, &denied) {
						return err
					}
					a.Health = "permission required"
				}
			}
		case b.Simulation, b.ChannelManager:
			a.Health = "disabled"
			a.Grants = nil
			ops := slices.Sorted(maps.Keys(b.BookingOperations()))
			if item.method == b.ChannelManager {
				ops = []b.Operation{b.OpSendMessage, b.OpSendAutomatedMessage, b.OpAvailability, b.OpReservations}
				if p.Accepted != nil {
					a.Health = "new consent required"
					if *p.Accepted == p.Offer {
						a.Health = "healthy"
					}
				}
			} else if p.Simulator {
				a.Health = "healthy"
			}
			for _, op := range ops {
				if op == b.OpConnect || op == b.OpDisconnect || op == b.OpAcknowledge {
					continue
				}
				a.Capabilities = append(a.Capabilities, b.Capability{Operation: op, RequiredGrant: string(op), Available: true})
				if a.Health == "healthy" {
					a.Grants = append(a.Grants, string(op))
				}
			}
		}
		for i, cap := range a.Capabilities {
			effective := a.Inspect(cap.Operation)
			if item.method != b.Simulation && item.method != b.ChannelManager && effective.Available && a.Require(b.OpSync) != nil {
				effective.Available = false
				effective.Limitation = "Restore connection.sync access."
			}
			a.Capabilities[i] = effective
		}
		p.Choices = append(p.Choices, bookingChoice{a, item.restriction})
	}
	return nil
}

func (p bookingPolicy) resolve(r bookingRoute) (b.ConnectionMethod, string) {
	if r.Pending {
		return "", "Reconcile the pending operation on its original method first."
	}
	if r.Operation == b.OpAcknowledge {
		return "", "Acknowledgments return to the authorized source stream."
	}
	if r.Operation == b.OpDisconnect || r.Operation == b.OpConnect {
		return "", "Use Admin connection controls."
	}
	if r.Method == "" && r.Direction == "write" {
		return "", "Choose an authorized method before writing."
	}
	for _, a := range p.Choices {
		if r.Method == "" && (a.Method == b.ChannelManager || a.Method == b.Simulation) || r.Method != "" && r.Method != a.Method {
			continue
		}
		if c := a.Inspect(r.Operation); !c.Available {
			if r.Method != "" {
				return "", c.Limitation + " (" + c.RequiredGrant + "). " + a.Restriction
			}
			continue
		}
		if r.Mode == "automatic" && r.Operation == b.OpSendMessage && a.Require(b.OpSendAutomatedMessage) != nil {
			return "", "Obtain message.automate permission or select manual approval."
		}
		return a.Method, ""
	}
	return "", "Connect a method with " + string(r.Operation) + " access. No paid fallback."
}

// Keep this check at the point where new work chooses its transport. Explicit
// source ingestion and acknowledgments never move to a different connector.
func (p bookingPolicy) route(op b.Operation) (b.ConnectionMethod, error) {
	r, ok := p.Routes[op]
	if !ok || r.Effective == "" {
		return "", &b.CapabilityError{Method: r.Method, Operation: op, RequiredGrant: string(op), Reason: r.Reason}
	}
	return r.Effective, nil
}

func revokeBookingPolicies(ctx context.Context, tx pgx.Tx, connection, admin string) error {
	_, err := tx.Exec(ctx, `WITH revoked AS (
		UPDATE booking_policy SET simulator=false,accepted=NULL,revision=revision+1 WHERE connection_id=$1
		RETURNING connection_id,property_id)
		INSERT INTO booking_policy_history(connection_id,property_id,actor,action,detail)
		SELECT connection_id,property_id,$2,'disconnect','{}' FROM revoked`, connection, admin)
	return err
}
