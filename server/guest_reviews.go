package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

type incomingReview struct {
	native     bool
	Mapping    string     `json:"mappingId,omitempty"`
	Connection string     `json:"connectionId"`
	Unit       string     `json:"unitId"`
	External   string     `json:"externalId"`
	Reference  string     `json:"reference"`
	Revision   int64      `json:"revision"`
	ReviewedAt time.Time  `json:"reviewedAt"`
	ReplyUntil *time.Time `json:"replyUntil"`
	Rating     int        `json:"rating"`
	Scale      int        `json:"scale"`
	Body       string     `json:"body"`
	Withdrawn  bool       `json:"withdrawn"`
}

func (in incomingReview) ingest(ctx context.Context, tx pgx.Tx, actor string) (string, error) {
	if !validID(in.Connection) || !validID(in.Unit) || !bookingText(in.External) || (in.Reference != "" && !bookingText(in.Reference)) || in.Revision < 1 || in.ReviewedAt.IsZero() {
		return "", invalidBooking("Supply a mapped account, unit, review ID, revision and review date.")
	}
	if in.Withdrawn {
		in.Body, in.Rating, in.Scale, in.ReplyUntil, in.Reference = "", 0, 0, nil, ""
	} else if in.Scale < 1 || in.Scale > 100 || in.Rating < 1 || in.Rating > in.Scale || in.Body != "" && !guestText(in.Body) {
		return "", invalidBooking("Check the rating, scale and permitted review text.")
	}
	var property string
	if err := tx.QueryRow(ctx, "SELECT property_id FROM booking_units WHERE id=$1", in.Unit).Scan(&property); err != nil {
		return "", err
	}
	p, err := loadServicePolicy(ctx, tx, actor, in.Connection, property, in.Unit, in.Mapping, b.OpReviews)
	if err != nil {
		return "", err
	}
	if err = lockReservationUnit(ctx, tx, p, in.Unit); err != nil {
		return "", err
	}
	if p.Native && !in.native {
		return "", pgx.ErrNoRows
	}
	if p.service == nil && !p.Native && p.Routes[b.OpReviews].Effective != b.Simulation {
		return "", workConflict("Enable the simulator and select it for review.read in Booking accounts.")
	}
	in.ReviewedAt = in.ReviewedAt.UTC()
	if in.ReplyUntil != nil {
		d := in.ReplyUntil.UTC()
		in.ReplyUntil = &d
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(raw)
	var id, unit, ref, mapping string
	var current int64
	var withdrawn bool
	var same *bool
	err = tx.QueryRow(ctx, `SELECT r.id,r.unit_id,r.reference,r.revision,v.withdrawn,h.digest=$4,coalesce(r.host_mapping::text,'')
        FROM guest_reviews r JOIN guest_review_history v ON v.review_id=r.id AND v.revision=r.revision
        LEFT JOIN guest_review_history h ON h.review_id=r.id AND h.revision=$3
        WHERE r.connection_id=$1 AND r.external_id=$2 FOR UPDATE OF r`, in.Connection, in.External, in.Revision, digest[:]).Scan(&id, &unit, &ref, &current, &withdrawn, &same, &mapping)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		err = tx.QueryRow(ctx, `INSERT INTO guest_reviews(connection_id,unit_id,external_id,reference,revision,assignee,host_mapping)
          VALUES($1,$2,$3,$4,$5,$6,nullif($7,'')::uuid) RETURNING id`, in.Connection, in.Unit, in.External, in.Reference, in.Revision, actor, in.Mapping).Scan(&id)
	case err != nil:
		return "", err
	case mapping != in.Mapping || unit != in.Unit || in.Reference != "" && ref != "" && ref != in.Reference || same != nil && !*same:
		return "", workConflict("Review identity or revision conflicts with the stored source. Check the original record.")
	case in.Revision <= current:
		return id, nil
	case withdrawn && !in.Withdrawn:
		return "", workConflict("A withdrawn review cannot be reopened.")
	default:
		// Keep uncertain or confirmed operations linked to their original
		// revision. An unapproved draft must start again after an edit.
		_, err = tx.Exec(ctx, `UPDATE booking_proposals SET outcome='escalated', reason='Review changed. Prepare a new draft.'
          WHERE id=(SELECT proposal FROM guest_reviews WHERE id=$1) AND outcome IN ('approval','manual')
          AND NOT (outcome='manual' AND method=$2)`, id, manualService)
		if err != nil {
			return "", err
		}
		_, err = tx.Exec(ctx, `UPDATE guest_reviews SET revision=$2,version=version+1,
          reference=CASE WHEN $3 THEN '' ELSE coalesce(nullif(reference,''),$4) END,
          draft='',proposal=(SELECT id FROM booking_proposals WHERE id=guest_reviews.proposal AND (outcome IN ('pending','confirmed')
              OR outcome='manual' AND method=$5))
          WHERE id=$1`, id, in.Revision, in.Withdrawn, in.Reference, manualService)
	}
	if err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `INSERT INTO guest_review_history(review_id,revision,actor,reviewed_at,reply_until,rating,scale,body,withdrawn,digest)
      VALUES($1,$2,$3,$4,$5,nullif($6,0),nullif($7,0),nullif($8,''),$9,$10)`, id, in.Revision, actor, in.ReviewedAt, in.ReplyUntil, in.Rating, in.Scale, in.Body, in.Withdrawn, digest[:])
	if err == nil && in.Withdrawn {
		_, err = tx.Exec(ctx, `UPDATE guest_review_history SET body=NULL,rating=NULL,scale=NULL,reply_until=NULL WHERE review_id=$1`, id)
	}
	return id, err
}

