package main

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	b "github.com/reve-llc/reve/server/integration"
)

func (f *hostFixture) listing(target string, in listingCommand, status int) listingEditor {
	f.t.Helper()
	path := "/api/v1/booking/listings?propertyId=" + f.property + "&target=" + target
	method := "POST"
	var body any = in
	if in.Action == "" {
		method = "GET"
		body = nil
	}
	r := f.do(method, path, body, f.manager, f.headers, status)
	var v listingEditor
	if status == 200 {
		decodeSchedulingResponse(f.t, r, &v)
	}
	return v
}

func sampleListing(property string) b.ListingContent {
	return b.ListingContent{Fields: map[string]string{
		"title": "Seaside stay", "description": "Quiet garden", "location": "Cabarete", "capacity": "4", "amenities": "Pool, Wi-Fi", "policies": "No parties",
		"nightly": "130.24", "currency": "USD", "ratePlan": "standard",
	}, Photos: []string{directSlug(property)}}
}

func (f *hostFixture) verify(v listingEditor, state string) listingCommand {
	return listingCommand{Action: "verify", Checked: true, Revision: v.Revision, Operation: v.Operation, State: state, Receipt: "lookup-" + v.Operation, Listing: v.ListingID, Room: v.ExternalUnitID, Observed: v.Content.Fields}
}

