package main

import (
	"context"
	"image/color"
	"strings"
	"testing"
	"time"

	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

func TestBookingComOperationalRevisions(t *testing.T) {
	for _, replay := range []bool{false, true} {
		t.Run(map[bool]string{false: "uninterrupted", true: "replay"}[replay], func(t *testing.T) {
			ctx := t.Context()
			f := bookingComTestSource(t, "ota-xml", false)
			jobs := &operationsFixture{syncFixture: f.syncFixture, property: f.property, id: f.account.ID}
			jobs.configure("automatic", "inspector@example.test")
			var hook struct{ WebhookID, Bearer string }
			decodeSchedulingResponse(t, f.do("POST", f.base+"/sync", map[string]string{"action": "rotate", "kind": "reservation.read", "method": "api"}, f.manager, f.headers, 200), &hook)
			deliver := func(e bookingObservation, when string) {
				t.Helper()
				attempts := 1
				if replay {
					attempts++
				}
				for range attempts {
					f.do("POST", "/api/v1/booking/webhooks/"+hook.WebhookID, recoveryPage{[]bookingObservation{e}}, hook.Bearer, nil, 202)
					jobs.sweep(when)
				}
			}
			f.send("first", bookingComMail)
			f.check(runCalendars(ctx, f.db, time.Now().Add(time.Minute), func(context.Context, string) ([]byte, error) {
				return []byte(calendarHeader + calendarEntry("linked", 1, 1, 5, "X-REVE-RESERVATION-ID:ABC\r\n") + calendarEnd), nil
			}))
			e := testRoomEvent(1, "ota-xml")
			deliver(e, "2096-04-01T10:00:00Z")
			f.expect("SELECT count(DISTINCT method) FROM booking_current_sources", 3)
			f.expect("SELECT count(*) FROM booking_sync_stays WHERE kind='reservation.read'", 1)
			f.expect("SELECT count(*) FROM reservation_jobs", 7)
			var job string
			f.check(f.db.QueryRow(ctx, "SELECT job_id FROM reservation_jobs WHERE service='housekeeping' AND occurrence=1").Scan(&job))
			// The visit is complete on the disconnected device. A competing
			// assignment appeared on a future visit whose dates didn't change.
			jobs.exec(`INSERT INTO job_plans(job_id,access_start,access_end,scheduled_at,access_instructions,property_instructions,problem_spots,task_instructions)
                VALUES($1,'2096-05-03 13:00Z','2096-05-03 14:00Z','2096-05-03 13:00Z','','','{}','Other work')`, casaJob)
			e = testRoomEvent(2, "ota-xml")
			e.Departure = "2096-05-06"
			deliver(e, "2096-05-02T14:00:00Z")
			f.expect("SELECT count(*) FROM reservation_jobs WHERE scheduled_at::date='2096-05-06'", 3)
			view := jobs.request(nil, 200)
			if len(view.Decisions) != 1 || !strings.Contains(strings.Join(view.Decisions[0].Exceptions, " "), "conflicting") {
				t.Fatal(view.Decisions)
			}
			e = testRoomEvent(3, "ota-xml")
			e.Departure, e.State = "2096-05-06", "cancelled"
			deliver(e, "2096-05-02T14:30:00Z")
			f.expect("SELECT count(*) FROM reservation_jobs", 8)
			f.expect("SELECT count(*) FROM reservation_jobs r JOIN jobs j ON j.id=r.job_id WHERE withdrawn_at IS NOT NULL", 6)
			path := "/api/v1/jobs/" + job
			evidence := evidenceJPEG(t, color.White)
			for range 2 {
				f.do("POST", path+"/visit", map[string]string{"operationId": casaJob, "kind": "arrival", "at": "2096-05-02T13:05:00Z"}, jobs.worker, nil, 200)
				f.do("PUT", path+"/work/evidence/"+villaJob+"?attempt=1&step=0&advance=true", evidence, jobs.worker, nil, 200)
				jobs.sweep("2096-05-03T14:00:00Z")
			}
			f.expect("SELECT count(*) FROM job_work_evidence", 1)
			f.expect("SELECT count(*) FROM job_work WHERE state='completed' AND job_id=$1", 1, job)
			f.expect("SELECT count(*) FROM booking_reservation_events", 3)
			f.expect("SELECT count(*) FROM reservation_decisions", 3)
		})
	}
}

func TestGuestServicePermissions(t *testing.T) {
	for _, ch := range []b.Channel{b.Airbnb, b.BookingCom, b.Vrbo, b.Expedia, b.Agoda} {
		t.Run(string(ch), func(t *testing.T) {
			f := newHostForChannel(t, villaID, "Villa Jacaranda", ch)
			set := func(grants ...b.Operation) {
				switch ch {
				case b.Vrbo:
					a := f.binding.Vrbo[f.mapping]
					a.Manual = grants
					f.binding.Vrbo[f.mapping] = a
				case b.Expedia:
					a := f.binding.Expedia[f.mapping]
					a.Manual = grants
					f.binding.Expedia[f.mapping] = a
				case b.Agoda:
					a := f.binding.Agoda[f.mapping]
					a.Manual = grants
					f.binding.Agoda[f.mapping] = a
				default:
					f.binding.GuestService = map[string][]b.Operation{f.mapping: grants}
				}
				f.bind()
			}
			fixture := &reservationFixture{policyFixture: &policyFixture{syncFixture: f.syncFixture, manager: f.manager, id: f.account.ID}, unit: f.account.Listings[0].UnitID}
			until := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
			r := &reviewFixture{reservationFixture: fixture, index: 2300, in: incomingReview{Mapping: f.mapping, Connection: fixture.id, Unit: fixture.unit, External: "review", Revision: 1, ReviewedAt: time.Now().Add(-time.Hour), ReplyUntil: &until, Rating: 4, Scale: 5, Body: "Private feedback"}}
			c := caseCommand{Action: "open", Mapping: f.mapping, ConnectionID: fixture.id, PropertyID: villaID, UnitID: fixture.unit, Kind: "guest", Category: "cleaning", Severity: "minor", Responsible: "host", Note: "Private complaint", External: "complaint", Deadline: &until}
			set()
			f.do("POST", reviewPath, r.in, f.manager, f.headers, 404)
			fixture.recordCase(caseView{}, 2500, c, 404)
			set(b.OpReviews, b.OpClaims)
			if ch == b.Airbnb {
				f.send("booking", hostBooking)
			}
			wrong := c
			wrong.PropertyID = casaID
			fixture.recordCase(caseView{}, 2500, wrong, 404)
			r.importReview()
			r.importReview()
			r.changeReview(reviewAction{Action: "draft", Phrases: []int{0, 1, 0}}, 200)
			r.changeReview(reviewAction{Action: "propose"}, 409)
			v := fixture.recordCase(caseView{}, 2500, c, 200)
			if ch == b.Airbnb {
				var stay string
				f.check(f.db.QueryRow(t.Context(), "SELECT id FROM booking_sync_stays WHERE kind='reservation.read'").Scan(&stay))
				amount := int64(750)
				v = fixture.recordCase(v, 2550, caseCommand{Action: "prepare", Amount: &amount, Remedy: "partial_refund", Currency: "USD", Basis: "Verified refund", StayID: stay}, 200)
				if v.State != "submitted" || !v.Received || v.StayID != stay || v.Requested != amount || !v.RespondUntil.Equal(until) {
					t.Fatal("received complaint lost its terms")
				}
				fixture.recordCase(v, 2551, caseCommand{Action: "submit", Note: "duplicate"}, 409)
			}
			respond := caseCommand{Action: "respond", Note: "Responded"}
			fixture.recordCase(v, 2501, respond, 409)
			set(b.OpReviews, b.OpClaims, b.OpRespondToReview, b.OpRespondToClaim)
			r.changeReview(reviewAction{Action: "propose"}, 200)
			remap := bookingChange{Action: "preview", Key: f.account.Listings[0].Key, PropertyID: villaID, NewUnit: "Replacement"}
			f.change(remap, 409)
			v = fixture.recordCase(v, 2502, respond, 200)
			proof := caseCommand{Action: "decide", ProposalID: v.Pending.ID, Listing: "listing", Room: "room", External: c.External, Receipt: "case-receipt"}
			response := reviewAction{Action: "decide", Listing: "listing", Room: "room", External: "review", Receipt: "review-receipt"}
			set(b.OpReviews, b.OpClaims, b.OpClaimStatus)
			r.changeReview(response, 409)
			fixture.recordCase(v, 2503, proof, 409)
			f.expect("SELECT count(*) FROM guest_service_receipts", 0)
			set(b.OpReviews, b.OpClaims, b.OpRespondToReview, b.OpRespondToClaim)
			_, err := f.db.Exec(t.Context(), "UPDATE booking_listings SET sales_state='unlisted' WHERE connection_id=$1", fixture.id)
			f.check(err)
			if ch == b.Expedia {
				_, err = f.db.Exec(t.Context(), "UPDATE guest_cases SET respond_until=now()-interval '1 minute'")
				f.check(err)
			}
			wrong = proof
			wrong.Room = "other"
			fixture.recordCase(v, 2503, wrong, 400)
			confirmed := fixture.recordCase(v, 2504, proof, 200)
			fixture.recordCase(v, 2504, proof, 200)
			fixture.recordCase(confirmed, 2505, respond, 409)
			response.Receipt = "case-receipt"
			r.changeReview(response, 409)
			response.Receipt = "review-receipt"
			r.changeReview(r.changeReview(response, 200), 200)
			r.in.Revision++
			r.importReview()
			r.changeReview(reviewAction{Action: "propose"}, 409)
			f.expect("SELECT count(*) FROM guest_service_receipts", 2)
			zero := int64(0)
			decision := caseCommand{Action: "decision", Note: "Remedy accepted", Amount: &zero, External: c.External, Receipt: "decision", Listing: "listing", Room: "room", Deadline: &until}
			fixture.recordCase(confirmed, 2506, decision, 409)
			set(b.OpClaims, b.OpClaimStatus)
			decided := fixture.recordCase(confirmed, 2507, decision, 200)
			disputed := fixture.recordCase(decided, 2508, caseCommand{Action: "dispute", Note: "New evidence"}, 200)
			escalation := caseCommand{Action: "escalate", Note: "Escalate with evidence"}
			fixture.recordCase(disputed, 2509, escalation, 409)
			set(b.OpClaims, b.OpEscalateClaim)
			pending := fixture.recordCase(disputed, 2510, escalation, 200)
			proof.ProposalID, proof.Receipt = pending.Pending.ID, "escalation"
			escalated := fixture.recordCase(pending, 2511, proof, 200)
			if escalated.State != "escalated" {
				t.Fatal("missing escalation")
			}
			f.expect("SELECT count(*) FROM guest_service_receipts", 4)
			if ch == b.Airbnb {
				set(b.OpClaims, b.OpClaimStatus)
				amount := int64(550)
				decision.Amount, decision.Receipt = &amount, "reconsidered"
				updated := fixture.recordCase(escalated, 2552, decision, 200)
				resolved := fixture.recordCase(updated, 2553, caseCommand{Action: "resolve", Note: "Verified amount", Amount: &amount}, 200)
				if resolved.Settlement != "pending" || *resolved.Approved != amount {
					t.Fatal(resolved.Settlement)
				}
			}
			set()
			for _, path := range []string{reviewPath, casePath} {
				if strings.Contains(f.do("GET", path, nil, f.manager, f.headers, 200).Body.String(), "Private") {
					t.Fatal("revoked data")
				}
			}
			f.do("GET", r.path, nil, f.manager, f.headers, 404)
			f.do("GET", casePath+"/"+v.ID+"/records", nil, f.manager, f.headers, 404)
		})
	}
}

func TestGuestServiceClaim(t *testing.T) {
	for _, ch := range []b.Channel{b.Vrbo, b.Airbnb} {
		t.Run(string(ch), func(t *testing.T) {
			f := newHostForChannel(t, casaID, "Casa Maré", ch)
			r := testVrboRental("Casa Maré", f.mapping)[f.mapping]
			d := r.Damage["PAST"]
			deadline, _ := time.Parse(time.RFC3339, d.Deadline)
			if ch == b.Vrbo {
				past := vrboPast(r)
				r.Damage = nil
				f.binding.Vrbo[f.mapping] = r
				f.bind()
				f.send("past", past)
			} else {
				f.binding.GuestService = map[string][]b.Operation{f.mapping: {b.OpClaims, b.OpClaimStatus}}
				f.bind()
				f.send("booking", hostBooking)
			}
			fixture := &reservationFixture{policyFixture: &policyFixture{syncFixture: f.syncFixture, manager: f.manager, id: f.account.ID}, unit: f.account.Listings[0].UnitID}
			var stay string
			f.check(f.db.QueryRow(t.Context(), "SELECT id FROM booking_sync_stays WHERE kind='reservation.read'").Scan(&stay))
			c := caseCommand{Action: "open", Mapping: f.mapping, ConnectionID: fixture.id, PropertyID: casaID, UnitID: fixture.unit, Kind: "host", Category: "damage_deposit", Severity: "major", Responsible: "guest", Note: "Glass"}
			v := fixture.recordCase(caseView{}, 2600, c, 200)
			amount := int64(1300)
			prepare := caseCommand{Action: "prepare", Remedy: "recovery", Amount: &amount, Currency: "USD", StayID: stay, Basis: "Checked deposit", Deadline: &deadline}
			_, err := f.db.Exec(t.Context(), `INSERT INTO inspections(id,job_id,assigned_by,inspector,standards,required) VALUES($1,$1,$2,$2,'Glass',false)`, casaJob, f.admin)
			f.check(err)
			_, err = f.db.Exec(t.Context(), `INSERT INTO inspection_events(operation,inspection,actor,action,note,severity,photo) VALUES($1,$1,$2,'maintenance','Broken','major',$3)`, casaJob, f.admin, evidenceJPEG(t, color.White))
			f.check(err)
			v = fixture.recordCase(v, 2601, caseCommand{Action: "evidence", InspectionEvent: casaJob}, 200)
			if ch == b.Vrbo {
				fixture.recordCase(v, 2602, prepare, 409)
				for _, alter := range []func(*channel.VrboDamage){
					func(x *channel.VrboDamage) { x.Arrangement = "" },
					func(x *channel.VrboDamage) { x.Limit = amount - 1 },
					func(x *channel.VrboDamage) { x.Currency = "DOP" },
					func(x *channel.VrboDamage) { x.Filing = false },
					func(x *channel.VrboDamage) { x.Checkout = "" },
					func(x *channel.VrboDamage) { x.Checkout = time.Now().AddDate(0, 0, -2).Format(time.RFC3339) },
					func(x *channel.VrboDamage) { x.Deadline = deadline.Add(time.Hour).Format(time.RFC3339) },
				} {
					bad := d
					alter(&bad)
					r.Damage = map[string]channel.VrboDamage{"PAST": bad}
					f.binding.Vrbo[f.mapping] = r
					f.bind()
					fixture.recordCase(v, 2602, prepare, 409)
				}
				r.Damage = map[string]channel.VrboDamage{"PAST": d}
				f.binding.Vrbo[f.mapping] = r
				f.bind()
			}
			v = fixture.recordCase(v, 2603, prepare, 200)
			submit := caseCommand{Action: "submit", Note: "Verified replacement"}
			if ch == b.Airbnb {
				fixture.recordCase(v, 2604, submit, 409)
				f.binding.GuestService[f.mapping] = append(f.binding.GuestService[f.mapping], b.OpSubmitClaim)
				f.bind()
			}
			v = fixture.recordCase(v, 2605, submit, 200)
			proof := caseCommand{Action: "decide", ProposalID: v.Pending.ID, Listing: "listing", Room: "room", External: "case-1", Receipt: "channel-proof", Deadline: &deadline}
			if ch == b.Vrbo {
				r.Damage = nil
				f.binding.Vrbo[f.mapping] = r
				f.bind()
				fixture.recordCase(v, 2606, proof, 409)
			} else {
				_, err = f.db.Exec(t.Context(), "UPDATE booking_sync_stays SET revision=revision+1 WHERE id=$1", stay)
				f.check(err)
				v = fixture.recordCase(v, 2607, proof, 200)
				if v.State != "submitted" || v.ExternalID != "case-1" {
					t.Fatal(v.State, v.ExternalID)
				}
			}
			f.expect("SELECT count(*) FROM guest_case_receipts", map[bool]int{true: 1, false: 0}[ch == b.Airbnb])
		})
	}
}

func TestGuestServiceManualReviewReceipt(t *testing.T) {
	for _, change := range []string{"expired", "edited", "withdrawn", "discard"} {
		t.Run(change, func(t *testing.T) {
			f := newHostForChannel(t, casaID, "Casa Maré", b.Airbnb)
			f.binding.GuestService = map[string][]b.Operation{f.mapping: {b.OpReviews, b.OpRespondToReview}}
			f.bind()
			fixture := &reservationFixture{policyFixture: &policyFixture{syncFixture: f.syncFixture, manager: f.manager, id: f.account.ID}, unit: f.account.Listings[0].UnitID}
			until := time.Now().Add(time.Hour)
			r := &reviewFixture{reservationFixture: fixture, index: 2750, in: incomingReview{Mapping: f.mapping, Connection: fixture.id, Unit: fixture.unit, External: "review", Revision: 1, ReviewedAt: time.Now().Add(-time.Hour), ReplyUntil: &until, Rating: 4, Scale: 5, Body: "Great"}}
			r.importReview()
			draft := reviewAction{Action: "draft", Phrases: []int{0, 1, 0}}
			r.changeReview(draft, 200)
			r.changeReview(reviewAction{Action: "propose"}, 200)
			original := r.v
			if change == "expired" {
				_, err := f.db.Exec(t.Context(), "UPDATE guest_review_history SET reply_until=now()-interval '1 second'")
				f.check(err)
				r.refresh()
			} else {
				r.in.Revision++
				r.in.Withdrawn = change == "withdrawn"
				r.importReview()
			}
			if r.v.Outcome != "manual" || r.v.Proposal != original.Proposal || !r.v.CanRecord || r.v.ProposalRevision != 1 || r.v.Draft != original.Draft {
				t.Fatal("lost outstanding response")
			}
			r.changeReview(draft, 409)
			r.changeReview(reviewAction{Action: "propose"}, 409)
			if change == "discard" {
				r.changeReview(reviewAction{Action: "decline"}, 200)
				r.changeReview(reviewAction{Action: "propose"}, 409)
				r.changeReview(draft, 200)
				return
			}
			r.changeReview(reviewAction{Action: "decide", Listing: "listing", Room: "room", External: "review", Receipt: "review-receipt"}, 200)
			f.expect("SELECT count(*) FROM guest_review_actions WHERE revision=1 AND action='decide'", 1)
			f.expect("SELECT count(*) FROM guest_review_receipts WHERE operation_id=$1 AND revision=1 AND response=$2", 1, original.Proposal, original.Draft)
			r.changeReview(draft, 409)
		})
	}
}
