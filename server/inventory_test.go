package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	b "github.com/reve-llc/reve/server/integration"
)

type inventoryFixture struct {
	*reservationFixture
	property, origin, second, path string
}

func newInventoryFixture(t *testing.T, property string) *inventoryFixture {
	f := &inventoryFixture{reservationFixture: newReservationFixture(t), property: property}
	f.origin = f.id
	if property == villaID {
		f.origin = f.other
		f.unit = f.calendar(property).Units[0].ID
	}
	f.path = "/api/v1/properties/" + property + "/inventory?unitId=" + f.unit + "&night=2027-05-01"
	f.second = f.connect(property, "Synthetic B")
	ctx := t.Context()
	_, err := f.db.Exec(ctx, "UPDATE booking_connections SET channel='vrbo' WHERE id=$1", f.second)
	f.check(err)
	_, err = f.db.Exec(ctx, `UPDATE booking_mappings m SET unit_id=$1 FROM booking_listings l WHERE l.id=m.listing_key AND l.connection_id=$2`, f.unit, f.second)
	f.check(err)
	return f
}

func (f *inventoryFixture) rules(id string, ops ...b.Operation) {
	v := f.read(id, f.property)
	set := func(in bookingPolicyChange) {
		in.Revision = v.Revision
		decodeSchedulingResponse(f.t, f.request(id, f.property, f.manager, in, 200), &v)
	}
	if !v.Simulator {
		set(bookingPolicyChange{Action: "enable_simulator"})
	}
	for _, op := range ops {
		limit := 20
		if b.BookingOperations()[op] == "read" {
			limit = 0
		}
		set(bookingPolicyChange{Action: "rule", Rule: bookingRule{Operation: op, Method: b.Simulation, Mode: "automatic", DailyLimit: limit}})
	}
}
func (f *inventoryFixture) night(body any, status int) inventoryNight {
	f.t.Helper()
	var v inventoryNight
	method := "GET"
	if body != nil {
		method = "POST"
	}
	res := f.do(method, f.path, body, f.manager, map[string]string{"X-Reve-Profile": f.admin}, status)
	if status == 200 {
		decodeSchedulingResponse(f.t, res, &v)
	}
	return v
}

func TestInventoryBookingEchoAndRelease(t *testing.T) {
	testBookingEcho(t, b.Vrbo)
}
func TestBookingComAvailabilityEcho(t *testing.T) {
	testBookingEcho(t, b.BookingCom)
}

