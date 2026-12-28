package main

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

func validateHostFields(f channel.Feature, fields map[string]string) error {
	// A new booking has a creation reference instead of an inbox request.
	// Older clients may still send the checkbox.
	if _, checked := fields["requestChecked"]; !checked && f.Number == 18 && fields["decision"] == "create" {
		f.Fields = slices.DeleteFunc(slices.Clone(f.Fields), func(name string) bool { return name == "requestChecked" })
	}
	if len(f.Fields) == 0 || len(f.Fields) != len(fields) {
		return invalidBooking("Complete the requested preparation fields.")
	}
	for _, name := range f.Fields {
		value := fields[name]
		valid := bookingText(value)
		switch name {
		case "draft", "summary", "before", "after", "amenities", "reason", "evidence", "eligibility":
			valid = guestText(value)
		case "arrival", "departure":
			day, err := time.Parse(time.DateOnly, value)
			valid = err == nil && day.Year() > 0 && fields["arrival"] < fields["departure"]
		case "deadline":
			deadline, err := time.Parse(time.RFC3339, value)
			valid = err == nil && deadline.After(time.Now())
		case "amount":
			amount, err := b.Money(value)
			valid = err == nil && amount > 0
		case "currency":
			valid = value == "USD" || value == "DOP"
		case "quantity":
			valid = fields["inventory"] == "block" && value == "0" || fields["inventory"] == "release" && value == "1"
		case "ratePlan", "occupancy":
			valid = channel.BookingID.MatchString(value)
		case "minimum":
			n, err := strconv.Atoi(value)
			valid = err == nil && n >= 1 && n <= 365
		case "requestChecked", "private", "licensed", "checked", "rights", "content":
			valid = value == "yes"
		case "sales":
			valid = value == "pause" || value == "resume"
		case "inventory":
			valid = value == "block" || value == "release"
		case "checkin", "checkout":
			valid = value == "allowed" || value == "closed"
		case "decision":
			valid = value == "accept" || value == "decline" || value == "create"
		case "status":
			valid = value == "active" || value == "completed" || value == "no_show"
		case "type":
			valid = slices.Contains([]string{"JPEG", "PNG", "PDF"}, value)
		}
		if !valid {
			return invalidBooking("Check the " + name + " field, dates and any deadline.")
		}
	}
	if f.Number == 9 && fields["before"] == fields["after"] {
		return invalidBooking("The listing field has not changed.")
	}
	return nil
}

