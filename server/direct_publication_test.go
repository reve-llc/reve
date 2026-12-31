package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

func TestDirectPublicationAndWithdrawal(t *testing.T) {
	f := newDirectFixture(t, nil)
	ctx := t.Context()
	var photo string
	f.check(f.db.QueryRow(ctx, `INSERT INTO booking_listing_photos(admin_id,property_id,jpeg) VALUES ($1,$2,$3) RETURNING id`, f.admin, casaID, []byte("sample")).Scan(&photo))
	const listings = "/api/v1/direct/listings"
	image := "/api/v1/direct/photos/" + photo
	f.do("GET", image, nil, "", nil, 404)
	content := b.ListingContent{
		Fields:       map[string]string{"title": "By the sea", "nightly": "450.91", "currency": "DOP", "capacity": "2", "hostNotes": "staff only"},
		Photos:       []string{photo},
		Translations: map[string]map[string]b.ListingTranslation{"es": {"title": {Text: "Junto al mar"}}},
	}
	f.exec("UPDATE booking_listings SET published_content=$1 WHERE connection_id=$2", content, f.id)
	catalog := func() map[string]*b.ListingContent {
		t.Helper()
		r := f.do("GET", listings, nil, "", nil, 200)
		var out map[string]*b.ListingContent
		f.check(json.Unmarshal(r.Body.Bytes(), &out))
		for _, private := range []string{"staff only", "hostNotes", casaID, f.admin, f.id, f.unit} {
			if strings.Contains(r.Body.String(), private) {
				t.Fatal("private listing data")
			}
		}
		return out
	}
	published := catalog()["mare"]
	if published == nil || published.Translations["es"]["title"].Text != "Junto al mar" || published.Fields["title"] != "By the sea" || len(published.Photos) != 1 || published.Photos[0] != photo {
		t.Fatal("missing published snapshot")
	}
	if got := f.do("GET", image, nil, "", nil, 200); got.Body.String() != "sample" || !strings.Contains(got.Header().Get("Cache-Control"), "no-store") {
		t.Fatal("unexpected photo response")
	}
	f.exec("UPDATE booking_listing_photos SET property_id=$1 WHERE id=$2", villaID, photo)
	f.do("GET", image, nil, "", nil, 404)
	if len(catalog()["mare"].Photos) != 0 {
		t.Fatal("exposed another property’s photo ID")
	}
	f.exec("UPDATE booking_listing_photos SET property_id=$1 WHERE id=$2", casaID, photo)
	q := f.search()["mare"]
	if q.Amount != 135273 || q.Currency != "DOP" {
		t.Fatal(q)
	}
	f.do("POST", directPath, f.sample, "", f.guest, 409)
	f.sample.Quote = q
	excess := f.sample
	excess.Guests = 3
	f.do("POST", directPath, excess, "", f.guest, 409)
	ask := f.sample
	ask.ID, ask.Action, ask.Body = reservationID(703), "inquire", "Is there parking?"
	inquiry := f.trip("", ask)
	if inquiry.Translations["es"]["title"] != "Junto al mar" {
		t.Fatal("missing translated trip title")
	}
	if f.search()["mare"] != q {
		t.Fatal("inquiry blocked sales")
	}
	state := func(value string) {
		f.exec("UPDATE booking_listings SET sales_state=$1 WHERE connection_id=$2", value, f.id)
	}
	for _, withdrawn := range []string{"paused", "unlisted"} {
		state(withdrawn)
		if card, ok := catalog()["mare"]; !ok || card != nil || len(f.search()) != 0 {
			t.Fatal("withdrawn listing still visible")
		}
		f.do("GET", image, nil, "", nil, 404)
		f.do("POST", directPath, f.sample, "", f.guest, 409)
		f.do("POST", directPath+"/"+inquiry.ID, directCommand{ID: reservationID(704), Action: "request"}, "", f.guest, 409)
		if f.trip("", ask).ID != inquiry.ID {
			t.Fatal("lost prior guest operation")
		}
		state("published")
		if f.search()["mare"] != q {
			t.Fatal("resume lost the published price")
		}
	}
	trip := f.trip("", f.sample)
	state("unlisted")
	if f.trip(trip.ID, directCommand{ID: reservationID(705), Action: "message", Body: "We arrive at five."}).State != "request" {
		t.Fatal("lost trip")
	}
	f.do("GET", directPath+"/"+trip.ID, nil, "", f.otherGuest, 404)
	accept := reservationCommand{Kind: "accept", Target: trip.ID, Revision: 2}
	f.act(706, "propose", accept, 200)
	f.act(706, "decide", accept, 200)
	if f.trip(trip.ID, nil).State != "confirmed" {
		t.Fatal("existing request lost after unlisting")
	}
}