func testBookingEcho(t *testing.T, provider b.Channel) {
	f := newInventoryFixture(t, casaID)
	ctx := t.Context()
	_, err := f.db.Exec(ctx, "UPDATE booking_connections SET channel=$1 WHERE id=$2", provider, f.second)
	f.check(err)
	for _, id := range []string{f.origin, f.second} {
		f.rules(id, b.OpAvailability, b.OpBlock, b.OpRelease)
	}
	f.stage(f.origin, b.OfficialAPI, sampleObservation(1))
	f.stage(f.origin, b.Email, sampleObservation(1))
	block := sampleObservation(1)
	block.State = "blocked"
	f.stage(f.origin, b.Calendar, block)
	f.check(runSchedules(ctx, f.db, time.Now()))
	v := f.night(nil, 200)
	if v.Bookings != 1 || v.Remaining != 0 || v.Conflict || len(v.Channels) != 2 {
		t.Fatal(v)
	}
	f.expect("SELECT count(*) FROM booking_proposals WHERE workflow='inventory' AND operation='availability.block' AND connection_id=$1", 4, f.second)
	var id string
	f.check(f.db.QueryRow(ctx, "SELECT operation_id FROM booking_inventory_observations WHERE night='2027-05-01'").Scan(&id))
	for i := 1; i <= 2; i++ {
		echo := sampleObservation(int64(i))
		echo.State, echo.Departure, echo.RecordID, echo.Reference = "blocked", "2027-05-02", "reve-inventory-"+id, ""
		f.stage(f.second, b.Calendar, echo)
		f.check(runSchedules(ctx, f.db, time.Now()))
	}
	f.expect("SELECT count(*) FROM booking_sync_events WHERE result='echo'", 2)
	f.expect("SELECT count(*) FROM booking_sync_stays", 1)
	f.expect("SELECT count(*) FROM booking_proposals WHERE workflow='inventory'", 4)
	f.night(inventoryChange{Action: "edit", Settings: inventorySettings{Maintenance: new(true)}}, 200)
	cancel := sampleObservation(2)
	cancel.State = "cancelled"
	f.stage(f.origin, b.Calendar, cancel)
	f.stage(f.origin, b.Email, cancel)
	f.stage(f.origin, b.OfficialAPI, cancel)
	f.check(runSchedules(ctx, f.db, time.Now()))
	v = f.night(nil, 200)
	if v.Bookings != 0 || v.Blocks != 1 || v.Remaining != 0 || v.Conflict {
		t.Fatal(v)
	}
	f.expect("SELECT count(*) FROM booking_inventory_observations WHERE value='1' AND night>'2027-05-01'", 3)
	f.expect("SELECT count(*) FROM booking_inventory_observations WHERE value='0' AND night='2027-05-01'", 2)
	c := newInquiry("maintenance")
	c.Kind = "create"
	f.act(70, "propose", c, 409)
	v = f.night(inventoryChange{Action: "edit", Revision: v.Revision, Settings: inventorySettings{Hold: new(true), Maintenance: new(false)}}, 200)
	if v.Remaining != 0 || v.Blocks != 1 {
		t.Fatal(v)
	}
	v = f.night(inventoryChange{Action: "edit", Revision: v.Revision, Settings: inventorySettings{Hold: new(false)}}, 200)
	if v.Remaining != 1 || v.Blocks != 0 {
		t.Fatal(v)
	}
	f.expect("SELECT count(*) FROM booking_inventory_observations WHERE value='0'", 0)
	// A calendar may echo a release after both listings have converged.
	var writes int
	f.check(f.db.QueryRow(ctx, "SELECT count(*) FROM booking_proposals WHERE workflow='inventory'").Scan(&writes))
	f.check(f.db.QueryRow(ctx, `SELECT id FROM booking_proposals WHERE connection_id=$1 AND operation='availability.release'
		AND request->>'night'='2027-05-01' AND outcome='confirmed'`, f.second).Scan(&id))
	for i := 3; i <= 4; i++ {
		echo := sampleObservation(int64(i))
		echo.State, echo.Departure, echo.RecordID, echo.Reference = "cancelled", "2027-05-02", "reve-inventory-"+id, ""
		f.stage(f.second, b.Calendar, echo)
		f.check(runSchedules(ctx, f.db, time.Now()))
	}
	f.expect("SELECT count(*) FROM booking_sync_events WHERE result='echo'", 4)
	f.expect("SELECT count(*) FROM booking_proposals WHERE workflow='inventory'", writes)
}