func TestPropertyListingChannels(t *testing.T) {
	for _, provider := range []b.Channel{b.Airbnb, b.BookingCom, b.Vrbo, b.Expedia, b.Agoda} {
		t.Run(string(provider), func(t *testing.T) {
			f := newHostForChannel(t, casaID, "Casa Maré", provider)
			if provider == b.Vrbo {
				f.check(runCalendars(t.Context(), f.db, time.Now().Add(time.Minute), func(context.Context, string) ([]byte, error) {
					return []byte(calendarHeader + calendarEntry("uid", 1, 1, 4, "X-REVE-RESERVATION-ID:ABC\r\n") + calendarEnd), nil
				}))
				f.send("booking", vrboBooking)
				f.send("question", hostMessage)
			}
			content := sampleListing(casaID)
			save := listingCommand{Action: "save", Content: content}
			f.listing("shared", save, 200)
			f.listing("direct", save, 200)
			d := f.listing("direct", listingCommand{Action: "publish", Checked: true, Revision: 1}, 200)
			if d.Verified != "published" {
				t.Fatal("Direct failed")
			}
			v := f.listing(f.mapping, listingCommand{}, 200)
			if !reflect.DeepEqual(v.Shared, &content) || v.Verified != "unknown" || !slices.Contains(v.Allowed, "publish") {
				t.Fatalf("missing preview or authorization %+v", v)
			}
			f.do("GET", "/api/v1/booking/listings?propertyId="+villaID+"&target="+f.mapping, nil, f.manager, f.headers, 404)
			content.Fields["capacity"] = "0"
			v = f.listing(f.mapping, save, 200)
			if v.Problems["capacity"] == "" {
				t.Fatal("missing validation")
			}
			f.listing(f.mapping, listingCommand{Action: "publish", Revision: 1, Checked: true}, 409)
			f.listing(f.mapping, save, 409)
			save.Revision = 1
			content.Fields["capacity"] = "6"
			v = f.listing(f.mapping, save, 200)
			if len(v.Problems) != 0 {
				t.Fatalf("%v", v.Problems)
			}
			for _, step := range []struct{ action, state string }{{"publish", "published"}, {"pause", "paused"}, {"resume", "published"}, {"unlist", "unlisted"}} {
				cmd := listingCommand{Action: step.action, Revision: v.Revision, Checked: true}
				before := v.Verified
				v = f.listing(f.mapping, cmd, 200)
				if v.Verified != before || v.Requested != step.action {
					t.Fatal("premature transition")
				}
				f.listing(f.mapping, cmd, 409)
				read := f.verify(v, step.state)
				wrong := read
				wrong.Room = "other"
				f.listing(f.mapping, wrong, 400)
				if step.action == "publish" {
					f.change(bookingChange{Action: "preview", PropertyID: casaID, Key: f.account.Listings[0].Key, NewUnit: "Forbidden"}, 409)
					h := hostCommand{Action: "prepare", ID: reservationID(20), Feature: 12, Fields: map[string]string{"reason": "review"}}
					f.host(h, 200)
					h.Action = "start"
					f.host(h, 409)
					f.host(hostCommand{ID: h.ID, Feature: 12, Action: "discarded"}, 200)
					if provider == b.Vrbo {
						grant := f.binding.Vrbo[f.mapping]
						restricted := grant
						restricted.Manual = nil
						f.binding.Vrbo[f.mapping] = restricted
						f.bind()
						f.listing(f.mapping, read, 409)
						f.binding.Vrbo[f.mapping] = grant
						f.bind()
					}
				}
				v = f.listing(f.mapping, read, 200)
				if v.Verified != step.state || v.Requested != "" {
					t.Fatal("unverified result")
				}
				if provider == b.Vrbo {
					guide := f.host(hostCommand{}, 200)
					if len(guide.Stays) != 1 || len(guide.Threads) != 1 || v.Future != 1 {
						t.Fatal("existing stay unavailable")
					}
					h := hostCommand{Action: "prepare", ID: reservationID(40 + int(v.Revision)), Feature: 18, Quote: "150", Currency: "USD", Fields: map[string]string{"amount": "150", "currency": "USD", "request": "new", "deadline": "2096-09-01T12:00:00Z", "requestChecked": "yes", "decision": "accept", "arrival": "2096-10-01", "departure": "2096-10-03"}}
					if step.action == "resume" || step.action == "unlist" {
						h.Fields["arrival"] = "2096-11-01"
						h.Fields["departure"] = "2096-11-03"
					}
					f.host(h, 200)
					h.Action = "start"
					if step.state == "published" {
						f.host(h, 200)
						h.Action = "unchanged"
						h.Listing = "listing"
						h.Receipt = "reviewed"
					} else {
						f.host(h, 409)
						h.Action = "discarded"
					}
					f.host(h, 200)
				}
			}
			f.expect("SELECT count(*) FROM booking_listings WHERE sales_state='published'", 1)
			f.expect("SELECT count(*) FROM booking_listings WHERE sales_state='unlisted'", 1)
			f.expect("SELECT count(*) FROM booking_outbox", 0)
			f.change(bookingChange{Action: "disconnect"}, 200)
			if len(f.listing(f.mapping, listingCommand{}, 200).Allowed) != 0 {
				t.Fatal("disconnected account offered actions")
			}
			f.listing(f.mapping, listingCommand{Action: "publish", Checked: true, Revision: v.Revision}, 409)
		})
	}
}

