package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

func (f *inventoryFixture) closure(channel b.Channel, state string) inventoryChange {
	f.t.Helper()
	v := f.night(nil, 200)
	for _, ch := range v.Channels {
		if strings.Contains(ch.Name, "Synthetic B") && strings.Contains(ch.Name, string(channel)) {
			d := ch.Fields[0]
			if d.Closure != state || (d.Verification == "") != (state == "verified") {
				f.t.Fatal(ch)
			}
			return inventoryChange{Action: "verify_closure", Mapping: ch.Mapping, Verification: d.Verification, Evidence: "TEST-verified"}
		}
	}
	f.t.Fatal(v)
	return inventoryChange{}
}

func TestUnitProtectionProviderClosures(t *testing.T) {
	for i, channel := range []b.Channel{b.BookingCom, b.Airbnb, b.Vrbo, b.Expedia, b.Agoda} {
		t.Run(string(channel), func(t *testing.T) {
			ctx := t.Context()
			property, other := casaID, villaID
			if i%2 == 1 {
				property, other = other, property
			}
			f := newInventoryFixture(t, property)
			_, err := f.db.Exec(ctx, "UPDATE booking_connections SET channel=$2 WHERE id=$1", f.second, channel)
			f.check(err)
			_, err = f.db.Exec(ctx, "UPDATE booking_methods SET revoked_at=now() WHERE connection_id=$1 AND method<>'calendar'", f.second)
			f.check(err)
			e := sampleObservation(1)
			e.Departure = "2027-05-02"
			for _, method := range []b.ConnectionMethod{b.OfficialAPI, b.Email, b.Calendar} {
				if method == b.Calendar {
					e.State = "blocked"
				}
				f.stage(f.origin, method, e)
			}
			f.check(runBookingSync(ctx, f.db, time.Now()))
			f.check(runInventory(ctx, f.db))
			verify := f.closure(channel, "unsupported")
			var out struct{ ExportPath string }
			headers := map[string]string{"X-Reve-Profile": f.admin}
			decodeSchedulingResponse(t, f.do("POST", "/api/v1/booking/accounts/"+f.second+"/calendars", map[string]string{"action": "rotate", "mapping": verify.Mapping}, f.manager, headers, 200), &out)
			f.do("GET", out.ExportPath, nil, "", nil, 200)
			f.closure(channel, "unsupported")
			f.do("POST", strings.Replace(f.path, property, other, 1), verify, f.manager, headers, 404)
			bad := verify
			bad.Verification = "stale"
			f.night(bad, 409)
			f.night(verify, 200)
			f.closure(channel, "verified")
			f.expect("SELECT count(*) FROM booking_unit_protections WHERE recovered_at IS NULL AND unit_id=$1", 1, f.unit)
			f.check(runBookingReconciliation(ctx, f.db, time.Now(), f.admin, f.second))
			if len(f.night(nil, 200).Protection) == 0 {
				t.Fatal("partial reconciliation reopened unit")
			}
			f.check(runBookingReconciliation(ctx, f.db, time.Now(), f.admin, f.origin))
			if v := f.night(nil, 200); len(v.Protection) > 0 || v.Remaining != 0 {
				t.Fatal(v)
			}
			f.expect("SELECT count(*) FROM booking_closure_verifications WHERE actor=$1", 1, f.admin)
			f.expect("SELECT count(*) FROM booking_proposals WHERE workflow='inventory'", 0)
		})
	}
}

