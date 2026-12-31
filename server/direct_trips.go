package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

const directCookie = "reve_guest"

func directHash(r *http.Request) []byte {
	c, err := r.Cookie(directCookie)
	if err != nil || !validToken(c.Value) {
		return nil
	}
	return tokenHash(c.Value)
}

// Issue the cookie before the first inquiry so a lost response to the
// inquiry can be retried with the same browser identity and operation ID.
func (a *app) directSession(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := &http.Cookie{Name: directCookie, Path: "/api/v1/direct", HttpOnly: true, Secure: !a.localHTTP, SameSite: http.SameSiteStrictMode, MaxAge: -1}
	if r.Method == http.MethodDelete {
		if _, err := a.db.Exec(ctx, "UPDATE direct_sessions SET token_hash=NULL WHERE token_hash=$1", directHash(r)); err != nil {
			serverError(w, err)
			return
		}
	} else {
		if !a.allowAuthAttempts(w, r, authBudget{"direct-session", 150, time.Minute}) {
			return
		}
		var exists bool
		if err := a.db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM direct_sessions WHERE token_hash=$1 AND expires_at>now())", directHash(r)).Scan(&exists); err != nil {
			serverError(w, err)
			return
		}
		if exists {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		c.Value, c.MaxAge = token(), 90*86400
		if _, err := a.db.Exec(ctx, "INSERT INTO direct_sessions(token_hash) VALUES($1)", tokenHash(c.Value)); err != nil {
			serverError(w, err)
			return
		}
	}
	http.SetCookie(w, c)
	w.WriteHeader(http.StatusNoContent)
}

type directCommand struct {
	Rating       int           `json:"rating,omitempty"`
	Revision     int64         `json:"revision,omitempty"`
	QuoteID      string        `json:"quoteId,omitempty"`
	ExpiresAt    *time.Time    `json:"expiresAt,omitempty"`
	File         []byte        `json:"file,omitempty"`
	QuotedNights []directNight `json:"quotedNights,omitempty"`
	directDates
	ID       string         `json:"id"`
	Action   string         `json:"action"`
	Quote    inventoryMoney `json:"quote"`
	Guest    string         `json:"guest"`
	Body     string         `json:"body"`
	Category string         `json:"category"`
	Refund   int64          `json:"refund"`
}

type directTrip struct {
	Translations map[string]map[string]string `json:"translations,omitempty"`
	Review       *tripReview                  `json:"review,omitempty"`
	Native       bool                         `json:"native,omitempty"`
	Policies     string                       `json:"policies,omitempty"`
	QuoteExpiry  *time.Time                   `json:"quoteExpiry,omitempty"`
	Revision     int64                        `json:"revision,omitempty"`
	Change       *directChangeView            `json:"change,omitempty"`
	QuotedNights []directNight                `json:"quotedNights,omitempty"`
	History      json.RawMessage              `json:"history,omitempty"`
	directDates
	Title    string          `json:"title,omitempty"`
	ID       string          `json:"id"`
	Quote    inventoryMoney  `json:"quote"`
	State    string          `json:"state"`
	Until    *time.Time      `json:"until,omitempty"`
	Messages json.RawMessage `json:"messages,omitempty"`
	Cases    []directCase    `json:"cases,omitempty"`

	connection, property, unit string
	thread, stay, ref          string
}

// Bind the session to the original inquiry, thread and converted stay.
// No workspace profile, email, reservation reference or URL grants access.
const tripQuery = `SELECT NOT c.simulated,coalesce(d.policies,''),d.translations,d.quote_expires_at,i.id,c.external_id,coalesce(d.listing_title,''),coalesce(s.arrival,i.arrival)::text,coalesce(s.departure,i.departure)::text,
    d.guests,d.currency,d.amount,coalesce(s.state,CASE WHEN i.state='request' AND i.expires_at<=clock_timestamp()
        THEN 'expired' ELSE i.state END),CASE WHEN i.state='request' THEN i.expires_at END,
    c.id,u.property_id,u.id,t.id,coalesce(s.id::text,''),i.reference
    FROM direct_trips d JOIN booking_inquiries i ON i.id=d.inquiry_id
    JOIN booking_connections c ON c.id=i.connection_id AND c.channel='direct' AND (c.simulated OR c.direct_quote_key IS NOT NULL)
    JOIN booking_units u ON u.id=i.unit_id AND u.simulated=c.simulated JOIN property_members pm ON pm.property_id=u.property_id AND pm.user_id=c.manager_id
    JOIN guest_threads t ON t.connection_id=c.id AND t.unit_id=u.id AND t.external_id=i.thread_id AND t.reference=i.reference
    LEFT JOIN booking_sync_stays s ON s.id=i.stay_id AND s.unit_id=u.id AND s.connection_id=c.id
        AND s.identity='stay:'||i.reference AND s.kind='reservation.read'
    WHERE d.session_id=$1 AND ($2='' OR i.id=nullif($2,'')::uuid) AND (i.stay_id IS NULL OR s.id IS NOT NULL)
    AND NOT t.ambiguous AND NOT t.purged AND t.retain_until>clock_timestamp()
    ORDER BY i.arrival DESC,i.id`

