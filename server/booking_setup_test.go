package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	b "github.com/reve-llc/reve/server/integration"
)

// Keep approved free sources working, even when a reservation arrives
// while the operator is correcting a pooled or disputed allocation.
func TestProviderSetup(t *testing.T) {
	for _, provider := range []b.Channel{b.Airbnb, b.BookingCom, b.Vrbo, b.Expedia, b.Agoda} {
		t.Run(string(provider), func(t *testing.T) {
			f := newHostForChannel(t, casaID, "Casa Maré", provider)
			account := f.account
			l := account.Listings[0]
			if !slices.Equal(account.Setup.Available, []b.ConnectionMethod{b.Calendar, b.Email}) || account.Setup.Dashboard == "" {
				t.Fatal(account.Setup)
			}
			f.change(bookingChange{Action: "authorize", Method: b.OfficialAPI}, 409)
			f.change(bookingChange{Action: "discover", Method: b.Browser}, 409)
			send := func(id, code, month string) {
				body := strings.NewReplacer("ABC", code, "2027-05", "2096-"+month).Replace(providerConfirmation(account.Account))
				raw := fixtureEmail(id, body, "")
				f.do("POST", "/api/v1/booking/email/"+account.ID, raw, f.mail.Bearer, relayEnvelope(account, f.mail.Address, "verified", raw), 202)
			}
			send("before", "BEFORE", "01")
			item := verifiedListing{Method: b.Email, PropertyID: casaID, UnitID: l.UnitID, ListingID: l.ListingID, ExternalUnitID: l.ExternalUnitID, Quantity: 1}
			wrong := item
			wrong.PropertyID = villaID
			if provider == b.BookingCom {
				wrong.Quantity, wrong.PropertyID = 2, casaID
			}
			f.binding.VerifiedListings = []verifiedListing{wrong}
			f.bind()
			f.host(hostCommand{}, 404)
			// A changed binding takes effect before an explicit discovery.
			send("held", "HELD", "05")
			send("held", "HELD", "05")
			f.expect("SELECT count(*) FROM booking_sync_stays", 1)
			f.expect("SELECT count(*) FROM booking_guarded_dates WHERE unit_id=$1 AND arrival='2096-05-01'", 1, l.UnitID)
			f.change(bookingChange{Action: "discover", Method: b.Email}, 200)
			if len(f.account.Waiting) != 1 || f.account.Waiting[0].Count != 1 || f.account.Listings[0].State != "conflict" || f.account.Listings[0].Check == "" {
				t.Fatal(f.account)
			}
			resolve := bookingChange{Action: "confirm", Key: l.Key, PropertyID: casaID, UnitID: l.UnitID}
			f.change(resolve, 409)
			f.binding.VerifiedListings = []verifiedListing{item, item}
			f.bind()
			f.change(resolve, 409)
			f.binding.VerifiedListings = []verifiedListing{item}
			f.bind()
			replay := bookingChange{Action: "replay_mapping", Method: b.Email, PropertyID: casaID, UnitID: l.UnitID, Key: l.Key}
			f.change(replay, 404)
			f.change(resolve, 200)
			cross := replay
			cross.PropertyID = villaID
			f.change(cross, 404)
			attempts := 2
			if provider == b.Vrbo || provider == b.Expedia || provider == b.Agoda {
				grants := f.binding
				f.binding.Vrbo, f.binding.Expedia, f.binding.Agoda = nil, nil, nil
				f.bind()
				f.change(replay, 200)
				if len(f.account.Waiting) != 1 || len(f.account.Listings[0].Gaps) != 2 {
					t.Fatal("missing room permissions")
				}
				f.expect("SELECT count(*) FROM booking_sync_stays", 1)
				f.binding = grants
				f.bind()
				attempts++
			}
			f.change(replay, 200)
			f.change(replay, 200)
			if len(f.account.Waiting) != 0 || f.account.Listings[0].FirstEmail == nil || f.account.Listings[0].MappingID != l.MappingID {
				t.Fatal(f.account)
			}
			send("after", "AFTER", "05")
			f.expect("SELECT count(*) FROM booking_email_deliveries WHERE attempts=$1 AND outcome='linked'", 1, attempts)
			f.expect("SELECT count(*) FROM booking_sync_stays WHERE state='confirmed'", 3)
			f.expect("SELECT count(DISTINCT (unit_id,arrival,departure,state,revision)) FROM booking_sync_stays WHERE arrival='2096-05-01'", 1)
			f.expect("SELECT checkpoint FROM booking_streams WHERE method='email'", 3)
			f.expect("SELECT count(*) FROM booking_source_receipts", 3)
			f.expect("SELECT count(*) FROM booking_calendars WHERE source_hash IS NOT NULL", 1)
			f.expect("SELECT count(*) FROM booking_unapplied_dates", 0)
		})
	}
}

