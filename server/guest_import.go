package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

// Synthetic incremental API and authorized notifications share this identity.
// A provider record is immutable at one revision, regardless of transport.
type guestIncoming struct {
	ConnectionID string    `json:"connectionId"`
	UnitID       string    `json:"unitId"`
	Thread       string    `json:"thread"`
	Reference    string    `json:"reference"`
	ExternalID   string    `json:"externalId"`
	Revision     int64     `json:"revision"`
	Author       string    `json:"author"`
	SentAt       time.Time `json:"sentAt"`
	ReplyUntil   time.Time `json:"replyUntil"`
	RetainUntil  time.Time `json:"retainUntil"`
	Body         string    `json:"body"`
	File         []byte    `json:"file"`
}

func guestText(body string) bool {
	return strings.TrimSpace(body) != "" && len(body) <= 4000 && !strings.ContainsRune(body, 0)
}

func guestMedia(data []byte) (string, error) {
	media := http.DetectContentType(data)
	if len(data) > 1<<20 || (media != "application/pdf" && media != "image/jpeg" && media != "image/png") {
		return "", invalidBooking("Choose a JPEG, PNG or PDF up to 1 MiB.")
	}
	return media, nil
}

func saveGuestFile(ctx context.Context, tx pgx.Tx, message, source string, data []byte) error {
	media, err := guestMedia(data)
	if err != nil {
		return err
	}
	hash := sha256.Sum256(data)
	_, err = tx.Exec(ctx, `WITH saved AS (
        INSERT INTO guest_files AS f(message_id,source,media_type,fingerprint,content)
        VALUES($1,$2,$3,$4,$5) ON CONFLICT(message_id,fingerprint) DO UPDATE SET source=f.source RETURNING id
    ) INSERT INTO guest_file_sources SELECT id,$2 FROM saved WHERE $2 IN ('api','email') ON CONFLICT DO NOTHING`, message, source, media, hash[:], data)
	return err
}

func (m guestIncoming) importAPI(ctx context.Context, tx pgx.Tx, admin string) (string, error) {
	if !validID(m.UnitID) || !validID(m.ConnectionID) || !bookingText(m.Author) || m.SentAt.IsZero() {
		return "", invalidBooking("Supply the mapped unit, account, guest and original time.")
	}
	var property string
	if err := tx.QueryRow(ctx, `SELECT property_id FROM booking_units WHERE id=$1`, m.UnitID).Scan(&property); err != nil {
		return "", err
	}
	p, err := loadBookingPolicy(ctx, tx, admin, m.ConnectionID, property)
	if err != nil {
		return "", err
	}
	if err = lockReservationUnit(ctx, tx, p, m.UnitID); err != nil {
		return "", err
	}
	if err = requireBookingMethod(ctx, tx, m.ConnectionID, b.OfficialAPI, b.OpMessages); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", workConflict("Authorize the simulated API in Booking accounts before importing messages.")
		}
		return "", err
	}
	var files []emailFile
	if m.File != nil {
		if err = requireBookingMethod(ctx, tx, m.ConnectionID, b.OfficialAPI, b.OpAttachment); err != nil {
			return "", err
		}
		files = []emailFile{{Content: m.File}}
	}
	thread, _, err := m.merge(ctx, tx, "api", files)
	if errors.Is(err, checkMailRoute) {
		return "", workConflict("Ambiguous guest, thread or revision. Check the original record before importing.")
	}
	return thread, err
}

