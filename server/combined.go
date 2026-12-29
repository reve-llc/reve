package main

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

type workspaceProfile struct {
	ID            string   `json:"id"`
	Role          string   `json:"role"`
	Properties    []string `json:"properties"`
	Jobs          []string `json:"jobs"`
	Conversations []string `json:"conversations"`
	Spending      []string `json:"spending"`
	Income        []string `json:"income"`
	Permissions   []string `json:"permissions"`
}

type workspaceAccess struct {
	Login       string              `json:"loginId"`
	Profiles    []workspaceProfile  `json:"profiles"`
	Sections    []string            `json:"sections"`
	Favorites   []string            `json:"favorites"`
	Permissions []string            `json:"permissions"`
	Properties  map[string][]string `json:"properties"`
}

var roleSections = map[string][]string{
	"worker":    {"jobs", "claims", "chat", "inspections", "stock"},
	"inspector": {"inspections", "findings", "chat"},
	"owner":     {"properties", "finance", "spending", "jobs", "chat", "inspections", "notifications", "bookings"},
	"manager":   {"jobs", "properties", "finance", "chat", "spending", "inspections", "invitations", "profiles", "templates", "bookings", "guest-inbox", "guest-reviews", "guest-cases", "booking-accounting", "stock"},
}
var rolePermissions = map[string][]string{
	"worker":    {"work.assigned", "claims.submit", "corrections.submit"},
	"inspector": {"inspections.review"},
	"owner":     {"statements.read", "spending.decide", "agreements.confirm", "notifications.manage"},
	"manager":   {"jobs.manage", "inspections.assign", "spending.request", "receipts.review", "finance.manage", "bookings.manage", "invitations.manage"},
}

// Resolve a linked actor for one request. Never change the session profile or
// use an account-wide union of memberships as an authorization predicate.
func (a *app) bindWorkspace(r *http.Request, u *user) error {
	id := r.Header.Get("X-Reve-Context")
	if id == "" && (r.Method == "GET" || r.Method == "HEAD") {
		id = r.URL.Query().Get("workspaceProfile")
	}
	if id == "" {
		return nil
	}
	if !validID(id) || strings.Contains(r.Pattern, "/session") {
		return pgx.ErrNoRows
	}
	return a.db.QueryRow(r.Context(), `SELECT id,role FROM users u
 WHERE id=$1 AND coalesce(login_id,id)=$2
 AND EXISTS(SELECT FROM property_members WHERE user_id=u.id)`, id, u.loginID).Scan(&u.ID, &u.Role)
}

const workspaceMembers = ` FROM users u WHERE coalesce(u.login_id,u.id)=$1 AND EXISTS(SELECT FROM property_members WHERE user_id=u.id)
 ORDER BY (u.id=$1) DESC,u.role`