type guestReview struct {
	Mapping    string     `json:"mappingId,omitempty"`
	Production bool       `json:"production"`
	ID         string     `json:"id"`
	Property   string     `json:"property"`
	PropertyID string     `json:"propertyId"`
	Unit       string     `json:"unit"`
	Channel    string     `json:"channel"`
	External   string     `json:"externalId"`
	Revision   int64      `json:"revision"`
	Version    int64      `json:"version"`
	Assignee   string     `json:"assignee"`
	Resolved   bool       `json:"resolved"`
	Controller bool       `json:"controller"`
	Stay       string     `json:"stayId,omitempty"`
	ReviewedAt time.Time  `json:"reviewedAt"`
	ReplyUntil *time.Time `json:"replyUntil"`
	Rating     int        `json:"rating"`
	Scale      int        `json:"scale"`
	Withdrawn  bool       `json:"withdrawn"`
	Outcome    string     `json:"outcome"`
}

// Assignees get only this review for as long as they are property Admins.
// They cannot read the booking account, guest identity or conversation here.
const reviewScope = ` FROM guest_reviews r JOIN booking_connections c ON c.id=r.connection_id
    JOIN booking_units u ON u.id=r.unit_id JOIN properties p ON p.id=u.property_id
    JOIN guest_review_history h ON h.review_id=r.id AND h.revision=r.revision
    JOIN users staff ON staff.id=r.assignee
    LEFT JOIN booking_proposals a ON a.id=r.proposal
    LEFT JOIN booking_sync_stays s ON s.connection_id=c.id AND s.unit_id=r.unit_id
      AND r.reference<>'' AND s.identity='stay:'||r.reference AND s.kind='reservation.read'
      AND (r.host_mapping IS NULL OR EXISTS(SELECT FROM booking_current_sources e WHERE e.mapping_id=r.host_mapping AND e.stay_id=s.id AND e.kind='reservation.read'))
    WHERE p.id=ANY($2::uuid[]) AND ((` + managedBookingConnection + `) OR (c.simulated AND r.assignee=$1 AND c.manager_id<>$1))
    AND EXISTS(SELECT FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key
        WHERE (r.host_mapping IS NULL OR r.host_mapping=m.id) AND m.unit_id=r.unit_id AND m.ended_at IS NULL AND l.connection_id=c.id AND l.state='confirmed')`