func TestInventoryIndependentPricing(t *testing.T) {
	f := newInventoryFixture(t, casaID)
	f.rules(f.origin, b.OpRates, b.OpUpdateRates, b.OpMinimumStay, b.OpUpdateMinimumStay, b.OpUpdateRestrictions)
	_, err := f.db.Exec(t.Context(), `UPDATE booking_methods SET revoked_at=now() WHERE connection_id=$1 AND method<>'calendar'`, f.second)
	f.check(err)
	f.do("GET", f.path, nil, f.owner, map[string]string{"X-Reve-Profile": f.ownerID}, 403)
	f.do("GET", strings.Replace(f.path, casaID, villaID, 1), nil, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 404)
	for _, s := range []inventorySettings{{Rate: &inventoryMoney{12000, "ZZZ"}}, {Fee: &inventoryMoney{-1, "DOP"}}, {Minimum: new(366)}} {
		f.night(inventoryChange{Action: "edit", Settings: s}, 400)
	}
	edit := inventoryChange{Action: "edit", Settings: inventorySettings{Rate: &inventoryMoney{12000, "USD"}, Minimum: new(3), Fee: &inventoryMoney{7000, "DOP"}, Arrival: new(false), Departure: new(true)}}
	v := f.night(edit, 200)
	if v.Revision != 1 || len(v.Channels) != 2 {
		t.Fatal(v)
	}
	for _, channel := range v.Channels {
		if len(channel.Fields) != 6 {
			t.Fatal(channel)
		}
		for _, field := range channel.Fields[1:] {
			if strings.Contains(channel.Name, "Synthetic B") {
				if field.Status != "unsynchronized" || !strings.Contains(field.Reason, "Calendar") {
					t.Fatal(field)
				}
				continue
			}
			switch field.Key {
			case "rate", "minimum":
				if field.Status != "confirmed" || field.Observed != field.Desired || field.Revision != 1 || field.At == nil {
					t.Fatal(field)
				}
			case "fee":
				if field.Status != "unsynchronized" || !strings.Contains(field.Reason, "fee.update") {
					t.Fatal(field)
				}
			default:
				if field.Status != "confirmed" || field.Observed != "" || field.ReadReason == "" {
					t.Fatal(field)
				}
			}
		}
	}
	f.night(edit, 409)
	edit.Revision = 1
	v = f.night(edit, 200)
	if v.Revision != 1 {
		t.Fatal(v)
	}
	f.expect("SELECT count(*) FROM booking_proposals WHERE workflow='inventory'", 4)
	f.expect("SELECT count(*) FROM booking_inventory_observations WHERE value IN ('USD 12000','3')", 2)
	f.rules(f.origin, b.OpUpdateFees)
	f.check(runInventory(t.Context(), f.db))
	f.expect("SELECT count(*) FROM booking_inventory_observations WHERE value='DOP 7000'", 1)
	f.expect("SELECT count(*) FROM booking_proposals WHERE workflow='inventory' AND connection_id=$1", 0, f.second)
}

func TestInventoryPartialFailureAndConcurrentBookings(t *testing.T) {
	f := newInventoryFixture(t, villaID)
	ctx := t.Context()
	for _, id := range []string{f.origin, f.second} {
		f.rules(id, b.OpUpdateRates, b.OpUpdateMinimumStay)
	}
	_, err := f.db.Exec(ctx, `INSERT INTO booking_inventory_nights(unit_id,night,revision,settings) VALUES($1,'2027-05-01',1,'{"rate":{"amount":15000,"currency":"USD"},"minimum":2}')`, f.unit)
	f.check(err)
	_, err = f.db.Exec(ctx, fmt.Sprintf(`CREATE FUNCTION interrupt_inventory() RETURNS trigger LANGUAGE plpgsql AS $$
    BEGIN IF NEW.field='minimum' AND EXISTS(SELECT FROM booking_proposals WHERE id=NEW.operation_id AND connection_id='%s')
    THEN RAISE EXCEPTION 'Synthetic outage'; END IF; RETURN NEW; END $$;
    CREATE TRIGGER interrupt BEFORE INSERT ON booking_inventory_observations FOR EACH ROW EXECUTE FUNCTION interrupt_inventory();`, f.second))
	f.check(err)
	if err := runInventory(ctx, f.db); err == nil || !strings.Contains(err.Error(), "Synthetic outage") {
		t.Fatal(err)
	}
	f.expect("SELECT count(*) FROM booking_inventory_observations", 3)
	f.expect("SELECT count(*) FROM booking_inventory_retries WHERE field='minimum'", 1)
	_, err = f.db.Exec(ctx, "DROP TRIGGER interrupt ON booking_inventory_observations")
	f.check(err)
	f.check(runInventory(ctx, f.db))
	f.check(runInventory(ctx, f.db))
	f.expect("SELECT count(*) FROM booking_inventory_observations WHERE revision=1", 4)
	f.expect("SELECT count(*) FROM booking_inventory_retries", 0)
	f.expect("SELECT count(*) FROM booking_proposals WHERE workflow='inventory'", 4)
	errs := make(chan error, 2)
	for _, id := range []string{f.origin, f.second} {
		go func() {
			_, err := f.db.Exec(ctx, `INSERT INTO booking_sync_stays(connection_id,unit_id,identity,kind,revision,arrival,departure,state)
      VALUES($1,$2,'stay:ABC','reservation.read',1,'2027-05-01','2027-05-02','confirmed')`, id, f.unit)
			errs <- err
		}()
	}
	f.check(<-errs)
	f.check(<-errs)
	f.check(runInventory(ctx, f.db))
	v := f.night(nil, 200)
	if v.Bookings != 2 || !v.Conflict || v.Remaining != 0 {
		t.Fatal(v)
	}
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE state='confirmed'", 2)
}