func TestSetupVerifiedMatch(t *testing.T) {
	f := newHostFixture(t, casaID, "Casa Maré")
	unit := f.account.Listings[0].UnitID
	cfg := bookingSourceConfig{AdminID: f.admin, Account: b.BookingAccount{Channel: b.Vrbo, ExternalID: "Casa Maré"}, Calendar: true,
		VerifiedListings: []verifiedListing{{Method: b.Calendar, PropertyID: casaID, UnitID: unit, ListingID: "listing", ExternalUnitID: "room", Quantity: 1}}}
	bind := func() {
		data, err := json.Marshal([]bookingSourceConfig{cfg, f.binding})
		f.check(err)
		t.Setenv("REVE_BOOKING_SOURCES", string(data))
	}
	bind()
	var vrbo bookingConnection
	change := func(in bookingChange, want int) {
		t.Helper()
		in.ConnectionID, in.Revision = vrbo.ID, vrbo.Revision
		w := f.do("POST", "/api/v1/booking/accounts", in, f.manager, f.headers, want)
		if want != 200 {
			return
		}
		var dir bookingDirectory
		decodeSchedulingResponse(t, w, &dir)
		for _, account := range dir.Connections {
			if account.Account == cfg.Account {
				vrbo = account
				return
			}
		}
		t.Fatal("missing account")
	}
	change(bookingChange{Action: "connect", Mode: "production", Account: cfg.Account, Method: b.Calendar}, 200)
	l := vrbo.Listings[0]
	if !l.Matched || l.State != "confirmed" || l.UnitID != unit || l.MappingID == f.mapping {
		t.Fatal(l)
	}
	// Neither the other channel's forwarding route nor its calendar
	// authority transfers with the unit.
	f.expect("SELECT count(*) FROM booking_email_sources WHERE connection_id=$1", 0, vrbo.ID)
	f.expect("SELECT count(*) FROM booking_calendars WHERE mapping_id=$1", 0, l.MappingID)
	change(bookingChange{Action: "disconnect"}, 200)
	change(bookingChange{Action: "discover", Method: b.Calendar}, 409)
	change(bookingChange{Action: "authorize", Method: b.Calendar}, 200)
	if vrbo.Listings[0].MappingID != l.MappingID {
		t.Fatal("duplicate assignment")
	}
	cfg.VerifiedListings = append(cfg.VerifiedListings, verifiedListing{Method: b.Calendar, PropertyID: villaID, UnitID: unit, ListingID: "other", ExternalUnitID: "room", Quantity: 1})
	bind()
	change(bookingChange{Action: "discover", Method: b.Calendar}, 200)
	for _, item := range vrbo.Listings {
		if item.ListingID == "other" {
			if item.State != "pending" || item.UnitID != "" {
				t.Fatal(item)
			}
			change(bookingChange{Action: "confirm", PropertyID: casaID, Key: item.Key, UnitID: unit}, 409)
			change(bookingChange{Action: "confirm", PropertyID: villaID, Key: item.Key, UnitID: unit}, 404)
		}
	}
	f.expect("SELECT count(*) FROM booking_units", 1)
	f.expect("SELECT count(*) FROM booking_mappings", 2)
}

