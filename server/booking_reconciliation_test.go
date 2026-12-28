package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	b "github.com/reve-llc/reve/server/integration"
)

func TestBookingComSourceOrders(t *testing.T) {
	c, m, a := b.Calendar, b.Email, b.OfficialAPI
	for _, order := range [][]b.ConnectionMethod{{a, c, m}, {a, m, c}, {c, a, m}, {c, m, a}, {m, c, a}, {m, a, c}, nil} {
		t.Run(fmt.Sprint(order), func(t *testing.T) {
			ctx := t.Context()
			f := newOperationsFixture(t, casaID, "automatic")
			f.exec("UPDATE booking_connections SET channel='booking.com' WHERE id=$1", f.id)
			f.exec(`INSERT INTO booking_inquiries(id,connection_id,unit_id,reference,thread_id,guest,arrival,departure,state)
				SELECT gen_random_uuid(),$1,id,'ABC','thread','Synthetic','2099-05-01','2099-05-04','inquiry' FROM booking_units WHERE property_id=$2`, f.id, casaID)
			now := time.Now().UTC()
			importOne := func(method b.ConnectionMethod) error {
				e := sampleObservation(1)
				e.Arrival, e.Departure, e.RecordID = "2099-05-01", "2099-05-04", string(method)+"-id"
				kind := b.OpReservations
				switch method {
				case c:
					kind, e.State, e.Revision = b.OpAvailability, "blocked", 70
				case a:
					e.Revision = 785
				}
				return pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error {
					s, err := openBookingStream(ctx, tx, f.admin, f.id, method, kind)
					if err != nil {
						return err
					}
					if err = stageBookingPage(ctx, tx, s, []bookingObservation{e}); err != nil {
						return err
					}
					return pollBookingPage(ctx, tx, s, now, true)
				})
			}
			for range 2 {
				if order == nil {
					done := make(chan error, 3)
					for _, method := range []b.ConnectionMethod{a, m, c} {
						go func() { done <- importOne(method) }()
					}
					for range 3 {
						f.check(<-done)
					}
				} else {
					for _, method := range order {
						f.check(importOne(method))
					}
				}
				f.check(runBookingSync(ctx, f.db, now))
				f.sweep(beforeStay)
				f.expect("SELECT count(*) FROM booking_sync_stays", 1)
				f.expect("SELECT count(*) FROM booking_reservation_events", 1)
				f.expect("SELECT count(*) FROM reservation_jobs", 6)
				f.expect("SELECT count(*) FROM guest_threads t JOIN booking_inquiries i USING(connection_id,unit_id,reference) JOIN booking_sync_stays b ON b.id=i.stay_id WHERE t.external_id=i.thread_id", 1)
				f.expect("SELECT count(*) FROM booking_source_links WHERE channel='booking.com' AND mapping_id IS NOT NULL AND stay_id IS NOT NULL AND received_at IS NOT NULL", 3)
				f.expect("SELECT count(*) FROM booking_streams WHERE checkpoint=1", 3)
				f.expect("SELECT count(*) FROM booking_inventory_ranges", 1)
				f.expect("SELECT count(*) FROM booking_simulated_receipts", 3)
			}
			var view struct{ Reconciliation reconciliationStatus }
			decodeSchedulingResponse(t, f.do("POST", "/api/v1/booking/accounts/"+f.id+"/sync", map[string]string{"action": "reconcile"}, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200), &view)
			v := view.Reconciliation
			if v.CompletedAt == nil || !v.Manual || len(v.Checks) != 1 || v.Checks[0].Sources != 3 || len(v.Checks[0].Findings) != 0 {
				t.Fatal(v)
			}
		})
	}
}

