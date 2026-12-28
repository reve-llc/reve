package main

import (
	"strings"
	"testing"
	"time"

	b "github.com/reve-llc/reve/server/integration"
)

type guestRulesFixture struct {
	*reservationFixture
	path string
}

func setupGuestRules(t *testing.T, mode string) *guestRulesFixture {
	f := newReservationFixture(t)
	limit := 0
	if mode == "automatic" {
		limit = 5
	}
	f.change(f.rule(b.Simulation, mode, limit), 200)
	f.change(bookingPolicyChange{Action: "rule", Rule: bookingRule{Operation: b.OpSendAutomatedMessage, Method: b.Simulation, Mode: "automatic", DailyLimit: 5}}, 200)
	return &guestRulesFixture{f, "/api/v1/booking/accounts/" + f.id + "/guest-rules?propertyId=" + casaID}
}
func (f *guestRulesFixture) edit(in any, status int) guestRuleView {
	f.t.Helper()
	method := "POST"
	if in == nil {
		method = "GET"
	}
	res := f.do(method, f.path, in, f.manager, map[string]string{"X-Reve-Profile": f.admin}, status)
	var view guestRuleView
	if status == 200 {
		decodeSchedulingResponse(f.t, res, &view)
	}
	return view
}
func (f *guestRulesFixture) sql(query string, args ...any) {
	f.t.Helper()
	_, err := f.db.Exec(f.t.Context(), query, args...)
	f.check(err)
}
func (f *guestRulesFixture) sweep(now time.Time) {
	f.t.Helper()
	f.check(runGuestSchedules(f.t.Context(), f.db, now))
}
func (f *guestRulesFixture) deliver(now time.Time) {
	f.t.Helper()
	f.check(runGuestInbox(f.t.Context(), f.db, now))
}
func guestTemplate(trigger, mode string) guestRuleChange {
	s := guestSettings{Approved: true, Mode: mode, Template: "Welcome {{guest}} to {{property}}", Minutes: 60}
	if trigger != "inquiry" && trigger != "confirmation" {
		s.At = "09:30"
	}
	return guestRuleChange{Action: "save", Rule: guestRule{Workflow: trigger, Settings: s}}
}

func TestGuestRulesInquiryModes(t *testing.T) {
	for mode, want := range map[string]string{"manual": "manual", "observation": "observed", "assisted": "approval", "automatic": "queued"} {
		t.Run(mode, func(t *testing.T) {
			f := setupGuestRules(t, mode)
			in := guestTemplate("inquiry", mode)
			f.edit(in, 200)
			f.act(1, "propose", newInquiry("alpha"), 200)
			f.act(1, "propose", newInquiry("alpha"), 200)
			f.sweep(time.Now())
			f.sweep(time.Now())
			v := f.edit(nil, 200)
			if len(v.Schedules) != 1 || v.Schedules[0].Outcome != want || v.Schedules[0].Admin == "" || len(v.Rules[0].Settings.Variables) != 2 {
				t.Fatal(v)
			}
			id := v.Schedules[0].ID
			f.expect("SELECT count(*) FROM guest_messages WHERE operation_id=$1 AND body LIKE 'Welcome Guest alpha%'", 1, id)
			f.expect("SELECT count(*) FROM guest_receipts", 0)
			if mode == "manual" || mode == "assisted" {
				f.deliver(time.Now())
				f.expect("SELECT count(*) FROM guest_receipts", 0)
				action := "approve"
				if mode == "manual" {
					action = "decide"
				}
				f.do("POST", "/api/v1/booking/guest-inbox/"+v.Schedules[0].Thread, map[string]string{"action": action, "id": id}, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200)
			}
			f.deliver(time.Now())
			f.sweep(time.Now())
			f.deliver(time.Now())
			count := 1
			if mode == "observation" {
				count = 0
			}
			f.expect("SELECT count(*) FROM guest_receipts", count)
			f.expect("SELECT count(*) FROM guest_schedules", 1)
		})
	}
}

