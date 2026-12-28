package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const maxEvidenceBytes = 32 << 20

type evidenceUpload struct {
	input       operationInput
	kind        string
	contentType string
	file        *os.File
	length      int64
	fingerprint [32]byte
}

func (a *app) uploadJobEvidence(w http.ResponseWriter, r *http.Request, account user) {
	job, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	job = strings.ToLower(job)
	if account.Role != "worker" {
		writeError(w, http.StatusForbidden, "Only assigned workers can add checklist evidence.")
		return
	}
	operationID := strings.ToLower(r.PathValue("operation"))
	attempt, attemptErr := strconv.Atoi(r.URL.Query().Get("attempt"))
	step, stepErr := strconv.Atoi(r.URL.Query().Get("step"))
	if !validID(operationID) || attemptErr != nil || attempt <= 0 || stepErr != nil || step < 0 {
		writeError(w, http.StatusBadRequest, "Choose the checklist attempt and step for this evidence.")
		return
	}
	ctx := r.Context()
	var authorized int
	err := a.db.QueryRow(ctx, `SELECT 1 FROM jobs j JOIN properties p ON p.id=j.property_id
		JOIN job_plans plan ON plan.job_id=j.id WHERE `+jobVisible+` AND j.id=$3`, account.ID, account.Role, job).
		Scan(&authorized)
	if err != nil {
		a.respondWork(w, r, account, job, err)
		return
	}
	if a.objects == nil {
		writeError(w, http.StatusServiceUnavailable, "Evidence storage is unavailable. Try again later.")
		return
	}

	advance := r.URL.Query().Get("advance") == "true"
	input := operationInput{ID: operationID, Attempt: attempt, Kind: "evidence", Step: &step}
	// Slow mobile uploads get a bounded longer body deadline after authorization.
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(2 * time.Minute))
	upload, err := readEvidence(w, r, input)
	if err != nil {
		a.respondWork(w, r, account, job, err)
		return
	}
	defer func() {
		upload.file.Close()
		os.Remove(upload.file.Name())
	}()

	// A retry must preserve whether saving the capture also finishes the step.
	if advance {
		upload.fingerprint = sha256.Sum256(append(upload.fingerprint[:], 1))
	}
	operation, err := a.reserveEvidence(ctx, account, job, upload)
	if err != nil || operation.accepted {
		a.respondWork(w, r, account, job, err)
		return
	}

	// All concurrent retries of this reservation have the same fingerprint and
	// write the same bytes. A storage write without final DB acceptance is private
	// and addressed again on retry instead of becoming a second evidence object.
	key := fmt.Sprintf("evidence/%s/%s/%s", job, account.ID, operationID)
	storeContext, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if err := a.objects.put(storeContext, key, upload.contentType, upload.file, upload.length); err != nil {
		a.respondWork(w, r, account, job, err)
		return
	}

	var superseded bool
	err = pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		target, err := lockWorkTarget(ctx, tx, account, job)
		if err != nil {
			return err
		}
		current, err := reserveWorkOperation(ctx, tx, account.ID, job, input, &upload.kind, upload.fingerprint[:])
		if err != nil || current.accepted {
			return err
		}
		if err := validateEvidenceTarget(ctx, tx, job, target, upload); err != nil {
			superseded = target.work.Attempt > input.Attempt || target.work.CompletedSteps > step || errors.Is(err, errStepCaptured)
			return err
		}
		var mediaID string
		if err := tx.QueryRow(ctx, `INSERT INTO media(property_id,job_id,object_key,content_type)
			VALUES ($1,$2,$3,$4) RETURNING id`, target.propertyID, job, key, upload.contentType).Scan(&mediaID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO job_work_evidence(operation_id,media_id) VALUES ($1,$2)`, operation.id, mediaID); err != nil {
			return err
		}
		if err := acceptWorkOperation(ctx, tx, operation.id); err != nil {
			return err
		}
		if !advance || target.task {
			return nil
		}
		input.Kind = "step"
		if err := applyWorkAction(ctx, tx, job, &target, input); err != nil {
			return err
		}
		return saveWork(ctx, tx, job, target)
	})
	if superseded {
		a.discardSupersededUpload(ctx, key)
	}
	a.respondWork(w, r, account, job, err)
}

func (a *app) reserveEvidence(ctx context.Context, account user, job string, upload evidenceUpload) (workOperation, error) {
	var operation workOperation
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		target, err := lockWorkTarget(ctx, tx, account, job)
		if err != nil {
			return err
		}
		operation, err = reserveWorkOperation(ctx, tx, account.ID, job, upload.input, &upload.kind, upload.fingerprint[:])
		if err != nil || operation.accepted {
			return err
		}
		return validateEvidenceTarget(ctx, tx, job, target, upload)
	})
	return operation, err
}

var errStepCaptured = workConflict("This step already has a capture. Refresh the job.")

func validateEvidenceTarget(ctx context.Context, tx pgx.Tx, job string, target workTarget, upload evidenceUpload) error {
	input := upload.input
	if target.work.Attempt != input.Attempt {
		return workConflict("The manager requested rework. Open the updated checklist.")
	}
	step, err := currentWorkStep(target, *input.Step)
	if err != nil || target.task {
		return err
	}
	if len(step.RequiredEvidence) != 1 || upload.kind != step.RequiredEvidence[0] {
		return workConflict("Capture only the media type shown for this step.")
	}
	// Recheck under the job lock after storage. Concurrent different operations
	// must not both become visible. Identical retries were handled earlier.
	accepted, err := hasCapture(ctx, tx, job, input.Attempt, *input.Step, upload.kind)
	if accepted {
		return errStepCaptured
	}
	return err
}

func readEvidence(w http.ResponseWriter, r *http.Request, input operationInput) (evidenceUpload, error) {
	badMedia := &workFault{http.StatusUnsupportedMediaType, "Attach a JPEG or PNG photo, or an MP4 or WebM video."}
	tooLarge := &workFault{http.StatusRequestEntityTooLarge, "Evidence is limited to 32 MiB per file."}
	if r.ContentLength > maxEvidenceBytes {
		return evidenceUpload{}, tooLarge
	}
	file, err := os.CreateTemp("", "reve-evidence-*")
	if err != nil {
		return evidenceUpload{}, err
	}
	keep := false
	defer func() {
		if !keep {
			file.Close()
			os.Remove(file.Name())
		}
	}()
	defer r.Body.Close()
	hash := sha256.New()
	length, err := io.Copy(io.MultiWriter(file, hash), http.MaxBytesReader(w, r.Body, maxEvidenceBytes))
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			return evidenceUpload{}, tooLarge
		}
		return evidenceUpload{}, err
	}

	var header [512]byte
	n, err := file.ReadAt(header[:], 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return evidenceUpload{}, err
	}
	contentType := http.DetectContentType(header[:n])
	var kind string
	switch contentType {
	case "image/jpeg", "image/png":
		kind = "photo"
		size, _, err := image.DecodeConfig(io.NewSectionReader(file, 0, length))
		if err != nil || size.Width <= 0 || size.Height <= 0 || int64(size.Width)*int64(size.Height) > 100_000_000 {
			return evidenceUpload{}, badMedia
		}
	case "video/mp4", "video/webm":
		kind = "video"
	default:
		return evidenceUpload{}, badMedia
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return evidenceUpload{}, err
	}
	fields, _ := json.Marshal(input)
	fingerprint := sha256.Sum256(append(hash.Sum(nil), fields...))
	keep = true
	return evidenceUpload{input, kind, contentType, file, length, fingerprint}, nil
}
