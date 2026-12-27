package main

import (
	"testing"
	"time"

	b "github.com/reve-llc/reve/server/integration"
)

func TestDirectGuestChanges(t *testing.T) {
	f := newDirectFixture(t, nil)
	f.native(casaID)
	f.change(bookingPolicyChange{Action: "rule", Rule: bookingRule{Operation: b.OpAcceptReservation, Method: b.Native, Mode: "automatic", DailyLimit: 2}}, 200)
	original := f.trip("", f.sample)
	if original.State != "confirmed" || original.Revision < 1 {
		t.Fatal("missing original confirmation", original.Revision)
	}
	path := directPath + "/" + original.ID
	f.nativeListing(casaID, listingCommand{Action: "unlist", Revision: 2, Checked: true}, 200)
	t.Setenv("REVE_DIRECT_BOOKINGS", "")
	date := func(n int) string { return time.Now().UTC().AddDate(0, 0, n).Format(time.DateOnly) }
	dates := map[string]any{"arrival": date(9), "departure": date(12), "revision": original.Revision}
	f.do("POST", path+"/quote", dates, "", f.otherGuest, 404)
	var q directQuote
	decodeSchedulingResponse(t, f.do("POST", path+"/quote", dates, "", f.guest, 200), &q)
	if q.QuoteID == "" || q.ExpiresAt == nil || len(q.Nights) != 3 || q.inventoryMoney != original.Quote {
		t.Fatal("wrong replacement offer")
	}
	move := directCommand{Action: "modify", Revision: original.Revision, ID: reservationID(1240), Quote: q.inventoryMoney,
		QuoteID: q.QuoteID, ExpiresAt: q.ExpiresAt, QuotedNights: q.Nights, directDates: directDates{Arrival: date(9), Departure: date(12)}}
	bad := move
	bad.QuoteID += "0"
	f.do("POST", path, bad, "", f.guest, 409)
	f.do("POST", path, move, "", f.otherGuest, 404)
	check := func(wantAction string, status int) {
		t.Helper()
		var id string
		f.check(f.db.QueryRow(t.Context(), `SELECT operation_id FROM direct_change_requests WHERE inquiry_id=$1 ORDER BY requested_at DESC LIMIT 1`, original.ID).Scan(&id))
		f.do("POST", reservationPath(casaID), reservationChange{Action: "decide", ID: id, ConnectionID: f.id, Command: reservationCommand{Kind: wantAction}}, f.manager, map[string]string{"X-Reve-Profile": f.admin}, status)
	}
	for range 2 {
		pending := f.trip(original.ID, move)
		if pending.Change == nil || pending.Change.Status != "review" || pending.Arrival != original.Arrival {
			t.Fatal("released before approval")
		}
	}
	cancel := directCommand{ID: reservationID(1241), Action: "cancel", Revision: original.Revision}
	f.do("POST", path, cancel, "", f.guest, 409)
	f.exec("UPDATE direct_change_requests SET expires_at=clock_timestamp()-interval '1 second' WHERE inquiry_id=$1", original.ID)
	check("modify", 409)
	if expired := f.trip(original.ID, nil); expired.Change.Status != "expired" || expired.Arrival != original.Arrival {
		t.Fatal("expired offer changed the original stay")
	}
	move.ID = reservationID(1242)
	if next := f.trip(original.ID, move); next.Change.Status != "review" {
		t.Fatal("replacement proposal blocked by an expired one")
	}
	f.exec(`INSERT INTO booking_inventory_nights(unit_id,night,settings) VALUES($1,$2,
        '{"fee":{"currency":"USD","amount":100},"rate":{"currency":"USD","amount":32400}}')`, f.unit, date(11))
	check("modify", 409)
	f.exec(`UPDATE booking_inventory_nights SET settings='{"maintenance":true}' WHERE unit_id=$1`, f.unit)
	check("modify", 409)
	f.exec(`DELETE FROM booking_inventory_nights WHERE unit_id=$1`, f.unit)
	check("modify", 200)
	check("modify", 200)
	changed := f.trip(original.ID, nil)
	if changed.Arrival != date(9) || changed.Departure != date(12) || changed.Revision != original.Revision+1 || changed.Change.Status != "confirmed" || changed.QuotedNights[0].Night != original.Arrival {
		t.Fatal("stay or original history lost")
	}
	f.do("POST", path, cancel, "", f.guest, 409)
	cancel.Revision = changed.Revision
	for range 2 {
		pending := f.trip(original.ID, cancel)
		if pending.State != "confirmed" || pending.Change.Status != "review" || pending.Change.Kind != "cancel" {
			t.Fatal("released before cancellation decision")
		}
	}
	check("cancel", 200)
	check("cancel", 200)
	after := f.trip(original.ID, cancel)
	if after.State != "cancelled" || after.Change.Status != "confirmed" {
		t.Fatal(after.State)
	}
	f.expect("SELECT count(*) FROM direct_change_requests", 3)
	f.expect("SELECT count(*) FROM booking_reservation_events WHERE connection_id=$1", 3, f.id)
	f.expect("SELECT count(*) FROM booking_financial_lines", 0)
	f.do("POST", path+"/quote", dates, "", f.guest, 409)
}
