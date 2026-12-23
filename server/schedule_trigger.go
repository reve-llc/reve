package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

const schedulePath = "/internal/schedule"

type scheduleTrigger struct {
	subject  string
	verifier *oidc.IDTokenVerifier
}

func configuredScheduleTrigger(ctx context.Context) (*scheduleTrigger, error) {
	subject := strings.TrimSpace(os.Getenv("REVE_SCHEDULER_SUBJECT"))
	audience := strings.TrimSpace(os.Getenv("REVE_SCHEDULER_AUDIENCE"))
	if subject == "" && audience == "" {
		return nil, nil
	}
	if subject == "" || audience == "" {
		return nil, errors.New("set REVE_SCHEDULER_SUBJECT and REVE_SCHEDULER_AUDIENCE together")
	}
	client := &http.Client{Timeout: 10 * time.Second}
	keys := oidc.NewRemoteKeySet(oidc.ClientContext(ctx, client), "https://www.googleapis.com/oauth2/v3/certs")
	return &scheduleTrigger{subject, oidc.NewVerifier(googleIssuer, keys, &oidc.Config{ClientID: audience})}, nil
}

func (a *app) triggerSchedule(w http.ResponseWriter, r *http.Request) {
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || raw == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	// The public workspace accepts anonymous traffic. Only the dedicated
	// scheduler service account may request a sweep, even with a valid Google ID.
	id, err := a.scheduler.verifier.Verify(r.Context(), raw)
	if err != nil || id.Subject != a.scheduler.subject || len(id.Audience) != 1 {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	if err := runSchedules(ctx, a.db, time.Now().UTC()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
