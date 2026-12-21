package main

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Match the actual assigned sequence. A property can add or reorder steps without
// publishing a new version of the template.
const referenceJoin = ` LEFT JOIN walkthrough_references ref
 ON ref.property_id=j.property_id AND ref.checklist_version_id=plan.checklist_version_id
 AND ref.steps=` + assignedSteps + ` `

type walkthroughExample struct {
	Step    int    `json:"step"`
	Kind    string `json:"kind"`
	MediaID string `json:"mediaId"`
}

type walkthroughReference struct {
	IsSource  bool                 `json:"isSource"`
	Positions []string             `json:"positions"`
	Examples  []walkthroughExample `json:"examples"`
}

const referenceRecord = `CASE WHEN ref.source_job_id IS NOT NULL AND $2 IN ('manager','worker')
 THEN jsonb_build_object('isSource',ref.source_job_id=j.id,'positions',ref.positions,'examples',ref.examples) END`

func (a *app) selectWalkthrough(w http.ResponseWriter, r *http.Request, account user) {
	if account.Role != "manager" {
		writeError(w, http.StatusForbidden, "Only managers can select a reference walkthrough.")
		return
	}
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	var input struct {
		Positions []string `json:"positions"`
	}
	if !readJSONLimit(w, r, &input, 64<<10) {
		return
	}
	for i, position := range input.Positions {
		position = strings.TrimSpace(position)
		if position == "" || utf8.RuneCountInString(position) > 300 {
			writeError(w, http.StatusBadRequest, "Describe where to stand at each stop in up to 300 characters.")
			return
		}
		input.Positions[i] = position
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		target, err := lockWorkTarget(ctx, tx, account, id)
		if err != nil {
			return err
		}
		if target.work.State != workCompleted {
			return workConflict("Choose a completed walkthrough.")
		}
		if len(input.Positions) != len(target.steps) {
			return workConflict("Provide a position for every step.")
		}
		// Only the final, accepted take per step and kind can cross assignments.
		// Receipts, claims, failed attempts and the rest of the original job stay private.
		tag, err := tx.Exec(ctx, `
            INSERT INTO walkthrough_references(property_id,checklist_version_id,source_job_id,selected_by,steps,positions,examples)
            SELECT j.property_id,plan.checklist_version_id,j.id,$2,`+assignedSteps+`,$3::jsonb,guide.examples
            FROM jobs j JOIN job_plans plan ON plan.job_id=j.id JOIN checklist_versions v ON v.id=plan.checklist_version_id
            CROSS JOIN LATERAL (
              SELECT jsonb_agg(to_jsonb(take) ORDER BY take.step,take.kind) AS examples FROM (
                SELECT DISTINCT ON (o.step_index,o.evidence_kind)
                 o.step_index AS step,o.evidence_kind AS kind,e.media_id AS "mediaId"
                FROM job_work_operations o JOIN job_work_evidence e ON e.operation_id=o.id
                JOIN media m ON m.id=e.media_id AND m.job_id=j.id AND m.property_id=j.property_id
                WHERE o.job_id=j.id AND o.attempt=$4 AND o.kind='evidence'
                  AND o.evidence_kind=(`+assignedSteps+`)->(o.step_index)->'requiredEvidence'->>0
                  AND o.accepted_at IS NOT NULL AND m.private_to_worker IS NULL
                ORDER BY o.step_index,o.evidence_kind,o.accepted_at DESC,o.id DESC
              ) take
            ) guide
            WHERE j.id=$1 AND guide.examples IS NOT NULL
            ON CONFLICT (property_id,checklist_version_id) DO UPDATE SET
              source_job_id=EXCLUDED.source_job_id,steps=EXCLUDED.steps,positions=EXCLUDED.positions,
              examples=EXCLUDED.examples,selected_by=EXCLUDED.selected_by,selected_at=now()`,
			id, account.ID, input.Positions, target.work.Attempt)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return workConflict("Select a walkthrough with checklist photos or videos.")
		}
		return nil
	})
	a.respondWork(w, r, account, id, err)
}

// Access follows the destination job. This does not grant general media access
// to the source job or expose a previous worker's other evidence.
func (a *app) getWalkthroughExample(w http.ResponseWriter, r *http.Request, account user) {
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	media := r.PathValue("media")
	if !validID(media) || (account.Role != "worker" && account.Role != "manager") {
		missing(w)
		return
	}
	var key, kind string
	err := a.db.QueryRow(r.Context(), `SELECT m.object_key,m.content_type
      FROM jobs j JOIN properties p ON p.id=j.property_id
      JOIN job_plans plan ON plan.job_id=j.id JOIN checklist_versions v ON v.id=plan.checklist_version_id
      `+referenceJoin+`
      JOIN media m ON m.job_id=ref.source_job_id AND m.property_id=p.id AND m.private_to_worker IS NULL
      WHERE `+jobVisible+` AND j.id=$3 AND m.id=$4
      AND EXISTS (SELECT FROM jsonb_array_elements(ref.examples) item WHERE item->>'mediaId'=m.id::text)`,
		account.ID, account.Role, id, media).Scan(&key, &kind)
	if err != nil {
		writeRecord(w, nil, err)
		return
	}
	a.serveMedia(w, r, key, kind)
}
