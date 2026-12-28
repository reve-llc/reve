package main

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// Interleave a second request between a successful write and final acceptance.
type interleavedStore struct {
	*testStore
	afterPut func()
}

func (s *interleavedStore) put(ctx context.Context, key, contentType string, body io.ReadSeeker, length int64) error {
	if err := s.testStore.put(ctx, key, contentType, body, length); err != nil {
		return err
	}
	if run := s.afterPut; run != nil {
		s.afterPut = nil
		run()
	}
	return nil
}

// Release the lock after the second transaction starts. If it finishes
// early, still check the outcome so the test catches a missed update.
func commitWhileWaiting(t *testing.T, tx pgx.Tx, result <-chan error) {
	t.Helper()
	ctx := t.Context()
	deadline := time.Now().Add(8 * time.Second)
	for {
		var waiting bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pg_locks
			WHERE NOT granted AND pg_backend_pid()=ANY(pg_blocking_pids(pid)))`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting || len(result) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("concurrent transaction did not wait for the row lock")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentDefaultEnrollment(t *testing.T) {
	db := workspaceTestDatabase(t)
	ctx := t.Context()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := seed(ctx, db, token()); err != nil {
		t.Fatal(err)
	}
	var manager, property string
	if err := db.QueryRow(ctx, `SELECT id FROM users WHERE email='manager@example.test'`).Scan(&manager); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO properties(name,access_instructions) VALUES('New property','Front desk') RETURNING id`).Scan(&property); err != nil {
		t.Fatal(err)
	}
	save, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer save.Rollback(ctx)
	if err := lockSchedule(ctx, save, manager); err != nil {
		t.Fatal(err)
	}
	if _, err := save.Exec(ctx, `INSERT INTO job_profiles(manager_id,name,zone,rules) VALUES($1,'Default','UTC','[]')`, manager); err != nil {
		t.Fatal(err)
	}
	enrolled := make(chan error, 1)
	go func() {
		_, err := db.Exec(ctx, `INSERT INTO property_members(property_id,user_id) VALUES($1,$2)`, property, manager)
		enrolled <- err
	}()
	commitWhileWaiting(t, save, enrolled)
	var id string
	if err := db.QueryRow(ctx, `SELECT property_id FROM property_automation WHERE manager_id=$1 AND property_id=$2`, manager, property).Scan(&id); err != nil {
		t.Fatal(err)
	}
}
