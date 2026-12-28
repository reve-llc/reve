package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/mail"
	"net/textproto"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/reve-llc/reve/server/integration"
)

// Roll back uncertain links and attachments but retain the original
// privately for reprocessing after a parser, mapping or reference correction.
type mailReview string

func (e mailReview) Error() string { return string(e) }

const checkMailRoute mailReview = "Verify the listing, unit and reservation reference before retrying."

func receiveBookingEmail(ctx context.Context, tx pgx.Tx, connection, admin string, route mailRoute, address, sender string, raw []byte) error {
	msg, messageID, err := readBookingMail(raw, sender)
	if err != nil {
		return err
	}
	// Relay retries may add Received headers. Bind the ID to the verified
	// origin, MIME interpretation and payload instead of the transport trace.
	content, err := io.ReadAll(msg.Body)
	if err != nil {
		return err
	}
	msg.Body = bytes.NewReader(content)
	header, err := json.Marshal([][]string{{sender}, msg.Header["Content-Type"], msg.Header["Content-Disposition"], msg.Header["Content-Transfer-Encoding"]})
	if err != nil {
		return err
	}
	h := sha256.New()
	h.Write(header)
	h.Write(content)
	sum := h.Sum(nil)
	var id string
	err = tx.QueryRow(ctx, `INSERT INTO booking_email_deliveries(connection_id,sender,message_id,fingerprint,original,recipient)
		VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING RETURNING id`, connection, sender, messageID, sum, raw, address).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		var same bool
		if err := tx.QueryRow(ctx, `SELECT fingerprint=$3 FROM booking_email_deliveries
			WHERE connection_id=$1 AND message_id=$2`, connection, messageID, sum).Scan(&same); err != nil {
			return err
		}
		if !same {
			return workConflict("The Message-ID already identifies another delivery.")
		}
		return nil
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE booking_email_sources SET verified_at=now() WHERE connection_id=$1`, connection); err != nil {
		return err
	}
	return processBookingEmail(ctx, tx, connection, admin, id, route, msg)
}

func processBookingEmail(ctx context.Context, tx pgx.Tx, connection, admin, id string, route mailRoute, msg *mail.Message) error {
	if !route.Simulated {
		if err := bookingSource(admin, route.Account).flagConflicts(ctx, tx, connection); err != nil {
			return err
		}
	}
	var noticeID, reason string
	var disputed, held *bookingNotice
	outcome := "linked"
	parser := "synthetic/v1"
	if !route.Simulated {
		parser = reservationMailFormats[route.Account.Channel].version
	}
	err := pgx.BeginFunc(ctx, tx, func(work pgx.Tx) error {
		var parts emailParts
		if err := parts.read(textproto.MIMEHeader(msg.Header), msg.Body, 0); err != nil {
			return mailReview(err.Error())
		}
		n, err := parseBookingNotice(parts.text, route)
		if err != nil {
			return mailReview(err.Error())
		}
		op := map[string]integration.Operation{"reservation": integration.OpReservations, "message": integration.OpMessages, "payout": integration.OpPayouts, "claim": integration.OpClaims}[n.Kind]
		if err = requireBookingMethod(ctx, work, connection, integration.Email, op); err != nil {
			return err
		}
		if !route.Simulated && n.Kind == "message" {
			other := integration.OpConversations
			if n.Inquiry || n.Reference == "" {
				other = integration.OpInquiries
			}
			if n.Stage == "request" {
				other = integration.OpRequests
			}
			if err = requireBookingMethod(ctx, work, connection, integration.Email, other); err != nil {
				return err
			}
		}
		// Production reservations trust text only. Validate MIME above but
		// never persist files or require a file grant to protect the stay.
		if !route.Simulated && n.Kind == "reservation" {
			parts.files = nil
		}
		if n.Kind == "reservation" && n.State != "cancelled" && n.State != "no_show" {
			disputed = &n
		}
		// Identify a verified reservation before any room-specific work.
		// A missing assignment would otherwise roll back even the routing
		// identifiers with the ingestion savepoint.
		if n.RoomType != "" && n.Unit == "?" {
			// Hold candidate rooms for review without advertising a fictitious allocation.
			return pgx.ErrNoRows
		}
		if n.Kind == "reservation" && n.Unit != "" {
			var mapped bool
			err := work.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_listings l
				JOIN booking_mappings m ON m.listing_key=l.id AND m.ended_at IS NULL
				WHERE l.connection_id=$1 AND l.listing_id=$2 AND l.external_unit_id=$3 AND l.state='confirmed')`,
				connection, n.Listing, n.Unit).Scan(&mapped)
			if err != nil {
				return err
			}
			if !mapped {
				held = &n
				return pgx.ErrNoRows
			}
		}
		var rentalMapping string
		if !route.Simulated && (route.Account.Channel == integration.Vrbo || route.Account.Channel == integration.Expedia || route.Account.Channel == integration.Agoda) {
			if err := work.QueryRow(ctx, `SELECT m.id FROM booking_mappings m JOIN booking_listings l ON m.listing_key=l.id
				WHERE l.connection_id=$1 AND l.listing_id=$2 AND l.external_unit_id=$3 AND l.state='confirmed' AND m.ended_at IS NULL`,
				connection, n.Listing, n.Unit).Scan(&rentalMapping); err != nil {
				return err
			}
			cfg := bookingSource(admin, route.Account)
			if route.Account.Channel == integration.Agoda {
				a := cfg.agodaRoom(rentalMapping, n.Listing, n.Unit)
				if !a.Allows(integration.Email, op) {
					return checkMailRoute
				}
				if n.Kind == "message" {
					kind := integration.OpConversations
					if n.Reference == "" {
						kind = integration.OpInquiries
					}
					grant := a.Thread(n.Thread)
					if grant.State == "" || !a.Allows(integration.Email, kind) {
						return checkMailRoute
					}
					if len(parts.files) > 0 && (!grant.Files || !a.Allows(integration.Email, integration.OpAttachment)) {
						parts.files = nil
						outcome = "file omitted"
					}
				}
			} else if route.Account.Channel == integration.Expedia {
				a := cfg.lodging(rentalMapping, n.Listing, n.Unit)
				other := integration.OpConversations
				if n.Reference == "" {
					other = integration.OpInquiries
				}
				if n.RoomType != "" && n.RoomType != a.Type || !slices.Contains(a.Email, op) || n.Kind == "message" && !slices.Contains(a.Email, other) || len(parts.files) > 0 && !slices.Contains(a.Email, integration.OpAttachment) {
					return checkMailRoute
				}
			} else if rental := cfg.rentalAccess(rentalMapping, n.Listing, n.Unit); rental.Owner == "" || n.Kind == "message" && !rental.Inbox {
				return checkMailRoute
			}
		}
		if len(parts.files) > 0 {
			if err = requireBookingMethod(ctx, work, connection, integration.Email, integration.OpAttachment); err != nil {
				var denied *integration.CapabilityError
				if route.Simulated || route.Account.Channel != integration.Agoda || !errors.As(err, &denied) {
					return err
				}
				parts.files = nil
				outcome = "file omitted"
			}
		}
		var same, allowed bool
		err = work.QueryRow(ctx, `SELECT n.id,n.details=$5::jsonb, EXISTS (
			SELECT FROM booking_units u JOIN property_members p ON p.property_id=u.property_id
			WHERE u.id=n.unit_id AND p.user_id=$6)
			FROM booking_email_notices n WHERE n.connection_id=$1 AND n.kind=$2 AND n.record_key=$3 AND n.revision=$4`,
			connection, n.Kind, n.Record, n.Revision, n, admin).Scan(&noticeID, &same, &allowed)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			noticeID, err = linkBookingEmail(ctx, work, connection, admin, id, n)
			if err != nil {
				return err
			}
		case err != nil:
			return err
		case !allowed:
			return checkMailRoute
		case !same:
			return mailReview("A different notification already uses this record and revision.")
		default:
			outcome = "duplicate"
		}
		if n.Kind == "message" {
			if err := importGuestEmail(ctx, work, noticeID, connection, n, parts.files); err != nil {
				return err
			}
		}
		if !route.Simulated && n.Kind == "message" {
			tag, err := work.Exec(ctx, `UPDATE guest_threads t SET host_mapping=m.id
                FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key,
                booking_email_notices n JOIN guest_messages g ON g.id=n.guest_message_id
                WHERE n.id=$1 AND t.id=g.thread_id AND l.connection_id=t.connection_id
                AND l.listing_id=$2 AND l.external_unit_id=$3 AND m.ended_at IS NULL AND m.unit_id=t.unit_id
                AND (t.host_mapping IS NULL OR t.host_mapping=m.id)`, noticeID, n.Listing, n.Unit)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return checkMailRoute
			}
		}
		if route.Account.Channel == integration.Vrbo && rentalMapping != "" && n.Thread != "" && bookingSource(admin, route.Account).Vrbo[rentalMapping].Inbox {
			if err := linkRentalThread(ctx, work, connection, rentalMapping, n.Thread); err != nil {
				return err
			}
		}
		for _, file := range parts.files {
			digest := sha256.Sum256(file.Content)
			if _, err = work.Exec(ctx, `INSERT INTO booking_email_files(notice_id,fingerprint,media_type,content)
				VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, noticeID, digest[:], file.MediaType, file.Content); err != nil {
				return err
			}
		}
		return nil
	})
	var review mailReview
	var denied *integration.CapabilityError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		reason = checkMailRoute.Error()
	case errors.As(err, &review):
		reason = review.Error()
	case errors.As(err, &denied):
		reason = "Restore this method's read permissions before retrying."
	case err != nil:
		return err
	}
	if held != nil {
		var arrival, departure *string
		if disputed != nil {
			arrival, departure = &held.Arrival, &held.Departure
		}
		if _, err := tx.Exec(ctx, `UPDATE booking_email_deliveries SET listing_id=$2,external_unit_id=$3,
			arrival=$4,departure=$5 WHERE id=$1`, id, held.Listing, held.Unit, arrival, departure); err != nil {
			return err
		}
	}
	if reason != "" {
		outcome, noticeID = "review", ""
		// The savepoint withheld the ambiguous link. Keep credible dates on
		// a confirmed assignment even when the sender reused a revision.
		// On retries a pre-assignment delivery still has its own date
		// guard. Do not duplicate it with a permanent dispute stay.
		var guarded bool
		if disputed != nil && held == nil {
			if check := tx.QueryRow(ctx, `SELECT arrival IS NOT NULL FROM booking_email_deliveries WHERE id=$1`, id).Scan(&guarded); check != nil {
				return check
			}
		}
		if !guarded && disputed != nil && (errors.Is(err, pgx.ErrNoRows) || errors.As(err, &review)) {
			if disputed.RoomType != "" && errors.Is(err, pgx.ErrNoRows) {
				s := bookingStream{ConnectionID: connection, Account: route.Account, Method: integration.Email}
				if err = s.holdExpediaRooms(ctx, tx, disputed.observation(1, id), disputed.RoomType); err != nil && !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
			} else if err = protectUnmatched(ctx, tx, connection, id, disputed.observation(1, id)); err != nil {
				return err
			}
		}
	}
	_, err = tx.Exec(ctx, `UPDATE booking_email_deliveries SET outcome=$2,reason=$3,notice_id=NULLIF($4,'')::uuid,
		parser=$5,attempts=attempts+1,original=CASE WHEN $2='review' THEN original END WHERE id=$1`, id, outcome, reason, noticeID, parser)
	return err
}

// Called with the connection locked. Route the reservation through the same
// ordered stream used by the API and calendars. Other notices cannot change a
// stay, authorize a send, create a payment or post a ledger entry.
func linkBookingEmail(ctx context.Context, tx pgx.Tx, connection, admin, id string, n bookingNotice) (string, error) {
	var event, stay, unit string
	if n.Kind == "reservation" {
		stream, err := openBookingStream(ctx, tx, admin, connection, integration.Email, integration.OpReservations)
		if err != nil {
			return "", err
		}
		var pos int64
		err = tx.QueryRow(ctx, `SELECT COALESCE(MAX(position),0)+1 FROM booking_sync_events WHERE stream_id=$1`, stream.ID).Scan(&pos)
		if err != nil {
			return "", err
		}
		if err = stageBookingPage(ctx, tx, stream, []bookingObservation{n.observation(pos, "email:"+id)}); err != nil {
			return "", err
		}
		if err = pollBookingPage(ctx, tx, stream, time.Now().UTC(), false); err != nil {
			return "", err
		}
		err = tx.QueryRow(ctx, `SELECT e.id,b.id,b.unit_id FROM booking_sync_events e JOIN booking_sync_stays b ON b.id=e.stay_id
			WHERE e.stream_id=$1 AND e.position=$2 AND e.result IN ('applied','linked','stale')`, stream.ID, pos).Scan(&event, &stay, &unit)
		if err != nil {
			return "", err
		}
	} else {
		err := tx.QueryRow(ctx, `SELECT m.unit_id FROM booking_listings l JOIN booking_mappings m ON m.listing_key=l.id AND m.ended_at IS NULL
			WHERE l.connection_id=$1 AND l.listing_id=$2 AND l.external_unit_id=$3 AND l.state='confirmed'`,
			connection, n.Listing, n.Unit).Scan(&unit)
		if err != nil {
			return "", err
		}
		// A later revision cannot silently move evidence between units or
		// replace a previously established reservation link.
		var conflict bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_email_notices
			WHERE connection_id=$1 AND kind=$2 AND record_key=$3 AND
			(unit_id<>$4 OR (details->>'Reference'<>'' AND details->>'Reference'<>$5)))`,
			connection, n.Kind, n.Record, unit, n.Reference).Scan(&conflict); err != nil {
			return "", err
		}
		if conflict {
			return "", checkMailRoute
		}
		if n.Reference != "" {
			err = tx.QueryRow(ctx, `SELECT id FROM booking_sync_stays WHERE connection_id=$1 AND identity=$2 AND unit_id=$3 AND kind=$4`,
				connection, "stay:"+n.Reference, unit, integration.OpReservations).Scan(&stay)
			if err != nil && !(n.Kind == "message" && n.Thread != "" && errors.Is(err, pgx.ErrNoRows)) {
				return "", err
			}
		}
	}
	var notice string
	err := tx.QueryRow(ctx, `INSERT INTO booking_email_notices(connection_id,unit_id,stay_id,event_id,kind,record_key,revision,details)
		VALUES($1,$2,NULLIF($3,'')::uuid,NULLIF($4,'')::uuid,$5,$6,$7,$8) RETURNING id`,
		connection, unit, stay, event, n.Kind, n.Record, n.Revision, n).Scan(&notice)
	return notice, err
}