func TestSetupRemap(t *testing.T) {
	f := newHostFixture(t, casaID, "Casa Maré")
	l := f.account.Listings[0]
	f.send("checked-out", strings.NewReplacer("ABC", "OLD", "2096-", "2001-").Replace(hostBooking))
	request := bookingChange{Key: l.Key, PropertyID: villaID, NewUnit: "Replacement"}
	move := f.preview(request)
	f.send("new", hostBooking)
	f.change(move, 409)
	move = f.preview(request)
	other := move
	other.NewUnit = "Another unit"
	f.change(other, 409)
	f.change(move, 200)
	f.host(hostCommand{}, 404)
	next := f.account.Listings[0]
	f.expect("SELECT count(*) FROM booking_remapped_dates WHERE unit_id=$1", 1, next.UnitID)
	f.expect("SELECT count(DISTINCT arrival) FROM booking_guarded_dates WHERE unit_id=$1 AND arrival='2096-05-01'", 1, next.UnitID)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE unit_id=$1", 2, l.UnitID)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE unit_id=$1", 0, next.UnitID)
	f.expect("SELECT count(*) FROM booking_calendars WHERE source_hash IS NOT NULL OR export_hash IS NOT NULL", 0)
	f.expect("SELECT count(*) FROM booking_email_sources WHERE connection_id=$1", 1, f.account.ID)
	f.send("cancelled", strings.NewReplacer("confirmation", "cancellation", "Revision: 1", "Revision: 2").Replace(hostBooking))
	f.expect("SELECT count(*) FROM booking_remapped_dates", 0)
}

func TestSetupAddressChange(t *testing.T) {
	f := newHostFixture(t, casaID, "Casa Maré")
	unit := f.account.Listings[0].UnitID
	forward := func(id string) {
		raw := fixtureEmail(id, strings.NewReplacer("Listing: listing", "Listing: second", "2027-", "2096-").Replace(providerConfirmation(f.account.Account)), "")
		f.do("POST", "/api/v1/booking/email/"+f.account.ID, raw, f.mail.Bearer, relayEnvelope(f.account, f.mail.Address, "verified", raw), 202)
	}
	forward("before")
	f.change(bookingChange{Action: "identify", Method: b.Email, PropertyID: casaID, ListingID: "second", ExternalUnitID: "room", Title: "Same home", UnitName: "Home"}, 200)
	var key string
	for _, l := range f.account.Listings {
		if l.ListingID == "second" {
			key = l.Key
		}
	}
	f.change(bookingChange{Action: "confirm", PropertyID: casaID, UnitID: unit, Key: key}, 200)
	decodeSchedulingResponse(t, f.do("POST", f.base+"/email", map[string]string{"action": "rotate", "sender": mailSender}, f.manager, f.headers, 200), &f.mail)
	f.change(bookingChange{Action: "replay_mapping", Method: b.Email, PropertyID: casaID, UnitID: unit, Key: key}, 200)
	f.expect("SELECT count(*) FROM booking_sync_stays", 0)
	f.expect("SELECT count(*) FROM booking_unapplied_dates", 1)
	forward("after")
	f.expect("SELECT count(*) FROM booking_sync_stays", 1)
	f.expect("SELECT count(*) FROM booking_unapplied_dates", 0)
}

