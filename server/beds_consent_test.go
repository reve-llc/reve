package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

func testBedsConfig(h *hostFixture, c bedsBinding) bedsBinding {
	l := h.account.Listings[0]
	c.Admin, c.Connection, c.Property, c.Mapping, c.Unit = h.admin, h.account.ID, h.property, h.mapping, l.UnitID
	c.Account, c.Listing, c.Room = h.account.Account, l.ListingID, l.ExternalUnitID
	if c.Offer.Version == "" {
		c.Offer = bedsOffer{"example-1", "EUR", 2300, "per month for this property", "Local test only"}
	}
	if c.HourlyLimit == 0 {
		c.HourlyLimit = 100
	}
	c.SingleUnit = true
	return c
}
func writeTestBeds(t *testing.T, cs ...bedsBinding) {
	t.Helper()
	data, err := json.Marshal(cs)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("REVE_BEDS24", string(data))
}
func bedsTestPath(h *hostFixture) string {
	return h.base + "/beds24?mapping=" + h.mapping + "&propertyId=" + h.property
}
func testBedsView(h *hostFixture, in *bedsCommand, status int) bedsView {
	h.t.Helper()
	method := "GET"
	var body any
	if in != nil {
		method = "POST"
		body = in
	}
	res := h.do(method, bedsTestPath(h), body, h.manager, h.headers, status)
	var v bedsView
	if status == 200 {
		for _, secret := range []string{"WebhookSecret", "RefreshToken", "\"token\"", "test-secret-"} {
			if strings.Contains(res.Body.String(), secret) {
				h.t.Fatal("exposed credential")
			}
		}
		decodeSchedulingResponse(h.t, res, &v)
	}
	return v
}
func testBedsDecision(h *hostFixture, v bedsView, ops ...b.Operation) bedsCommand {
	var id string
	h.check(h.db.QueryRow(h.t.Context(), "SELECT gen_random_uuid()").Scan(&id))
	if len(ops) == 0 {
		return bedsCommand{ID: id, Version: v.Version, Action: "disable"}
	}
	return bedsCommand{ID: id, Version: v.Version, Action: "enable", Accepted: v.Offer, Terms: v.Terms, Operations: ops}
}
func enableTestBeds(t *testing.T, h *hostFixture, c bedsBinding) bedsBinding {
	t.Helper()
	c = testBedsConfig(h, c)
	writeTestBeds(t, c)
	v := testBedsView(h, nil, 200)
	in := testBedsDecision(h, v, c.Scopes...)
	v = testBedsView(h, &in, 200)
	if !v.Enabled {
		t.Fatal("missing active approval")
	}
	c.Version = v.Version
	return c
}

func sampleBedsBinding() bedsBinding {
	return bedsBinding{BedsAccount: 60, BedsProperty: 61, BedsRoom: 62, BedsUnit: 1, BedsOffer: 1, RatePlan: "standard",
		RefreshToken: "test-secret-refresh-1234", WebhookSecret: "test-secret-webhook-1234567890-1234567890",
		Scopes: []b.Operation{b.OpReservations, b.OpNotifications, b.OpBlock, b.OpOperationStatus}}
}

