package main

import (
	"image/color"
	"testing"
	"time"
)

func TestJobProfiles(t *testing.T) {
	db := workspaceTestDatabase(t)
	ctx := t.Context()
	password := token()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := seed(ctx, db, password); err != nil {
		t.Fatal(err)
	}
	do := workspaceTestRequester(t, (&app{db: db, objects: &testStore{}}).handler())
	login := workspaceTestSignIn(t, do, password)
	manager := login("manager@example.test")
	worker := login("mateo@example.test")
	owner := login("ines@example.test")
	const profiles = "/api/v1/job-profiles"
	const casa = "/api/v1/properties/" + casaID + "/automation"
	const villa = "/api/v1/properties/" + villaID + "/automation"
	const jobs = "/api/v1/jobs"
	var initial []jobProfile
	decodeSchedulingResponse(t, do("GET", profiles, nil, manager, nil, 200), &initial)
	if len(initial) != 1 || initial[0].Name != "Default" {
		t.Fatal(initial)
	}
	do("GET", profiles, nil, worker, nil, 403)
	do("GET", casa, nil, owner, nil, 403)
	do("GET", profiles+"/workers", nil, worker, nil, 403)
	var workers []struct{ ID, Name string }
	decodeSchedulingResponse(t, do("GET", profiles+"/workers", nil, manager, nil, 200), &workers)
	var mateo, lucia string
	for _, w := range workers {
		if w.Name == "Mateo Cruz" {
			mateo = w.ID
		} else {
			lucia = w.ID
		}
	}
	if mateo == "" || lucia == "" {
		t.Fatal(workers)
	}
	template := func(title string) string {
		var v checklistVersion
		decodeSchedulingResponse(t, do("POST", "/api/v1/checklist-templates", map[string]any{"title": title, "serviceType": "cleaning", "steps": []checklistStep{{Title: title, RequiredEvidence: []string{"photo"}}}}, manager, nil, 201), &v)
		return v.TemplateID
	}
	base, custom := template("All rooms"), template("Terrace")
	t0 := time.Now().UTC().Add(2 * time.Hour).Truncate(time.Minute)
	stay := guestStay{ID: casaJob, Checkin: t0, Checkout: t0.Add(time.Hour)}
	profile := jobProfile{Name: "Default", Zone: "UTC", Rules: []jobRule{
		{ID: casaJob, TemplateID: base, Title: "Prepare", Window: 60, Assignment: "property", jobTrigger: jobTrigger{Trigger: "checkin", Offset: -30}},
		{ID: villaJob, Kind: "task", Instructions: "Leave flowers", Title: "Flowers", Window: 30, Assignment: "worker", WorkerID: mateo, jobTrigger: jobTrigger{Trigger: "checkin"}},
		{ID: casaID, Kind: "task", Title: "Read meter", Window: 45, Assignment: "unassigned", jobTrigger: jobTrigger{Trigger: "checkout", Offset: 15}},
	}}
	do("PUT", profiles, profile, worker, nil, 403)
	do("PUT", profiles, profile, manager, nil, 200)
	do("PUT", profiles, profile, manager, nil, 409)
	alt := jobProfile{Name: "Villa", Zone: "UTC", Rules: []jobRule{
		{ID: villaID, Kind: "task", Title: "Pool", Window: 60, Assignment: "worker", WorkerID: mateo, jobTrigger: jobTrigger{Trigger: "daily", Time: t0.Format("15:04")}},
	}}
	do("PUT", profiles, alt, manager, nil, 200)
	settings := propertyAutomation{Stays: []guestStay{stay}, Assignments: map[string]staffing{"cleaning": {WorkerID: mateo, TemplateID: custom}}}
	do("PUT", villa, settings, manager, nil, 404)
	do("PUT", casa, settings, manager, nil, 200)
	do("PUT", casa, settings, manager, nil, 409)
	do("PUT", villa, propertyAutomation{Profile: "Villa", Stays: []guestStay{stay}}, manager, nil, 200)
	run := func(now time.Time) {
		t.Helper()
		if err := runSchedules(ctx, db, now); err != nil {
			t.Fatal(err)
		}
	}
	list := func() map[string]job {
		var all []job
		decodeSchedulingResponse(t, do("GET", jobs, nil, manager, nil, 200), &all)
		auto := map[string]job{}
		for _, j := range all {
			if j.Automatic {
				if _, ok := auto[j.Title]; ok {
					t.Fatal("duplicate", j.Title)
				}
				auto[j.Title] = j
			}
		}
		return auto
	}
	run(t0.Add(-31 * time.Minute))
	if len(list()) != 0 {
		t.Fatal("early trigger")
	}
	run(t0.Add(-30 * time.Minute))
	first := list()
	if len(first) != 1 || first["Prepare"].Checklist.TemplateID != custom || first["Prepare"].WorkerName != "Mateo Cruz" {
		t.Fatal(first)
	}
	at := t0.Add(75 * time.Minute)
	errs := make(chan error, 2)
	for range 2 {
		go func() { errs <- runSchedules(ctx, db, at) }()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	all := list()
	if len(all) != 4 || !all["Pool"].Unassigned || !all["Read meter"].Unassigned || all["Flowers"].Unassigned || all["Flowers"].Kind != "task" || all["Flowers"].Checklist.Steps[0].Instructions != "Leave flowers" {
		t.Fatalf("%+v", all)
	}
	meter := jobs + "/" + all["Read meter"].ID
	do("GET", meter, nil, worker, nil, 404)
	assign := map[string]string{"workerId": mateo}
	do("PUT", meter+"/assignment", assign, worker, nil, 403)
	do("PUT", meter+"/assignment", map[string]string{"workerId": lucia}, manager, nil, 409)
	// An inspection can precede staffing. The worker and inspector
	// profiles of the same person cannot fill both roles by default.
	var inspector string
	if err := db.QueryRow(ctx, `INSERT INTO users(login_id,name,role) VALUES ($1,'Mateo','inspector') RETURNING id`, mateo).Scan(&inspector); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO property_members(property_id,user_id) VALUES($1,$2)`, casaID, inspector); err != nil {
		t.Fatal(err)
	}
	do("POST", "/api/v1/inspections", inspectionChange{Operation: pilotOperation(700), Action: "assign", Job: all["Read meter"].ID, Inspector: inspector, Required: true, Note: "Verify reading"}, manager, nil, 200)
	do("PUT", meter+"/assignment", assign, manager, nil, 409)
	if _, err := db.Exec(ctx, `INSERT INTO review_policy_events(property_id,operation,allowed,reason) VALUES($1,'inspection',true,'Single staff pilot')`, casaID); err != nil {
		t.Fatal(err)
	}
	do("PUT", meter+"/assignment", assign, manager, nil, 200)
	do("PUT", meter+"/assignment", assign, manager, nil, 409)
	do("GET", meter, nil, worker, nil, 200)
	do("PUT", meter+"/work/evidence/"+casaID+"?attempt=1&step=0", evidenceJPEG(t, color.White), worker, nil, 200)
	zero := 0
	for _, key := range []string{"Read meter", "Flowers"} {
		j := all[key]
		var work jobWork
		decodeSchedulingResponse(t, do("POST", jobs+"/"+j.ID+"/work", operationInput{j.ID, 1, "step", &zero, ""}, worker, nil, 200), &work)
		if work.State != "completed" {
			t.Fatal(work)
		}
	}
	do("PUT", meter+"/work/reference", map[string]any{"positions": []string{"Door"}}, manager, nil, 409)
	manual := scheduleJobRequest{Kind: "task", Title: "Repair", WorkerID: mateo, PropertyID: casaID, AccessStart: t0, AccessEnd: at, ScheduledAt: &t0}
	if j := getScheduledJob(t, do("POST", jobs, manual, manager, nil, 201)); j.Kind != "task" || j.Automatic {
		t.Fatal(j)
	}
	manual.ChecklistVersionID = base
	do("POST", jobs, manual, manager, nil, 400)
	// Replaying an already processed range cannot create another job.
	if _, err := db.Exec(ctx, `UPDATE property_automation SET checked_through=$1`, t0.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	run(at)
	if len(list()) != 4 {
		t.Fatal("replayed jobs")
	}
}

func TestDefaultProfileInheritance(t *testing.T) {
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
	manager := workspaceTestSignIn(t, do, password)("manager@example.test")
	profile := jobProfile{Name: "Default", Zone: "America/Santo_Domingo", Rules: []jobRule{
		{ID: casaJob, Title: "Daily visit", Kind: "task", Window: 60, Assignment: "unassigned", jobTrigger: jobTrigger{Trigger: "daily", Time: "10:00"}},
	}}
	const path = "/api/v1/job-profiles"
	const settings = "/api/v1/properties/" + villaID + "/automation"
	do("PUT", path, profile, manager, nil, 200)
	// A new property inherits Default without requiring the manager to open it.
	_, err := db.Exec(ctx, `WITH added AS (INSERT INTO properties(name,access_instructions) VALUES ('New property','Front desk') RETURNING id)
  INSERT INTO property_members SELECT added.id,u.id FROM added, users u WHERE u.email='manager@example.test'`)
	if err != nil {
		t.Fatal(err)
	}
	do("PUT", path, jobProfile{Name: "Paused", Zone: "UTC", Rules: []jobRule{}}, manager, nil, 200)
	do("PUT", settings, propertyAutomation{Profile: "Paused"}, manager, nil, 200)
	today := time.Now().UTC()
	at := time.Date(today.Year(), today.Month(), today.Day(), 14, 0, 0, 0, time.UTC).Add(24 * time.Hour)
	if _, err := db.Exec(ctx, `UPDATE property_automation SET checked_through=$1`, at.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	check := func(when time.Time, want int) {
		t.Helper()
		if err := runSchedules(ctx, db, when); err != nil {
			t.Fatal(err)
		}
		var count int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM automatic_jobs a JOIN job_plans p ON p.job_id=a.job_id WHERE p.scheduled_at=$1`, when).Scan(&count); err != nil || count != want {
			t.Fatalf("got %d jobs at %s, want %d, err %v", count, when, want, err)
		}
	}
	check(at, 2)
	do("PUT", settings, propertyAutomation{Revision: 1}, manager, nil, 200)
	check(at.Add(24*time.Hour), 3)
}