func TestInventorySiblingListingsAndDecisions(t *testing.T) {
	f := newInventoryFixture(t, casaID)
	ctx := t.Context()
	_, err := f.db.Exec(ctx, `WITH sibling AS (
        INSERT INTO booking_listings(connection_id,listing_id,external_unit_id,title,unit_name,amenities,review_property_id,state)
        VALUES($1,'sibling','room','Studio','Studio','{}',$2,'confirmed') RETURNING id)
        INSERT INTO booking_mappings(listing_key,unit_id,confirmed_by) SELECT id,$3,$4 FROM sibling`, f.origin, casaID, f.unit, f.admin)
	f.check(err)
	f.rules(f.origin, b.OpBlock, b.OpRelease)
	c := newInquiry("local")
	c.Kind = "create"
	f.act(81, "propose", c, 200)
	f.check(runInventory(ctx, f.db))
	v := f.night(nil, 200)
	if v.AvailableUnits != 0 || len(v.Channels) != 3 {
		t.Fatal(v)
	}
	for _, channel := range v.Channels {
		if strings.Contains(channel.Name, "airbnb") && (!channel.Unrouted || channel.Fields[0].Status != "confirmed") {
			t.Fatal(channel)
		}
	}
	f.expect("SELECT count(*) FROM booking_inventory_observations WHERE value='0'", 8)
	// The third listing is calendar-only. Record its closure separately
	// for every occupied night, then reconcile both accounts after cancellation.
	first := f.path
	for n := 1; n <= 4; n++ {
		f.path = strings.Replace(first, "2027-05-01", fmt.Sprintf("2027-05-%02d", n), 1)
		for _, ch := range f.night(nil, 200).Channels {
			if strings.Contains(ch.Name, "vrbo") {
				if ch.Fields[0].Closure != "unsupported" {
					t.Fatal(ch)
				}
				f.night(inventoryChange{Action: "verify_closure", Mapping: ch.Mapping, Verification: ch.Fields[0].Verification, Evidence: "pilot confirmation"}, 200)
			}
		}
	}
	f.path = first
	f.act(82, "propose", reservationCommand{Kind: "cancel", Target: f.calendar(casaID).Stays[0].ID, Revision: 1}, 200)
	f.check(runInventory(ctx, f.db))
	f.expect("SELECT count(*) FROM booking_inventory_observations WHERE value='1'", 0)
	for _, account := range []string{f.origin, f.second} {
		f.check(runBookingReconciliation(ctx, f.db, time.Now(), f.admin, account))
	}
	f.check(runInventory(ctx, f.db))
	f.expect("SELECT count(*) FROM booking_inventory_observations WHERE value='1'", 8)
	if f.night(nil, 200).AvailableUnits != 1 {
		t.Fatal("listing duplicates counted as additional capacity")
	}
	f.rules(f.second, b.OpRates)
	p := f.read(f.second, casaID)
	f.request(f.second, casaID, f.manager, bookingPolicyChange{Action: "rule", Revision: p.Revision, Rule: bookingRule{Operation: b.OpUpdateRates, Method: b.Simulation, Mode: "assisted"}}, 200)
	price := func(revision, amount int64) string {
		v := f.night(inventoryChange{Action: "edit", Revision: revision, Settings: inventorySettings{Rate: &inventoryMoney{amount, "USD"}}}, 200)
		for _, channel := range v.Channels {
			for _, d := range channel.Fields {
				if d.Status == "approval" {
					return d.Decision
				}
			}
		}
		t.Fatal("no approval", v)
		return ""
	}
	old := price(0, 5000)
	current := price(1, 8000)
	f.night(inventoryChange{Action: "approve", Decision: old}, 409)
	f.night(inventoryChange{Action: "approve", Decision: current}, 200)
	f.check(runInventory(ctx, f.db))
	f.expect("SELECT count(*) FROM booking_inventory_observations WHERE value='USD 8000'", 1)
	f.expect("SELECT count(*) FROM booking_inventory_observations WHERE value='USD 5000'", 0)
}