func TestIndependentSourceRevisions(t *testing.T) {
	f := newSyncFixture(t)
	ctx := t.Context()
	now := time.Now().UTC()
	for i, channel := range []b.Channel{b.BookingCom, b.Airbnb, b.Vrbo, b.Expedia, b.Agoda} {
		t.Run(string(channel), func(t *testing.T) {
			id := f.connect([]string{casaID, villaID}[i%2], string(channel))
			_, err := f.db.Exec(ctx, "UPDATE booking_connections SET channel=$2 WHERE id=$1", id, channel)
			f.check(err)
			apply := func(method b.ConnectionMethod, e bookingObservation) {
				f.stage(id, method, e)
				f.check(runBookingSync(ctx, f.db, now))
			}
			e := sampleObservation(1)
			e.RecordID, e.Revision = "api", 785
			apply(b.OfficialAPI, e)
			e.RecordID, e.Revision = "notice", 1
			apply(b.Email, e)
			e.Position, e.Revision, e.EventID, e.Arrival, e.Departure = 2, 2, "move", "2027-06-01", "2027-06-04"
			apply(b.Email, e)
			f.expect("SELECT count(*) FROM booking_current_sources WHERE connection_id=$1 AND method='email' AND revision=2", 1, id)
			f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1 AND kind='reservation.read'", 1, id)
			f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1 AND state='blocked' AND arrival='2027-06-01'", 1, id)
			e.Position, e.EventID, e.Revision, e.Arrival, e.Departure = 3, "return", 3, "2027-05-01", "2027-05-05"
			apply(b.Email, e)
			f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1 AND state='blocked'", 0, id)
			e.Position, e.EventID, e.Revision, e.State = 4, "release", 4, "cancelled"
			apply(b.Email, e)
			f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1 AND state='blocked' AND arrival='2027-05-01'", 1, id)
			e.Position, e.EventID, e.Revision, e.RecordID = 2, "cancel", 786, "api"
			apply(b.OfficialAPI, e)
			f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1 AND state='blocked'", 0, id)
			e.Position, e.EventID, e.Revision, e.RecordID, e.Reference, e.State = 1, "hold", 1, "other", "", "blocked"
			apply(b.Calendar, e)
			e.Position, e.EventID, e.Revision, e.RecordID, e.Reference, e.State = 5, "late", 2, "notice", "ABC", "confirmed"
			apply(b.Email, e)
			f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1 AND kind='reservation.read' AND state='cancelled'", 1, id)
			f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1 AND state='blocked'", 1, id)
			_, err = f.db.Exec(ctx, "UPDATE booking_methods SET revoked_at=now() WHERE connection_id=$1 AND method='api'", id)
			f.check(err)
			f.check(runBookingReconciliation(ctx, f.db, now, f.admin, id))
			f.expect(`SELECT count(*) FROM booking_reconciliation_checks k JOIN booking_reconciliation_runs r ON k.run_id=r.id
				WHERE r.connection_id=$1 AND k.evidence->'expected'='["calendar","email"]'::jsonb AND checked_at IS NOT NULL`, 1, id)
		})
	}
}

func TestUncorroboratedRecordIDs(t *testing.T) {
	f := newSyncFixture(t)
	id := f.connect(casaID, "Casa Maré")
	e := sampleObservation(1)
	e.Reference, e.RecordID, e.Revision = "", "unverified", 31
	f.stage(id, b.Email, e)
	e.Arrival, e.Departure, e.Revision = "2027-06-01", "2027-06-04", 1
	f.stage(id, b.OfficialAPI, e)
	f.check(runBookingSync(t.Context(), f.db, time.Now()))
	f.expect("SELECT count(DISTINCT arrival) FROM booking_sync_stays WHERE state='blocked'", 2)
	f.expect("SELECT count(*) FROM booking_reservation_events", 0)
}