// A new property can be published only through the reviewed editor. Its
// operational name, access instructions and identifiers stay in the workspace.
func TestDirectPublicationNewHome(t *testing.T) {
	f := newDirectFixture(t, nil)
	h := map[string]string{"X-Reve-Profile": f.admin}
	ctx := t.Context()
	var property, photo string
	f.check(f.db.QueryRow(ctx, "INSERT INTO properties(name,access_instructions) VALUES('Private home','Private directions') RETURNING id").Scan(&property))
	f.exec("INSERT INTO property_members(property_id,user_id) VALUES($1,$2)", property, f.admin)
	f.do("POST", "/api/v1/booking/accounts", bookingChange{Action: "publish_direct", PropertyID: property}, f.manager, h, 404)
	f.check(f.db.QueryRow(ctx, `INSERT INTO booking_listing_photos(admin_id,property_id,jpeg) VALUES ($1,$2,$3) RETURNING id`, f.admin, property, []byte("new")).Scan(&photo))
	path := "/api/v1/booking/listings?target=direct&propertyId=" + property
	content := b.ListingContent{Fields: map[string]string{
		"title": "Garden retreat", "description": "New house", "location": "Cabarete",
		"amenities": "Pool", "policies": "Quiet evenings", "currency": "USD", "nightly": "234.54", "capacity": "3",
	}, Photos: []string{photo}, Translations: map[string]map[string]b.ListingTranslation{
		"es": {
			"title":       {Source: "Garden retreat", Text: "Refugio con jardín"},
			"description": {Source: "Private draft", Text: "Obsoleto"},
			"policies":    {Source: "Quiet evenings", Text: "Noches tranquilas"},
		},
	}}
	f.do("POST", path, listingCommand{Action: "save", Content: content}, f.manager, h, 200)
	if len(f.search()) != 1 || strings.Contains(f.do("GET", "/api/v1/direct/listings", nil, "", nil, 200).Body.String(), "Refugio") {
		t.Fatal("draft for sale")
	}
	f.do("POST", path, listingCommand{Action: "publish", Revision: 1, Checked: true}, f.manager, h, 200)
	slug := directSlug(property)
	r := f.do("GET", "/api/v1/direct/listings", nil, "", nil, 200)
	if !strings.Contains(r.Body.String(), slug) || strings.Contains(r.Body.String(), property) || strings.Contains(r.Body.String(), "Private") {
		t.Fatal("published home must have only its guest-facing details")
	}
	if !strings.Contains(r.Body.String(), "Refugio con jardín") || strings.Contains(r.Body.String(), "Obsoleto") || strings.Contains(r.Body.String(), `"source"`) {
		t.Fatal("published translations must contain only current guest copy")
	}
	q := f.search()[slug]
	if q.Currency != "USD" || q.Amount != 70362 {
		t.Fatal(q)
	}
	f.sample.Listing, f.sample.Quote = slug, q
	trip := f.trip("", f.sample)
	if trip.Listing != slug || trip.State != "request" {
		t.Fatal("new home did not accept a request")
	}
	f.do("POST", path, listingCommand{Action: "unlist", Revision: 2, Checked: true}, f.manager, h, 200)
	if strings.Contains(f.do("GET", "/api/v1/direct/listings", nil, "", nil, 200).Body.String(), slug) {
		t.Fatal("withdrawn home in catalog")
	}
	f.do("GET", "/api/v1/direct/photos/"+photo, nil, "", nil, 404)
	if existing := f.trip(trip.ID, nil); existing.ID != trip.ID || existing.Title != "Garden retreat" || existing.Translations["es"]["title"] != "Refugio con jardín" {
		t.Fatal("existing guest access lost")
	}
}

// The guest has already read the public rate and is waiting on the account
// when the Admin commits a pause. The stale snapshot cannot start a new trip.
func TestDirectPublicationConcurrentPause(t *testing.T) {
	f := newDirectFixture(t, nil)
	ctx := t.Context()
	pause, err := f.db.Begin(ctx)
	f.check(err)
	defer pause.Rollback(ctx)
	_, err = pause.Exec(ctx, "SELECT id FROM booking_connections WHERE id=$1 FOR UPDATE", f.id)
	f.check(err)
	_, err = pause.Exec(ctx, "UPDATE booking_listings SET sales_state='paused' WHERE connection_id=$1", f.id)
	f.check(err)
	f.sample.Action, f.sample.Body = "inquire", "Is there a cot?"
	f.rejectRacingRequest(pause)
}

func (f *directFixture) rejectRacingRequest(pause pgx.Tx) {
	t := f.t
	t.Helper()
	ctx := t.Context()
	raw, err := json.Marshal(f.sample)
	f.check(err)
	r := httptest.NewRequest("POST", directPath, bytes.NewReader(raw))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cookie", f.guest["Cookie"])
	handler := (&app{db: f.db}).handler()
	status := make(chan int, 1)
	go func() {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		status <- w.Code
	}()
	deadline := time.Now().Add(8 * time.Second)
	for {
		var waiting bool
		f.check(pause.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pg_locks
     WHERE NOT granted AND pg_backend_pid()=ANY(pg_blocking_pids(pid)))`).Scan(&waiting))
		if waiting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("guest request did not reach the concurrent change")
		}
		time.Sleep(10 * time.Millisecond)
	}
	f.check(pause.Commit(ctx))
	if code := <-status; code != 409 {
		t.Fatalf("stale request returned %d", code)
	}
	f.expect("SELECT count(*) FROM direct_trips", 0)
}
