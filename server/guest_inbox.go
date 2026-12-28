package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

type guestThread struct {
	Native       bool       `json:"native,omitempty"`
	Production   bool       `json:"production" db:"-"`
	ID           string     `json:"id"`
	ConnectionID string     `json:"connectionId"`
	UnitID       string     `json:"unitId"`
	PropertyID   string     `json:"propertyId"`
	Property     string     `json:"property"`
	Unit         string     `json:"unit"`
	Channel      string     `json:"channel"`
	ExternalID   string     `json:"externalId"`
	Guest        string     `json:"guest"`
	Admin        string     `json:"admin"`
	Reference    string     `json:"reference"`
	InquiryID    string     `json:"inquiryId"`
	StayID       string     `json:"stayId"`
	State        string     `json:"state"`
	ReplyUntil   time.Time  `json:"replyUntil"`
	RetainUntil  time.Time  `json:"retainUntil"`
	Ambiguous    bool       `json:"ambiguous"`
	Unread       int        `json:"unread"`
	Latest       *time.Time `json:"latest"`
}

type guestMessage struct {
	ID          string      `json:"id"`
	ExternalID  string      `json:"externalId"`
	Revision    int64       `json:"revision"`
	Author      string      `json:"author"`
	SentAt      time.Time   `json:"sentAt"`
	Body        string      `json:"body"`
	Source      string      `json:"source"`
	OperationID string      `json:"operationId"`
	Delivery    string      `json:"delivery"`
	Method      string      `json:"method"`
	Reason      string      `json:"reason"`
	Files       []guestFile `json:"files"`
}

type guestFile struct {
	ID        string `json:"id"`
	MediaType string `json:"mediaType"`
}

type guestView struct {
	SourceMore  bool   `json:"sourceMore,omitempty"`
	Listing     string `json:"listing,omitempty"`
	Allocation  string `json:"allocation,omitempty"`
	Destination string `json:"destination,omitempty"`
	CanRefresh  bool   `json:"canRefresh,omitempty"`
	DailyLimit  int    `json:"dailyLimit,omitempty"`
	guestThread
	Messages    []guestMessage `json:"messages"`
	ReplyReason string         `json:"replyReason"`
	FileReason  string         `json:"fileReason"`
	Mode        string         `json:"mode"`
	Method      string         `json:"method"`
}

