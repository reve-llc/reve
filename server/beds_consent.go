package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	b "github.com/reve-llc/reve/server/integration"
)

type bedsOffer struct {
	Version     string `json:"version"`
	Currency    string `json:"currency"`
	Amount      int64  `json:"amount"`
	Basis       string `json:"basis"`
	Limitations string `json:"limitations"`
}

// Operator configuration only. Never embed this in a client response or log.
type bedsBinding struct {
	Admin, Connection, Property, Mapping, Unit, Listing, Room string
	Account                                                   b.BookingAccount
	BedsAccount, BedsProperty, BedsRoom, BedsUnit, BedsOffer  int64
	RatePlan, Token, RefreshToken, WebhookSecret              string
	Scopes                                                    []b.Operation
	Offer                                                     bedsOffer
	HourlyLimit                                               int
	SingleUnit                                                bool
	Version                                                   int64 `json:"-"`
}

type bedsApproval struct {
	Version    int64         `json:"version"`
	Enabled    bool          `json:"enabled"`
	Operations []b.Operation `json:"operations"`
	Reason     string        `json:"reason"`
	Updated    time.Time     `json:"updated"`
	digest     []byte
	offer      bedsOffer
}

func bedsMappings(ctx context.Context, tx pgx.Tx) ([]string, error) {
	rows, err := tx.Query(ctx, "SELECT mapping_id FROM beds_consents WHERE enabled ORDER BY updated_at,mapping_id")
	return collect(rows, err, pgx.RowTo[string])
}

func lockBeds(ctx context.Context, tx pgx.Tx, mapping string) (bedsBinding, bedsApproval, error) {
	var c bedsBinding
	var a bedsApproval
	if !validID(mapping) {
		return c, a, pgx.ErrNoRows
	}
	err := tx.QueryRow(ctx, `SELECT c.manager_id,c.id,c.channel,c.external_id,u.property_id,m.id,u.id,l.listing_id,l.external_unit_id
    FROM booking_connections c JOIN booking_listings l ON l.connection_id=c.id
    JOIN booking_mappings m ON m.listing_key=l.id JOIN booking_units u ON u.id=m.unit_id
    WHERE m.id=$1 AND NOT c.simulated AND NOT u.simulated AND c.channel<>'direct' FOR UPDATE OF c`, mapping).
		Scan(&c.Admin, &c.Connection, &c.Account.Channel, &c.Account.ExternalID, &c.Property, &c.Mapping, &c.Unit, &c.Listing, &c.Room)
	if err != nil {
		return c, a, err
	}
	err = tx.QueryRow(ctx, `SELECT version,enabled,digest,operations,offer,reason,updated_at FROM beds_consents WHERE mapping_id=$1 FOR UPDATE`, mapping).
		Scan(&a.Version, &a.Enabled, &a.digest, &a.Operations, &a.offer, &a.Reason, &a.Updated)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return c, a, err
}

// Both approval and routing are invalidated by a change of terms, assignment,
// credentials, scopes or the operator's quota.
func (c bedsBinding) digest() []byte {
	data, _ := json.Marshal(c)
	h := sha256.Sum256(data)
	return h[:]
}
func (c bedsBinding) allows(op b.Operation) bool { return slices.Contains(c.Scopes, op) }