func TestUnitProtectionBookingComRetryAndMissingReceipt(t *testing.T) {
	ctx := t.Context()
	f := newInventoryFixture(t, casaID)
	_, err := f.db.Exec(ctx, "UPDATE booking_connections SET channel='booking.com' WHERE id=$1", f.second)
	f.check(err)
	f.rules(f.second, b.OpBlock, b.OpRelease)
	e := sampleObservation(1)
	e.Departure = "2027-05-02"
	f.stage(f.origin, b.OfficialAPI, e)
	f.check(runBookingSync(ctx, f.db, time.Now()))
	_, err = f.db.Exec(ctx, `CREATE FUNCTION interrupt_closure() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'Closure unavailable'; END $$;
		CREATE TRIGGER interrupt BEFORE INSERT ON booking_inventory_observations FOR EACH ROW EXECUTE FUNCTION interrupt_closure()`)
	f.check(err)
	if err = runInventory(ctx, f.db); err == nil || !strings.Contains(err.Error(), "Closure unavailable") {
		t.Fatal(err)
	}
	f.closure(b.BookingCom, "failed")
	var op string
	f.check(f.db.QueryRow(ctx, "SELECT operation_id FROM booking_inventory_retries").Scan(&op))
	c := newInquiry("disputed")
	c.Kind = "create"
	f.act(700, "propose", c, 409)
	c.Arrival = "2027-05-02"
	f.act(701, "propose", c, 200)
	f.expect("SELECT count(*) FROM booking_proposals WHERE id=$1 AND outcome='approval' AND reason<>''", 1, reservationID(701))
	f.expect("SELECT count(*) FROM booking_rules WHERE connection_id=$1 AND operation='reservation.create' AND mode='automatic'", 1, f.origin)
	villa := &inventoryFixture{reservationFixture: f.reservationFixture, property: villaID}
	villa.rules(f.other, b.OpCreateReservation)
	c.UnitID = f.calendar(villaID).Units[0].ID
	f.do("POST", reservationPath(villaID), reservationChange{Action: "propose", Command: c, ID: reservationID(702), ConnectionID: f.other}, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200)
	f.expect("SELECT count(*) FROM booking_proposals WHERE id=$1 AND outcome='confirmed'", 1, reservationID(702))
	_, err = f.db.Exec(ctx, "DROP TRIGGER interrupt ON booking_inventory_observations")
	f.check(err)
	f.check(runInventory(ctx, f.db))
	f.closure(b.BookingCom, "verified")
	f.expect("SELECT count(*) FROM booking_inventory_observations WHERE operation_id=$1", 1, op)
	_, err = f.db.Exec(ctx, "DELETE FROM booking_inventory_observations WHERE operation_id=$1", op)
	f.check(err)
	for range 2 {
		f.check(runInventory(ctx, f.db))
	}
	verify := f.closure(b.BookingCom, "pending")
	f.expect("SELECT count(*) FROM booking_proposals WHERE workflow='inventory'", 1)
	f.night(verify, 200)
	f.expect("SELECT count(*) FROM booking_closure_verifications WHERE operation_id=$1", 1, op)
	f.act(701, "approve", reservationCommand{Kind: "create"}, 409)
	f.check(runBookingReconciliation(ctx, f.db, time.Now(), f.admin, f.origin))
	f.expect("SELECT count(*) FROM booking_unit_protections WHERE reason='comparison' AND recovered_at IS NULL AND unit_id=$1", 1, f.unit)
}

func TestUnitProtectionDirectApproval(t *testing.T) {
	f := newDirectFixture(t, nil)
	ctx := t.Context()
	f.change(bookingPolicyChange{Action: "rule", Rule: bookingRule{Operation: b.OpAcceptReservation, Method: b.Simulation, Mode: "automatic", DailyLimit: 5}}, 200)
	f.exec(`INSERT INTO booking_calendars(mapping_id,source_hash,last_success,refresh_after)
		SELECT m.id,$2,now()-interval '1 hour',now()-interval '45 minutes' FROM booking_mappings m
		JOIN booking_listings l ON l.id=m.listing_key WHERE l.connection_id=$1`, f.external, tokenHash("https://example.test/stale.ics"))
	trip := f.trip("", f.sample)
	if trip.State != "request" {
		t.Fatal(trip)
	}
	f.do("GET", "/api/v1/properties/"+casaID+"/inventory?unitId="+f.unit+"&night="+f.sample.Arrival, nil, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200)
	f.do("POST", reservationPath(casaID), reservationChange{Action: "approve", ID: trip.ID, ConnectionID: f.id, Command: reservationCommand{Kind: "accept"}}, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200)
	if f.trip(trip.ID, nil).State != "confirmed" {
		t.Fatal("Admin approval did not convert the original hold")
	}
	f.exec("UPDATE booking_calendars SET last_success=now(),refresh_after=now()+interval '15 minutes'")
	inv := &inventoryFixture{reservationFixture: f.reservationFixture, property: casaID}
	inv.rules(f.external, b.OpBlock, b.OpRelease)
	f.check(runInventory(ctx, f.db))
	f.expect("SELECT count(*) FROM booking_unit_protections WHERE recovered_at IS NULL", 1)
	for _, id := range []string{f.external, f.id} {
		f.check(runBookingReconciliation(ctx, f.db, time.Now(), f.admin, id))
	}
	f.expect("SELECT count(*) FROM booking_unit_protections WHERE recovered_at IS NULL", 0)
	next := time.Now().UTC().AddDate(0, 0, 19)
	f.sample.Arrival, f.sample.Departure = next.Format(time.DateOnly), next.AddDate(0, 0, 3).Format(time.DateOnly)
	f.sample.ID = reservationID(911)
	if f.trip("", f.sample).State != "confirmed" {
		t.Fatal("automatic policy did not resume")
	}
}

