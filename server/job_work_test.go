package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func evidenceJPEG(t *testing.T, background color.Color) []byte {
	t.Helper()
	picture := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := range 4 {
		for x := range 4 {
			picture.Set(x, y, background)
		}
	}
	var data bytes.Buffer
	if err := jpeg.Encode(&data, picture, nil); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func TestReadEvidenceJPEG(t *testing.T) {
	raw := evidenceJPEG(t, color.White)
	request := httptest.NewRequest(http.MethodPut, "/", bytes.NewReader(raw))
	upload, err := readEvidence(httptest.NewRecorder(), request, operationInput{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		upload.file.Close()
		if err := os.Remove(upload.file.Name()); err != nil {
			t.Error(err)
		}
	}()
	actual, err := io.ReadAll(upload.file)
	if err != nil || !bytes.Equal(actual, raw) || upload.contentType != "image/jpeg" {
		t.Fatalf("photo validation changed the upload: length %d, type %s, error %v", len(actual), upload.contentType, err)
	}
}

func verifyJobWork(t *testing.T,
	do func(string, string, any, string, map[string]string, int) *httptest.ResponseRecorder,
	handler http.Handler, db *pgxpool.Pool, objects *testStore, manager, worker, otherWorker string,
) {
	t.Helper()
	settingsPath := "/api/v1/properties/" + casaID + "/checklist-settings/cleaning"
	settings := map[string]any{"evidenceSteps": []checklistStep{
		{Title: "Exterior before entry", PreEntry: true, RequiredEvidence: []string{"photo"}},
		{Title: "Recurring drain issue", RequiredEvidence: []string{"photo"}},
	}}
	do("PUT", settingsPath, settings, manager, nil, 200)
	var template checklistVersion
	decodeSchedulingResponse(t, do("POST", "/api/v1/checklist-templates", map[string]any{
		"title": "Evidence checklist", "serviceType": "Cleaning",
		"steps": []checklistStep{{Title: "Kitchen", RequiredEvidence: []string{"photo"}}},
	}, manager, nil, 201), &template)
	var workers []struct{ ID, Name string }
	decodeSchedulingResponse(t, do("GET", "/api/v1/properties/"+casaID+"/workers", nil, manager, nil, 200), &workers)
	workerID := ""
	for _, candidate := range workers {
		if candidate.Name == "Mateo Cruz" {
			workerID = candidate.ID
		}
	}
	input := map[string]any{
		"title": "Gated cleaning", "propertyId": casaID, "workerId": workerID, "checklistVersionId": template.ID,
		"accessStart": "2026-12-21T09:00:00-04:00", "accessEnd": "2026-12-21T11:00:00-04:00",
		"scheduledAt": "2026-12-21T09:30:00-04:00",
	}
	job := getScheduledJob(t, do("POST", "/api/v1/jobs", input, manager, nil, 201))
	if steps := job.Checklist.Steps; len(steps) != 3 || !steps[0].PreEntry || steps[1].Title != "Kitchen" ||
		steps[2].Title != "Recurring drain issue" {
		t.Fatalf("assigned steps = %+v", steps)
	}
	do("PUT", settingsPath, map[string]any{"evidenceSteps": []checklistStep{}}, manager, nil, 200)

	path := "/api/v1/jobs/" + job.ID + "/work"
	operationID := func(n int) string { return fmt.Sprintf("e9100000-0000-4000-8000-%012x", n) }
	update := func(actor, action string, op, attempt int, step *int, note string, status int) jobWork {
		t.Helper()
		var result jobWork
		out := do("POST", path, operationInput{operationID(op), attempt, action, step, note}, actor, nil, status)
		if status == 200 {
			decodeSchedulingResponse(t, out, &result)
		}
		return result
	}
	uploadPath := func(op, attempt, step int) string {
		return fmt.Sprintf("%s/evidence/%s?attempt=%d&step=%d", path, operationID(op), attempt, step)
	}
	photo := evidenceJPEG(t, color.White)
	changed := evidenceJPEG(t, color.Black)
	outside, kitchen, drain := 0, 1, 2
	do("GET", path, nil, otherWorker, nil, 404)
	do("PUT", uploadPath(1, 1, outside), photo, otherWorker, nil, 404)
	do("PUT", uploadPath(1, 1, outside), photo, manager, nil, 403)
	update(worker, "step", 2, 1, &kitchen, "", 409)
	update(worker, "step", 2, 1, &outside, "", 409)

	// Fail the DB acceptance after object storage succeeds, then retry the same
	// reservation. The private object stays on the original key throughout.
	ctx := t.Context()
	if _, err := db.Exec(ctx, "ALTER TABLE job_work_evidence ADD CONSTRAINT test_reject_evidence CHECK (false)"); err != nil {
		t.Fatal(err)
	}
	do("PUT", uploadPath(1, 1, outside), photo, worker, nil, 500)
	if len(objects.files) != 1 {
		t.Fatalf("wanted a stored object before the DB error, got %d", len(objects.files))
	}
	var notAccepted jobWork
	decodeSchedulingResponse(t, do("GET", path, nil, worker, nil, 200), &notAccepted)
	if len(notAccepted.Evidence) != 0 {
		t.Fatalf("uncommitted evidence became visible: %+v", notAccepted)
	}
	do("PUT", uploadPath(1, 1, outside), changed, worker, nil, 409)
	if _, err := db.Exec(ctx, "ALTER TABLE job_work_evidence DROP CONSTRAINT test_reject_evidence"); err != nil {
		t.Fatal(err)
	}

	var retries sync.WaitGroup
	for range 3 {
		retries.Go(func() {
			r := httptest.NewRequest("PUT", uploadPath(1, 1, outside), bytes.NewReader(photo))
			r.Header.Set("Authorization", "Bearer "+worker)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != 200 {
				t.Errorf("concurrent retry returned %d [%s]", w.Code, w.Body)
			}
		})
	}
	retries.Wait()
	if len(objects.files) != 1 {
		t.Fatalf("retry created %d objects", len(objects.files))
	}
	var first jobWork
	decodeSchedulingResponse(t, do("GET", path, nil, worker, nil, 200), &first)
	if len(first.Evidence) != 1 || first.State != workInProgress || first.CompletedAt != nil {
		t.Fatalf("evidence did not settle once: %+v", first)
	}
	mediaPath := "/api/v1/media/" + first.Evidence[0].MediaID
	do("GET", mediaPath, nil, otherWorker, nil, 404)
	if stored := do("GET", mediaPath, nil, manager, nil, 200).Body.Bytes(); !bytes.Equal(stored, photo) {
		t.Fatal("stored photos differ from the accepted upload")
	}
	update(worker, "step", 2, 1, &outside, "", 200)
	update(worker, "step", 2, 1, &outside, "", 200)
	update(worker, "step", 2, 1, &kitchen, "", 409)
	do("PUT", uploadPath(3, 1, kitchen), photo, worker, nil, 200)
	update(worker, "step", 4, 1, &kitchen, "", 200)
	update(worker, "step", 5, 1, &drain, "", 409)
	do("PUT", uploadPath(6, 1, drain), photo, worker, nil, 200)
	finished := update(worker, "step", 5, 1, &drain, "", 200)
	if finished.CompletedAt == nil || finished.State != workCompleted || finished.CompletedSteps != 3 {
		t.Fatalf("routine completion = %+v", finished)
	}
	update(manager, "exception", 7, 1, nil, "Should not replace a completion.", 409)

	second := getScheduledJob(t, do("POST", "/api/v1/jobs", input, manager, nil, 201))
	path = "/api/v1/jobs/" + second.ID + "/work"
	do("PUT", uploadPath(11, 1, 0), photo, worker, nil, 200)
	update(worker, "block", 12, 1, nil, "Door was locked.", 200)
	update(worker, "exception", 13, 1, nil, "Do not allow.", 403)
	reworked := update(manager, "rework", 14, 1, nil, "Return with a new key.", 200)
	if reworked.Attempt != 2 || len(reworked.Evidence) != 1 || reworked.CompletedSteps != 0 {
		t.Fatalf("rework lost evidence or did not reset progress: %+v", reworked)
	}
	update(worker, "step", 15, 1, &outside, "", 409)
	update(worker, "flag", 16, 2, nil, "Water damage.", 200)
	exception := update(manager, "exception", 17, 2, nil, "Owner is arranging repairs.", 200)
	if exception.State != workException || exception.CompletedAt != nil || len(exception.History) != 4 {
		t.Fatalf("manager exception = %+v", exception)
	}
}