func TestAirbnbReconciliationResume(t *testing.T) {
	f := newPolicyFixture(t)
	ctx, now := t.Context(), time.Now().UTC()
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := f.db.Exec(ctx, sql, args...)
		f.check(err)
	}
	// Map two properties on one account so interruption happens within
	// a run. The second account remains a separate authorization boundary.
	exec("UPDATE booking_listings SET connection_id=$1,listing_id='villa' WHERE connection_id=$2", f.id, f.other)
	exec(`INSERT INTO booking_inquiries(id,connection_id,unit_id,reference,thread_id,guest,arrival,departure,state)
		SELECT gen_random_uuid(),$1,id,ref,ref,'Same guest','2096-05-01','2096-05-05','inquiry'
		FROM booking_units CROSS JOIN (VALUES('ABC'),('XYZ')) x(ref) WHERE property_id=$2`, f.id, casaID)
	a, other, villa := sampleObservation(1), sampleObservation(2), sampleObservation(3)
	a.Arrival, a.Departure = "2096-05-01", "2096-05-05"
	other.Arrival, other.Departure = a.Arrival, a.Departure
	other.Reference, other.RecordID = "XYZ", "second"
	villa.Reference, villa.RecordID, villa.ListingID = "V", "villa", "villa"
	f.stage(f.id, b.OfficialAPI, a, other, villa)
	f.check(runBookingSync(ctx, f.db, now))
	f.expect("SELECT count(DISTINCT stay_id) FROM booking_inquiries WHERE guest='Same guest' AND state='converted'", 2)
	var mapping string
	f.check(f.db.QueryRow(ctx, `SELECT m.id FROM booking_mappings m JOIN booking_units u ON u.id=m.unit_id WHERE u.property_id=$1`, casaID).Scan(&mapping))
	t.Setenv("REVE_CALENDAR_SOURCES", fmt.Sprintf(`{"%s":"https://example.test/airbnb"}`, mapping))
	f.do("POST", "/api/v1/booking/accounts/"+f.id+"/calendars", map[string]string{"action": "enable", "mapping": mapping}, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200)
	first := calendarEntry("first", 1, 1, 5, "X-REVE-RESERVATION-ID:ABC\r\n")
	second := calendarEntry("second", 1, 1, 5, "X-REVE-RESERVATION-ID:XYZ\r\n")
	for _, events := range []string{first + second, second} {
		now = now.Add(calendarInterval)
		f.check(runCalendars(ctx, f.db, now, func(context.Context, string) ([]byte, error) {
			return []byte(calendarHeader + events + calendarEnd), nil
		}))
	}
	f.expect("SELECT count(*) FROM booking_calendar_incidents WHERE reason='missing'", 1)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE state='confirmed'", 3)
	exec("UPDATE booking_outbox SET state='checking' WHERE event_id IN (SELECT id FROM booking_sync_events WHERE position=3)")
	// Lose the second transaction only. No result may be committed
	// alongside a failed property checkpoint.
	exec(fmt.Sprintf(`CREATE FUNCTION interrupt_check() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN IF NEW.property_id='%s' AND NEW.checked_at IS NOT NULL THEN RAISE EXCEPTION 'interrupt'; END IF; RETURN NEW; END $$;
		CREATE TRIGGER interrupt_check BEFORE UPDATE ON booking_reconciliation_checks
			FOR EACH ROW EXECUTE FUNCTION interrupt_check()`, villaID))
	if err := runBookingReconciliation(ctx, f.db, now, "", ""); err == nil {
		t.Fatal("injected failure ignored")
	}
	f.expect("SELECT count(*) FROM booking_reconciliation_checks WHERE checked_at IS NOT NULL AND property_id=$1", 1, casaID)
	f.expect("SELECT count(*) FROM booking_reconciliation_checks WHERE checked_at IS NULL AND attempts=1 AND property_id=$1", 1, villaID)
	f.expect("SELECT count(*) FROM booking_reconciliation_runs WHERE connection_id=$1 AND completed_at IS NULL", 1, f.id)
	exec("DROP TRIGGER interrupt_check ON booking_reconciliation_checks")
	db, err := pgxpool.NewWithConfig(ctx, f.db.Config())
	f.check(err)
	defer db.Close()
	for range 2 {
		f.check(runBookingReconciliation(ctx, db, now, "", ""))
	}
	f.expect("SELECT attempts FROM booking_reconciliation_checks WHERE property_id=$1", 1, casaID)
	f.expect("SELECT attempts FROM booking_reconciliation_checks WHERE property_id=$1", 2, villaID)
	path := "/api/v1/booking/accounts/" + f.id + "/sync"
	action := map[string]string{"action": "reconcile"}
	headers := map[string]string{"X-Reve-Profile": f.admin}
	var response struct{ Reconciliation reconciliationStatus }
	decodeSchedulingResponse(t, f.do("POST", path, action, f.manager, headers, 200), &response)
	if len(response.Reconciliation.Checks) != 2 || response.Reconciliation.CompletedAt == nil {
		t.Fatal(response)
	}
	f.expect(`SELECT count(*) FROM booking_reconciliation_checks a JOIN booking_reconciliation_checks b USING(property_id)
		WHERE a.attempts>=1 AND b.attempts=1 AND a.run_id<>b.run_id AND a.findings=b.findings AND a.evidence=b.evidence
		AND b.run_id IN (SELECT id FROM booking_reconciliation_runs WHERE requested_by IS NOT NULL)`, 2)
	f.expect(`SELECT count(*) FROM booking_reconciliation_checks WHERE property_id=$1
		AND findings @> '[{"reason":"overlap"},{"reason":"missing","source":"calendar"}]'`, 2, casaID)
	f.expect(`SELECT count(*) FROM booking_reconciliation_checks WHERE property_id=$1 AND findings @> '[{"reason":"receipt"}]'`, 2, villaID)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE state='confirmed'", 3)
	exec("DELETE FROM property_members WHERE user_id=$1 AND property_id=$2", f.admin, villaID)
	f.do("POST", path, action, f.manager, headers, 404)
	f.do("GET", path, nil, f.manager, headers, 404)
	f.expect("SELECT count(*) FROM booking_reconciliation_runs WHERE connection_id=$1", 2, f.id)
}