func TestPropertyListingMediaAndConflicts(t *testing.T) {
	f := newHostFixture(t, casaID, "Casa Maré")
	content := sampleListing(casaID)
	var imageBytes bytes.Buffer
	f.check(png.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 30, 30))))
	path := "/api/v1/booking/listings/photos"
	f.do("POST", path+"?propertyId="+casaID, []byte("invalid"), f.manager, f.headers, 400)
	var photo struct{ ID string }
	decodeSchedulingResponse(t, f.do("POST", path+"?propertyId="+casaID, imageBytes.Bytes(), f.manager, f.headers, 200), &photo)
	f.do("GET", path+"/"+photo.ID, nil, f.manager, f.headers, 200)
	f.do("GET", "/api/v1/direct/photos/"+photo.ID, nil, "", nil, 404)
	content.Photos = []string{photo.ID}
	save := listingCommand{Action: "save", Content: content}
	f.do("POST", "/api/v1/booking/listings?target=shared&propertyId="+villaID, save, f.manager, f.headers, 404)
	f.listing("direct", save, 200)
	f.listing("direct", listingCommand{Action: "publish", Checked: true, Revision: 1}, 200)
	f.do("GET", "/api/v1/direct/photos/"+photo.ID, nil, "", nil, 200)
	f.listing("direct", listingCommand{Action: "pause", Checked: true, Revision: 2}, 200)
	f.do("GET", "/api/v1/direct/photos/"+photo.ID, nil, "", nil, 404)
	f.listing(f.mapping, save, 200)
	f.change(bookingChange{Action: "identify", Method: b.Calendar, PropertyID: casaID, Title: "Channel title", ListingID: "listing", ExternalUnitID: "room", UnitName: "Home"}, 200)
	f.listing(f.mapping, listingCommand{Action: "publish", Checked: true, Revision: 1}, 409)
	save.Revision = 1
	save.Choices = map[string]string{"title": "channel"}
	save.Observed = map[string]string{"title": "stale"}
	f.listing(f.mapping, save, 409)
	save.Observed = f.listing(f.mapping, listingCommand{}, 200).Source
	v := f.listing(f.mapping, save, 200)
	if v.Content.Fields["title"] != "Channel title" || v.Content.Fields["description"] != "Quiet garden" || v.Content.Photos[0] != photo.ID {
		t.Fatal("merged unrelated fields")
	}
	v = f.listing(f.mapping, listingCommand{Action: "publish", Checked: true, Revision: v.Revision}, 200)
	f.change(bookingChange{Action: "identify", Method: b.Calendar, PropertyID: casaID, Title: "Channel title", ListingID: "listing", ExternalUnitID: "room", UnitName: "Home", Amenities: []string{"Pool", "Wi-Fi"}}, 200)
	v = f.listing(f.mapping, f.verify(v, "published"), 200)
	v.Content.Fields["policies"] = "Late arrival"
	f.listing(f.mapping, listingCommand{Action: "save", Content: v.Content, Revision: v.Revision}, 200)
	v = f.listing(f.mapping, listingCommand{Action: "edit", Revision: v.Revision + 1, Checked: true}, 200)
	v = f.listing(f.mapping, f.verify(v, "published"), 200)
	if v.Content.Fields["policies"] != "Late arrival" {
		t.Fatal("missing edit")
	}
	owner := workspaceTestSignIn(t, f.do, f.password)("ines@example.test")
	f.do("GET", path+"/"+photo.ID, nil, owner, nil, 404)
	f.do("GET", "/api/v1/booking/listings?target=direct&propertyId="+casaID, nil, owner, nil, 404)
}

func TestPropertyListingCreationRecovery(t *testing.T) {
	for _, property := range []string{casaID, villaID} {
		results := []b.ListingContent{}
		for _, replay := range []bool{false, true} {
			f := newHostFixture(t, property, "Manual")
			var unit string
			f.check(f.db.QueryRow(t.Context(), `INSERT INTO booking_units(property_id,name,simulated) VALUES($1,'Suite',false) RETURNING id`, property).Scan(&unit))
			target := "new." + f.account.ID + "." + unit
			f.listing(target, listingCommand{Action: "save", Content: sampleListing(property)}, 200)
			start := listingCommand{Action: "create", Checked: true, Revision: 1}
			f.listing(target, start, 409)
			f.binding.ListingCreation = map[string]string{unit: property}
			f.bind()
			v := f.listing(target, start, 200)
			if replay {
				f.listing(target, start, 409)
				start.Revision++
				f.listing(target, start, 409)
				v = f.listing(target, listingCommand{}, 200)
				f.change(bookingChange{Action: "identify", Method: b.Calendar, ListingID: "new", ExternalUnitID: "suite", PropertyID: property, Title: "Seaside stay", UnitName: "Suite"}, 200)
				for _, l := range f.account.Listings {
					if l.ListingID == "new" {
						f.change(bookingChange{Action: "confirm", Key: l.Key, UnitID: unit, PropertyID: property}, 409)
					}
				}
			}
			read := f.verify(v, "draft")
			read.Listing, read.Room = "new", "suite"
			v = f.listing(target, read, 200)
			if replay {
				f.listing(target, read, 409)
			}
			if v.Verified != "draft" || v.Requested != "" {
				t.Fatal("missing creation confirmation")
			}
			f.expect("SELECT count(*) FROM booking_listings WHERE listing_id='new'", 1)
			f.expect("SELECT count(*) FROM booking_mappings WHERE unit_id=$1", 1, unit)
			f.expect("SELECT count(*) FROM booking_listing_revisions WHERE action='create'", 1)
			var mapping string
			f.check(f.db.QueryRow(t.Context(), "SELECT id FROM booking_mappings WHERE unit_id=$1", unit).Scan(&mapping))
			results = append(results, f.listing(mapping, listingCommand{}, 200).Content)
			f.listing(strings.ToUpper(target), listingCommand{}, 404)
		}
		if !reflect.DeepEqual(results[0], results[1]) {
			t.Fatal("recovery changed the draft")
		}
	}
}

