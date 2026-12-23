package main

import (
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func TestScheduleTriggerConfiguration(t *testing.T) {
	t.Setenv("REVE_SCHEDULER_SUBJECT", "")
	t.Setenv("REVE_SCHEDULER_AUDIENCE", "")
	trigger, err := configuredScheduleTrigger(t.Context())
	if err != nil || trigger != nil {
		t.Fatal("empty configuration must disable the trigger")
	}
	workspaceTestRequester(t, (&app{}).handler())("POST", schedulePath, nil, "", nil, 404)
	t.Setenv("REVE_SCHEDULER_SUBJECT", "12345")
	if _, err := configuredScheduleTrigger(t.Context()); err == nil {
		t.Fatal("accepted a missing audience")
	}
	t.Setenv("REVE_SCHEDULER_AUDIENCE", "https://reve.test/internal/schedule")
	if trigger, err := configuredScheduleTrigger(t.Context()); err != nil || trigger == nil {
		t.Fatalf("complete configuration: %v", err)
	}
}

func TestScheduleTrigger(t *testing.T) {
	ctx := t.Context()
	db := workspaceTestDatabase(t)
	google, grants := fakeGoogle(t)
	do := workspaceTestRequester(t, (&app{db: db, scheduler: &scheduleTrigger{"12345", google.verifier}}).handler())
	signed := func(subject, audience string, expiry time.Time) string {
		t.Helper()
		grants.Store("trigger", googleTestGrant{oauth2.S256ChallengeFromVerifier("fixture"), map[string]any{
			"sub": subject, "iss": googleIssuer, "aud": audience, "exp": expiry.Unix(),
		}})
		tokens, err := google.oauth.Exchange(ctx, "trigger", oauth2.VerifierOption("fixture"))
		if err != nil {
			t.Fatal(err)
		}
		return tokens.Extra("id_token").(string)
	}
	future := time.Now().Add(time.Hour)
	for _, key := range []string{"", "workspace-session", signed("wrong", "reve-test", future), signed("12345", "wrong", future), signed("12345", "reve-test", time.Now().Add(-time.Hour))} {
		do("POST", schedulePath, nil, key, nil, 401)
	}
	valid := signed("12345", "reve-test", future)
	do("GET", schedulePath, nil, valid, nil, 405)
	// A failed sweep must be visible to Cloud Scheduler.
	do("POST", schedulePath, nil, valid, nil, 500)
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	do("POST", schedulePath, nil, valid, nil, 204)
	do("POST", schedulePath, nil, valid, nil, 204)
}
