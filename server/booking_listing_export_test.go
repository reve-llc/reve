package main

import (
	"testing"
	"time"

	b "github.com/reve-llc/reve/server/integration"
)

func TestOwnerListingExport(t *testing.T) {
	for i, provider := range []b.Channel{b.Airbnb, b.BookingCom, b.Vrbo, b.Expedia, b.Agoda} {
		t.Run(string(provider), func(t *testing.T) {
			property, email, other := casaID, "ines@example.test", "elena@example.test"
			if i%2 == 1 {
				property, email, other = villaID, other, email
			}
			f := newHostForChannel(t, property, "Test export", provider)
			sign := workspaceTestSignIn(t, f.do, f.password)
			owner, wrong := sign(email), sign(other)
			profile := func(name string) map[string]string {
				var id string
				f.check(f.db.QueryRow(t.Context(), "SELECT id FROM users WHERE email=$1", name).Scan(&id))
				return map[string]string{"X-Reve-Profile": id}
			}
			h, otherH := profile(email), profile(other)
			path, task := f.base+"/listing-export", "/api/v1/booking/listing-export/"+f.account.ID
			f.do("GET", path, nil, owner, h, 404)
			g := listingExportGrant{Property: property, Owner: h["X-Reve-Profile"], Evidence: "Test single report", Operation: b.OpListings, Expires: time.Now().UTC().Add(time.Hour)}
			f.binding.ListingExport = &g
			f.bind()
			var view exportView
			decodeSchedulingResponse(t, f.do("GET", path, nil, owner, h, 200), &view)
			authorize := map[string]any{"action": "authorize", "revision": view.Revision, "grant": view.Grant}
			f.do("POST", path, authorize, wrong, otherH, 404)
			f.do("POST", path, authorize, f.manager, f.headers, 404)
			begin := map[string]string{"action": "begin"}
			start := func() string {
				var v exportView
				decodeSchedulingResponse(t, f.do("POST", path, authorize, owner, h, 200), &v)
				if !validToken(v.Pairing) {
					t.Fatal("missing approval")
				}
				f.do("POST", task, begin, v.Pairing, nil, 200)
				f.do("POST", task, begin, v.Pairing, nil, 404)
				return v.Pairing
			}
			data := map[string]any{"action": "import", "account": f.account.Account, "propertyId": property, "rows": []exportRow{{"listing", "room"}, {"new", "room"}, {"new", "room"}}}
			key := start()
			f.do("POST", path, map[string]string{"action": "revoke"}, f.manager, f.headers, 200)
			f.do("POST", task, data, key, nil, 404)
			key = start()
			g.Operation = b.OpMessages
			f.bind()
			f.do("POST", task, data, key, nil, 404)
			g.Operation = b.OpListings
			g.Evidence = "Revised permission"
			f.bind()
			f.do("POST", task, data, key, nil, 404)
			f.do("POST", path, authorize, owner, h, 409)
			authorize["grant"] = g
			key = start()
			f.binding.EmailSender = ""
			f.binding.Calendar = false
			f.bind()
			f.do("POST", task, data, key, nil, 404)
			f.binding.EmailSender = mailSender
			f.binding.Calendar = true
			f.binding.VerifiedListings = []verifiedListing{{ListingID: "new", ExternalUnitID: "room", PropertyID: property, Quantity: 2}}
			f.bind()
			f.do("POST", task, data, key, nil, 409)
			f.binding.VerifiedListings = nil
			f.bind()
			data["propertyId"] = reservationID(593)
			f.do("POST", task, data, key, nil, 400)
			data["propertyId"] = property
			f.do("POST", task, data, key, nil, 200)
			f.do("POST", task, data, key, nil, 404)
			f.expect("SELECT count(*) FROM booking_listing_exports WHERE imported=1 AND secret_hash IS NULL", 1)
			f.expect("SELECT count(*) FROM booking_listings WHERE state='pending' AND review_property_id=$1", 1, property)
			f.expect("SELECT count(*) FROM booking_listings WHERE state='confirmed'", 1)
			f.expect("SELECT count(*) FROM booking_mappings", 1)
			f.expect("SELECT count(*) FROM booking_methods WHERE method='browser'", 0)
		})
	}
}
