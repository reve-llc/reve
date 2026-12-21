package main

import (
	"reflect"
	"testing"
)

// Re-run migration 020 against pre-change records. Their original indexes are
// also used by offline clients, history entries and the selected reference.
func TestSingleCaptureMigration(t *testing.T) {
	db := workspaceTestDatabase(t)
	ctx := t.Context()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := seed(ctx, db, token()); err != nil {
		t.Fatal(err)
	}
	steps := []checklistStep{
		{Title: "Outside", PreEntry: true, RequiredEvidence: []string{"video", "photo"}},
		{Title: "Lobby"},
		{Title: "Pool", RequiredEvidence: []string{"video", "photo"}},
	}
	var version string
	if err := db.QueryRow(ctx, `WITH t AS (
 INSERT INTO checklist_templates(manager_id,title,service_type)
 SELECT id,'Legacy','inspection' FROM users WHERE email='manager@example.test' RETURNING id
 ) INSERT INTO checklist_versions(template_id,version,steps) SELECT id,1,$1 FROM t RETURNING id`, steps).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO job_plans(job_id,checklist_version_id,access_start,access_end,scheduled_at,
 access_instructions,property_instructions,problem_spots,evidence_steps)
 VALUES ($1,$2,now(),now()+interval '1 hour',now(),'','','{}',$3)`, casaJob, version, steps); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO walkthrough_references(property_id,checklist_version_id,source_job_id,selected_by,steps,positions,examples)
 SELECT $1,$2,$3,id,$4,'["Gate","Sofa","Pool"]',
 '[{"step":2,"kind":"video","mediaId":"retained"},{"step":2,"kind":"photo","mediaId":"extra"}]'
 FROM users WHERE email='manager@example.test'`, casaID, version, casaJob, steps); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM schema_migrations WHERE version='migrations/020_single_capture.sql'`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	var template, assigned, reference []checklistStep
	var examples []walkthroughExample
	if err := db.QueryRow(ctx, `SELECT v.steps,p.evidence_steps,r.steps,r.examples FROM checklist_versions v
 JOIN job_plans p ON p.checklist_version_id=v.id JOIN walkthrough_references r ON r.source_job_id=p.job_id
 WHERE v.id=$1`, version).Scan(&template, &assigned, &reference, &examples); err != nil {
		t.Fatal(err)
	}
	for i, kind := range []string{"photo", "photo", "video"} {
		steps[i].RequiredEvidence = []string{kind}
	}
	for _, saved := range [][]checklistStep{template, assigned, reference} {
		if !reflect.DeepEqual(saved, steps) {
			t.Fatalf("converted stops = %+v", saved)
		}
	}
	if len(examples) != 1 || examples[0].MediaID != "retained" || examples[0].Step != 2 {
		t.Fatalf("converted examples = %+v", examples)
	}
}