func (h hostScope) apply(ctx context.Context, tx pgx.Tx, v hostView, in hostCommand) error {
	if in.Action == "link" {
		return h.linkBlock(ctx, tx, v, in)
	}
	if !validID(in.ID) || in.Feature < 1 || in.Feature > len(v.Features) {
		return invalidBooking("Choose a valid host action.")
	}
	f := v.Features[in.Feature-1]
	if !h.simulated && f.Number >= 29 && f.Number <= 33 {
		read := b.OpClaims
		if f.Number <= 30 {
			read = b.OpReviews
		}
		grants := h.serviceGrants(v)
		if !slices.Contains(grants, read) {
			return pgx.ErrNoRows
		}
		if in.Action == "start" || in.Action == "dispatch" {
			return workConflict("Use Guest cases or Guest reviews to check eligibility and record the result.")
		}
		if in.Action == "verified" {
			for _, op := range f.Operations {
				if !slices.Contains(grants, op) {
					return workConflict("Verify the original operation permission first.")
				}
			}
		}
	}
	if in.Action == "prepare" {
		if err := validateHostFields(f, in.Fields); err != nil {
			return err
		}
		var stay, thread *string
		var recipient []byte
		var revision *int64
		if ref := in.Fields["reference"]; ref != "" {
			err := tx.QueryRow(ctx, `SELECT s.id,s.revision FROM booking_calendar_stays s WHERE s.connection_id=$1 AND s.unit_id=$2
                AND s.kind='reservation.read' AND s.identity='stay:'||$3
                AND EXISTS(SELECT FROM booking_current_sources e WHERE e.mapping_id=$4 AND e.stay_id=s.id AND e.kind='reservation.read')
                AND ($5 OR s.state IN ('confirmed','active'))`, h.connection, h.unit, ref, h.mapping, f.Number != 19 && f.Number != 20 && f.Number != 21).Scan(&stay, &revision)
			if err != nil {
				return err
			}
		}
		if target := in.Fields["thread"]; target != "" {
			if !h.simulated {
				g, err := h.guideGuest(ctx, tx, v, target)
				if err != nil {
					return err
				}
				recipient = g.recipientHash()
			}
			if err := v.checkAgodaThread(ctx, tx, h.mapping, in, in.Fields); err != nil {
				return err
			}
			if !v.lodgingInbox() {
				return workConflict("Verify traveler messaging access in Partner Central.")
			}
			if v.Rental != nil && !v.Rental.Inbox {
				return workConflict("Verify the Vrbo rental inbox before preparing a traveler action.")
			}
			err := tx.QueryRow(ctx, `SELECT id FROM guest_threads WHERE connection_id=$1 AND unit_id=$2 AND external_id=$3
                AND NOT ambiguous AND NOT purged AND retain_until>now() AND ($4 OR host_mapping=$5)
                AND ($6 OR reply_until>now()) AND CASE WHEN reference='' THEN $7::boolean ELSE $8::boolean END FOR UPDATE`,
				h.connection, h.unit, target, h.simulated, h.mapping, f.Number == 31, v.threadAccess(b.OpInquiries), v.threadAccess(b.OpConversations)).Scan(&thread)
			if err != nil {
				return err
			}
		}
		var scope string
		if !h.simulated && (f.Number == 18 || f.Number == 20) {
			var err error
			scope, err = h.reservationScope(ctx, tx, in.Fields)
			if err != nil {
				return err
			}
		}
		var id string
		err := tx.QueryRow(ctx, `INSERT INTO booking_host_actions AS a(id,mapping_id,actor,feature,fields,thread_id,stay_id,revision,reservation_scope,recipient_hash)
            VALUES ($1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9,'')::jsonb,$10) ON CONFLICT(id) DO UPDATE SET id=a.id
            WHERE a.night_field IS NULL AND a.reply_policy IS NULL AND a.mapping_id=excluded.mapping_id AND a.feature=excluded.feature AND a.fields=excluded.fields RETURNING id`,
			in.ID, h.mapping, h.admin, f.Number, in.Fields, thread, stay, revision, scope, recipient).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return workConflict("This action ID already belongs to a different preparation.")
		}
		return err
	}
	var fields map[string]string
	var recipient []byte
	var started *time.Time
	var outcome, receipt string
	var current, matching, threadValid bool
	err := tx.QueryRow(ctx, `SELECT a.fields,a.recipient_hash,a.started_at,coalesce(a.outcome,''),coalesce(a.receipt,''),
        a.stay_id IS NULL OR a.revision=s.revision,
        CASE WHEN a.feature=19 THEN s.state=a.fields->>'status' AND s.revision>a.revision
             WHEN a.feature=21 THEN s.state='cancelled' AND s.revision>a.revision
             WHEN a.feature=20 THEN s.state IN ('confirmed','active') AND s.revision>a.revision
                 AND s.arrival::text=a.fields->>'arrival' AND s.departure::text=a.fields->>'departure' ELSE true END,
        a.thread_id IS NULL OR (NOT t.ambiguous AND NOT t.purged AND t.retain_until>now() AND (a.feature=31 OR t.reply_until>now()))
        FROM booking_host_actions a LEFT JOIN booking_sync_stays s ON s.id=a.stay_id
        LEFT JOIN guest_threads t ON t.id=a.thread_id WHERE a.id=$1 AND a.mapping_id=$2 AND a.feature=$3 AND a.night_field IS NULL AND (a.reply_policy IS NOT NULL)=$4 FOR UPDATE OF a`,
		in.ID, h.mapping, f.Number, in.inbox).Scan(&fields, &recipient, &started, &outcome, &receipt, &current, &matching, &threadValid)
	if err != nil {
		return err
	}
	if err := v.checkAgodaThread(ctx, tx, h.mapping, in, fields); err != nil {
		return err
	}
	if outcome != "" {
		if outcome == in.Action && receipt == in.Receipt {
			return nil
		}
		return workConflict("This preparation already has a recorded outcome.")
	}
	switch in.Action {
	case "start", "dispatch":
		if target := fields["thread"]; target != "" && !h.simulated {
			g, err := h.guideGuest(ctx, tx, v, target)
			if err != nil {
				return err
			}
			if f.Number >= 25 && f.Number <= 27 {
				if !bytes.Equal(recipient, g.recipientHash()) || g.Ambiguous {
					return workConflict("Recheck the guest and conversation before replying.")
				}
				if err := checkGuestDuplicate(ctx, tx, h.mapping, target, fields["draft"]); err != nil {
					return err
				}
			}
		}
		if f.Number >= 7 && f.Number <= 12 {
			var pending bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_listing_heads WHERE target=$1 AND snapshot->>'requested'<>''
				UNION ALL SELECT FROM booking_host_actions WHERE mapping_id=$1::text::uuid AND feature BETWEEN 7 AND 12
				AND started_at IS NOT NULL AND checked_at IS NULL)`, h.mapping).Scan(&pending); err != nil {
				return err
			}
			if pending {
				return workConflict("Check the outstanding action under Property listings first.")
			}
		}
		if fields["decision"] == "accept" || fields["decision"] == "create" || fields["inventory"] == "release" {
			if err := checkListingSales(ctx, tx, h.connection, h.unit, h.mapping); err != nil {
				return err
			}
		}
		if in.Action == "dispatch" && v.Lodging == nil && v.Agoda == nil {
			return pgx.ErrNoRows
		}
		if started != nil || !current || !threadValid {
			return workConflict("Check the latest stay, conversation and action status before proceeding.")
		}
		if !h.simulated && (v.Room != nil || h.account.Channel == b.Airbnb) && f.Number >= 14 && f.Number <= 17 {
			grant := bookingSource(h.admin, h.account).Nightly[h.mapping]
			ops := f.Operations
			if f.Number == 14 {
				ops = []b.Operation{b.Operation("availability." + fields["inventory"])}
			}
			for _, op := range ops {
				if len(v.Methods[b.OpSync]) == 0 || !slices.Contains(grant.Manual, op) {
					return workConflict("Verify manual permission for " + string(op) + " on this listing first.")
				}
			}
			if h.account.Channel == b.Airbnb && fields["currency"] != "" && fields["currency"] != grant.Currency {
				return workConflict("Check the verified currency before continuing.")
			}
		}
		if f.Number == 15 {
			plan := fields["ratePlan"]
			if plan == "" {
				plan = "standard"
			}
			if err = h.checkPlanPending(ctx, tx, plan, fields["arrival"], fields["departure"]); err != nil {
				return err
			}
		}
		if v.Lodging != nil || v.Agoda != nil {
			if err := h.startRoomAction(ctx, tx, v, in, f, fields); err != nil {
				return err
			}
		}
		if v.Rental != nil {
			if err := h.checkRentalStart(ctx, tx, f, fields); err != nil {
				return err
			}
		}
		if v.Room != nil && !h.simulated {
			if f.Number >= 25 && f.Number <= 27 && !v.Room.RequestMessaging {
				var inquiry bool
				if err := tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM booking_current_sources e JOIN booking_sync_stays s ON s.id=e.stay_id
                    WHERE e.mapping_id=a.mapping_id AND e.kind='reservation.read' AND s.kind='reservation.read'
                    AND s.identity='stay:'||t.reference AND s.unit_id=t.unit_id AND s.connection_id=t.connection_id)
                    FROM guest_threads t JOIN booking_host_actions a ON a.thread_id=t.id WHERE a.id=$1`, in.ID).Scan(&inquiry); err != nil {
					return err
				}
				if inquiry {
					return workConflict("Reply held. Check request-to-book messaging in the Extranet before replying manually.")
				}
			}
			if f.Number >= 14 && f.Number <= 17 && v.Room.Capacity != 1 {
				return workConflict("Check pooled room quantities directly in the Extranet.")
			}
			if plan := fields["ratePlan"]; plan != "" && !slices.ContainsFunc(v.Room.Plans, func(p channel.RatePlan) bool {
				return p.ID == plan && p.Occupancy == fields["occupancy"] && (fields["currency"] == "" || p.Currency == fields["currency"])
			}) {
				return workConflict("Check this room’s rate plan, occupancy and currency in the Extranet.")
			}
		}
		if err = validateHostFields(f, fields); err != nil {
			return err
		}
		var pending bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_host_actions WHERE mapping_id=$1 AND feature=$2
            AND started_at IS NOT NULL AND checked_at IS NULL
            AND thread_id IS NOT DISTINCT FROM (SELECT thread_id FROM booking_host_actions WHERE id=$3))`, h.mapping, f.Number, in.ID).Scan(&pending); err != nil {
			return err
		}
		if pending {
			return workConflict("Verify the previous action first. Do not repeat an uncertain change.")
		}
		if fields["decision"] == "accept" || fields["decision"] == "create" || fields["inventory"] == "release" || f.Number == 20 || f.Number == 10 {
			var conflict bool
			err = tx.QueryRow(ctx, `SELECT EXISTS(
                SELECT FROM booking_calendar_stays s JOIN booking_host_actions a ON a.id=$4 WHERE s.unit_id=$1
                AND s.id IS DISTINCT FROM a.stay_id AND s.state NOT IN ('cancelled','no_show') AND s.arrival<$3 AND s.departure>$2
                UNION ALL SELECT FROM booking_guarded_dates WHERE unit_id=$1 AND arrival<$3 AND departure>$2
                UNION ALL SELECT FROM booking_inventory_nights WHERE unit_id=$1 AND night>=$2 AND night<$3
                  AND (settings @> '{"maintenance":true}' OR settings @> '{"hold":true}'))`, h.unit, fields["arrival"], fields["departure"], in.ID).Scan(&conflict)
			if err != nil {
				return err
			}
			if conflict {
				return workConflict("The requested dates overlap occupied or disputed nights. Check the property calendar.")
			}
		}
		if !h.simulated && f.Number >= 18 && f.Number <= 21 {
			if err = h.startReservation(ctx, tx, v, in, fields); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, "UPDATE booking_host_actions SET started_at=clock_timestamp() WHERE id=$1", in.ID)
	case "discarded":
		if started != nil {
			return workConflict("Check the provider status before closing an action already started.")
		}
		_, err = tx.Exec(ctx, "UPDATE booking_host_actions SET outcome='discarded',checked_at=clock_timestamp() WHERE id=$1", in.ID)
	case "verified", "unchanged":
		if started == nil || !bookingText(in.Receipt) || in.Listing != h.listing {
			return invalidBooking("Check the listing ID and supply a provider receipt or status reference.")
		}
		if v.Agoda != nil && (in.Allocation != h.room || fields["thread"] != "" && in.Thread != fields["thread"]) {
			return invalidBooking("Check the original Agoda room and guest thread.")
		}
		if v.Lodging != nil {
			if in.Allocation != h.room || f.Number >= 25 && f.Number <= 27 && in.Thread != fields["thread"] {
				return invalidBooking("Check the original Expedia allocation and traveler thread.")
			}
		}
		if v.Rental != nil && f.Number >= 25 && f.Number <= 27 && in.Thread != fields["thread"] {
			return invalidBooking("Confirm the traveler thread after checking the Vrbo inbox.")
		}
		if !h.simulated && f.Number >= 18 && f.Number <= 21 {
			if err = h.verifyReservationAccess(v, f.Number, fields); err != nil {
				return err
			}
		}
		if f.Number == 19 && in.Action == "verified" && !matching {
			if err = h.recordVisit(ctx, tx, in, fields); err != nil {
				return err
			}
			matching = true
		}
		if in.Action == "verified" && !matching {
			return workConflict("Wait for a matching verified reservation update before confirming this change.")
		}
		if (fields["decision"] == "accept" || fields["decision"] == "create") && in.Action == "verified" {
			var accepted bool
			err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_current_sources e JOIN booking_sync_stays s ON s.id=e.stay_id
                WHERE e.mapping_id=$1 AND e.kind='reservation.read' AND s.identity='stay:'||$2 AND s.state IN ('confirmed','active')
                AND s.arrival=$3 AND s.departure=$4 AND e.received_at>=(SELECT started_at FROM booking_host_actions WHERE id=$5)
                AND e.state IN ('confirmed','active'))`, h.mapping, in.Reference, fields["arrival"], fields["departure"], in.ID).Scan(&accepted)
			if err != nil {
				return err
			}
			if !accepted {
				return workConflict("Wait for the verified confirmation code and matching dates.")
			}
		}
		if in.Action == "verified" && f.Number >= 10 && f.Number <= 12 {
			state := "published"
			if f.Number == 12 {
				state = "unlisted"
			} else if fields["sales"] == "pause" {
				state = "paused"
			}
			if err = h.recordGuideSales(ctx, tx, state, in); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE booking_host_actions SET outcome=$2,receipt=$3,checked_at=clock_timestamp() WHERE id=$1`, in.ID, in.Action, in.Receipt)
	default:
		return invalidBooking("Choose a host action.")
	}
	if err != nil {
		return err
	}
	if f.Number == 14 || f.Number >= 18 && f.Number <= 21 {
		return refreshUnitProtection(ctx, tx, h.unit)
	}
	return nil
}

// Enter the actual UID from the authorized export and corroborate it with
// an independent confirmation code. Dates alone never identify a stay.
func (h hostScope) linkBlock(ctx context.Context, tx pgx.Tx, v hostView, in hostCommand) error {
	if !bookingText(in.Receipt) || !bookingText(in.Reference) || !bookingText(in.UID) || in.Listing != h.listing {
		return invalidBooking("Verify the event UID, listing, confirmation code and host evidence.")
	}
	if err := requireBookingMethod(ctx, tx, h.connection, b.Calendar, b.OpAvailability); err != nil || (!slices.Contains(v.Methods[b.OpAvailability], b.Calendar) && !h.simulated) {
		return workConflict("Restore the authorized calendar first.")
	}
	key := calendarRecordKey(h.mapping, in.UID)
	var block, stay, cal, ref string
	err := tx.QueryRow(ctx, `SELECT a.id,b.id,x.id,y.id FROM booking_current_sources x JOIN booking_sync_stays a ON a.id=x.stay_id
        JOIN booking_calendar_events e ON e.mapping_id=x.mapping_id AND e.record_key=x.record_key
        JOIN booking_current_sources y ON y.mapping_id=x.mapping_id AND y.kind='reservation.read'
        JOIN booking_sync_stays b ON b.id=y.stay_id
        WHERE x.mapping_id=$1 AND x.record_key=$2 AND x.method='calendar' AND x.state='blocked'
        AND a.kind='availability.read' AND a.identity LIKE 'source:%' AND a.state='blocked' AND NOT e.detached AND e.disputed_for IS NULL
        AND y.method IN ('email','api') AND y.reference=$3 AND b.identity='stay:'||$3 AND b.kind='reservation.read'
        AND b.state NOT IN ('cancelled','no_show') AND y.state NOT IN ('cancelled','no_show')
        AND (a.unit_id,a.arrival,a.departure)=(b.unit_id,b.arrival,b.departure)
        AND (y.arrival,y.departure)=(b.arrival,b.departure)
        AND NOT EXISTS(SELECT FROM booking_current_sources other WHERE other.stay_id=b.id AND other.method='calendar')
        ORDER BY y.received_at DESC LIMIT 1`, h.mapping, key, in.Reference).Scan(&block, &stay, &cal, &ref)
	if errors.Is(err, pgx.ErrNoRows) {
		return workConflict("No independent reservation matches this anonymous UID and listing. Check the original records.")
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO booking_host_links(calendar_event,reservation_event,actor,evidence) VALUES($1,$2,$3,$4)`, cal, ref, h.admin, in.Receipt); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "UPDATE booking_sync_events SET stay_id=$2 WHERE stay_id=$1", block, stay); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "DELETE FROM booking_sync_stays WHERE id=$1", block); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE booking_calendar_events SET observation=jsonb_set(observation,'{reference}',to_jsonb($3::text)) WHERE mapping_id=$1 AND record_key=$2`, h.mapping, key, in.Reference)
	if err != nil {
		return err
	}
	return refreshUnitProtection(ctx, tx, h.unit)
}
