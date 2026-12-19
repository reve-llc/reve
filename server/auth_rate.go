package main

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

type authBudget struct {
	bucket string
	limit  int
	window time.Duration
}

// Consume the shared budget first so even new identifiers cannot cause unbounded writes.
func (a *app) allowAuthAttempts(w http.ResponseWriter, r *http.Request, budgets ...authBudget) bool {
	ctx := r.Context()
	for index, budget := range budgets {
		seconds := int(budget.window / time.Second)
		var attempts int
		err := a.db.QueryRow(ctx, `
			INSERT INTO auth_rate_limits (bucket, attempts, expires_at)
			VALUES ($1, 1, statement_timestamp() + make_interval(secs => $3::integer))
			ON CONFLICT (bucket) DO UPDATE
			SET attempts = CASE WHEN auth_rate_limits.expires_at <= statement_timestamp() THEN 1 ELSE auth_rate_limits.attempts + 1 END,
			    expires_at = CASE WHEN auth_rate_limits.expires_at <= statement_timestamp() THEN EXCLUDED.expires_at ELSE auth_rate_limits.expires_at END
			WHERE auth_rate_limits.expires_at <= statement_timestamp() OR auth_rate_limits.attempts < $2
			RETURNING attempts`, budget.bucket, budget.limit, seconds).Scan(&attempts)
		if errors.Is(err, pgx.ErrNoRows) {
			w.Header().Set("Retry-After", strconv.Itoa(seconds))
			writeError(w, http.StatusTooManyRequests, "Too many attempts. Wait a few minutes and try again.")
			return false
		}
		if err != nil {
			serverError(w, err)
			return false
		}
		if index == 0 && attempts == 1 {
			// Prune only when a shared window opens. The indexed delete also clears unused account buckets.
			if _, err := a.db.Exec(ctx, `DELETE FROM auth_rate_limits WHERE expires_at <= statement_timestamp()`); err != nil {
				serverError(w, err)
				return false
			}
		}
	}
	return true
}