func importGuestEmail(ctx context.Context, tx pgx.Tx, notice, connection string, n bookingNotice, files []emailFile) error {
	m := guestIncoming{ConnectionID: connection, ExternalID: n.Record, Revision: n.Revision, Thread: n.Thread, Reference: n.Reference, Author: n.Author, Body: n.Text}
	if err := tx.QueryRow(ctx, `SELECT unit_id FROM booking_email_notices WHERE id=$1`, notice).Scan(&m.UnitID); err != nil {
		return err
	}
	// Older templates supplied only a reservation. Use an exact link or
	// retain a read-only notice for review. Never infer a thread from dates.
	if m.Thread == "" && n.Reference != "" {
		rows, err := tx.Query(ctx, `SELECT external_id FROM guest_threads WHERE connection_id=$1 AND unit_id=$2 AND reference=$3 LIMIT 2`, connection, m.UnitID, n.Reference)
		threads, err := collect(rows, err, pgx.RowTo[string])
		if err != nil {
			return err
		}
		if len(threads) > 1 {
			return checkMailRoute
		}
		if len(threads) == 1 {
			m.Thread = threads[0]
		}
	}
	unverified := m.Thread == ""
	if unverified {
		// No participant can be identified. Preserve the email review path.
		if m.Reference == "" {
			return mailReview("Include a thread ID or an exact reservation reference.")
		}
		m.Thread = "stay:" + m.Reference
	}
	if n.ReplyUntil != "" && n.SentAt == "" {
		return mailReview("Include the original timestamp when specifying a reply deadline.")
	}
	for _, field := range []struct {
		text   string
		target *time.Time
	}{{n.SentAt, &m.SentAt}, {n.ReplyUntil, &m.ReplyUntil}, {n.RetainUntil, &m.RetainUntil}} {
		if field.text != "" {
			t, err := time.Parse(time.RFC3339, field.text)
			if err != nil {
				return mailReview("Use RFC 3339 timestamps for guest messages.")
			}
			*field.target = t
		}
	}
	thread, message, err := m.merge(ctx, tx, "email", files)
	if err != nil {
		var fault *workFault
		if errors.As(err, &fault) {
			return mailReview("Check the thread, retention window and message fields.")
		}
		return err
	}
	if n.Participant != "" {
		tag, err := tx.Exec(ctx, `UPDATE guest_threads SET participant=$2
            WHERE id=$1 AND (participant='' OR participant=$2)`, thread, n.Participant)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return checkMailRoute
		}
	}
	if unverified {
		if _, err = tx.Exec(ctx, `UPDATE guest_threads SET ambiguous=true WHERE id=$1`, thread); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE booking_email_notices SET guest_message_id=$2 WHERE id=$1`, notice, message)
	return err
}

// Account is locked by the caller. Reject contradictory identifiers before
// copying content or files into a participant's timeline.
func (m guestIncoming) merge(ctx context.Context, tx pgx.Tx, source string, files []emailFile) (string, string, error) {
	if !bookingText(m.Thread) || !bookingText(m.ExternalID) || m.Revision < 1 || !guestText(m.Body) ||
		m.Reference != "" && !bookingText(m.Reference) || m.Author != "" && !bookingText(m.Author) {
		return "", "", invalidBooking("Check the message, thread, guest and revision.")
	}
	now := time.Now().UTC()
	if !m.RetainUntil.IsZero() && !m.RetainUntil.After(now) {
		return "", "", invalidBooking("The retention window has ended.")
	}
	if m.SentAt.After(now.Add(5 * time.Minute)) {
		return "", "", invalidBooking("Verify the original message time.")
	}
	var thread string
	// A nonempty reference may name only this unit and this inquiry.
	var conflict bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(
         SELECT FROM booking_inquiries WHERE connection_id=$1 AND reference=$2 AND (unit_id<>$3 OR thread_id<>$4)
         UNION ALL SELECT FROM booking_sync_stays WHERE connection_id=$1 AND identity='stay:'||$2 AND unit_id<>$3
         UNION ALL SELECT FROM guest_messages g JOIN guest_threads t ON t.id=g.thread_id
         WHERE g.connection_id=$1 AND g.external_id=$5 AND g.operation_id IS NULL AND t.external_id<>$4)`,
		m.ConnectionID, m.Reference, m.UnitID, m.Thread, m.ExternalID).Scan(&conflict); err != nil {
		return "", "", err
	}
	if conflict {
		return "", "", checkMailRoute
	}
	sent := m.SentAt
	if sent.IsZero() {
		// Legacy simulated mail has no timestamp. Revisions keep the first
		// known send time even when imported after later messages.
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT sent_at FROM guest_messages
			WHERE connection_id=$1 AND external_id=$2 AND operation_id IS NULL ORDER BY revision LIMIT 1), $3)`,
			m.ConnectionID, m.ExternalID, now).Scan(&sent); err != nil {
			return "", "", err
		}
	}
	var reply, retain *time.Time
	if !m.ReplyUntil.IsZero() {
		reply = &m.ReplyUntil
	}
	if !m.RetainUntil.IsZero() {
		retain = &m.RetainUntil
	}
	err := tx.QueryRow(ctx, `INSERT INTO guest_threads AS t(connection_id,unit_id,external_id,guest,reference,reply_until,retain_until,window_at)
      VALUES($1,$2,$3,$4,$5,coalesce($6::timestamptz,$8::timestamptz+interval '7 days'),
        least($7::timestamptz,now()+interval '90 days'),CASE WHEN $6 IS NOT NULL THEN $8::timestamptz END)
      ON CONFLICT(connection_id,external_id) DO UPDATE SET
       reference=coalesce(nullif(t.reference,''),excluded.reference),guest=coalesce(nullif(t.guest,''),excluded.guest),
       reply_until=CASE WHEN excluded.window_at>t.window_at OR t.window_at IS NULL AND excluded.window_at IS NOT NULL
         THEN excluded.reply_until WHEN excluded.window_at=t.window_at THEN least(t.reply_until,excluded.reply_until) ELSE t.reply_until END,
       window_at=greatest(t.window_at,excluded.window_at),retain_until=least(t.retain_until,excluded.retain_until)
      WHERE t.unit_id=excluded.unit_id AND (t.reference='' OR $5='' OR t.reference=$5)
        AND (t.guest='' OR $4='' OR t.guest=$4) AND NOT t.purged AND t.retain_until>now()
      RETURNING id`, m.ConnectionID, m.UnitID, m.Thread, m.Author, m.Reference, reply, retain, sent).Scan(&thread)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", checkMailRoute
	}
	if err != nil {
		return "", "", err
	}
	var message string
	err = tx.QueryRow(ctx, `INSERT INTO guest_messages AS g(connection_id,thread_id,external_id,revision,author,sent_at,body,source)
        VALUES($1,$2,$3,$4,$5,$6,$7,$8)
        ON CONFLICT(connection_id,external_id,revision) WHERE operation_id IS NULL DO UPDATE SET
        author=coalesce(nullif(g.author,''),excluded.author),
        sent_at=CASE WHEN g.source='email' AND $8='api' THEN excluded.sent_at ELSE g.sent_at END,
        source=CASE WHEN $8='api' THEN 'api' ELSE g.source END
        WHERE g.thread_id=excluded.thread_id AND g.body=excluded.body
         AND (g.author='' OR excluded.author='' OR g.author=excluded.author)
         AND (g.source='email' OR $9 OR g.sent_at=excluded.sent_at)
        RETURNING id`, m.ConnectionID, thread, m.ExternalID, m.Revision, m.Author, sent, m.Body, source, m.SentAt.IsZero()).Scan(&message)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", checkMailRoute
	}
	if err != nil {
		return "", "", err
	}
	if source == "email" || source == "api" {
		if _, err = tx.Exec(ctx, "INSERT INTO guest_message_sources VALUES ($1,$2) ON CONFLICT DO NOTHING", message, source); err != nil {
			return "", "", err
		}
	}
	for _, f := range files {
		if err = saveGuestFile(ctx, tx, message, source, f.Content); err != nil {
			return "", "", err
		}
	}
	return thread, message, nil
}
