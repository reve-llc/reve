package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	b "github.com/reve-llc/reve/server/integration"
)

const reviewPath = "/api/v1/booking/reviews"

type reviewFixture struct {
	*reservationFixture
	in    incomingReview
	path  string
	v     reviewView
	index int
}

func newReviewFixture(t *testing.T) *reviewFixture {
	f := &reviewFixture{reservationFixture: newReservationFixture(t), index: 780}
	f.change(bookingPolicyChange{Action: "rule", Rule: bookingRule{Method: b.Simulation, Mode: "automatic", Operation: b.OpReviews}}, 200)
	until := time.Now().Add(24 * time.Hour)
	f.in = incomingReview{Connection: f.id, Unit: f.unit, External: "review-1", Reference: "ABC", Revision: 1, ReviewedAt: time.Now().Add(-time.Hour), ReplyUntil: &until, Rating: 4, Scale: 5, Body: "Good stay"}
	return f
}

func (f *reviewFixture) importReview() {
	f.t.Helper()
	var result struct{ ID string }
	decodeSchedulingResponse(f.t, f.do("POST", reviewPath, f.in, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200), &result)
	if !validID(result.ID) || f.path != "" && f.path != reviewPath+"/"+result.ID {
		f.t.Fatal("review identity changed")
	}
	f.path = reviewPath + "/" + result.ID
	f.refresh()
}

func (f *reviewFixture) refresh() {
	f.t.Helper()
	f.v = reviewView{}
	decodeSchedulingResponse(f.t, f.do("GET", f.path, nil, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200), &f.v)
}

func (f *reviewFixture) changeReview(in reviewAction, status int) reviewAction {
	f.t.Helper()
	if in.ID == "" {
		f.index++
		in.ID = reservationID(f.index)
		in.Version = f.v.Version
	}
	res := f.do("POST", f.path, in, f.manager, map[string]string{"X-Reve-Profile": f.admin}, status)
	if status == 200 {
		f.v = reviewView{}
		decodeSchedulingResponse(f.t, res, &f.v)
	}
	return in
}

func (f *reviewFixture) assist() {
	f.change(bookingPolicyChange{Action: "rule", Rule: bookingRule{Method: b.Simulation, Mode: "assisted", Operation: b.OpRespondToReview}}, 200)
}

func TestGuestReviewsEditedRatingAndUncertainPublication(t *testing.T) {
	f := newReviewFixture(t)
	f.assist()
	f.importReview()
	f.importReview()
	if f.v.Stay != "" {
		t.Fatal("linked unknown stay")
	}
	c := newInquiry("ABC")
	c.Kind = "create"
	f.act(5, "propose", c, 200)
	f.changeReview(reviewAction{Action: "assign", Assignee: f.admin}, 200)
	f.changeReview(reviewAction{Action: "note", Note: "Private maintenance request"}, 200)
	old := f.in
	f.in.Revision, f.in.Rating, f.in.Body = 2, 3, "Tap needs attention"
	f.importReview()
	f.in = old
	f.importReview()
	if f.v.Stay == "" || f.v.Rating != 3 || f.v.Revision != 2 || f.v.Resolved || f.v.Assignee == "" {
		t.Fatal(f.v)
	}
	f.expect("SELECT count(*) FROM guest_reviews", 1)
	f.expect("SELECT count(*) FROM guest_review_history", 2)
	f.in.Body = "Contradiction"
	f.do("POST", reviewPath, f.in, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 409)
	f.changeReview(reviewAction{Action: "draft", Phrases: []int{0, 2, 2}}, 200)
	f.changeReview(reviewAction{Action: "propose", Lost: true}, 200)
	if f.v.Outcome != "approval" {
		t.Fatal(f.v.Outcome)
	}
	f.expect("SELECT count(*) FROM guest_review_receipts", 0)
	approve := f.changeReview(reviewAction{Action: "approve"}, 200)
	f.changeReview(approve, 200)
	if f.v.Outcome != "pending" || len(f.v.Published) > 0 && string(f.v.Published) != "null" {
		t.Fatal(f.v.Outcome)
	}
	f.changeReview(reviewAction{Action: "propose"}, 409)
	for range 2 {
		f.check(reconcileReviews(t.Context(), f.db))
	}
	f.refresh()
	if f.v.Outcome != "confirmed" || !strings.Contains(string(f.v.Published), f.v.Draft) || strings.Contains(string(f.v.Published), "Private") || f.v.Resolved {
		t.Fatal(string(f.v.Published))
	}
	f.expect("SELECT count(*) FROM guest_review_receipts WHERE published_by=$1", 1, f.admin)
	f.changeReview(reviewAction{Action: "resolve", Note: "Repair verified"}, 200)
	if !f.v.Resolved || f.v.Outcome != "confirmed" {
		t.Fatal(f.v)
	}
}