func TestUnitProtectionAcceptanceRace(t *testing.T) {
	f := newDirectFixture(t, nil)
	ctx := t.Context()
	f.change(bookingPolicyChange{Action: "rule", Rule: bookingRule{Operation: b.OpAcceptReservation, Method: b.Simulation, Mode: "automatic", DailyLimit: 5}}, 200)
	e := sampleObservation(1)
	e.Arrival, e.Departure = f.sample.Arrival, f.sample.Departure
	c := newInquiry("competing")
	c.Kind, c.Arrival, c.Departure, c.UnitID = "create", e.Arrival, e.Departure, f.unit
	local := reservationChange{ID: reservationID(810), ConnectionID: f.external, Action: "propose", Command: c}
	var session string
	f.check(f.db.QueryRow(ctx, "SELECT id FROM direct_sessions ORDER BY id LIMIT 1").Scan(&session))
	ready := make(chan struct{})
	done := make(chan error, 3)
	for i, act := range []func(context.Context, pgx.Tx) error{
		func(ctx context.Context, tx pgx.Tx) error { _, err := f.sample.apply(ctx, tx, session, ""); return err },
		func(ctx context.Context, tx pgx.Tx) error { return local.apply(ctx, tx, f.admin, casaID) },
		func(ctx context.Context, tx pgx.Tx) error {
			s, err := openBookingStream(ctx, tx, f.admin, f.external, b.OfficialAPI, b.OpReservations)
			if err != nil {
				return err
			}
			if err = stageBookingPage(ctx, tx, s, []bookingObservation{e}); err != nil {
				return err
			}
			return pollBookingPage(ctx, tx, s, time.Now(), false)
		},
	} {
		go func() {
			<-ready
			err := pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error { return act(ctx, tx) })
			if i < 2 && err != nil {
				if _, ok := err.(*workFault); ok {
					err = nil
				}
			}
			if err != nil {
				err = fmt.Errorf("participant %d: %w", i, err)
			}
			done <- err
		}()
	}
	close(ready)
	for range 3 {
		f.check(<-done)
	}
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE identity='stay:ABC' AND state='confirmed'", 1)
	f.expect("SELECT (count(*)<=1)::int FROM booking_reservation_receipts", 1)
	v := f.calendar(casaID)
	if len(v.Stays) > 1 && (!v.Stays[0].Conflict || !v.Stays[1].Conflict) {
		t.Fatal(v.Stays)
	}
}

func TestUnitProtectionPendingEvidenceAndRemap(t *testing.T) {
	for _, change := range []string{"staged", "remapped", "overdue"} {
		t.Run(change, func(t *testing.T) {
			f := newDirectFixture(t, nil)
			trip := f.trip("", f.sample)
			switch change {
			case "staged":
				e := sampleObservation(1)
				e.Arrival, e.Departure = f.sample.Arrival, f.sample.Departure
				f.stage(f.external, b.OfficialAPI, e)
			case "remapped":
				f.exec(`WITH ended AS (UPDATE booking_mappings m SET ended_at=now()
					FROM booking_listings l WHERE l.id=m.listing_key AND l.connection_id=$1
					RETURNING m.listing_key,m.unit_id,m.confirmed_by)
					INSERT INTO booking_mappings(listing_key,unit_id,confirmed_by) SELECT * FROM ended`, f.external)
			case "overdue":
				f.exec(`INSERT INTO booking_streams(connection_id,method,connector,kind,next_poll_at)
					VALUES($1,'api','simulator','reservation.read',now()-interval '10 minutes')
					ON CONFLICT(connection_id,method,connector,kind) DO UPDATE SET next_poll_at=excluded.next_poll_at`, f.external)
			}
			f.do("POST", reservationPath(casaID), reservationChange{Action: "decide", ID: trip.ID, ConnectionID: f.id, Command: reservationCommand{Kind: "accept"}}, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 409)
			if f.trip(trip.ID, nil).State != "request" {
				t.Fatal("stale approval converted a hold")
			}
			f.expect("SELECT count(*) FROM booking_reservation_receipts", 0)
		})
	}
}
