package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

// The V2 booking and webhook shapes overlap. Do not deserialize guest,
// financial or free text fields, and never use a webhook action as status.
type bedsBooking struct {
	ID           int64  `json:"id"`
	PropertyID   int64  `json:"propertyId"`
	RoomID       int64  `json:"roomId"`
	UnitID       int64  `json:"unitId"`
	RoomQty      int64  `json:"roomQty"`
	OfferID      int64  `json:"offerId"`
	Channel      string `json:"channel"`
	APIReference string `json:"apiReference"`
	Arrival      string `json:"arrival"`
	Departure    string `json:"departure"`
	ModifiedTime string `json:"modifiedTime"`
	Status       string `json:"status"`
}

func (c bedsBinding) channel() string {
	switch c.Account.Channel {
	case b.BookingCom:
		return "booking"
	case b.Airbnb, b.Vrbo, b.Agoda, b.Expedia:
		return string(c.Account.Channel)
	}
	return ""
}

func (c bedsBinding) normalize(v bedsBooking, hook bool) (bookingObservation, error) {
	modified, err := time.Parse(time.RFC3339Nano, v.ModifiedTime)
	if err != nil {
		modified, err = time.Parse("2006-01-02T15:04:05", v.ModifiedTime)
	}
	if err != nil || c.channel() == "" || v.Channel != c.channel() || v.ID < 1 ||
		v.PropertyID != c.BedsProperty || v.RoomID != c.BedsRoom || v.UnitID != c.BedsUnit ||
		v.OfferID != c.BedsOffer || v.RoomQty != 1 || !emailKey.MatchString(v.APIReference) {
		return bookingObservation{}, errBedsRetry
	}
	state := v.Status
	if hook || state == "new" {
		state = "confirmed"
	}
	if state != "confirmed" && state != "cancelled" {
		return bookingObservation{}, errBedsRetry
	}
	e := bookingObservation{Position: 1, RecordID: bedsNumber(c.BedsAccount) + "/" + bedsNumber(v.ID), Reference: v.APIReference,
		Revision: modified.UnixMicro(), ListingID: c.Listing, ExternalUnitID: c.Room, Arrival: v.Arrival, Departure: v.Departure, State: state}
	data, _ := json.Marshal(e)
	e.EventID = fmt.Sprintf("%x", tokenHash(c.Mapping+"/"+string(data)))
	if !e.valid(b.OpReservations) {
		return bookingObservation{}, errBedsRetry
	}
	return e, nil
}