// Use the same scope for direct links, search, decisions and downloads.
// Thread identity survives changes to the reservation, including checkout.
func guestThreads(ctx context.Context, tx pgx.Tx, admin, id, search string) ([]guestThread, error) {
	props, err := bookingProperties(ctx, tx, admin)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT NOT c.simulated,t.id,c.id,u.id,p.id,p.name,u.name,c.channel,t.external_id,t.guest,a.name,t.reference,
        coalesce(i.id::text,''),coalesce(s.id::text,''),coalesce(s.state,i.state,''),
        t.reply_until,t.retain_until,t.ambiguous OR t.guest='' OR EXISTS(
            SELECT FROM booking_inquiries x WHERE x.connection_id=c.id AND x.reference=t.reference AND x.thread_id<>t.external_id),
        (SELECT count(*) FROM guest_messages m WHERE m.thread_id=t.id AND m.read_at IS NULL),
        (SELECT max(m.sent_at) FROM guest_messages m WHERE m.thread_id=t.id) AS latest
       FROM guest_threads t JOIN booking_connections c ON c.id=t.connection_id JOIN users a ON a.id=c.manager_id
       JOIN booking_units u ON u.id=t.unit_id JOIN properties p ON p.id=u.property_id
       LEFT JOIN booking_inquiries i ON i.connection_id=c.id AND i.thread_id=t.external_id AND i.unit_id=u.id
          AND i.reference=t.reference AND NOT t.ambiguous
       LEFT JOIN booking_sync_stays s ON s.connection_id=c.id AND s.identity='stay:'||t.reference AND s.kind='reservation.read'
          AND s.unit_id=u.id AND NOT t.ambiguous
       WHERE `+localBookingConnection+` AND p.id=ANY($2::uuid[]) AND t.retain_until>clock_timestamp() AND NOT t.purged
        AND EXISTS(SELECT FROM booking_mappings map JOIN booking_listings l ON l.id=map.listing_key
           WHERE map.unit_id=u.id AND map.ended_at IS NULL AND l.connection_id=c.id AND l.state='confirmed')
        AND ($3='' OR t.id=nullif($3,'')::uuid)
        AND ($4='' OR strpos(lower(concat_ws(' ',p.name,u.name,c.channel,t.guest,t.external_id,t.reference)),lower($4))>0
          OR EXISTS(SELECT FROM guest_messages m WHERE m.thread_id=t.id AND strpos(lower(m.body),lower($4))>0))
       ORDER BY latest DESC NULLS LAST,t.id`, admin, props, id, search)
	return collect(rows, err, pgx.RowToStructByPos[guestThread])
}

func loadGuestThread(ctx context.Context, tx pgx.Tx, admin, id string) (guestThread, error) {
	if !validID(id) {
		return guestThread{}, pgx.ErrNoRows
	}
	v, err := guestThreads(ctx, tx, admin, id, "")
	if err != nil {
		return guestThread{}, err
	}
	if len(v) != 1 {
		return guestThread{}, pgx.ErrNoRows
	}
	return v[0], nil
}

func (v *guestView) load(ctx context.Context, tx pgx.Tx, p bookingPolicy, id string) error {
	var err error
	v.guestThread, err = loadGuestThread(ctx, tx, p.admin, id)
	if err != nil {
		return err
	}
	now := time.Now()
	v.ReplyReason = guestReplyReason(v.guestThread, p, false, now)
	v.FileReason = guestReplyReason(v.guestThread, p, true, now)
	v.Method = string(p.Routes[b.OpSendMessage].Effective)
	v.Mode = p.Routes[b.OpSendMessage].Mode
	rows, err := tx.Query(ctx, `SELECT m.id,m.external_id,m.revision,coalesce(nullif(m.author,''),'Guest'),m.sent_at,m.body,m.source,
        coalesce(m.operation_id::text,''),coalesce(m.delivery,p.outcome,'received'),coalesce(p.method,''),coalesce(p.reason,''),
        ARRAY(SELECT json_build_object('id',f.id,'mediaType',f.media_type) FROM guest_files f WHERE f.message_id=m.id ORDER BY f.id)
        FROM guest_messages m LEFT JOIN booking_proposals p ON p.id=m.operation_id
        WHERE m.thread_id=$1 ORDER BY m.sent_at,m.external_id,m.revision,m.id`, id)
	v.Messages, err = collect(rows, err, pgx.RowToStructByPos[guestMessage])
	return err
}

func (a *app) guestInbox(w http.ResponseWriter, r *http.Request, u user) {
	w.Header().Set("Cache-Control", "private, no-store")
	if u.Role != "manager" {
		missing(w)
		return
	}
	id, file := r.PathValue("id"), r.PathValue("file")
	if file == "" && r.Header.Get("X-Reve-Profile") != u.ID {
		writeError(w, 409, "Reload your current workspace.")
		return
	}
	var incoming guestIncoming
	var in struct {
		Action string `json:"action"`
		guestReply
	}
	post := r.Method == http.MethodPost
	if post {
		var body any = &in
		if id == "" {
			body = &incoming
		}
		if !readJSONLimit(w, r, body, 2<<20) {
			return
		}
	}
	ctx := r.Context()
	var result any
	var content []byte
	var send *channel.HostWrite
	run := func(tx pgx.Tx) error {
		if id == "" {
			if post {
				thread, err := incoming.importAPI(ctx, tx, u.ID)
				result = map[string]string{"id": thread}
				return err
			}
			q := strings.TrimSpace(r.URL.Query().Get("q"))
			if len(q) > 200 || strings.ContainsRune(q, 0) {
				return invalidBooking("Enter a shorter search.")
			}
			threads, err := listGuestInbox(ctx, tx, u.ID, q)
			result = threads
			return err
		}
		t, err := loadGuestThread(ctx, tx, u.ID, id)
		if errors.Is(err, pgx.ErrNoRows) {
			result, err = a.externalGuest(ctx, tx, u.ID, id, file, in.Action, in.guestReply, &send, &content)
			return err
		}
		if err != nil {
			return err
		}
		p, err := loadBookingPolicy(ctx, tx, u.ID, t.ConnectionID, t.PropertyID)
		if err != nil {
			return err
		}
		if file != "" {
			if !validID(file) {
				return pgx.ErrNoRows
			}
			if _, err = loadGuestThread(ctx, tx, u.ID, id); err != nil {
				return err
			}
			var source string
			err = tx.QueryRow(ctx, `SELECT f.content,f.source FROM guest_files f JOIN guest_messages m ON m.id=f.message_id
                WHERE m.thread_id=$1 AND f.id=$2`, id, file).Scan(&content, &source)
			if err != nil || source == "reply" || p.Native && source == "direct" {
				return err
			}
			return requireBookingMethod(ctx, tx, p.connection, b.ConnectionMethod(source), b.OpAttachment)
		}
		if post {
			if in.Action == "read" {
				_, err = tx.Exec(ctx, `UPDATE guest_messages SET read_at=now() WHERE thread_id=$1 AND read_at IS NULL`, id)
			} else {
				in.ThreadID = id
				err = sendGuestReply(ctx, tx, p, in.guestReply, in.Action)
			}
			if err != nil {
				return err
			}
			p, err = loadBookingPolicy(ctx, tx, u.ID, t.ConnectionID, t.PropertyID)
			if err != nil {
				return err
			}
		}
		var view guestView
		result = &view
		return view.load(ctx, tx, p, id)
	}
	err := pgx.BeginFunc(ctx, a.db, run)
	if err == nil && send != nil {
		err = pgx.BeginFunc(ctx, a.db, run)
		if err != nil && send != nil {
			// The second pass failed before the adapter call. Close only our
			// matching, still-unverified intent, even if the caller disconnected.
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			_, discardErr := a.db.Exec(cleanup, `UPDATE booking_host_actions
				SET started_at=NULL,bridge_hash=NULL,request_hash=NULL,checked_at=clock_timestamp(),outcome='discarded'
				WHERE id=$1 AND actor=$2 AND thread_id=$3 AND request_hash=$4 AND checked_at IS NULL AND reply_policy IS NOT NULL`,
				send.ID, u.ID, id, send.Hash())
			if discardErr != nil {
				err = errors.Join(err, discardErr)
			}
		}
	}
	var denied *b.CapabilityError
	if errors.As(err, &denied) {
		err = workConflict(denied.Error() + " Restore the original permission in Booking accounts.")
	}
	if file != "" && err == nil {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="guest-file"`)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Write(content)
		return
	}
	writeRecord(w, result, err)
}