func TestGuestRulesRescheduleAndCancel(t *testing.T) {
	f := setupGuestRules(t, "automatic")
	today := time.Now().UTC()
	f.sql(`INSERT INTO property_automation(manager_id,property_id,settings,checked_through) VALUES($1,$2,'{"zone":"America/Santo_Domingo"}',now())
        ON CONFLICT(manager_id,property_id) DO UPDATE SET settings=excluded.settings`, f.admin, casaID)
	in := newInquiry("move")
	in.Kind = "create"
	day := func(n int) string { return today.AddDate(0, 0, n).Format(time.DateOnly) }
	in.Arrival, in.Departure = day(2), day(5)
	f.act(1, "propose", in, 200)
	v := f.edit(guestTemplate("arrival", "automatic"), 200)
	if len(v.Schedules) != 1 || v.Schedules[0].Due.UTC().Format("2006-01-02 15:04") != day(2)+" 13:30" {
		t.Fatal(v)
	}
	old := v.Schedules[0].Due
	stay := f.calendar(casaID).Stays[0].ID
	f.act(2, "propose", reservationCommand{Kind: "modify", Target: stay, Revision: 1, Arrival: day(3), Departure: day(5)}, 200)
	f.sweep(today)
	f.expect("SELECT count(*) FROM guest_schedules WHERE decision='replaced'", 1)
	f.expect("SELECT count(*) FROM guest_schedules WHERE decision='scheduled' AND due_at=$1", 1, old.AddDate(0, 0, 1))
	f.act(3, "propose", reservationCommand{Kind: "cancel", Target: stay, Revision: 2}, 200)
	for _, at := range []time.Time{today, old, old.AddDate(0, 0, 1)} {
		f.sweep(at)
		f.deliver(at)
	}
	f.expect("SELECT count(*) FROM guest_schedules WHERE decision='cancelled'", 1)
	f.expect("SELECT count(*) FROM guest_messages", 0)
}

func TestGuestRulesOverdueAndScope(t *testing.T) {
	f := setupGuestRules(t, "automatic")
	f.path = "/api/v1/booking/accounts/" + f.other + "/guest-rules?propertyId=" + villaID
	unit := f.calendar(villaID).Units[0].ID
	f.sql(`INSERT INTO guest_threads(connection_id,unit_id,external_id,guest) VALUES ($1,$2,'outside','Guest')`, f.other, unit)
	f.sql(`INSERT INTO guest_messages(connection_id,thread_id,external_id,revision,author,sent_at,body,source)
        SELECT connection_id,id,'message',1,'Guest',now(),'Is the room free?','api' FROM guest_threads WHERE external_id='outside'`)
	in := guestTemplate("inquiry", "automatic")
	in.Rule.Settings.Template = "Your visit on {{arrival}}"
	v := f.edit(in, 200)
	if len(v.Schedules) != 1 || !strings.Contains(v.Schedules[0].Reason, "Missing arrival") {
		t.Fatal(v)
	}
	f.sweep(time.Now().Add(2 * time.Hour))
	f.sweep(time.Now().Add(3 * time.Hour))
	v = f.edit(nil, 200)
	if !strings.Contains(v.Schedules[0].Reason, "overdue") || v.Schedules[0].Escalated == nil {
		t.Fatal(v)
	}
	f.expect("SELECT count(*) FROM booking_policy_history WHERE action='guest.blocked' AND detail->>'escalated'='true'", 1)
	f.expect("SELECT count(*) FROM guest_messages WHERE source='reply'", 0)
	f.do("GET", f.path, nil, f.owner, map[string]string{"X-Reve-Profile": f.ownerID}, 403)
	f.edit(guestRuleChange{Action: "dismiss", ID: v.Schedules[0].ID}, 200)
	f.path = "/api/v1/booking/accounts/" + f.id + "/guest-rules?propertyId=" + villaID
	f.edit(nil, 404)
}