func TestGuestReviewsExpiryAndWithdrawal(t *testing.T) {
	f := newReviewFixture(t)
	f.importReview()
	if !strings.Contains(f.v.Reason, "review.respond") {
		t.Fatal(f.v.Reason)
	}
	f.changeReview(reviewAction{Action: "draft", Phrases: []int{0, 0, 0}}, 200)
	f.changeReview(reviewAction{Action: "propose"}, 409)
	f.assist()
	f.changeReview(reviewAction{Action: "propose"}, 200)
	f.in.Revision++
	f.importReview()
	f.changeReview(reviewAction{Action: "approve"}, 409)
	f.changeReview(reviewAction{Action: "draft", Phrases: []int{0, 0, 0}}, 200)
	f.changeReview(reviewAction{Action: "propose"}, 200)
	_, err := f.db.Exec(t.Context(), "UPDATE guest_review_history SET reply_until=now()")
	f.check(err)
	f.changeReview(reviewAction{Action: "approve"}, 409)
	f.refresh()
	if !strings.Contains(f.v.Reason, "closed") {
		t.Fatal(f.v.Reason)
	}
	f.in.Revision++
	f.in.Withdrawn = true
	f.importReview()
	f.changeReview(reviewAction{Action: "draft", Phrases: []int{0, 1, 2}}, 409)
	f.expect("SELECT count(*) FROM guest_review_receipts", 0)
	f.expect("SELECT count(*) FROM guest_review_history WHERE body IS NOT NULL OR rating IS NOT NULL", 0)
	f.in.Withdrawn = false
	f.in.Revision++
	f.do("POST", reviewPath, f.in, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 409)
}

func TestGuestReviewsAssignmentScope(t *testing.T) {
	f := newReviewFixture(t)
	f.assist()
	f.importReview()
	ctx := t.Context()
	var staff string
	f.check(f.db.QueryRow(ctx, `INSERT INTO users(email,name,role,password_hash)
        SELECT 'second@example.test','Other Admin','manager',password_hash FROM users WHERE id=$1 RETURNING id`, f.admin).Scan(&staff))
	_, err := f.db.Exec(ctx, "INSERT INTO property_members VALUES($1,$2)", villaID, staff)
	f.check(err)
	token := workspaceTestSignIn(t, f.do, f.password)("second@example.test")
	h := map[string]string{"X-Reve-Profile": staff}
	f.changeReview(reviewAction{Action: "assign", Assignee: staff}, 404)
	f.do("GET", f.path, nil, token, h, 404)
	f.do("GET", f.path, nil, f.owner, map[string]string{"X-Reve-Profile": f.ownerID}, 403)
	_, err = f.db.Exec(ctx, "INSERT INTO property_members VALUES($1,$2)", casaID, staff)
	f.check(err)
	f.do("GET", f.path, nil, token, h, 404)
	f.changeReview(reviewAction{Action: "assign", Assignee: staff}, 200)
	draft := reviewAction{Action: "draft", ID: reservationID(937), Version: f.v.Version, Phrases: []int{0, 1, 2}}
	f.do("POST", f.path, draft, token, h, 200)
	f.refresh()
	if f.v.Draft == "" || f.v.Assignee != "Other Admin" {
		t.Fatal(f.v)
	}
	f.do("POST", f.path, reviewAction{Action: "propose", ID: reservationID(938), Version: f.v.Version}, token, h, 404)
	_, err = f.db.Exec(ctx, "DELETE FROM property_members WHERE property_id=$1 AND user_id=$2", casaID, staff)
	f.check(err)
	f.do("GET", f.path, nil, token, h, 404)
	var list []guestReview
	data := f.do("GET", reviewPath, nil, token, h, 200).Body.Bytes()
	f.check(json.Unmarshal(data, &list))
	if len(list) != 0 {
		t.Fatal(list)
	}
}

func TestGuestReviewsVillaReadOnlyAndRevocation(t *testing.T) {
	f := newReviewFixture(t)
	f.in.Connection = f.other
	f.in.Unit = f.calendar(villaID).Units[0].ID
	change := func(in bookingPolicyChange) {
		in.Revision = f.read(f.other, villaID).Revision
		f.request(f.other, villaID, f.manager, in, 200)
	}
	change(bookingPolicyChange{Action: "enable_simulator"})
	change(bookingPolicyChange{Action: "rule", Rule: bookingRule{Method: b.Simulation, Mode: "automatic", Operation: b.OpReviews}})
	f.importReview()
	f.changeReview(reviewAction{Action: "draft", Phrases: []int{2, 1, 1}}, 200)
	f.changeReview(reviewAction{Action: "propose"}, 409)
	f.do("GET", f.path, nil, f.owner, map[string]string{"X-Reve-Profile": f.ownerID}, 403)
	change(bookingPolicyChange{Action: "rule", Rule: bookingRule{Method: b.Simulation, Mode: "assisted", Operation: b.OpRespondToReview}})
	f.changeReview(reviewAction{Action: "propose"}, 200)
	change(bookingPolicyChange{Action: "disable_simulator"})
	f.changeReview(reviewAction{Action: "approve"}, 409)
	f.refresh()
	if !strings.Contains(f.v.Reason, "review.read") {
		t.Fatal(f.v.Reason)
	}
	f.expect("SELECT count(*) FROM guest_review_receipts", 0)
}
