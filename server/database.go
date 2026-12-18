package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

//go:embed migrations/*.sql
var migrations embed.FS

func migrate(ctx context.Context, db *pgxpool.Pool) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(724381191)`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
			version text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
			return err
		}
		scripts, err := fs.Glob(migrations, "migrations/*.sql")
		if err != nil {
			return err
		}
		for _, script := range scripts {
			var applied bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM schema_migrations WHERE version = $1)`, script).Scan(&applied); err != nil {
				return err
			}
			if applied {
				continue
			}
			sql, err := migrations.ReadFile(script)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, string(sql), pgx.QueryExecModeSimpleProtocol); err != nil {
				return fmt.Errorf("migration %s: %w", script, err)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ($1)`, script); err != nil {
				return err
			}
		}
		return nil
	})
}

const (
	casaID   = "10000000-0000-4000-8000-000000000001"
	villaID  = "10000000-0000-4000-8000-000000000002"
	casaJob  = "20000000-0000-4000-8000-000000000001"
	villaJob = "20000000-0000-4000-8000-000000000002"
)

func seed(ctx context.Context, db *pgxpool.Pool, password string) error {
	if !validPassword(password) {
		return errors.New("REVE_FIXTURE_PASSWORD must be between 12 and 72 bytes")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO properties (id, name, access_instructions) VALUES
			($1, 'Casa Maré', 'Sign in with the concierge and collect or return the unit key at the desk.'),
			($2, 'Villa Jacaranda', 'Use the gate and the lockbox.')
			ON CONFLICT (id) DO NOTHING`, casaID, villaID); err != nil {
			return err
		}
		for _, account := range []struct {
			email, name, role string
			properties        []string
		}{
			{"ines@example.test", "Inês Duarte", "owner", []string{casaID}},
			{"mateo@example.test", "Mateo Cruz", "worker", []string{casaID}},
			{"elena@example.test", "Elena Reyes", "owner", []string{villaID}},
			{"lucia@example.test", "Lucía Vega", "worker", []string{villaID}},
			{"manager@example.test", "Rosa Acosta", "manager", []string{casaID, villaID}},
		} {
			var id, role string
			if _, err := tx.Exec(ctx, `INSERT INTO users (email, name, role, password_hash) VALUES ($1,$2,$3,$4)
				ON CONFLICT (email) DO NOTHING`, account.email, account.name, account.role, hash); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `SELECT id, role FROM users WHERE email = $1`, account.email).Scan(&id, &role); err != nil {
				return err
			}
			if role != account.role {
				return fmt.Errorf("fixture account %s has incompatible role", account.email)
			}
			for _, property := range account.properties {
				if _, err := tx.Exec(ctx, `INSERT INTO property_members (property_id, user_id)
					VALUES ($1, $2) ON CONFLICT DO NOTHING`, property, id); err != nil {
					return err
				}
			}
		}
		for _, item := range []struct{ id, property, email string }{
			{casaJob, casaID, "mateo@example.test"},
			{villaJob, villaID, "lucia@example.test"},
		} {
			if _, err := tx.Exec(ctx, `INSERT INTO jobs (id, property_id, worker_id, title)
				SELECT $1,$2,id,'Property readiness' FROM users WHERE email = $3 ON CONFLICT (id) DO NOTHING`,
				item.id, item.property, item.email); err != nil {
				return err
			}
		}
		return nil
	})
}

func validPassword(password string) bool {
	return len(password) >= 12 && len(password) <= 72
}

func validEmail(email string) bool {
	local, domain, found := strings.Cut(email, "@")
	return found && len(email) <= 254 && len(local) > 0 && len(domain) > 0 &&
		!strings.ContainsAny(email, " \t\r\n<>") && !strings.Contains(domain, "@")
}