func directTrips(ctx context.Context, tx pgx.Tx, session, id string) ([]directTrip, error) {
	rows, err := tx.Query(ctx, tripQuery, session, id)
	return collect(rows, err, func(row pgx.CollectableRow) (directTrip, error) {
		var t directTrip
		err := row.Scan(&t.Native, &t.Policies, &t.Translations, &t.QuoteExpiry, &t.ID, &t.Listing, &t.Title, &t.Arrival, &t.Departure, &t.Guests, &t.Quote.Currency, &t.Quote.Amount, &t.State, &t.Until,
			&t.connection, &t.property, &t.unit, &t.thread, &t.stay, &t.ref)
		return t, err
	})
}

func loadTrip(ctx context.Context, tx pgx.Tx, session, id string) (directTrip, bookingPolicy, error) {
	var t directTrip
	var p bookingPolicy
	if !validID(id) {
		return t, p, pgx.ErrNoRows
	}
	var admin, connection, property string
	err := tx.QueryRow(ctx, `SELECT c.manager_id,c.id,u.property_id FROM direct_trips d JOIN booking_inquiries i ON i.id=d.inquiry_id
        JOIN booking_connections c ON c.id=i.connection_id JOIN booking_units u ON u.id=i.unit_id
        WHERE d.session_id=$1 AND i.id=$2`, session, id).Scan(&admin, &connection, &property)
	if err != nil {
		return t, p, err
	}
	p, err = loadBookingPolicy(ctx, tx, admin, connection, property)
	if err != nil {
		return t, p, err
	}
	trips, err := directTrips(ctx, tx, session, id)
	if err != nil {
		return t, p, err
	}
	if len(trips) != 1 {
		return t, p, pgx.ErrNoRows
	}
	t = trips[0]
	return t, p, lockReservationUnit(ctx, tx, p, t.unit)
}

func (a *app) directTrips(w http.ResponseWriter, r *http.Request) {
	id, file := r.PathValue("id"), r.PathValue("file")
	w.Header().Set("Cache-Control", "private, no-store")
	mutate := r.Method == http.MethodPost
	renew := mutate && id == ""
	var in directCommand
	if mutate && (!readJSONLimit(w, r, &in, 2<<20) || !a.allowAuthAttempts(w, r, authBudget{"direct-action", 300, time.Minute})) {
		return
	}
	var result any
	var download caseFile
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		session, err := currentGuest(ctx, tx, r)
		if errors.Is(err, pgx.ErrNoRows) {
			if id == "" && !mutate {
				result = []directTrip{}
				return nil
			}
			return pgx.ErrNoRows
		}
		if err != nil {
			return err
		}
		if mutate {
			id, err = in.apply(ctx, tx, session, id)
			if err != nil {
				return err
			}
		}
		if id == "" {
			result, err = directTrips(ctx, tx, session, "")
			return err
		}
		t, p, err := loadTrip(ctx, tx, session, id)
		if err != nil {
			return err
		}
		if file != "" {
			return t.download(ctx, tx, p, r, &download)
		}
		if err = t.detail(ctx, tx, p); err != nil {
			return err
		}
		result = t
		if renew {
			_, err = tx.Exec(ctx, "UPDATE direct_sessions SET expires_at=now()+interval '90 days' WHERE id=$1", session)
		}
		return err
	})
	if err == nil && renew {
		c, _ := r.Cookie(directCookie)
		http.SetCookie(w, &http.Cookie{Name: directCookie, Value: c.Value, Path: "/api/v1/direct", HttpOnly: true, Secure: !a.localHTTP, SameSite: http.SameSiteStrictMode, MaxAge: 90 * 86400})
	}
	if err == nil && file != "" {
		download.serve(a, w, r)
		return
	}
	writeRecord(w, result, err)
}