func TestSetupStreamReplay(t *testing.T) {
	f := newSyncFixture(t)
	id := f.connect(casaID, "Casa Maré")
	a, other := sampleObservation(1), sampleObservation(2)
	a.ListingID = "new"
	other.ListingID, other.RecordID, other.Reference = "other", "other", "XYZ"
	// The last cancellation shares the first record's route but lands
	// on a later replay page. Keep the unrelated listing waiting too.
	page := []bookingObservation{a, other}
	for i := 3; i <= 51; i++ {
		event := sampleObservation(int64(i))
		event.ListingID, event.RecordID, event.Reference = "new", fmt.Sprint(i), fmt.Sprint(i)
		day := time.Date(2096, 1, i, 0, 0, 0, 0, time.UTC)
		event.Arrival, event.Departure = day.Format(time.DateOnly), day.AddDate(0, 0, 1).Format(time.DateOnly)
		page = append(page, event)
	}
	s := f.stage(id, b.OfficialAPI, page[:50]...)
	cancel := sampleObservation(52)
	cancel.ListingID, cancel.State = "new", "cancelled"
	f.stage(id, b.OfficialAPI, page[50], cancel)
	for range 2 {
		f.check(runBookingSync(t.Context(), f.db, time.Now()))
	}
	f.expect("SELECT count(*) FROM booking_sync_events WHERE result='waiting'", 52)
	manager := workspaceTestSignIn(t, f.do, f.password)("manager@example.test")
	h := map[string]string{"X-Reve-Profile": f.admin}
	change := func(in bookingChange) bookingConnection {
		t.Helper()
		var directory bookingDirectory
		in.ConnectionID = id
		decodeSchedulingResponse(t, f.do("POST", "/api/v1/booking/accounts", in, manager, h, 200), &directory)
		return directory.Connections[0]
	}
	account := change(bookingChange{Action: "identify", Revision: 5, Method: b.OfficialAPI, PropertyID: casaID, ListingID: a.ListingID, ExternalUnitID: a.ExternalUnitID, Title: "New", UnitName: "Suite"})
	var key, unit string
	for _, l := range account.Listings {
		if l.ListingID == "new" {
			key = l.Key
		} else {
			unit = l.UnitID
		}
	}
	account = change(bookingChange{Action: "confirm", Revision: account.Revision, PropertyID: casaID, UnitID: unit, Key: key})
	for i := range 2 {
		account = change(bookingChange{Action: "replay_mapping", Revision: account.Revision, PropertyID: casaID, UnitID: unit, Key: key, Method: b.OfficialAPI})
		if i == 0 && len(account.Waiting) != 2 {
			t.Fatal(account.Waiting)
		}
	}
	if len(account.Waiting) != 1 || account.Waiting[0].ListingID != "other" {
		t.Fatal(account.Waiting)
	}
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE unit_id=$1 AND state='cancelled'", 1, unit)
	f.expect("SELECT checkpoint FROM booking_streams WHERE id=$1", 52, s.ID)
	f.expect("SELECT count(*) FROM booking_outbox", 52)
}

func TestSetupDirectorySnapshot(t *testing.T) {
	f := newHostFixture(t, casaID, "Casa")
	ctx := t.Context()
	// An independent account save holds both locks through its own directory refresh.
	edit, err := f.db.Begin(ctx)
	f.check(err)
	defer edit.Rollback(ctx)
	_, err = edit.Exec(ctx, "SELECT c.id FROM booking_connections c JOIN booking_methods m ON c.id=m.connection_id WHERE c.id=$1 FOR UPDATE", f.account.ID)
	f.check(err)
	refresh, err := f.db.Begin(ctx)
	f.check(err)
	defer refresh.Rollback(ctx)
	_, err = refresh.Exec(ctx, "SET LOCAL lock_timeout='250ms'")
	f.check(err)
	var directory bookingDirectory
	f.check(directory.load(ctx, refresh, f.admin, []string{casaID}))
	if len(directory.Connections) != 1 {
		t.Fatal(directory.Connections)
	}
}

func TestRemapCalendarIncident(t *testing.T) {
	f := newHostFixture(t, casaID, "Casa")
	l := f.account.Listings[0]
	move := f.preview(bookingChange{Key: l.Key, PropertyID: villaID, NewUnit: "Replacement"})
	ctx := t.Context()
	now := time.Now().Add(time.Minute)
	f.check(runCalendars(ctx, f.db, now, func(context.Context, string) ([]byte, error) { return nil, errors.New("unavailable") }))
	f.expect("SELECT count(*) FROM booking_calendar_incidents WHERE resolved_at IS NULL AND mapping_id=$1", 1, f.mapping)
	f.change(move, 409)
	f.expect("SELECT count(*) FROM booking_calendars WHERE mapping_id=$1 AND source_hash IS NOT NULL", 1, f.mapping)
}