func TestGuestRulesReceiptAndRevision(t *testing.T) {
	f := setupGuestRules(t, "automatic")
	f.act(1, "propose", newInquiry("alpha"), 200)
	in := guestTemplate("inquiry", "automatic")
	v := f.edit(in, 200)
	id := v.Schedules[0].ID
	f.sql(`UPDATE booking_proposals SET request=request||'{"fault":"lost"}' WHERE id=$1`, id)
	f.deliver(time.Now())
	f.expect("SELECT count(*) FROM guest_messages WHERE delivery='uncertain'", 1)
	f.edit(in, 409)
	in.Rule.Version = 1
	in.Rule.Settings.Template = "Hello {{guest}}"
	f.edit(in, 200)
	f.deliver(time.Now())
	f.sweep(time.Now())
	f.deliver(time.Now())
	f.expect("SELECT count(*) FROM guest_receipts", 1)
	f.expect("SELECT count(*) FROM guest_messages WHERE delivery='confirmed'", 1)
	f.expect("SELECT count(*) FROM guest_schedules s JOIN guest_rules r ON s.rule_id=r.id WHERE s.id=$1 AND r.version=1", 1, id)
	f.expect("SELECT count(*) FROM booking_policy_history WHERE action='guest.proposed' AND detail->>'version'='1'", 1)
}

func TestGuestRulesRecheckBeforeDelivery(t *testing.T) {
	for _, change := range []string{"pause", "recipient", "window", "permission", "cancel"} {
		t.Run(change, func(t *testing.T) {
			f := setupGuestRules(t, "automatic")
			in := newInquiry("alpha")
			in.Kind = "create"
			f.act(1, "propose", in, 200)
			rule := guestTemplate("confirmation", "automatic")
			f.edit(rule, 200)
			f.expect("SELECT count(*) FROM guest_messages WHERE delivery='queued'", 1)
			switch change {
			case "pause":
				rule.Rule.Version = 1
				rule.Rule.Settings.Approved = false
				f.edit(rule, 200)
			case "recipient":
				f.sql("UPDATE guest_threads SET guest='Other guest'")
			case "window":
				f.sql("UPDATE guest_threads SET reply_until=now()")
			case "permission":
				f.change(bookingPolicyChange{Action: "disable_simulator"}, 200)
			case "cancel":
				f.act(2, "propose", reservationCommand{Kind: "cancel", Target: f.calendar(casaID).Stays[0].ID, Revision: 1}, 200)
			}
			f.deliver(time.Now())
			f.expect("SELECT count(*) FROM guest_receipts", 0)
			f.expect("SELECT count(*) FROM guest_messages WHERE delivery='failed'", 1)
			f.sweep(time.Now())
			f.deliver(time.Now())
			f.expect("SELECT count(*) FROM guest_receipts", 0)
		})
	}
}

func TestGuestRulesDepartureAndFollowUp(t *testing.T) {
	f := setupGuestRules(t, "automatic")
	now := time.Now().UTC()
	in := newInquiry("checkout")
	in.Kind = "create"
	in.Arrival = now.AddDate(0, 0, 1).Format(time.DateOnly)
	in.Departure = now.AddDate(0, 0, 2).Format(time.DateOnly)
	f.act(1, "propose", in, 200)
	v := f.edit(guestTemplate("departure", "automatic"), 200)
	due := v.Schedules[0].Due
	follow := guestTemplate("follow_up", "automatic")
	follow.Rule.Settings.Days = 1
	f.edit(follow, 200)
	f.sweep(due)
	f.deliver(due)
	f.expect("SELECT count(*) FROM guest_receipts", 1)
	f.expect("SELECT count(*) FROM guest_schedules WHERE workflow='follow_up'", 0)
	stay := f.calendar(casaID).Stays[0].ID
	f.act(2, "propose", reservationCommand{Kind: "check_in", Target: stay, Revision: 1}, 200)
	f.act(3, "propose", reservationCommand{Kind: "complete", Target: stay, Revision: 2}, 200)
	next := due.AddDate(0, 0, 1)
	f.sweep(next)
	f.deliver(next)
	f.sweep(next)
	f.expect("SELECT count(*) FROM guest_receipts", 2)
	f.expect("SELECT count(*) FROM guest_schedules WHERE workflow='follow_up' AND due_at=$1", 1, next)
}