func (in directCommand) apply(ctx context.Context, tx pgx.Tx, session, id string) (string, error) {
	if !validID(in.ID) {
		return "", invalidBooking("Supply a stable operation ID.")
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return "", err
	}
	hash := tokenHash(id + "\n" + string(raw))
	var prior string
	var same bool
	err = tx.QueryRow(ctx, `SELECT inquiry_id,fingerprint=$3 FROM direct_operations WHERE session_id=$1 AND operation_id=$2`, session, in.ID, hash).Scan(&prior, &same)
	if err == nil {
		if !same {
			return "", workConflict("This request already has a different action.")
		}
		return prior, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	var op string
	if err = tx.QueryRow(ctx, "SELECT gen_random_uuid()").Scan(&op); err != nil {
		return "", err
	}
	if id == "" {
		if in.Action != "inquire" && in.Action != "request" || !bookingText(in.Guest) || in.Action == "inquire" && !guestText(in.Body) {
			return "", invalidBooking("Enter a guest name and a question for an inquiry.")
		}
		id = op
		if err = in.start(ctx, tx, session, id); err != nil {
			return "", err
		}
	}
	t, p, err := loadTrip(ctx, tx, session, id)
	if err != nil {
		return "", err
	}
	if in.File != nil && (!t.Native || in.Action != "message") {
		return "", invalidBooking("Add files to a Direct trip message.")
	}
	switch in.Action {
	case "modify", "cancel":
		if err = t.change(ctx, tx, p, op, in); err != nil {
			return "", err
		}
	case "inquire", "request", "message":
		if in.Action == "inquire" && id != op {
			return "", invalidBooking("Use the existing conversation.")
		}
		if in.Body != "" || in.Action == "message" {
			if !guestText(in.Body) {
				return "", invalidBooking("Enter a message of up to 4,000 bytes.")
			}
			var message string
			err = tx.QueryRow(ctx, `INSERT INTO guest_messages(connection_id,thread_id,external_id,revision,author,sent_at,body,source)
                SELECT connection_id,id,$2,1,guest,clock_timestamp(),$3,'direct' FROM guest_threads WHERE id=$1 RETURNING id`, t.thread, op, in.Body).Scan(&message)
			if err == nil && in.File != nil {
				err = saveGuestFile(ctx, tx, message, "direct", in.File)
			}
			if err != nil {
				return "", err
			}
		}
		if in.Action == "request" {
			if err = t.hold(ctx, tx, p, op); err != nil {
				return "", err
			}
		}
	case "review":
		if err = t.review(ctx, tx, p, in); err != nil {
			return "", err
		}
	case "case":
		if err = t.openCase(ctx, tx, p, op, in); err != nil {
			return "", err
		}
	default:
		return "", invalidBooking("Choose a guest action.")
	}
	_, err = tx.Exec(ctx, `INSERT INTO direct_operations(session_id,operation_id,fingerprint,inquiry_id) VALUES($1,$2,$3,$4)`, session, in.ID, hash, id)
	return id, err
}

func (in directCommand) start(ctx context.Context, tx pgx.Tx, session, id string) error {
	s, err := directAccount(ctx, tx, in.Listing)
	if err != nil {
		return err
	}
	p, err := loadBookingPolicy(ctx, tx, s.admin, s.connection, s.property)
	if err != nil {
		return err
	}
	if !p.Simulator && !p.Native {
		return pgx.ErrNoRows
	}
	if err = lockReservationUnit(ctx, tx, p, s.unit); err != nil {
		return err
	}
	// Reload after locking so a concurrent pause, remap or price change wins.
	current, err := directAccount(ctx, tx, in.Listing)
	if err != nil {
		return err
	}
	if current.connection != s.connection || current.unit != s.unit || !current.open() {
		return workConflict("This listing is closed to new requests.")
	}
	q, err := current.quote(ctx, tx, in.directDates, "", "")
	if err != nil {
		return err
	}
	var policies string
	if current.native {
		if err = in.verifyQuote(current, in.directDates, q, ""); err != nil {
			return err
		}
		policies = current.content.Fields["policies"]
	} else {
		in.ExpiresAt = nil
	}
	if q.inventoryMoney != in.Quote || (current.native || in.QuotedNights != nil) && !slices.Equal(q.Nights, in.QuotedNights) {
		return workConflict("The price changed. Check the latest rates and fees before requesting.")
	}
	c := reservationCommand{Kind: "inquire", UnitID: s.unit, Arrival: in.Arrival, Departure: in.Departure, Reference: id, Thread: id, Guest: in.Guest}
	if err = c.startInquiry(ctx, tx, p, id); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE guest_threads SET reply_until=retain_until WHERE connection_id=$1 AND external_id=$2`, s.connection, id); err != nil {
		return err
	}
	var translations = make(map[string]map[string]string)
	title := directListings[current.property].name
	if current.content != nil {
		title = current.content.Fields["title"]
		for language, fields := range current.content.Translations {
			copy := map[string]string{}
			for _, key := range []string{"title", "policies"} {
				if key == "policies" && policies == "" {
					continue
				}
				if field := fields[key]; field.Text != "" {
					copy[key] = field.Text
				}
			}
			if len(copy) > 0 {
				translations[language] = copy
			}
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO direct_trips(inquiry_id,session_id,guests,currency,amount,listing_title,quoted_nights,quote_expires_at,policies,translations) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, id, session, in.Guests, q.Currency, q.Amount, title, q.Nights, in.ExpiresAt, policies, translations)
	return err
}

func (t directTrip) hold(ctx context.Context, tx pgx.Tx, p bookingPolicy, op string) error {
	method := b.Simulation
	if p.Native {
		method = b.Native
	}
	if t.State != "inquiry" || p.Routes[b.OpAcceptReservation].Effective != method {
		return workConflict("Requests are unavailable. Check this stay or message the property.")
	}
	until := time.Now().UTC().Add(15 * time.Minute)
	c := reservationCommand{Kind: "request", Target: t.ID, UnitID: t.unit, Revision: 1, ExpiresAt: &until, Arrival: t.Arrival, Departure: t.Departure}
	if err := c.recheckDirect(ctx, tx, p, ""); err != nil {
		return err
	}
	if err := c.startRequest(ctx, tx, p, op); err != nil {
		return err
	}
	_, result, err := mergeBookingStay(ctx, tx, bookingStream{ConnectionID: p.connection, Kind: b.OpAvailability}, t.unit,
		bookingObservation{Reference: t.ref, RecordID: t.ref, Arrival: t.Arrival, Departure: t.Departure, Revision: 1, State: "blocked"})
	if err != nil {
		return err
	}
	if result != "applied" {
		return workConflict("Check the existing reservation.")
	}
	// Use the same stored proposal, approval and automatic limit as the
	// staff calendar. No property work is scheduled for an occupancy block.
	return (reservationChange{ID: op, ConnectionID: p.connection, Action: "propose", Command: reservationCommand{
		Kind: "accept", UnitID: t.unit, Target: t.ID, Revision: 2}}).apply(ctx, tx, p.admin, p.property)
}

type directCase struct {
	ID       string            `json:"id"`
	Category string            `json:"category"`
	State    string            `json:"state"`
	Photos   []sharedCasePhoto `json:"photos"`
}

func (t directTrip) openCase(ctx context.Context, tx pgx.Tx, p bookingPolicy, op string, in directCommand) error {
	if t.stay == "" || !slices.Contains(caseCategories["guest"], in.Category) || in.Refund < 0 || in.Refund > t.Quote.Amount {
		return invalidBooking("Choose a booking and a valid issue or refund amount.")
	}
	remedy := "service"
	if in.Refund > 0 {
		remedy = "partial_refund"
		if in.Refund == t.Quote.Amount {
			remedy = "full_refund"
		}
	}
	if (in.Category == "partial_refund" || in.Category == "full_refund") && in.Category != remedy {
		return invalidBooking("Check the requested refund against the booking total.")
	}
	cmd := caseCommand{ID: op, Action: "open", ConnectionID: t.connection, PropertyID: t.property, UnitID: t.unit, ThreadID: t.thread,
		Kind: "guest", Category: in.Category, Severity: "minor", Responsible: "admin", Note: in.Body}
	if err := cmd.open(ctx, tx, p.admin); err != nil {
		return err
	}
	k, _, err := loadGuestCase(ctx, tx, p.admin, op)
	if err != nil {
		return err
	}
	if err = k.apply(ctx, tx, p, cmd); err != nil {
		return err
	}
	k.Revision++
	cmd = caseCommand{Action: "prepare", Revision: k.Revision, StayID: t.stay, Remedy: remedy, Currency: t.Quote.Currency, Amount: &in.Refund}
	if err = tx.QueryRow(ctx, "SELECT gen_random_uuid()").Scan(&cmd.ID); err != nil {
		return err
	}
	if err = k.apply(ctx, tx, p, cmd); err != nil {
		return err
	}
	k, _, err = loadGuestCase(ctx, tx, p.admin, op)
	if err != nil {
		return err
	}
	reason, err := k.restriction(ctx, tx, p, time.Now())
	if err != nil {
		return err
	}
	if reason != "" {
		return workConflict("The claim period has ended. Contact the property in this conversation.")
	}
	return nil
}

func (t directTrip) casePhotos(ctx context.Context, tx pgx.Tx, p bookingPolicy, id string) (guestCase, []sharedCasePhoto, error) {
	k, _, err := loadGuestCase(ctx, tx, p.admin, id)
	if err != nil {
		return k, nil, err
	}
	if k.Kind != "guest" || k.ThreadID != t.thread || k.StayID != t.stay || k.UnitID != t.unit || k.ConnectionID != t.connection {
		return k, nil, pgx.ErrNoRows
	}
	photos, err := sharedCasePhotos(ctx, tx, k, p, "guest", t.thread)
	return k, photos, err
}

func (t *directTrip) detail(ctx context.Context, tx pgx.Tx, p bookingPolicy) error {
	if err := t.loadReview(ctx, tx); err != nil {
		return err
	}
	if err := t.loadChange(ctx, tx); err != nil {
		return err
	}
	// Expose dates and state changes only inside this guest's scoped trip.
	if err := tx.QueryRow(ctx, `SELECT d.quoted_nights,(
  SELECT json_agg(json_build_object('kind',e.kind,'arrival',e.arrival,'departure',e.departure,
      'at',e.recorded_at) ORDER BY e.phase,e.revision)
  FROM (
     SELECT 1 AS phase,h.state AS kind,i.arrival,i.departure,h.recorded_at,h.revision
     FROM booking_inquiry_events h WHERE h.inquiry_id=i.id AND h.state<>'converted'
     UNION ALL
     SELECT 2,r.kind,r.arrival,r.departure,r.recorded_at,r.revision
     FROM booking_reservation_events r WHERE r.stay_id=i.stay_id AND r.connection_id=i.connection_id
         AND r.unit_id=i.unit_id) e)
 FROM direct_trips d JOIN booking_inquiries i ON i.id=d.inquiry_id
 WHERE d.inquiry_id=$1 AND i.connection_id=$2 AND i.unit_id=$3`, t.ID, t.connection, t.unit).Scan(&t.QuotedNights, &t.History); err != nil {
		return err
	}
	err := tx.QueryRow(ctx, `SELECT coalesce(json_agg(json_build_object('body',m.body,'guest',m.source='direct','sentAt',m.sent_at,
        'files',ARRAY(SELECT f.id FROM guest_files f WHERE f.message_id=m.id AND f.source=m.source))
        ORDER BY m.sent_at,m.id),'[]') FROM guest_messages m WHERE m.thread_id=$1 AND (m.source='direct' OR m.delivery='confirmed')`, t.thread).Scan(&t.Messages)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT id FROM guest_cases WHERE thread_id=$1 AND kind='guest' AND stay_id=nullif($2,'')::uuid ORDER BY created_at`, t.thread, t.stay)
	ids, err := collect(rows, err, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range ids {
		k, photos, err := t.casePhotos(ctx, tx, p, id)
		if err != nil {
			return err
		}
		t.Cases = append(t.Cases, directCase{id, k.Category, k.State, photos})
	}
	return nil
}

func (t directTrip) download(ctx context.Context, tx pgx.Tx, p bookingPolicy, r *http.Request, out *caseFile) error {
	id := r.PathValue("file")
	if !validID(id) {
		return pgx.ErrNoRows
	}
	if r.PathValue("case") == "" {
		return tx.QueryRow(ctx, `SELECT f.content FROM guest_files f JOIN guest_messages m ON m.id=f.message_id
            WHERE m.thread_id=$1 AND ((m.delivery='confirmed' AND f.source='reply') OR (m.source='direct' AND f.source='direct')) AND f.id=$2`, t.thread, id).Scan(&out.data)
	}
	k, photos, err := t.casePhotos(ctx, tx, p, r.PathValue("case"))
	if err != nil {
		return err
	}
	for _, photo := range photos {
		if photo.ID == id && photo.Kind == r.PathValue("kind") {
			return out.read(ctx, tx, k, caseSource{ID: id, Kind: photo.Kind, File: true, Linked: true})
		}
	}
	return pgx.ErrNoRows
}
