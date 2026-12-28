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
		{Title: "Exterior before entry", Position: "Stand outside the gate.", PreEntry: true, RequiredEvidence: []string{"photo"}},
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
	if steps := job.Checklist.Steps; len(steps) != 3 || !steps[0].PreEntry || steps[0].Position != "Stand outside the gate." || steps[1].Title != "Kitchen" ||
		steps[2].Title != "Recurring drain issue" {
		t.Fatalf("assigned steps = %+v", steps)
	}
	samePlan := getScheduledJob(t, do("POST", "/api/v1/jobs", input, manager, nil, 201))
	referencePath := "/api/v1/jobs/" + samePlan.ID + "/work"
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
	do("PUT", uploadPath(91, 1, outside), changed, worker, nil, 409)
	var before jobWork
	decodeSchedulingResponse(t, do("GET", referencePath, nil, worker, nil, 200), &before)
	if before.Reference != nil {
		t.Fatal("unfinished work supplied a reference")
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

	selection := map[string]any{"positions": []string{"Outside the gate", "At the kitchen door", "Beside the sink"}}
	do("PUT", path+"/reference", selection, worker, nil, 403)
	do("PUT", referencePath+"/reference", selection, manager, nil, 409)
	do("PUT", path+"/reference", map[string]any{"positions": []string{"one"}}, manager, nil, 409)
	do("PUT", path+"/reference", selection, manager, nil, 200)
	examplePath := referencePath + "/reference/" + first.Evidence[0].MediaID
	do("GET", examplePath, nil, otherWorker, nil, 404)
	do("GET", examplePath, nil, worker, nil, 200)
	var next jobWork
	decodeSchedulingResponse(t, do("GET", referencePath, nil, worker, nil, 200), &next)
	if next.Reference == nil || len(next.Reference.Examples) != 3 || next.Reference.Examples[0].MediaID != first.Evidence[0].MediaID || len(next.Evidence) != 0 {
		t.Fatalf("expected framing photos separate from current evidence, got %+v", next)
	}
	do("GET", referencePath, nil, otherWorker, nil, 404)
	do("POST", referencePath, operationInput{operationID(33), 1, "step", &outside, ""}, worker, nil, 409)
	second := getScheduledJob(t, do("POST", "/api/v1/jobs", input, manager, nil, 201))
	path = "/api/v1/jobs/" + second.ID + "/work"
	var changedPlan jobWork
	decodeSchedulingResponse(t, do("GET", path, nil, worker, nil, 200), &changedPlan)
	if changedPlan.Reference != nil {
		t.Fatal("reordered steps must not inherit mismatched photos")
	}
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

func TestFixedWalkthroughAcrossWorkers(t *testing.T) {
	db := workspaceTestDatabase(t)
	ctx := t.Context()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	password := token()
	if err := seed(ctx, db, password); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO property_members(property_id,user_id)
		SELECT $1,id FROM users WHERE email='lucia@example.test'`, casaID); err != nil {
		t.Fatal(err)
	}
	objects := &interleavedStore{testStore: &testStore{}}
	server := &app{db: db, objects: objects, localHTTP: true}
	do := workspaceTestRequester(t, server.handler())
	signIn := workspaceTestSignIn(t, do, password)
	manager, first, next := signIn("manager@example.test"), signIn("mateo@example.test"), signIn("lucia@example.test")
	owner := signIn("ines@example.test")
	var template checklistVersion
	decodeSchedulingResponse(t, do("POST", "/api/v1/checklist-templates", map[string]any{
		"title": "Repeat visit", "serviceType": "Cleaning",
		"steps": []checklistStep{{Title: "Terrace", RequiredEvidence: []string{"photo"}}, {Title: "Pool", RequiredEvidence: []string{"video"}}},
	}, manager, nil, 201), &template)
	schedule := func(email string) string {
		t.Helper()
		var workerID string
		if err := db.QueryRow(ctx, "SELECT id FROM users WHERE email=$1", email).Scan(&workerID); err != nil {
			t.Fatal(err)
		}
		job := getScheduledJob(t, do("POST", "/api/v1/jobs", map[string]any{
			"title": "Walkthrough", "propertyId": casaID, "workerId": workerID, "checklistVersionId": template.ID,
			"accessStart": "2026-12-21T09:00:00-04:00", "accessEnd": "2026-12-21T11:00:00-04:00",
			"scheduledAt": "2026-12-21T09:30:00-04:00",
		}, manager, nil, 201))
		return "/api/v1/jobs/" + job.ID + "/work"
	}
	read := func(path, actor string) jobWork {
		var result jobWork
		decodeSchedulingResponse(t, do("GET", path, nil, actor, nil, 200), &result)
		return result
	}
	complete := func(path, actor string, n int) {
		t.Helper()
		id := func(i int) string { return fmt.Sprintf("bc100000-0000-4000-8000-%012x", n+i) }
		take := func(i, step int, data []byte, status int) jobWork {
			t.Helper()
			response := do("PUT", fmt.Sprintf("%s/evidence/%s?attempt=1&step=%d&advance=true", path, id(i), step), data, actor, nil, status)
			var work jobWork
			if status == 200 {
				decodeSchedulingResponse(t, response, &work)
			}
			return work
		}
		photo := evidenceJPEG(t, color.Black)
		video := []byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom")
		take(1, 0, video, 409)
		take(2, 1, video, 409)
		for range 2 {
			saved := take(3, 0, photo, 200)
			if saved.CompletedSteps != 1 || len(saved.Evidence) != 1 || saved.State != workInProgress {
				t.Fatalf("photo did not advance exactly once: %+v", saved)
			}
		}
		take(4, 0, photo, 409)
		take(5, 1, photo, 409)
		saved := take(6, 1, video, 200)
		if saved.CompletedSteps != 2 || len(saved.Evidence) != 2 || saved.State != workCompleted {
			t.Fatalf("video did not finish: %+v", saved)
		}
	}
	for i, advance := range []string{"", "&advance=true"} {
		path := schedule("mateo@example.test")
		capture := func(n int) string {
			return path + "/evidence/" + pilotOperation(800+i*2+n) + "?attempt=1&step=0" + advance
		}
		winner := evidenceJPEG(t, color.Black)
		before := len(objects.files)
		objects.afterPut = func() { do("PUT", capture(1), winner, first, nil, 200) }
		do("PUT", capture(0), evidenceJPEG(t, color.White), first, nil, 409)
		accepted := read(path, first)
		if len(objects.files) != before+1 || len(accepted.Evidence) != 1 {
			t.Fatal("lost or duplicated a concurrent capture")
		}
		if result := do("GET", "/api/v1/media/"+accepted.Evidence[0].MediaID, nil, first, nil, 200); !bytes.Equal(result.Body.Bytes(), winner) {
			t.Fatal("lost winning evidence")
		}
	}
	original := schedule("mateo@example.test")
	complete(original, first, 10)
	selectJob := func(path string) {
		do("PUT", path+"/reference", map[string]any{"positions": []string{"Stand by the door.", "Stand beside the pool."}}, manager, nil, 200)
	}
	selectJob(original)
	repeat := schedule("lucia@example.test")
	work := read(repeat, next)
	if work.Reference == nil || len(work.Reference.Examples) != 2 || work.Reference.Positions[0] != "Stand by the door." {
		t.Fatalf("missing reference: %+v", work)
	}
	if read(repeat, owner).Reference != nil {
		t.Fatal("owner received a worker guide")
	}
	do("GET", original, nil, next, nil, 404)
	for _, example := range work.Reference.Examples {
		do("GET", "/api/v1/media/"+example.MediaID, nil, next, nil, 404)
		url := repeat + "/reference/" + example.MediaID
		do("GET", url, nil, owner, nil, 404)
		out := do("GET", url, nil, next, nil, 200)
		if example.Kind == "photo" && !bytes.Equal(out.Body.Bytes(), evidenceJPEG(t, color.Black)) {
			t.Fatal("expected matching photo")
		}
	}
	complete(repeat, next, 20)
	if !read(original, manager).Reference.IsSource || read(repeat, next).Reference.IsSource {
		t.Fatal("completion replaced the reference")
	}
	selectJob(repeat)
	if !read(repeat, manager).Reference.IsSource || read(original, first).Reference.IsSource {
		t.Fatal("manager replacement failed")
	}
	for _, example := range work.Reference.Examples {
		do("GET", repeat+"/reference/"+example.MediaID, nil, next, nil, 404)
	}
}
