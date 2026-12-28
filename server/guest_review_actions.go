package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	b "github.com/reve-llc/reve/server/integration"
)

// No arbitrary text, substitutions or private fields cross the publication
// boundary. The Admin previews the exact public text before proposing it.
var reviewPhrases = [][]string{
	{"Thank you for sharing your experience.", "We appreciate your feedback.", "Thank you for staying with us."},
	{"", "We are glad you enjoyed your stay.", "We are sorry the stay fell short of your expectations.", "We take feedback about cleanliness seriously.", "We appreciate you bringing this maintenance concern to our attention."},
	{"", "We hope to welcome you again.", "Our team will review your suggestions.", "Please contact us through the booking channel if you need further help."},
}

type reviewAction struct {
	Listing  string `json:"listing,omitempty"`
	Room     string `json:"room,omitempty"`
	External string `json:"externalId,omitempty"`
	Receipt  string `json:"receipt,omitempty"`
	ID       string `json:"id"`
	Version  int64  `json:"version"`
	Action   string `json:"action"`
	Assignee string `json:"assignee"`
	Note     string `json:"note"`
	Phrases  []int  `json:"phrases"`
	Lost     bool   `json:"lost"`
}

type reviewIntent struct {
	Review   string `json:"review"`
	Revision int64  `json:"revision"`
	Response string `json:"response"`
	Lost     bool   `json:"lost"`
}

func (v guestReview) unavailable(p bookingPolicy, now time.Time) string {
	route := p.Routes[b.OpRespondToReview]
	switch {
	case v.Withdrawn:
		return "The channel withdrew this review."
	case v.Outcome == "confirmed":
		return "A response has already been published."
	case v.Outcome == "pending":
		return "Publication is uncertain. Check the original receipt."
	case v.ReplyUntil == nil:
		return "This review does not allow a public response."
	case !now.Before(*v.ReplyUntil):
		return "The response window has closed."
	case p.service != nil:
		return route.Reason
	case p.Native:
		if route.Effective != b.Native {
			return "Enable Direct Reve for review.respond in Booking accounts."
		}
		return ""
	case p.Routes[b.OpReviews].Effective != b.Simulation:
		return "Restore simulator review.read access in Booking accounts."
	case route.Effective != b.Simulation:
		return "Choose the simulator for review.respond in Booking accounts. " + route.Reason
	}
	return ""
}

