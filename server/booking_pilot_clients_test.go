package main

import (
	"net/http/httptest"
	"os"
	"os/signal"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// Rehearse in a fresh schema with the same handlers as the Go pilot.
// This optional loopback server never starts a scheduler or external clients.
func TestBookingPilotClients(t *testing.T) {
	if os.Getenv("REVE_BOOKING_PILOT_CLIENTS") != "1" {
		t.Skip("see docs/booking-pilot.md for the interactive rehearsal")
	}
	password := os.Getenv("REVE_FIXTURE_PASSWORD")
	if !validPassword(password) {
		t.Fatal("set a disposable fixture password of 12–72 bytes")
	}
	f, _ := runBookingPilot(t, true)
	f.pilotAssignments()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	f.check(err)
	_, err = f.db.Exec(t.Context(), "UPDATE users SET password_hash=$1 WHERE email LIKE '%@example.test'", hash)
	f.check(err)
	// Return the simulated poll clock to wall time before showing status.
	f.check(runBookingSync(t.Context(), f.db, time.Now().UTC()))
	f.delayPilotChange()
	ctx, stop := signal.NotifyContext(t.Context(), os.Interrupt)
	defer stop()
	server := httptest.NewServer((&app{db: f.db, localHTTP: true, webDir: "../web/dist", objects: &testStore{}}).handler())
	defer server.Close()
	t.Logf("Booking pilot v1 · %s · closes after 30 minutes", server.URL)
	select {
	case <-ctx.Done():
	case <-time.After(30 * time.Minute):
	}
}

// Add current assignments alongside the reservation jobs, so the phone's
// access window is valid on the day of the rehearsal.
func (f *bookFixture) pilotAssignments() {
	t := f.t
	var template checklistVersion
	decodeSchedulingResponse(t, f.do("POST", "/api/v1/checklist-templates", map[string]any{
		"title": "Pilot entry", "serviceType": "maintenance", "steps": []checklistStep{{Title: "Check door", RequiredEvidence: []string{"photo"}}},
	}, f.manager, nil, 201), &template)
	for index, property := range []string{casaID, villaID} {
		person := func(role string) string {
			return f.one("SELECT id FROM users JOIN property_members ON user_id=id WHERE property_id=$1 AND role=$2", property, role)
		}
		start := time.Now().UTC().Truncate(time.Minute)
		input := scheduleJobRequest{PropertyID: property, WorkerID: person("worker"), Title: "Entry review", ChecklistVersionID: template.ID, AccessStart: start.Add(-time.Minute), AccessEnd: start.Add(time.Hour), ScheduledAt: &start}
		j := getScheduledJob(t, f.do("POST", "/api/v1/jobs", input, f.manager, nil, 201))
		f.do("POST", "/api/v1/inspections", inspectionChange{Operation: reservationID(8400 + index), Job: j.ID, Action: "assign", Inspector: person("inspector"), Note: "Check the entry", Required: true}, f.manager, nil, 200)
	}
}