func TestBedsConsent(t *testing.T) {
	h := newHostFixture(t, casaID, "Front desk")
	c := testBedsConfig(h, sampleBedsBinding())
	writeTestBeds(t, c)
	v := testBedsView(h, nil, 200)
	if v.Enabled || v.Offer == nil || v.Offer.Amount != 2300 || v.Terms == "" || v.Version != 0 {
		t.Fatalf("offer %+v", v)
	}
	h.do("GET", strings.Replace(bedsTestPath(h), casaID, villaID, 1), nil, h.manager, h.headers, 404)
	h.do("GET", bedsTestPath(h), nil, h.manager, nil, 409)
	for _, ops := range [][]b.Operation{{b.OpNotifications}, {b.OpReservations, b.OpBlock}, {b.OpReservations, b.OpRelease}, {b.OpReservations, b.OpReservations}} {
		invalid := testBedsDecision(h, v, ops...)
		testBedsView(h, &invalid, 409)
	}
	approved := testBedsDecision(h, v, b.OpReservations)
	invalid := approved
	invalid.Accepted = nil
	testBedsView(h, &invalid, 409)
	h.expect("SELECT count(*) FROM beds_decisions", 0)
	v = testBedsView(h, &approved, 200)
	if !v.Enabled || v.Version != 1 {
		t.Fatal("not approved")
	}
	testBedsView(h, &approved, 409)
	h.expect("SELECT count(*) FROM beds_decisions", 1)
	check := func(want bool, op b.Operation) {
		t.Helper()
		err := pgx.BeginFunc(t.Context(), h.db, func(tx pgx.Tx) error {
			cfg, err := activeBeds(t.Context(), tx, h.mapping, op)
			if want {
				if err != nil || !cfg.allows(op) {
					t.Fatal(op, err)
				}
			} else if !errors.Is(err, pgx.ErrNoRows) {
				t.Fatalf("unexpectedly authorized %s: %v", op, err)
			}
			return nil
		})
		h.check(err)
	}
	check(true, b.OpReservations)
	check(false, b.OpNotifications)
	check(false, b.OpBlock)
	changed := c
	changed.Offer.Amount++
	writeTestBeds(t, changed)
	check(false, b.OpReservations)
	writeTestBeds(t, c)
	check(false, b.OpReservations)
	v = testBedsView(h, nil, 200)
	if v.Enabled || v.Version != 2 {
		t.Fatal(v)
	}
	yes := testBedsDecision(h, v, c.Scopes...)
	changed.Offer = c.Offer
	changed.RefreshToken += "2"
	writeTestBeds(t, changed)
	testBedsView(h, &yes, 409)
	v = testBedsView(h, nil, 200)
	yes = testBedsDecision(h, v, c.Scopes...)
	v = testBedsView(h, &yes, 200)
	check(true, b.OpBlock)
	no := testBedsDecision(h, v)
	v = testBedsView(h, &no, 200)
	if v.Enabled || v.Version != 4 {
		t.Fatal(v)
	}
	check(false, b.OpReservations)
	h.expect("SELECT count(*) FROM booking_methods WHERE revoked_at IS NULL AND method IN ('calendar','email')", 2)
	h.expect("SELECT count(*) FROM beds_requests", 0)
	h.expect("SELECT count(*) FROM beds_decisions WHERE actor IS NULL", 1)
}

func TestBedsConsentBindings(t *testing.T) {
	for _, ch := range []b.Channel{b.Airbnb, b.BookingCom, b.Expedia, b.Agoda, b.Vrbo} {
		t.Run(string(ch), func(t *testing.T) {
			h := newHostForChannel(t, casaID, "Binding", ch)
			c := testBedsConfig(h, sampleBedsBinding())
			for _, bad := range []func(*bedsBinding){
				func(v *bedsBinding) { v.Admin = villaID }, func(v *bedsBinding) { v.Room = "other" }, func(v *bedsBinding) { v.Account.ExternalID += "2" },
				func(v *bedsBinding) { v.Property = villaID }, func(v *bedsBinding) { v.BedsUnit = 2 }, func(v *bedsBinding) { v.HourlyLimit = 0 },
				func(v *bedsBinding) { v.Token = "test-secret-123456789" }, func(v *bedsBinding) { v.Offer.Basis = "" },
			} {
				invalid := c
				bad(&invalid)
				writeTestBeds(t, invalid)
				if testBedsView(h, nil, 200).Offer != nil {
					t.Fatal("invalid offer")
				}
			}
			writeTestBeds(t, c, c)
			if testBedsView(h, nil, 200).Offer != nil {
				t.Fatal("duplicate")
			}
			writeTestBeds(t, c)
			if ch != b.Airbnb && ch != b.BookingCom {
				if testBedsView(h, nil, 200).Offer != nil {
					t.Fatal("missing manager scope")
				}
				return
			}
			enableTestBeds(t, h, c)
			h.change(bookingChange{Action: "disconnect"}, 200)
			if v := testBedsView(h, nil, 200); v.Enabled || v.Offer != nil {
				t.Fatal("survived disconnect")
			}
			h.change(bookingChange{Action: "authorize", Method: b.Calendar}, 200)
			if v := testBedsView(h, nil, 200); v.Enabled || v.Offer == nil {
				t.Fatal("incorrect reconnection")
			}
			h.expect("SELECT count(*) FROM beds_decisions", 2)
		})
	}
}