func (v guestReview) apply(ctx context.Context, tx pgx.Tx, p bookingPolicy, actor string, in reviewAction) error {
	if !validID(in.ID) {
		return invalidBooking("Supply a stable action ID.")
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(raw)
	var same bool
	err = tx.QueryRow(ctx, `SELECT actor=$2 AND review_id=$3 AND digest=$4 FROM guest_review_actions WHERE id=$1`, in.ID, actor, v.ID, digest[:]).Scan(&same)
	if err == nil {
		if same {
			return nil
		}
		return workConflict("This operation already has a different action.")
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if v.Version != in.Version {
		return workConflict("The review changed. Refresh before continuing.")
	}
	err = nil
	var detail string
	switch in.Action {
	case "assign":
		if v.Production || !v.Controller || !validID(in.Assignee) {
			return pgx.ErrNoRows
		}
		err = tx.QueryRow(ctx, `SELECT u.name FROM property_members m JOIN users u ON u.id=m.user_id
        WHERE m.property_id=$1 AND u.id=$2 AND u.role='manager' FOR KEY SHARE OF m`, v.PropertyID, in.Assignee).Scan(&detail)
		if err == nil {
			_, err = tx.Exec(ctx, "UPDATE guest_reviews SET assignee=$2,resolved=false WHERE id=$1", v.ID, in.Assignee)
		}
	case "note", "resolve", "reopen":
		if !guestText(in.Note) {
			return invalidBooking("Include an internal follow-up note.")
		}
		detail = in.Note
		if in.Action != "note" {
			_, err = tx.Exec(ctx, "UPDATE guest_reviews SET resolved=$2 WHERE id=$1", v.ID, in.Action == "resolve")
		}
	case "draft":
		if v.Withdrawn || v.Outcome == "pending" || v.Outcome == "confirmed" || v.Outcome == "approval" || v.Outcome == "manual" {
			return workConflict("Check the current review and pending publication first.")
		}
		if len(in.Phrases) != len(reviewPhrases) {
			return invalidBooking("Choose all parts of the public response.")
		}
		var parts []string
		for i, index := range in.Phrases {
			if index < 0 || index >= len(reviewPhrases[i]) {
				return invalidBooking("Choose an available response phrase.")
			}
			if text := reviewPhrases[i][index]; text != "" {
				parts = append(parts, text)
			}
		}
		detail = strings.Join(parts, " ")
		_, err = tx.Exec(ctx, "UPDATE guest_reviews SET draft=$2,proposal=NULL WHERE id=$1", v.ID, detail)
	case "propose", "approve", "decide", "decline", "reconcile":
		if !v.Controller {
			return pgx.ErrNoRows
		}
		detail, err = v.publish(ctx, tx, p, in)
	default:
		return invalidBooking("Choose a review action.")
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `WITH changed AS (UPDATE guest_reviews SET version=version+1 WHERE id=$1 RETURNING id,revision,version)
        INSERT INTO guest_review_actions(id,review_id,version,revision,actor,action,detail,digest)
        SELECT $2,id,version,coalesce((SELECT revision FROM guest_review_receipts
            WHERE review_id=changed.id AND $4='decide'),revision),$3,$4,$5,$6 FROM changed`, v.ID, in.ID, actor, in.Action, detail, digest[:])
	return err
}

func (v guestReview) publish(ctx context.Context, tx pgx.Tx, p bookingPolicy, in reviewAction) (string, error) {
	if v.Production && in.Lost {
		return "", invalidBooking("Lost receipts can only be simulated on test accounts.")
	}
	var draft, id string
	if err := tx.QueryRow(ctx, "SELECT draft,coalesce(proposal::text,'') FROM guest_reviews WHERE id=$1", v.ID).Scan(&draft, &id); err != nil {
		return "", err
	}
	if in.Action == "decide" && p.service != nil {
		// Recording a verified manual response cannot publish another one.
		if route := p.Routes[b.OpRespondToReview]; route.Effective != manualService {
			return "", workConflict(route.Reason)
		}
	} else if in.Action != "decline" && in.Action != "reconcile" {
		if reason := v.unavailable(p, time.Now()); reason != "" {
			return "", workConflict(reason)
		}
	}
	if in.Action == "propose" {
		if draft == "" || v.Outcome == "approval" || v.Outcome == "manual" {
			return "", workConflict("Prepare a draft or decide the existing proposal.")
		}
		if p.service != nil {
			var duplicate bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_host_actions WHERE mapping_id=$1 AND feature=30 AND fields->>'review'=$2 AND started_at IS NOT NULL AND (checked_at IS NULL OR outcome='verified'))`, v.Mapping, v.External).Scan(&duplicate); err != nil {
				return "", err
			}
			if duplicate {
				return "", workConflict("Check the existing host guide response first.")
			}
		}
		id = in.ID
	} else if id == "" || v.Outcome == "confirmed" || v.Outcome == "declined" {
		return "", workConflict("Select an outstanding proposal.")
	}
	request, err := json.Marshal(reviewIntent{v.ID, v.Revision, draft, in.Lost})
	if err != nil {
		return "", err
	}
	dispatch := v.dispatch
	if p.service != nil {
		dispatch = func(ctx context.Context, tx pgx.Tx, p bookingPolicy, a bookingProposal, check bool) (bool, error) {
			if check || a.Method != manualService || in.External != v.External {
				return false, invalidBooking("Verify the original review ID in the channel.")
			}
			if err := p.serviceReceipt(ctx, tx, id, in.Listing, in.Room, in.Receipt); err != nil {
				return false, err
			}
			var saved reviewIntent
			if err := json.Unmarshal(a.Request, &saved); err != nil {
				return false, err
			}
			if saved.Review != v.ID || saved.Revision > v.Revision || saved.Response == "" ||
				saved.Revision == v.Revision && saved.Response != draft {
				return false, workConflict("Check the original review and response.")
			}
			_, err := tx.Exec(ctx, `INSERT INTO guest_review_receipts(operation_id,review_id,revision,published_by,external_id,response)
                VALUES($1,$2,$3,$4,$5,$6)`, a.ID, v.ID, saved.Revision, p.admin, in.Receipt, saved.Response)
			return err == nil, err
		}
	}
	err = p.act(ctx, tx, bookingIntent{ID: id, Operation: b.OpRespondToReview, Workflow: "guest.review", Request: request}, in.Action, dispatch)
	if err != nil {
		return "", err
	}
	var outcome string
	err = tx.QueryRow(ctx, `UPDATE guest_reviews r SET proposal=a.id FROM booking_proposals a WHERE r.id=$1 AND a.id=$2
        RETURNING a.outcome`, v.ID, id).Scan(&outcome)
	return outcome, err
}

func (v guestReview) dispatch(ctx context.Context, tx pgx.Tx, p bookingPolicy, a bookingProposal, check bool) (bool, error) {
	var saved reviewIntent
	if err := json.Unmarshal(a.Request, &saved); err != nil {
		return false, err
	}
	if saved.Review != v.ID || (a.Method != b.Simulation && !(p.Native && a.Method == b.Native)) {
		return false, workConflict("Verify the original review and connection.")
	}
	if !check {
		tag, err := tx.Exec(ctx, `INSERT INTO guest_review_receipts(operation_id,review_id,revision,published_by,external_id,response)
          SELECT $1,r.id,h.revision,$2,'review-reply-'||r.id,r.draft FROM guest_reviews r
          JOIN guest_review_history h ON h.review_id=r.id AND h.revision=r.revision
          WHERE r.id=$3 AND r.revision=$4 AND r.draft=$5 AND NOT h.withdrawn AND h.reply_until>clock_timestamp()`,
			a.ID, p.admin, v.ID, saved.Revision, saved.Response)
		if err != nil {
			return false, err
		}
		if tag.RowsAffected() == 0 {
			return false, workConflict("The review or response window changed. Refresh before publishing.")
		}
		if saved.Lost {
			return false, nil
		}
	}
	var verified bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM guest_review_receipts WHERE operation_id=$1 AND review_id=$2
      AND revision=$3 AND response=$4)`, a.ID, v.ID, saved.Revision, saved.Response).Scan(&verified)
	return verified, err
}

// Reconciliation is a receipt lookup only. A subsequent edit or withdrawal
// cannot authorize a second public response.
func reconcileReviews(ctx context.Context, db *pgxpool.Pool) error {
	type task struct{ ID, Manager, Connection, Property, Operation string }
	rows, err := db.Query(ctx, `SELECT r.id,c.manager_id,c.id,a.property_id,a.id FROM guest_reviews r JOIN booking_proposals a ON a.id=r.proposal
       JOIN booking_connections c ON c.id=r.connection_id WHERE a.outcome='pending'`)
	tasks, err := collect(rows, err, pgx.RowToStructByPos[task])
	if err != nil {
		return err
	}
	var failures []error
	for _, t := range tasks {
		err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			p, err := loadBookingPolicy(ctx, tx, t.Manager, t.Connection, t.Property)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			v := guestReview{ID: t.ID}
			return p.act(ctx, tx, bookingIntent{ID: t.Operation, Workflow: "guest.review", Operation: b.OpRespondToReview}, "reconcile", v.dispatch)
		})
		if err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