func TestPropertyListingGuideRevision(t *testing.T) {
	f := newHostFixture(t, casaID, "Casa Maré")
	v := f.listing(f.mapping, listingCommand{Action: "save", Content: sampleListing(casaID)}, 200)
	unlist := hostCommand{Action: "prepare", ID: reservationID(801), Feature: 12, Fields: map[string]string{"reason": "close"}}
	f.host(unlist, 200)
	unlist.Action = "start"
	for i, sales := range []string{"pause", "resume"} {
		c := hostCommand{Action: "prepare", Feature: 11, ID: reservationID(803 + i), Fields: map[string]string{"sales": sales}}
		f.host(c, 200)
		c.Action = "start"
		f.host(c, 200)
		f.host(unlist, 409)
		c.Action, c.Listing, c.Receipt = "verified", "listing", sales
		f.host(c, 200)
	}
	f.listing(f.mapping, listingCommand{Action: "unlist", Checked: true, Revision: v.Revision}, 409)
	current := f.listing(f.mapping, listingCommand{}, 200)
	if current.Revision != 3 || current.Verified != "published" || !reflect.DeepEqual(current.Content, v.Content) {
		t.Fatal(current)
	}
}

func TestPropertyListingExistingGuest(t *testing.T) {
	f := newReservationFixture(t)
	ctx := t.Context()
	accept := f.startRequest(1, "ABC")
	f.act(3, "propose", accept, 200)
	stay := f.calendar(casaID).Stays[0].ID
	h := hostFixture{syncFixture: f.syncFixture, manager: f.manager, property: casaID, headers: map[string]string{"X-Reve-Profile": f.admin}}
	f.check(f.db.QueryRow(ctx, "SELECT m.id FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key WHERE l.connection_id=$1", f.id).Scan(&h.mapping))
	v := h.listing(h.mapping, listingCommand{Action: "unlist", Checked: true}, 200)
	v = h.listing(h.mapping, h.verify(v, "unlisted"), 200)
	if v.Verified != "unlisted" {
		t.Fatal(v)
	}
	newStay := newInquiry("NEW")
	newStay.Kind, newStay.Arrival, newStay.Departure = "create", "2096-01-01", "2096-01-05"
	f.act(4, "propose", newStay, 409)
	f.act(5, "propose", reservationCommand{Kind: "modify", Revision: 1, Target: stay, Arrival: "2027-05-01", Departure: "2027-05-06"}, 200)
	f.act(6, "propose", reservationCommand{Kind: "cancel", Revision: 2, Target: stay}, 200)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE state='cancelled'", 1)
	f.expect("SELECT count(*) FROM booking_listings WHERE connection_id=$1 AND sales_state='unknown'", 1, f.other)
}