func TestBedsStoppedReview(t *testing.T) {
	h := newHostFixture(t, casaID, "Delayed check")
	c := enableTestBeds(t, h, sampleBedsBinding())
	stay := bedsStay("airbnb")
	h.do("POST", "/api/v1/booking/beds24/"+h.mapping+"/webhook", map[string]any{"booking": stay}, c.WebhookSecret, nil, 202)
	v := testBedsView(h, nil, 200)
	disable := testBedsDecision(h, v)
	v = testBedsView(h, &disable, 200)
	var status struct{ Stopped []bedsReview }
	h.check(json.Unmarshal(v.Status, &status))
	if len(status.Stopped) != 1 || status.Stopped[0].Evidence != "" {
		t.Fatal(string(v.Status))
	}
	in := testBedsDecision(h, v)
	in.Action = "review"
	in.Review = &status.Stopped[0]
	in.Review.Receipt = "Fixture checked"
	in.Review.Evidence = casaID
	testBedsView(h, &in, 409)
	h.send("free", hostBooking)
	h.check(json.Unmarshal(testBedsView(h, nil, 200).Status, &status))
	if len(status.Stopped) != 1 || status.Stopped[0].Reference != "ABC" || status.Stopped[0].Evidence == casaID {
		t.Fatal(status)
	}
	in.Review = &status.Stopped[0]
	in.Review.Receipt = "Fixture checked"
	in.Review.Reference = "other"
	testBedsView(h, &in, 409)
	in.Review.Reference = "ABC"
	testBedsView(h, &in, 200)
	testBedsView(h, &in, 409)
	h.expect("SELECT count(*) FROM beds_reviews WHERE admin_id=$1", 1, h.admin)
	h.expect("SELECT count(*) FROM beds_deliveries WHERE resolved_at IS NULL", 0)
	h.expect("SELECT count(*) FROM beds_requests", 0)
	h.expect("SELECT count(*) FROM booking_unit_protections WHERE reason='unprocessed' AND verified_at IS NOT NULL AND recovered_at IS NULL", 1)
}

func TestBedsAccessChanges(t *testing.T) {
	h := newHostFixture(t, casaID, "Case")
	c := enableTestBeds(t, h, sampleBedsBinding())
	other := c
	other.Mapping = villaID
	other.BedsUnit++
	other.Unit = villaID
	other.WebhookSecret += "-2"
	writeTestBeds(t, c, other)
	if v := testBedsView(h, nil, 200); v.Offer != nil || v.Enabled {
		t.Fatal("conflicting single unit")
	}
	enableTestBeds(t, h, c)
	h.change(bookingChange{Action: "revoke", Method: b.Email}, 200)
	if !testBedsView(h, nil, 200).Enabled {
		t.Fatal("calendar is still active")
	}
	h.change(bookingChange{Action: "revoke", Method: b.Calendar}, 200)
	h.change(bookingChange{Action: "authorize", Method: b.Calendar}, 200)
	if testBedsView(h, nil, 200).Enabled {
		t.Fatal("resumed after revocation")
	}
	enableTestBeds(t, h, c)
	h.binding.Calendar = false
	h.bind()
	if testBedsView(h, nil, 200).Enabled {
		t.Fatal("survived removal of last operator grant")
	}
	h.binding.Calendar = true
	h.bind()
	if testBedsView(h, nil, 200).Enabled {
		t.Fatal("lost revocation on restoring operator grant")
	}
}