func TestDirectReconciliation(t *testing.T) {
	f := newDirectFixture(t, nil)
	f.change(bookingPolicyChange{Action: "rule", Rule: bookingRule{Operation: b.OpAcceptReservation, Method: b.Simulation, Mode: "automatic", DailyLimit: 1}}, 200)
	if f.trip("", f.sample).State != "confirmed" {
		t.Fatal("missing accepted stay")
	}
	f.check(runBookingReconciliation(t.Context(), f.db, time.Now(), "", ""))
	f.expect(`SELECT count(*) FROM booking_reconciliation_checks k JOIN booking_reconciliation_runs r ON k.run_id=r.id
		WHERE r.connection_id=$1 AND completed_at IS NOT NULL AND findings='[]'
		AND jsonb_array_length(evidence->'stays')=1 AND evidence->'operations' @> '[{"verified":true}]'`, 1, f.id)
	f.exec("DELETE FROM booking_reservation_receipts")
	f.check(runBookingReconciliation(t.Context(), f.db, time.Now(), f.admin, f.id))
	f.expect(`SELECT count(*) FROM booking_reconciliation_checks WHERE findings @> '[{"source":"reservation","reason":"receipt"}]'`, 1)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE state='confirmed'", 1)
}

func TestReconciliationDisputeRecovery(t *testing.T) {
	m := setupMail(t)
	ctx := t.Context()
	now := time.Now().UTC()
	m.send("first", confirmation, "")
	m.send("reused", strings.ReplaceAll(confirmation, "2027-05-", "2027-06-"), "")
	m.expect("SELECT count(*) FROM booking_email_deliveries WHERE outcome='review'", 1)
	m.expect("SELECT count(*) FROM booking_sync_stays WHERE arrival='2027-06-01' AND state='blocked'", 1)
	e := sampleObservation(1)
	e.Arrival, e.Departure = "2027-07-01", "2027-07-04"
	m.stage(m.connection, b.OfficialAPI, e)
	m.check(runBookingSync(ctx, m.db, now))
	m.expect("SELECT count(*) FROM booking_sync_stays WHERE state='blocked'", 2)
	_, err := m.db.Exec(ctx, "DELETE FROM booking_sync_stays WHERE state='blocked' AND arrival='2027-05-01'")
	m.check(err)
	for range 2 {
		m.check(runBookingReconciliation(ctx, m.db, now, m.admin, m.connection))
	}
	m.expect("SELECT count(*) FROM booking_sync_stays WHERE state='blocked'", 2)
	m.expect("SELECT count(*) FROM booking_reservation_events", 2)
	m.expect("SELECT count(DISTINCT evidence) FROM booking_reconciliation_checks", 1)
}

func TestReconciliationSkipsExpiredDirectHolds(t *testing.T) {
	f := newDirectFixture(t, nil)
	expired := f.trip("", f.sample)
	f.exec("UPDATE booking_inquiries SET expires_at=now()-interval '1 minute' WHERE id=$1", expired.ID)
	f.sample.ID = reservationID(832)
	f.guest = f.otherGuest
	f.trip("", f.sample)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE state='blocked'", 2)
	f.check(runBookingReconciliation(t.Context(), f.db, time.Now(), f.admin, f.id))
	f.expect("SELECT count(*) FROM booking_reconciliation_checks WHERE checked_at IS NOT NULL AND findings='[]'::jsonb", 1)
	f.expect("SELECT count(*) FROM booking_unit_protections WHERE reason='comparison'", 0)
}
