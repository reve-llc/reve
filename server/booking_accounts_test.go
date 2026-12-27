package main

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/reve-llc/reve/server/integration"
)

func TestBookingAccounts(t *testing.T) {
	db := workspaceTestDatabase(t)
	ctx := t.Context()
	password := token()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := seed(ctx, db, password); err != nil {
		t.Fatal(err)
	}
	const path = "/api/v1/booking/accounts"
	const api = integration.OfficialAPI
	const mail = integration.Email
	do := workspaceTestRequester(t, (&app{db: db}).handler())
	login := workspaceTestSignIn(t, do, password)
	manager := login("manager@example.test")
	owner := login("ines@example.test")
	worker := login("mateo@example.test")
	var admin, other string
	if err := db.QueryRow(ctx, `SELECT id FROM users WHERE email='manager@example.test'`).Scan(&admin); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO users(email,name,role,password_hash)
		SELECT 'other@example.test','Other','manager',password_hash FROM users WHERE id=$1 RETURNING id`, admin).Scan(&other); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO property_members(user_id,property_id) VALUES ($1,$2)`, other, villaID); err != nil {
		t.Fatal(err)
	}
	second := login("other@example.test")
	h := map[string]string{"X-Reve-Profile": admin}
	h2 := map[string]string{"X-Reve-Profile": other}
	do("GET", path, nil, manager, nil, 409)
	do("GET", path, nil, manager, h2, 409)
	do("GET", path, nil, worker, nil, 403)
	do("POST", path, map[string]string{"action": "connect", "password": "not accepted"}, manager, h, 400)
	var directory bookingDirectory
	change := func(in bookingChange) {
		t.Helper()
		decodeSchedulingResponse(t, do("POST", path, in, manager, h, 200), &directory)
	}
	find := func(id string) bookingConnection {
		t.Helper()
		for _, c := range directory.Connections {
			if c.Account.ExternalID == id {
				return c
			}
		}
		t.Fatal("missing account", id)
		return bookingConnection{}
	}
	act := func(id, action string) bookingChange {
		c := find(id)
		return bookingChange{Action: action, ConnectionID: c.ID, Revision: c.Revision, Method: api}
	}
	connect := func(id string, channel integration.Channel) bookingChange {
		return bookingChange{Action: "connect", Account: integration.BookingAccount{Channel: channel, ExternalID: id}, Method: api}
	}
	importUnit := func(id, property string) {
		t.Helper()
		in := act(id, "import")
		in.ListingID = "listing"
		in.ExternalUnitID = "room"
		in.Title = "Seaside"
		in.UnitName = "Double"
		in.Amenities = []string{"Kitchen", "Pool"}
		in.PropertyID = property
		change(in)
	}
	confirm := func(id, property, unit, newUnit string) bookingChange {
		in := act(id, "confirm")
		in.Key = find(id).Listings[0].Key
		in.PropertyID = property
		in.UnitID = unit
		in.NewUnit = newUnit
		return in
	}
	route := func(id, record string, method integration.ConnectionMethod) (integration.PropertyMapping, error) {
		c := find(id)
		source := integration.BookingSource{Account: c.Account, Method: method, Connector: "simulator", ExternalID: record}
		var result integration.PropertyMapping
		err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			var err error
			result, err = routeBookingRecord(ctx, tx, c.ID, source, integration.OpReservations, "listing", "room")
			return err
		})
		return result, err
	}
	checkRoute := func(id, record string, method integration.ConnectionMethod, state, property string) {
		t.Helper()
		got, err := route(id, record, method)
		if err != nil || got.State != state || got.PropertyID != property || (got.UnitID == "") != (property == "") {
			t.Fatalf("route %s/%s via %s = %+v, %v", id, record, method, got, err)
		}
	}

	change(connect("casa", integration.Airbnb))
	checkRoute("casa", "stay1", api, "pending", "")
	importUnit("casa", casaID)
	checkRoute("casa", "stay1", api, "pending", "")
	c := find("casa")
	if len(c.Waiting) != 1 || c.Waiting[0].Count != 1 || c.Listings[0].State != "pending" || len(c.Listings[0].Amenities) != 2 {
		t.Fatalf("review %+v", c)
	}
	first := confirm("casa", casaID, "", "Suite")
	change(first)
	do("POST", path, first, manager, h, 409)
	checkRoute("casa", "stay1", api, "confirmed", casaID)
	unit := find("casa").Listings[0].UnitID
	change(connect("casa2", integration.Vrbo))
	importUnit("casa2", casaID)
	change(confirm("casa2", casaID, unit, ""))
	for _, id := range []string{"casa", "casa2"} {
		change(act(id, "disconnect"))
		change(act(id, "authorize"))
		importUnit(id, casaID)
		c := find(id)
		if len(c.Listings) != 1 || c.Listings[0].UnitID != unit || c.Listings[0].State != "confirmed" || len(c.Waiting) != 0 {
			t.Fatal(c)
		}
	}
	if len(directory.Properties) != 2 || len(directory.Properties[0].Units) != 1 {
		t.Fatal(directory.Properties)
	}

	change(connect("villa", integration.Airbnb))
	importUnit("villa", villaID)
	if find("villa").Listings[0].State != "pending" {
		t.Fatal("cross-account mapping")
	}
	do("POST", path, confirm("villa", villaID, unit, ""), manager, h, 404)
	do("GET", path, nil, owner, nil, 403)
	do("POST", path, act("villa", "disconnect"), owner, nil, 403)
	do("POST", path, act("villa", "disconnect"), second, h2, 404)
	do("POST", path, connect("casa", integration.Airbnb), second, h2, 409)
	var separate bookingDirectory
	decodeSchedulingResponse(t, do("GET", path, nil, second, h2, 200), &separate)
	if len(separate.Connections) != 0 || len(separate.Properties) != 1 || separate.Properties[0].ID != villaID {
		t.Fatal(separate)
	}

	add := act("casa", "authorize")
	add.Method = mail
	change(add)
	change(act("casa", "revoke"))
	var denied *integration.CapabilityError
	if _, err := route("casa", "stay1", api); !errors.As(err, &denied) {
		t.Fatalf("revoked method: %v", err)
	}
	checkRoute("casa", "stay1", mail, "confirmed", casaID)
	c = find("casa")
	if len(c.Methods) != 2 || !c.Methods[0].Revoked || c.Methods[0].Capabilities[0].Available || !c.Methods[1].Capabilities[0].Available {
		t.Fatal(c.Methods)
	}
	for _, connection := range directory.Connections {
		for _, access := range connection.Methods {
			if access.Account != connection.Account {
				t.Fatalf("%s method account = %+v, want %+v", access.Method, access.Account, connection.Account)
			}
		}
	}
	change(act("casa", "authorize"))
	importUnit("casa", villaID)
	if find("casa").Listings[0].State != "conflict" {
		t.Fatal("missing conflict")
	}
	checkRoute("casa", "stay2", mail, "conflict", "")
	move := confirm("casa", villaID, "", "Garden")
	do("POST", path, move, manager, h, 409)
	move.Action = "preview"
	change(move)
	move.Action, move.PreviewID = "confirm", directory.Preview.ID
	change(move)
	checkRoute("casa", "stay2", mail, "confirmed", villaID)
	checkRoute("casa", "stay1", api, "confirmed", casaID)

	if _, err := db.Exec(ctx, `DELETE FROM property_members WHERE user_id=$1 AND property_id=$2`, admin, casaID); err != nil {
		t.Fatal(err)
	}
	do("POST", path, act("casa2", "disconnect"), manager, h, 404)
	do("POST", path, confirm("casa", casaID, unit, ""), manager, h, 404)
	if _, err := route("casa", "stay1", api); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("lost membership: %v", err)
	}
	decodeSchedulingResponse(t, do("GET", path, nil, manager, h, 200), &separate)
	if len(separate.Connections) != 2 || len(separate.Properties) != 1 || separate.Properties[0].ID != villaID {
		t.Fatal(separate)
	}
	feed := connect("feed", integration.Agoda)
	feed.Method = integration.Calendar
	change(feed)
	manual := act("feed", "import")
	manual.Method = integration.Calendar
	manual.ListingID, manual.ExternalUnitID = "house", "lower"
	manual.Title, manual.UnitName = "Garden", "Ground floor"
	manual.PropertyID = villaID
	do("POST", path, manual, manager, h, 409)
	manual.Action = "identify"
	change(manual)
	change(confirm("feed", villaID, find("casa").Listings[0].UnitID, ""))
	if find("feed").Listings[0].State != "confirmed" {
		t.Fatal("calendar-only mapping")
	}
	if _, err := route("feed", "stay", integration.Calendar); !errors.As(err, &denied) {
		t.Fatalf("calendar cannot read reservations: %v", err)
	}

}