func listGuestReviews(ctx context.Context, tx pgx.Tx, actor, id string) ([]guestReview, error) {
	props, err := bookingProperties(ctx, tx, actor)
	if err != nil {
		return nil, err
	}
	access, err := servicePolicies(ctx, tx, actor, "", b.OpReviews)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT coalesce(r.host_mapping::text,''),NOT c.simulated,r.id,p.name,p.id,u.name,c.channel,r.external_id,r.revision,r.version,staff.name,r.resolved,c.manager_id=$1,
        CASE WHEN c.manager_id=$1 THEN coalesce(s.id::text,'') ELSE '' END,h.reviewed_at,h.reply_until,
        coalesce(h.rating,0),coalesce(h.scale,0),h.withdrawn,
        coalesce(a.outcome,CASE WHEN r.draft='' THEN 'unanswered' ELSE 'draft' END)`+reviewScope+`
        AND ($3='' OR r.id=nullif($3,'')::uuid) ORDER BY r.resolved,h.reviewed_at DESC,r.id`, actor, props, id)
	reviews, err := collect(rows, err, pgx.RowToStructByPos[guestReview])
	return slices.DeleteFunc(reviews, func(r guestReview) bool { return r.Mapping != "" && access[r.Mapping].service == nil }), err
}

type reviewView struct {
	Destination string `json:"destination,omitempty"`
	Listing     string `json:"listing,omitempty"`
	Room        string `json:"room,omitempty"`
	guestReview
	CanRecord        bool            `json:"canRecord"`
	ProposalRevision int64           `json:"proposalRevision,omitempty"`
	Draft            string          `json:"draft"`
	Proposal         string          `json:"proposal"`
	Reason           string          `json:"reason"`
	Mode             string          `json:"mode"`
	Published        json.RawMessage `json:"published"`
	History          json.RawMessage `json:"history"`
	Actions          json.RawMessage `json:"actions"`
	Team             json.RawMessage `json:"team"`
	Options          [][]string      `json:"options"`
}

func (v *reviewView) load(ctx context.Context, tx pgx.Tx, p bookingPolicy) error {
	v.Options = reviewPhrases
	if p.service != nil {
		v.Destination, v.Listing, v.Room = p.service.profile.Guide.Dashboard, p.service.listing, p.service.room
	}
	if v.Controller {
		v.Mode = p.Routes[b.OpRespondToReview].Mode
		v.Reason = v.unavailable(p, time.Now())
		v.CanRecord = p.service != nil && v.Outcome == "manual" && p.Routes[b.OpRespondToReview].Effective == manualService
	}
	return tx.QueryRow(ctx, `SELECT CASE WHEN a.outcome='manual' THEN a.request->>'response' ELSE r.draft END,
        coalesce((a.request->>'revision')::bigint,0),coalesce(r.proposal::text,''),
        coalesce(nullif($2,''), CASE WHEN a.outcome='manual' AND (a.request->>'revision')::bigint<>r.revision
            THEN 'The review changed. Check the earlier response in the channel.' END,a.reason,''),
        (SELECT json_build_object('reference',z.external_id,'at',z.published_at,'actor',u.name,'response',z.response,'revision',z.revision)
         FROM guest_review_receipts z JOIN users u ON u.id=z.published_by WHERE z.operation_id=a.id AND a.outcome='confirmed' AND NOT $3),
        (SELECT json_agg(json_build_object('revision',h.revision,'rating',h.rating,'scale',h.scale,'body',h.body,'at',h.observed_at)
         ORDER BY h.revision DESC) FROM guest_review_history h WHERE h.review_id=r.id),
        (SELECT coalesce(json_agg(json_build_object('action',l.action,'detail',l.detail,'actor',u.name,'at',l.recorded_at,'revision',l.revision)
          ORDER BY l.version DESC),'[]') FROM guest_review_actions l JOIN users u ON u.id=l.actor WHERE l.review_id=r.id),
        (SELECT coalesce(json_agg(json_build_object('id',u.id,'name',u.name) ORDER BY u.name),'[]') FROM users u
          JOIN property_members m ON m.user_id=u.id WHERE m.property_id=$4 AND u.role='manager' AND $5)
        FROM guest_reviews r LEFT JOIN booking_proposals a ON a.id=r.proposal WHERE r.id=$1`, v.ID, v.Reason, v.Withdrawn, v.PropertyID, v.Controller).
		Scan(&v.Draft, &v.ProposalRevision, &v.Proposal, &v.Reason, &v.Published, &v.History, &v.Actions, &v.Team)
}

func (a *app) guestReviews(w http.ResponseWriter, r *http.Request, u user) {
	w.Header().Set("Cache-Control", "private, no-store")
	if !requireManager(w, u) {
		return
	}
	if r.Header.Get("X-Reve-Profile") != u.ID {
		writeError(w, 409, "Reload your current workspace.")
		return
	}
	id := r.PathValue("id")
	if id != "" && !validID(id) {
		missing(w)
		return
	}
	post := r.Method == http.MethodPost
	var in reviewAction
	var incoming incomingReview
	if post {
		var body any = &in
		if id == "" {
			body = &incoming
		}
		if !readJSON(w, r, body) {
			return
		}
	}
	var result any
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		if id == "" {
			if post {
				review, err := incoming.ingest(ctx, tx, u.ID)
				result = map[string]string{"id": review}
				return err
			}
			reviews, err := listGuestReviews(ctx, tx, u.ID, "")
			result = reviews
			return err
		}
		var controller, connection, property, unit, mapping string
		props, err := bookingProperties(ctx, tx, u.ID)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, "SELECT c.manager_id,c.id,p.id,u.id,coalesce(r.host_mapping::text,'')"+reviewScope+" AND r.id=$3", u.ID, props, id).Scan(&controller, &connection, &property, &unit, &mapping)
		if err != nil {
			return err
		}
		p, err := loadServicePolicy(ctx, tx, controller, connection, property, unit, mapping, b.OpReviews)
		if err != nil {
			return err
		}
		reviews, err := listGuestReviews(ctx, tx, u.ID, id)
		if err != nil {
			return err
		}
		if len(reviews) != 1 {
			return pgx.ErrNoRows
		}
		if post {
			if err := reviews[0].apply(ctx, tx, p, u.ID, in); err != nil {
				return err
			}
			p, err = loadServicePolicy(ctx, tx, controller, connection, property, unit, mapping, b.OpReviews)
			if err != nil {
				return err
			}
			reviews, err = listGuestReviews(ctx, tx, u.ID, id)
			if err != nil {
				return err
			}
			if len(reviews) != 1 {
				return pgx.ErrNoRows
			}
		}
		v := reviewView{guestReview: reviews[0]}
		result = &v
		return v.load(ctx, tx, p)
	})
	writeRecord(w, result, err)
}