func (a *app) bedsWebhook(w http.ResponseWriter, r *http.Request) {
	mapping := r.PathValue("mapping")
	ctx := r.Context()
	var payload struct{ Booking bedsBooking }
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256<<10))
	if media != "application/json" || err != nil || json.Unmarshal(raw, &payload) != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	accepted := false
	err = pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		c, err := activeBeds(ctx, tx, mapping, b.OpReservations, b.OpNotifications)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if len(r.Header.Values("Authorization")) != 1 || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+c.WebhookSecret)) != 1 {
			return nil
		}
		v := payload.Booking
		e, err := c.normalize(v, true)
		if err != nil {
			return nil
		}
		if _, err = tx.Exec(ctx, "SELECT id FROM booking_units WHERE id=$1 FOR UPDATE", c.Unit); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO beds_deliveries(mapping_id,version,booking,modified,fingerprint,arrival,departure,reference)
   VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING`, mapping, c.Version, v.ID, e.Revision, tokenHash(e.EventID+"/"+v.Status), e.Arrival, e.Departure, e.Reference)
		if err != nil {
			return err
		}
		accepted = true
		return refreshUnitProtection(ctx, tx, c.Unit)
	})
	switch {
	case err != nil:
		writeRecord(w, nil, err)
	case !accepted:
		w.WriteHeader(http.StatusUnauthorized)
	default:
		w.WriteHeader(http.StatusAccepted)
	}
}

// No general API, simulator or replay endpoint can authorize this method.
// Only the exact mapping locked by activeBeds can pin a record to a unit.
func (c bedsBinding) route(ctx context.Context, tx pgx.Tx, e bookingObservation) (b.PropertyMapping, error) {
	m := b.PropertyMapping{Account: c.Account, PropertyID: c.Property, UnitID: c.Unit, ListingID: c.Listing, ExternalUnitID: c.Room, State: "confirmed"}
	tag, err := tx.Exec(ctx, `INSERT INTO booking_record_routes AS r(connection_id,method,kind,external_id,listing_id,external_unit_id,mapping_id)
 VALUES($1,'channel_manager','reservation.read',$2,$3,$4,$5)
 ON CONFLICT(connection_id,method,kind,external_id) DO UPDATE SET mapping_id=r.mapping_id
 WHERE r.mapping_id=excluded.mapping_id AND r.listing_id=excluded.listing_id AND r.external_unit_id=excluded.external_unit_id`,
		c.Connection, e.RecordID, c.Listing, c.Room, c.Mapping)
	if err == nil && tag.RowsAffected() != 1 {
		err = workConflict("Check the original Beds24 booking assignment.")
	}
	return m, err
}

func (c bedsBinding) stream(ctx context.Context, tx pgx.Tx, hook bool) (bookingStream, int64, error) {
	s := bookingStream{beds: &c, Webhook: hook, ConnectionID: c.Connection, Method: b.ChannelManager, Kind: b.OpReservations, Account: c.Account, Connector: "beds24"}
	_, err := tx.Exec(ctx, `INSERT INTO booking_methods AS m(connection_id,method,connector,grants,health)
 VALUES($1,'channel_manager','beds24','{reservation.read}','healthy') ON CONFLICT(connection_id,method,connector)
 DO UPDATE SET health='healthy',revoked_at=NULL WHERE m.revoked_at IS NOT NULL`, c.Connection)
	if err != nil {
		return s, 0, err
	}
	var pos int64
	err = tx.QueryRow(ctx, `INSERT INTO booking_streams AS s(connection_id,method,connector,kind)
 VALUES ($1,'channel_manager','beds24','reservation.read') ON CONFLICT(connection_id,method,connector,kind)
 DO UPDATE SET kind=s.kind RETURNING id,checkpoint`, c.Connection).Scan(&s.ID, &pos)
	return s, pos, err
}

// Keep disputed nights and already started host actions. Old consent
// versions can never queue, send or check another action.
func stopBedsWork(ctx context.Context, tx pgx.Tx, mapping string, version int64) error {
	if _, err := tx.Exec(ctx, `UPDATE beds_deliveries SET stopped_at=clock_timestamp()
 WHERE mapping_id=$1 AND version=$2 AND resolved_at IS NULL AND stopped_at IS NULL`, mapping, version); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE booking_methods m SET revoked_at=clock_timestamp(),health='revoked'
 FROM beds_consents c WHERE c.mapping_id=$1 AND m.connection_id=c.connection_id AND m.connector='beds24'
 AND m.revoked_at IS NULL AND NOT EXISTS(SELECT FROM beds_consents other WHERE other.connection_id=c.connection_id AND other.enabled)`, mapping)
	return err
}

func (c bedsClient) apply(ctx context.Context, tx pgx.Tx, rows []bedsBooking, hook bool, full *time.Time) error {
	s, pos, err := c.stream(ctx, tx, hook)
	if err != nil {
		return err
	}
	for _, v := range rows {
		e, err := c.normalize(v, false)
		if err != nil {
			return err
		}
		var duplicate bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_sync_events WHERE stream_id=$1 AND event_key=$2)`, s.ID, e.EventID).Scan(&duplicate); err != nil {
			return err
		}
		if !duplicate {
			pos++
			e.Position = pos
			if err = stageBookingPage(ctx, tx, s, []bookingObservation{e}); err != nil {
				return err
			}
			if err = pollBookingPage(ctx, tx, s, c.now, false); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO beds_event_refs(event_id,mapping_id,version,account,property,room,unit,offer,rate_plan,booking)
    SELECT id,$3,$4,$5,$6,$7,$8,$9,$10,$11 FROM booking_sync_events WHERE stream_id=$1 AND position=$2`,
				s.ID, pos, c.Mapping, c.Version, c.BedsAccount, c.BedsProperty, c.BedsRoom, c.BedsUnit, c.BedsOffer, c.RatePlan, v.ID)
			if err != nil {
				return err
			}
		}
		if full != nil && e.State != "cancelled" {
			if _, err = tx.Exec(ctx, `INSERT INTO beds_seen(mapping_id,version,through_at,reference) VALUES($1,$2,$3,$4)
    ON CONFLICT DO NOTHING`, c.Mapping, c.Version, *full, e.Reference); err != nil {
				return err
			}
		}
		if _, err = tx.Exec(ctx, `UPDATE beds_deliveries SET resolved_at=clock_timestamp() WHERE mapping_id=$1
   AND booking=$2 AND modified<=$3 AND version=$4 AND reference=$5 AND stopped_at IS NULL AND resolved_at IS NULL`, c.Mapping, v.ID, e.Revision, c.Version, e.Reference); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE booking_streams SET last_success=$2,last_attempt=$2 WHERE id=$1`, s.ID, c.now)
	return err
}