func TestGuestRulesAuthorityAndLimits(t *testing.T) {
	f := setupGuestRules(t, "automatic")
	f.change(bookingPolicyChange{Action: "rule", Rule: bookingRule{Operation: b.OpSendAutomatedMessage, Method: b.Simulation, Mode: "automatic", DailyLimit: 1}}, 200)
	f.act(1, "propose", newInquiry("one"), 200)
	f.act(2, "propose", newInquiry("two"), 200)
	bad := guestTemplate("inquiry", "automatic")
	bad.Rule.Settings.Template = "{{internal_note}}"
	f.edit(bad, 400)
	f.edit(guestTemplate("inquiry", "automatic"), 200)
	f.deliver(time.Now())
	f.sweep(time.Now())
	f.expect("SELECT count(*) FROM guest_receipts", 1)
	f.expect("SELECT count(*) FROM guest_schedules WHERE decision='blocked' AND reason LIKE 'Daily%'", 1)
	f.act(3, "propose", newInquiry("three"), 200)
	f.sql("UPDATE guest_threads SET ambiguous=true WHERE reference='three'")
	f.sweep(time.Now())
	f.expect("SELECT count(*) FROM guest_schedules WHERE decision='blocked' AND reason LIKE 'Verify the recipient%'", 1)
	f.expect("SELECT count(*) FROM guest_messages", 2)
}

func TestGuestRulesAnsweredInquiry(t *testing.T) {
	for _, stage := range []string{"before rule", "after proposal", "before dispatch"} {
		t.Run(stage, func(t *testing.T) {
			f := setupGuestRules(t, "assisted")
			m := f.incoming("alpha")
			m.SentAt = time.Now().Add(-time.Minute)
			if stage == "before rule" {
				m.SentAt = m.SentAt.Add(-24 * time.Hour)
			}
			thread := f.receive(m)
			rule := guestTemplate("inquiry", "assisted")
			var id string
			if stage != "before rule" {
				id = f.edit(rule, 200).Schedules[0].ID
			}
			custom := reservationID(2780)
			f.thread(thread, map[string]string{"action": "propose", "id": custom, "body": "Take the first left."})
			f.thread(thread, map[string]string{"action": "approve", "id": custom})
			f.deliver(time.Now())
			f.expect("SELECT count(*) FROM guest_receipts WHERE operation_id=$1", 1, custom)
			switch stage {
			case "before rule":
				f.edit(rule, 200)
			case "before dispatch":
				f.thread(thread, map[string]string{"action": "approve", "id": id})
				f.deliver(time.Now())
			}
			f.sweep(time.Now().Add(2 * time.Hour))
			f.expect("SELECT count(*) FROM guest_receipts", 1)
			f.expect("SELECT count(*) FROM guest_schedules WHERE decision='dismissed' AND escalated_at IS NULL", 1)
			f.expect("SELECT count(*) FROM booking_proposals WHERE outcome IN ('approval','pending')", 0)
		})
	}
}

func TestGuestRulesDispatchClock(t *testing.T) {
	for _, expired := range []bool{false, true} {
		t.Run(map[bool]string{false: "newly due", true: "expired"}[expired], func(t *testing.T) {
			f := setupGuestRules(t, "automatic")
			start := time.Now().Add(-time.Minute)
			m := f.incoming("alpha")
			m.SentAt = time.Now().Add(-time.Second)
			if expired {
				m.SentAt = start.Add(-time.Minute)
			}
			f.receive(m)
			f.edit(guestTemplate("inquiry", "automatic"), 200)
			if expired {
				f.sql("UPDATE guest_threads SET reply_until=now()-interval '1 second'")
			}
			f.deliver(start)
			f.expect("SELECT count(*) FROM guest_receipts", map[bool]int{true: 0, false: 1}[expired])
		})
	}
}