func (c bedsBinding) routes(ops []b.Operation) bool {
	if len(ops) == 0 || !slices.Contains(ops, b.OpReservations) {
		return false
	}
	for i, op := range ops {
		if !c.allows(op) || slices.Contains(ops[:i], op) {
			return false
		}
		switch op {
		case b.OpReservations:
		case b.OpNotifications:
			if len(c.WebhookSecret) < 32 {
				return false
			}
		case b.OpBlock, b.OpOperationStatus:
			if !c.SingleUnit || c.BedsUnit != 1 || len(c.RefreshToken) < 16 ||
				!slices.Contains(ops, b.OpBlock) || !slices.Contains(ops, b.OpOperationStatus) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func (c bedsBinding) valid() bool {
	o := c.Offer
	if !bookingText(o.Version) || !bookingText(o.Basis) || !bookingText(o.Limitations) || o.Amount <= 0 || o.Amount > 999999999999 ||
		!slices.Contains([]string{"EUR", "USD", "DOP", "GBP", "CAD", "AUD"}, o.Currency) ||
		c.HourlyLimit < 1 || c.HourlyLimit > 1000000 || c.BedsAccount <= 0 || c.BedsProperty <= 0 || c.BedsRoom <= 0 || c.BedsUnit <= 0 || c.BedsOffer <= 0 ||
		!bookingText(c.RatePlan) || !c.routes(c.Scopes) {
		return false
	}
	if (c.Token == "") == (c.RefreshToken == "") || len(c.Token+c.RefreshToken) < 16 {
		return false
	}
	for _, value := range []string{c.Token, c.RefreshToken, c.WebhookSecret} {
		if strings.ContainsAny(value, " \t\r\n\x00") || len(value) > 4096 {
			return false
		}
	}
	if c.WebhookSecret != "" && (c.WebhookSecret == c.Token || c.WebhookSecret == c.RefreshToken) {
		return false
	}
	return true
}

func (c bedsBinding) permits(cfg bookingSourceConfig) bool {
	if cfg.AdminID != c.Admin || cfg.Account != c.Account || cfg.mappingProblem(c.Listing, c.Room, c.Mapping, c.Property, c.Unit) != "" {
		return false
	}
	var manager string
	var ops []b.Operation
	switch c.Account.Channel {
	case b.Airbnb:
		return true
	case b.BookingCom:
		if r, ok := cfg.BookingCom[c.Mapping]; ok {
			for _, plan := range r.Plans {
				if plan.ID == c.RatePlan {
					return true
				}
			}
			return false
		}
		return true
	case b.Vrbo:
		r := cfg.rentalAccess(c.Mapping, c.Listing, c.Room)
		if !bookingText(r.Owner) {
			return false
		}
		manager, ops = r.Manager, r.ManagerScopes
	case b.Expedia:
		r := cfg.lodging(c.Mapping, c.Listing, c.Room)
		ok := false
		for _, plan := range r.Plans {
			if plan.ID == c.RatePlan && plan.Valid() {
				ok = true
			}
		}
		if !ok {
			return false
		}
		manager, ops = r.Manager, r.ManagerScopes
	case b.Agoda:
		r := cfg.agodaRoom(c.Mapping, c.Listing, c.Room)
		ok := false
		for _, plan := range r.Plans {
			if plan.ID == c.RatePlan {
				ok = true
			}
		}
		if !ok {
			return false
		}
		manager, ops = r.Manager, r.ManagerScopes
	default:
		return false
	}
	if manager != "beds24" {
		return false
	}
	for _, op := range c.Scopes {
		if !slices.Contains(ops, op) {
			return false
		}
	}
	return true
}

// Resolve the assignment from the database. Configuration cannot transfer
// access to a different unit or revive a disconnected account.
func (target bedsBinding) configured(ctx context.Context, tx pgx.Tx) (bedsBinding, error) {
	var empty bedsBinding
	var bindings []bedsBinding
	if json.Unmarshal([]byte(os.Getenv("REVE_BEDS24")), &bindings) != nil {
		return empty, nil
	}
	cfg := bookingSource(target.Admin, target.Account)
	var match bedsBinding
	for _, v := range bindings {
		if v.Mapping != target.Mapping {
			continue
		}
		if match.Mapping != "" || v.Admin != target.Admin || v.Property != target.Property || v.Connection != target.Connection || v.Account != target.Account ||
			v.Unit != target.Unit || v.Listing != target.Listing || v.Room != target.Room || !v.valid() || !v.permits(cfg) {
			return empty, nil
		}
		match = v
	}
	if match.Mapping == "" {
		return empty, nil
	}
	for _, v := range bindings {
		if v.Mapping == match.Mapping {
			continue
		}
		if v.WebhookSecret != "" && v.WebhookSecret == match.WebhookSecret {
			return empty, nil
		}
		if v.BedsAccount != match.BedsAccount {
			continue
		}
		if v.HourlyLimit != match.HourlyLimit {
			return empty, nil
		}
		if v.BedsProperty != match.BedsProperty || v.BedsRoom != match.BedsRoom {
			continue
		}
		// Several channels can share a room only if they agree on the
		// same physical unit. A room blackout affects every allocation.
		if v.BedsUnit == match.BedsUnit {
			if v.Account.Channel == match.Account.Channel || v.Unit != match.Unit {
				return empty, nil
			}
		} else if v.SingleUnit || match.SingleUnit || v.Unit == match.Unit {
			return empty, nil
		}
	}
	props, err := bookingProperties(ctx, tx, target.Admin)
	if errors.Is(err, pgx.ErrNoRows) {
		return empty, nil
	}
	if err != nil {
		return empty, err
	}
	var methods []string
	for _, method := range []b.ConnectionMethod{b.Calendar, b.Email, b.OfficialAPI} {
		if len(cfg.capabilities(method)) > 0 && (method != b.OfficialAPI || slices.Contains(cfg.Approval.Mappings, target.Mapping)) {
			methods = append(methods, string(method))
		}
	}
	var current bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_connections c JOIN booking_listings l ON l.connection_id=c.id
 JOIN booking_mappings m ON m.listing_key=l.id JOIN booking_units u ON u.id=m.unit_id
 WHERE `+managedBookingConnection+` AND c.id=$3 AND m.id=$4 AND m.ended_at IS NULL AND l.state='confirmed'
 AND l.review_property_id=u.property_id AND u.property_id=ANY($2::uuid[]) AND EXISTS(
 SELECT FROM booking_methods WHERE connection_id=c.id AND connector='production' AND method=ANY($5::text[]) AND revoked_at IS NULL))`,
		target.Admin, props, target.Connection, target.Mapping, methods).Scan(&current)
	if !current {
		return empty, err
	}
	return match, err
}

// Both records and any work stopped by revocation commit atomically.
// Caller holds the connection and consent locks in that order.
func (c bedsBinding) decide(ctx context.Context, tx pgx.Tx, a bedsApproval, actor, id, reason string, enable bool) error {
	ver := a.Version + 1
	if enable {
		a.digest = c.digest()
		a.offer = c.Offer
	}
	_, err := tx.Exec(ctx, `WITH decision AS (
 INSERT INTO beds_consents(mapping_id,connection_id,property_id,admin_id,version,enabled,digest,operations,offer,reason)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
 ON CONFLICT(mapping_id) DO UPDATE SET version=excluded.version,enabled=excluded.enabled,
 digest=excluded.digest,operations=excluded.operations,offer=excluded.offer,reason=excluded.reason,updated_at=clock_timestamp()
 RETURNING *)
 INSERT INTO beds_decisions(mapping_id,version,actor,operation_id,enabled,digest,operations,offer,reason)
 SELECT mapping_id,version,nullif($11,'')::uuid,nullif($12,'')::uuid,enabled,digest,operations,offer,reason FROM decision`,
		c.Mapping, c.Connection, c.Property, c.Admin, ver, enable, a.digest, a.Operations, a.offer, reason, actor, id)
	var constraint *pgconn.PgError
	if errors.As(err, &constraint) && constraint.Code == "23505" {
		return workConflict("This decision is already recorded. Refresh before making a new choice.")
	}
	if err == nil && !enable {
		err = stopBedsWork(ctx, tx, c.Mapping, a.Version)
	}
	return err
}

func revokeBeds(ctx context.Context, tx pgx.Tx, mapping string, version int64) error {
	c, a, err := lockBeds(ctx, tx, mapping)
	if err != nil || !a.Enabled || a.Version != version {
		return err
	}
	return c.decide(ctx, tx, a, "", "", "Beds24 rejected the account or permission. Review access.", false)
}

func currentBeds(ctx context.Context, tx pgx.Tx, c bedsBinding, a bedsApproval) (bedsBinding, bedsApproval, error) {
	cfg, err := c.configured(ctx, tx)
	if err != nil {
		return c, a, err
	}
	if a.Enabled && (cfg.Mapping == "" || !bytes.Equal(a.digest, cfg.digest()) || !cfg.routes(a.Operations)) {
		if err = c.decide(ctx, tx, a, "", "", "Terms, assignment or access changed. Review the current offer.", false); err != nil {
			return c, a, err
		}
		_, a, err = lockBeds(ctx, tx, c.Mapping)
	}
	return cfg, a, err
}

func activeBeds(ctx context.Context, tx pgx.Tx, mapping string, ops ...b.Operation) (bedsBinding, error) {
	c, a, err := lockBeds(ctx, tx, mapping)
	if err != nil {
		return bedsBinding{}, err
	}
	cfg, a, err := currentBeds(ctx, tx, c, a)
	if err != nil {
		return bedsBinding{}, err
	}
	if !a.Enabled {
		return bedsBinding{}, pgx.ErrNoRows
	}
	cfg.Scopes, cfg.Version = a.Operations, a.Version
	for _, op := range ops {
		if !cfg.allows(op) {
			return bedsBinding{}, pgx.ErrNoRows
		}
	}
	return cfg, nil
}

func disableBeds(ctx context.Context, tx pgx.Tx, admin, connection, mapping string) error {
	rows, err := tx.Query(ctx, `SELECT mapping_id FROM beds_consents WHERE connection_id=$1 AND enabled AND ($2='' OR mapping_id=nullif($2,'')::uuid) ORDER BY mapping_id`, connection, mapping)
	ids, err := collect(rows, err, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range ids {
		c, a, err := lockBeds(ctx, tx, id)
		if err != nil {
			return err
		}
		if a.Enabled {
			if err = c.decide(ctx, tx, a, admin, "", "Access revoked or assignment retired.", false); err != nil {
				return err
			}
		}
	}
	return nil
}
