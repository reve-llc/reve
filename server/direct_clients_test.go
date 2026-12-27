package main

import (
	"context"
	"encoding/json"
	"image/color"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	b "github.com/reve-llc/reve/server/integration"
)

// Disposable, seeded Postgres. The UI must publish, make the decision,
// withdraw sales and service both stays through the actual HTTP handlers.
func TestDirectNativeClients(t *testing.T) {
	if os.Getenv("REVE_DIRECT_CLIENTS") != "1" {
		t.Skip("set REVE_DIRECT_CLIENTS to rehearse Direct in Chrome")
	}
	f := newDirectFixture(t, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	var grants []directGrant
	for _, property := range []string{casaID, villaID} {
		var unit, photo string
		f.check(f.db.QueryRow(ctx, "INSERT INTO booking_units(property_id,name,simulated) VALUES($1,'Garden',false) RETURNING id", property).Scan(&unit))
		f.check(f.db.QueryRow(ctx, "INSERT INTO booking_listing_photos(admin_id,property_id,jpeg) VALUES($1,$2,$3) RETURNING id", f.admin, property, evidenceJPEG(t, color.White)).Scan(&photo))
		grants = append(grants, directGrant{f.admin, property, unit})
		content := b.ListingContent{Fields: map[string]string{"title": directListings[property].name, "description": "The guest home", "policies": "Quiet evenings", "amenities": "Pool", "location": "Cabarete", "capacity": "4", "nightly": "180.50", "currency": "USD"}, Photos: []string{photo}}
		f.nativeListing(property, listingCommand{Action: "save", UnitID: unit, Content: content}, 200)
	}
	cfg, err := json.Marshal(grants)
	f.check(err)
	t.Setenv("REVE_DIRECT_BOOKINGS", string(cfg))
	srv := httptest.NewServer((&app{db: f.db, webDir: "../web/dist", localHTTP: true, objects: &testStore{}}).handler())
	defer srv.Close()
	// Run the same receipt worker as the scheduler, using a shorter tick.
	stop := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		ticker := time.NewTicker(150 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				done <- nil
				return
			case now := <-ticker.C:
				if err := runGuestInbox(ctx, f.db, now); err != nil {
					done <- err
					return
				}
			}
		}
	}()
	cmd := exec.CommandContext(ctx, "node", "../scripts/owner-browser/direct.mjs", srv.URL, casaID, villaID)
	cmd.Stdin = strings.NewReader(f.password)
	out, err := cmd.CombinedOutput()
	close(stop)
	f.check(<-done)
	if err != nil {
		t.Fatalf("Chrome Direct: %v\n%s", err, out)
	}
	for _, g := range grants {
		f.expect("SELECT count(*) FROM booking_sync_stays WHERE unit_id=$1 AND state='cancelled'", 1, g.Unit)
		f.expect("SELECT count(*) FROM booking_reservation_events WHERE unit_id=$1", 6, g.Unit)
		f.expect("SELECT count(*) FROM guest_review_receipts r JOIN guest_reviews v ON v.id=r.review_id WHERE v.unit_id=$1", 1, g.Unit)
		f.expect("SELECT count(*) FROM guest_receipts r JOIN guest_threads g ON g.id=r.thread_id WHERE g.unit_id=$1 AND r.method='native'", 1, g.Unit)
	}
	f.expect("SELECT count(*) FROM finance_journal", 0)
}