func TestInventoryLocalBlockCalendarAndLimits(t *testing.T) {
	f := newInventoryFixture(t, casaID)
	ctx := t.Context()
	f.change(bookingPolicyChange{Action: "rule", Rule: bookingRule{Operation: b.OpUpdateRestrictions, Method: b.Simulation, Mode: "automatic", DailyLimit: 1}}, 200)
	v := f.night(inventoryChange{Action: "edit", Settings: inventorySettings{Maintenance: new(true), Arrival: new(true), Departure: new(true)}}, 200)
	f.check(runInventory(ctx, f.db))
	f.expect("SELECT count(*) FROM booking_proposals WHERE outcome='escalated' AND reason LIKE 'Daily%'", 1)
	f.expect("SELECT count(*) FROM booking_inventory_observations WHERE field IN ('closedToArrival','closedToDeparture')", 1)
	if len(f.calendar(casaID).Stays) != 1 {
		t.Fatal("maintenance not on reservation calendar")
	}
	var mapping string
	f.check(f.db.QueryRow(ctx, `SELECT m.id FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key WHERE l.connection_id=$1`, f.second).Scan(&mapping))
	var out struct {
		ExportPath string `json:"exportPath"`
	}
	decodeSchedulingResponse(t, f.do("POST", "/api/v1/booking/accounts/"+f.second+"/calendars", map[string]string{"action": "rotate", "mapping": mapping}, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200), &out)
	get := func() string { return f.do("GET", out.ExportPath, nil, "", nil, 200).Body.String() }
	if !strings.Contains(get(), "DTSTART;VALUE=DATE:20270501") || strings.Contains(get(), "Maintenance") {
		t.Fatal(get())
	}
	f.night(inventoryChange{Action: "edit", Revision: v.Revision, Settings: inventorySettings{Maintenance: new(false)}}, 200)
	if !strings.Contains(get(), "STATUS:CANCELLED") || len(f.calendar(casaID).Stays) != 0 {
		t.Fatal(get())
	}
}

func TestInventoryReadWithoutWriting(t *testing.T) {
	f := newInventoryFixture(t, casaID)
	ctx := t.Context()
	f.rules(f.origin, b.OpRates, b.OpAvailability, b.OpRelease)
	_, err := f.db.Exec(ctx, `INSERT INTO booking_inventory_observations(mapping_id,night,field,value,revision)
   SELECT m.id,'2027-05-01','rate','USD 12500',9 FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key WHERE l.connection_id=$1`, f.origin)
	f.check(err)
	_, err = f.db.Exec(ctx, `INSERT INTO booking_inventory_observations(mapping_id,night,field,value,revision)
   SELECT m.id,'2027-05-01','remaining','0',11 FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key WHERE l.connection_id=$1`, f.origin)
	f.check(err)
	v := f.night(inventoryChange{Action: "sync"}, 200)
	f.expect("SELECT count(*) FROM booking_proposals WHERE workflow='inventory'", 0)
	for _, channel := range v.Channels {
		for _, field := range channel.Fields {
			if field.Key == "rate" && field.Observed == "USD 12500" && field.Status == "channel_only" && field.Revision == 9 {
				return
			}
		}
	}
	t.Fatal(v)
}

func TestInventoryWriteOnlyPreservesExternalClosure(t *testing.T) {
	f := newInventoryFixture(t, casaID)
	f.rules(f.origin, b.OpBlock, b.OpRelease)
	_, err := f.db.Exec(t.Context(), `INSERT INTO booking_inventory_observations(mapping_id,night,field,value,revision)
		SELECT m.id,'2027-05-01','remaining','0',11 FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key WHERE l.connection_id=$1`, f.origin)
	f.check(err)
	v := f.night(inventoryChange{Action: "edit", Settings: inventorySettings{Maintenance: new(true)}}, 200)
	f.night(inventoryChange{Action: "edit", Revision: v.Revision, Settings: inventorySettings{Maintenance: new(false)}}, 200)
	f.expect("SELECT count(*) FROM booking_inventory_observations WHERE value='0' AND revision=11 AND operation_id IS NULL", 1)
	f.expect("SELECT count(*) FROM booking_proposals WHERE workflow='inventory'", 0)
}