func (a *app) access(ctx context.Context, u user) (workspaceAccess, error) {
	out := workspaceAccess{Login: u.loginID, Profiles: []workspaceProfile{}, Sections: []string{}, Permissions: []string{}, Properties: map[string][]string{}}
	rows, err := a.db.Query(ctx, `SELECT u.id,u.role,
 ARRAY(SELECT m.property_id::text FROM property_members m WHERE m.user_id=u.id ORDER BY 1),
 ARRAY(SELECT j.id::text FROM jobs j JOIN property_members m ON m.property_id=j.property_id
   WHERE m.user_id=u.id AND j.withdrawn_at IS NULL AND (u.role IN ('manager','owner') OR (u.role='worker' AND j.worker_id=u.id)) ORDER BY 1),
 ARRAY(SELECT c.id::text FROM conversations c JOIN property_members m ON m.property_id=c.property_id
   LEFT JOIN jobs j ON j.id=c.job_id WHERE m.user_id=u.id AND
   (u.role='manager' OR u.role='owner' AND c.job_id IS NULL OR u.role='worker' AND j.worker_id=u.id AND j.withdrawn_at IS NULL) ORDER BY 1),
 ARRAY(SELECT s.id::text FROM spending_requests s JOIN property_members m ON m.property_id=s.property_id
   WHERE m.user_id=u.id AND (u.role='manager' OR u.role='owner' AND (s.charge_terms IS NULL
     OR EXISTS(SELECT FROM finance_terms a WHERE a.id=s.charge_terms AND a.owner_id=u.id))) ORDER BY 1),
 ARRAY(SELECT r.id::text FROM income_receipts r JOIN property_members m ON m.property_id=r.property_id
   WHERE m.user_id=u.id AND u.role IN ('manager','owner') ORDER BY 1)
`+workspaceMembers, u.loginID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var p workspaceProfile
		if err := rows.Scan(&p.ID, &p.Role, &p.Properties, &p.Jobs, &p.Conversations, &p.Spending, &p.Income); err != nil {
			return out, err
		}
		p.Permissions = rolePermissions[p.Role]
		for _, prop := range p.Properties {
			out.Properties[prop] = append(out.Properties[prop], p.ID)
		}
		for _, perm := range p.Permissions {
			if !slices.Contains(out.Permissions, perm) {
				out.Permissions = append(out.Permissions, perm)
			}
		}
		out.Profiles = append(out.Profiles, p)
		for _, s := range roleSections[p.Role] {
			if !slices.Contains(out.Sections, s) {
				out.Sections = append(out.Sections, s)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	err = a.db.QueryRow(ctx, `SELECT sections FROM workspace_favorites WHERE login_id=$1`, u.loginID).Scan(&out.Favorites)
	if errors.Is(err, pgx.ErrNoRows) {
		out.Favorites = out.Sections[:min(3, len(out.Sections))]
		err = nil
	}
	out.Favorites = slices.DeleteFunc(out.Favorites, func(s string) bool { return !slices.Contains(out.Sections, s) })
	return out, err
}

func (a *app) workspace(w http.ResponseWriter, r *http.Request, u user) {
	access, err := a.access(r.Context(), u)
	if err != nil {
		serverError(w, err)
		return
	}
	if r.Method == "PUT" {
		var input struct {
			Favorites []string `json:"favorites"`
		}
		if !readJSON(w, r, &input) {
			return
		}
		if input.Favorites == nil || len(input.Favorites) > 3 {
			writeError(w, 400, "Choose up to three favorites.")
			return
		}
		for i, s := range input.Favorites {
			if !slices.Contains(access.Sections, s) || slices.Contains(input.Favorites[:i], s) {
				writeError(w, 400, "Choose distinct available sections.")
				return
			}
		}
		_, err = a.db.Exec(r.Context(), `INSERT INTO workspace_favorites(login_id,sections) VALUES($1,$2)
 ON CONFLICT(login_id) DO UPDATE SET sections=excluded.sections`, u.loginID, input.Favorites)
		access.Favorites = input.Favorites
	}
	writeRecord(w, access, err)
}

type recordProfile struct {
	ID   string
	Role string
}

// Reuse the single-profile projections, including private fields and amount
// calculations. Prefer assigned work, the owner's decision, and Admin detail.
func combinedRows[T any](ctx context.Context, db jobQueryer, profiles []recordProfile, roles []string, query string, id func(T) string, merge func(*T, T)) ([]T, error) {
	seen := map[string]int{}
	out := []T{}
	for _, role := range roles {
		for _, p := range profiles {
			if p.Role != role {
				continue
			}
			rows, err := db.Query(ctx, query, p.ID, p.Role)
			items, err := collect(rows, err, pgx.RowToStructByName[T])
			if err != nil {
				return nil, err
			}
			for _, item := range items {
				key := id(item)
				if index, ok := seen[key]; ok {
					if merge != nil {
						merge(&out[index], item)
					}
				} else {
					seen[key] = len(out)
					out = append(out, item)
				}
			}
		}
	}
	return out, nil
}

func (a *app) workspaceRecords(w http.ResponseWriter, r *http.Request, u user) {
	ctx := r.Context()
	// List queries enforce their own per-profile visibility. They only need
	// member IDs and roles, not navigation favorites or every visible record ID.
	rows, err := a.db.Query(ctx, `SELECT u.id,u.role`+workspaceMembers, u.loginID)
	profiles, err := collect(rows, err, pgx.RowToStructByName[recordProfile])
	if err != nil {
		serverError(w, err)
		return
	}
	var result any
	switch r.PathValue("kind") {
	case "jobs":
		result, err = combinedRows(ctx, a.db, profiles, []string{"worker", "manager", "owner"}, jobQuery+" ORDER BY p.name,j.title,j.id", func(x job) string { return x.ID }, func(selected *job, other job) {
			// Keep the assigned Worker projection and include counts only from a visible Admin row.
			selected.OpenClaims = max(selected.OpenClaims, other.OpenClaims)
		})
	case "properties":
		result, err = combinedRows(ctx, a.db, profiles, []string{"manager", "owner"}, `SELECT p.id,p.name,p.access_instructions FROM properties p WHERE `+propertyVisible+" ORDER BY p.name,p.id", func(x property) string { return x.ID }, nil)
	case "conversations":
		var threads []conversation
		threads, err = combinedRows(ctx, a.db, profiles, []string{"worker", "manager", "owner"}, conversationQuery, func(x conversation) string { return x.ID }, nil)
		slices.SortFunc(threads, func(a, b conversation) int {
			return cmp.Or(cmp.Compare(b.LatestSequence, a.LatestSequence), cmp.Compare(a.PropertyName, b.PropertyName),
				cmp.Compare(a.Subject, b.Subject), cmp.Compare(a.ID, b.ID))
		})
		result = threads
	case "spending-requests":
		var requests []spendingRequest
		requests, err = combinedRows(ctx, a.db, profiles, []string{"owner", "manager"}, spendingQuery, func(x spendingRequest) string { return x.ID }, nil)
		slices.SortFunc(requests, func(a, b spendingRequest) int {
			if (a.Status == "pending") != (b.Status == "pending") {
				if a.Status == "pending" {
					return -1
				}
				return 1
			}
			// The first event is always submission, even after a decision.
			return cmp.Or(b.History[0].At.Compare(a.History[0].At), cmp.Compare(a.ID, b.ID))
		})
		result = requests
	default:
		missing(w)
		return
	}
	writeRecord(w, result, err)
}
