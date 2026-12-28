package main

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

type caseSource struct {
	Kind      string `json:"kind"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Revision  int64  `json:"revision"`
	Job       string `json:"job,omitempty"`
	File      bool   `json:"file"`
	Shareable bool   `json:"shareable"`
	Linked    bool   `json:"linked"`
	Guest     bool   `json:"guest"`
	Owner     bool   `json:"owner"`
}

func (s caseSource) shared(audience string) bool {
	return audience == "guest" && s.Guest || audience == "owner" && s.Owner
}

func recordThread(ctx context.Context, tx pgx.Tx, k guestCase, p bookingPolicy) (string, error) {
	if k.ThreadID == "" {
		return "", nil
	}
	t, err := p.caseThread(ctx, tx, k.ThreadID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if t.Ambiguous || t.ConnectionID != p.connection || t.UnitID != k.UnitID || (k.StayID != "" && t.StayID != k.StayID) {
		return "", nil
	}
	return t.ID, nil
}

// Resolve current access from the source for every operation. The case
// contains only IDs. Never expose internal chat, bank imports or evidence
// selected from another guest's thread.
func caseSources(ctx context.Context, tx pgx.Tx, k guestCase, p bookingPolicy, thread string) ([]caseSource, error) {
	var messages []string
	var methods []b.ConnectionMethod
	if p.service != nil && thread != "" {
		list, err := productionGuests(ctx, tx, p.admin, thread, "")
		if err != nil {
			return nil, err
		}
		if len(list) != 1 || list[0].mapping != k.Mapping {
			return nil, pgx.ErrNoRows
		}
		messages, methods = list[0].MessageIDs, list[0].methods(true)
	}
	rows, err := tx.Query(ctx, `WITH work AS (
		SELECT id,title FROM jobs WHERE property_id=$1 AND withdrawn_at IS NULL
	), sources(kind,id,name,revision,job,file,shareable) AS (
		SELECT 'message',m.id,m.sent_at::text||' · '||left(m.body,80),m.revision,NULL::uuid,false,false
			FROM guest_messages m WHERE m.thread_id=nullif($2,'')::uuid AND ($5 OR m.id=ANY($6::uuid[]))
		UNION ALL SELECT 'attachment',f.id,m.external_id||' · '||f.media_type,m.revision,NULL,true,false
			FROM guest_files f JOIN guest_messages m ON m.id=f.message_id WHERE m.thread_id=nullif($2,'')::uuid AND ($5 OR m.id=ANY($6::uuid[])
            AND EXISTS(SELECT FROM guest_file_sources x WHERE x.file_id=f.id AND x.source=ANY($7::text[])))
		UNION ALL SELECT 'job',j.id,j.title,coalesce(v.version,1),j.id,false,false
			FROM work j LEFT JOIN job_plans a ON a.job_id=j.id LEFT JOIN checklist_versions v ON v.id=a.checklist_version_id
		UNION ALL SELECT 'inspection',e.operation,j.title||' · '||e.action||' · '||e.created_at::text,1,j.id,
			coalesce(octet_length(e.photo)>0,false),coalesce(octet_length(e.photo)>0,false) AND e.action IN ('passed','returned','corrected')
			FROM inspection_events e JOIN inspections i ON i.id=e.inspection JOIN work j ON j.id=i.job_id
		UNION ALL SELECT 'worker_claim',c.id,j.title||' · '||c.kind||' · '||coalesce(c.resolution,'open'),1,j.id,false,false
			FROM worker_claims c JOIN work j ON j.id=c.job_id WHERE c.property_id=$1
		UNION ALL SELECT 'media',m.id,coalesce(j.title,'Property')||' · '||m.content_type,1,m.job_id,true,
			m.private_to_worker IS NULL AND m.content_type LIKE 'image/%'
			FROM media m LEFT JOIN work j ON j.id=m.job_id WHERE m.property_id=$1 AND (m.job_id IS NULL OR j.id IS NOT NULL)
			AND NOT EXISTS(SELECT FROM worker_reimbursements r WHERE r.receipt_media_id=m.id)
		UNION ALL SELECT 'worker_receipt',r.receipt_media_id,j.title||' · '||s.currency||' '||r.amount,1,j.id,true,false
			FROM worker_reimbursements r JOIN spending_requests s ON s.id=r.authorization_id JOIN work j ON j.id=s.job_id
			WHERE r.property_id=$1 AND s.property_id=$1
		UNION ALL SELECT 'spending',s.id,s.category||' · '||s.currency||' '||s.amount||' · '||coalesce(d.decision,'pending'),
			CASE WHEN d.decision IS NULL THEN 1 ELSE 2 END,s.job_id,false,false
			FROM spending_requests s LEFT JOIN spending_decisions d ON d.request_id=s.id WHERE s.property_id=$1
		UNION ALL SELECT 'receipt',r.id,v.reference||' · '||v.currency||' '||v.amount,v.version,NULL,false,false
			FROM income_receipts r CROSS JOIN LATERAL (SELECT * FROM income_receipt_revisions WHERE receipt_id=r.id ORDER BY version DESC LIMIT 1) v
			WHERE r.property_id=$1
		UNION ALL SELECT 'journal',j.id,i.reference||' · '||j.category||' · '||i.currency||' '||j.bank||' minor units',1,NULL,false,false
			FROM finance_journal j JOIN finance_items i ON i.id=j.item WHERE j.property_id=$1 AND i.manager=$3
	)
	SELECT s.kind,s.id,s.name,s.revision,coalesce(s.job::text,''),s.file,s.shareable,l.source_id IS NOT NULL,
		coalesce((SELECT r.action='share' FROM guest_case_records r WHERE r.case_id=$4 AND r.kind=s.kind AND r.source_id=s.id
			AND r.audience='guest' ORDER BY revision DESC LIMIT 1),false),
		coalesce((SELECT r.action='share' FROM guest_case_records r WHERE r.case_id=$4 AND r.kind=s.kind AND r.source_id=s.id
			AND r.audience='owner' ORDER BY revision DESC LIMIT 1),false)
	FROM sources s LEFT JOIN guest_case_links l ON l.case_id=$4 AND l.kind=s.kind AND l.source_id=s.id
	ORDER BY s.kind,s.name,s.id`, k.PropertyID, thread, p.admin, k.ID, p.service == nil, messages, methods)
	return collect(rows, err, pgx.RowToStructByPos[caseSource])
}

type sharedCasePhoto struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

type caseFile struct {
	key, media string
	data       []byte
}

func (f caseFile) serve(a *app, w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", `attachment; filename="case-evidence"`)
	if f.key != "" {
		a.serveMedia(w, r, f.key, f.media)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Write(f.data)
}

func (f *caseFile) read(ctx context.Context, tx pgx.Tx, k guestCase, s caseSource) error {
	if !s.File || !s.Linked {
		return pgx.ErrNoRows
	}
	switch s.Kind {
	case "media", "worker_receipt":
		return tx.QueryRow(ctx, `SELECT object_key,content_type FROM media WHERE id=$1 AND property_id=$2`, s.ID, k.PropertyID).Scan(&f.key, &f.media)
	case "inspection":
		return tx.QueryRow(ctx, `SELECT e.photo FROM inspection_events e JOIN inspections i ON i.id=e.inspection JOIN jobs j ON j.id=i.job_id
			WHERE e.operation=$1 AND j.property_id=$2 AND j.withdrawn_at IS NULL AND octet_length(e.photo)>0`, s.ID, k.PropertyID).Scan(&f.data)
	case "attachment":
		var source string
		err := tx.QueryRow(ctx, `SELECT f.source,f.content FROM guest_files f JOIN guest_messages m ON m.id=f.message_id
			JOIN guest_threads t ON t.id=m.thread_id WHERE f.id=$1 AND m.thread_id=$2 AND t.retain_until>clock_timestamp() AND NOT t.purged`, s.ID, k.ThreadID).Scan(&source, &f.data)
		if err != nil || source == "reply" || k.Mapping != "" || source == "direct" && k.Channel == "direct" && k.Production {
			return err
		}
		return requireBookingMethod(ctx, tx, k.ConnectionID, b.ConnectionMethod(source), b.OpAttachment)
	}
	return pgx.ErrNoRows
}

// My trips exposes only guest complaints for the exact stay on this thread.
func (k guestCase) canShareWithGuest(p bookingPolicy, thread string) bool {
	return thread != "" && (!p.direct() || k.Kind == "guest" && k.StayID != "")
}

// verifiedThread is the authenticated guest's thread from the calling
// service, never a request parameter. Shared views contain only file IDs.
func sharedCasePhotos(ctx context.Context, tx pgx.Tx, k guestCase, p bookingPolicy, audience, verifiedThread string) ([]sharedCasePhoto, error) {
	if audience == "guest" {
		thread, err := recordThread(ctx, tx, k, p)
		if err != nil {
			return nil, err
		}
		if !k.canShareWithGuest(p, thread) || thread != verifiedThread {
			return nil, pgx.ErrNoRows
		}
	} else if audience != "owner" {
		return nil, pgx.ErrNoRows
	}
	sources, err := caseSources(ctx, tx, k, p, "")
	if err != nil {
		return nil, err
	}
	photos := []sharedCasePhoto{}
	for _, s := range sources {
		if s.Linked && s.File && s.Shareable && s.shared(audience) {
			photos = append(photos, sharedCasePhoto{s.Kind, s.ID})
		}
	}
	return photos, nil
}

func (a *app) caseRecords(w http.ResponseWriter, r *http.Request, u user) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, kind, file := r.PathValue("id"), r.PathValue("kind"), r.PathValue("file")
	if !validID(id) || file != "" && !validID(file) {
		missing(w)
		return
	}
	if file == "" && r.Header.Get("X-Reve-Profile") != u.ID {
		writeError(w, 409, "Reload your current workspace.")
		return
	}
	var in caseRecordCommand
	post := r.Method == http.MethodPost
	if post && !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	var result any
	var content caseFile
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		admin := u.ID
		var audience string
		switch r.PathValue("view") {
		case "records":
			if u.Role != "manager" {
				return pgx.ErrNoRows
			}
		case "preview":
			if u.Role != "manager" || post {
				return pgx.ErrNoRows
			}
			audience = "guest"
		case "shared":
			if u.Role != "owner" || post {
				return pgx.ErrNoRows
			}
			audience = "owner"
			if err := tx.QueryRow(ctx, `SELECT c.created_by FROM guest_cases c JOIN property_members m ON m.property_id=c.property_id
				WHERE c.id=$1 AND m.user_id=$2 FOR KEY SHARE OF m`, id, u.ID).Scan(&admin); err != nil {
				return err
			}
		default:
			return pgx.ErrNoRows
		}
		k, p, err := loadGuestCase(ctx, tx, admin, id)
		if err != nil {
			return err
		}
		if audience != "" {
			photos, err := sharedCasePhotos(ctx, tx, k, p, audience, k.ThreadID)
			if err != nil {
				return err
			}
			if file == "" {
				result = photos
				return nil
			}
			for _, photo := range photos {
				if photo.Kind == kind && photo.ID == file {
					return content.read(ctx, tx, k, caseSource{Kind: kind, ID: file, File: true, Linked: true})
				}
			}
			return pgx.ErrNoRows
		}
		if post {
			if err = in.apply(ctx, tx, k, p, u); err != nil {
				return err
			}
		}
		var v caseRecordView
		if err = v.load(ctx, tx, k, p); err != nil {
			return err
		}
		if file != "" {
			for _, source := range v.Sources {
				if source.ID == file && source.Kind == kind {
					return content.read(ctx, tx, k, source)
				}
			}
			return pgx.ErrNoRows
		}
		result = v
		return nil
	})
	var denied *b.CapabilityError
	if errors.As(err, &denied) {
		err = workConflict("Restore the source attachment permission in Booking accounts.")
	}
	if err == nil && file != "" {
		content.serve(a, w, r)
		return
	}
	writeRecord(w, result, err)
}
