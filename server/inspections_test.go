package main

import (
	"bytes"
	"image/color"
	"strings"
	"testing"
)

func TestInspectionIsolation(t *testing.T) {
	db := workspaceTestDatabase(t)
	ctx := t.Context()
	password := token()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := seed(ctx, db, password); err != nil {
		t.Fatal(err)
	}
	do := workspaceTestRequester(t, (&app{db: db}).handler())
	login := workspaceTestSignIn(t, do, password)
	admin := login("manager@example.test")
	invite, err := issueInvitation(ctx, db, "inspect@example.test", "inspector", casaID, nil)
	if err != nil {
		t.Fatal(err)
	}
	do("POST", "/api/v1/invitations/accept", map[string]string{"token": invite.Token, "password": password, "name": "Inspector"}, "", nil, 204)
	inspector := login("inspect@example.test")
	worker := login("mateo@example.test")
	var id string
	if err := db.QueryRow(ctx, "SELECT id FROM users WHERE role='inspector'").Scan(&id); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"finance", "properties", "jobs", "notifications", "conversations", "spending-requests", "media/" + casaJob, "device-accounts"} {
		do("GET", "/api/v1/"+path, nil, inspector, nil, 404)
	}
	const path = "/api/v1/inspections"
	assign := inspectionChange{Operation: casaID, Job: villaJob, Action: "assign", Inspector: id, Note: "Check sink", Required: true}
	do("POST", path, assign, admin, nil, 404)
	assign.Job = casaJob
	do("POST", path, assign, admin, nil, 200)
	view := do("GET", path, nil, inspector, nil, 200).Body.String()
	if !strings.Contains(view, "Check sink") || strings.Contains(view, "Jacaranda") {
		t.Fatal(view)
	}
	finding := inspectionChange{ID: casaID, Operation: villaID, Action: "returned", Note: "Leak", Severity: "major"}
	finding.Photo = []byte("not a jpeg")
	do("POST", path, finding, inspector, nil, 400)
	finding.Photo = make([]byte, (8<<20)+1)
	do("POST", path, finding, inspector, nil, 400)
	finding.Photo = evidenceJPEG(t, color.White)
	do("POST", path, finding, worker, nil, 404)
	do("POST", path, finding, inspector, nil, 200)
	do("POST", path, finding, inspector, nil, 200)
	var stored []byte
	if err := db.QueryRow(ctx, "SELECT photo FROM inspection_events WHERE operation=$1", villaID).Scan(&stored); err != nil || !bytes.Equal(stored, finding.Photo) {
		t.Fatal("inspection photo was not preserved", err)
	}
	finding.Photo = evidenceJPEG(t, color.Black)
	do("POST", path, finding, inspector, nil, 404)
	finding.Photo = nil
	finding.Operation = casaJob
	finding.Action = "passed"
	do("POST", path, finding, inspector, nil, 404)
	do("POST", path, inspectionChange{Operation: villaJob, ID: casaID, Action: "corrected", Note: "Repaired"}, worker, nil, 200)
	do("POST", path, finding, inspector, nil, 200)
}
