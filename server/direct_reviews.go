package main

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type tripReview struct {
	Rating   int    `json:"rating"`
	Body     string `json:"body"`
	Response string `json:"response,omitempty"`
}

// loadTrip already locked this guest's original connection and unit.
// Only a confirmed checkout exposes the review, including after unlisting.
func (t *directTrip) loadReview(ctx context.Context, tx pgx.Tx) error {
	if !t.Native || t.State != "completed" || t.stay == "" {
		return nil
	}
	t.Review = &tripReview{}
	err := tx.QueryRow(ctx, `SELECT h.rating,coalesce(h.body,''),coalesce(z.response,'')
        FROM guest_reviews r JOIN guest_review_history h ON h.review_id=r.id AND h.revision=r.revision
        LEFT JOIN booking_proposals p ON p.id=r.proposal AND p.outcome='confirmed' AND p.method='native'
        LEFT JOIN guest_review_receipts z ON z.operation_id=p.id AND z.review_id=r.id AND z.revision=r.revision
        WHERE r.connection_id=$1 AND r.unit_id=$2 AND r.reference=$3 AND r.external_id=$4 AND NOT h.withdrawn`,
		t.connection, t.unit, t.ref, t.ID).Scan(&t.Review.Rating, &t.Review.Body, &t.Review.Response)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	return err
}

func (t directTrip) review(ctx context.Context, tx pgx.Tx, p bookingPolicy, in directCommand) error {
	if err := t.loadReview(ctx, tx); err != nil {
		return err
	}
	if t.Review == nil || t.Review.Rating != 0 {
		return workConflict("A Direct stay can be reviewed once after checkout.")
	}
	now := time.Now().UTC()
	until := now.AddDate(0, 0, 30)
	_, err := (incomingReview{native: true, Connection: t.connection, Unit: t.unit, External: t.ID, Reference: t.ref,
		Revision: 1, Rating: in.Rating, Scale: 5, Body: in.Body, ReviewedAt: now, ReplyUntil: &until}).ingest(ctx, tx, p.admin)
	return err
}
