package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		slog.Error("reve", "error", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if len(args) == 0 || (len(args) != 1 && !(len(args) == 5 && args[0] == "review-policy") && (len(args) != 3 || args[0] != "invite-manager")) {
		return errors.New("usage: reve migrate | seed | serve | schedule | invite-manager EMAIL PROPERTY_ID")
	}
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		return errors.New("set DATABASE_URL")
	}
	db, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		return errors.New("DATABASE_URL is invalid")
	}
	defer db.Close()
	switch args[0] {
	case "review-policy":
		if len(args) != 5 || !validID(args[1]) || (args[3] != "allow" && args[3] != "deny") || strings.TrimSpace(args[4]) == "" {
			return errors.New("usage: reve review-policy PROPERTY_ID inspection|approval|reimbursement allow|deny REASON")
		}
		_, err = db.Exec(ctx, `INSERT INTO review_policy_events(property_id,operation,allowed,reason) VALUES($1,$2,$3,$4)`, args[1], args[2], args[3] == "allow", args[4])
		return err
	case "migrate":
		return migrate(ctx, db)
	case "seed":
		if os.Getenv("REVE_ALLOW_SYNTHETIC_SEED") != "1" {
			return errors.New("set REVE_ALLOW_SYNTHETIC_SEED=1 only for a synthetic test database")
		}
		return seed(ctx, db, os.Getenv("REVE_FIXTURE_PASSWORD"))
	case "invite-manager":
		if len(args) != 3 {
			return errors.New("usage: reve invite-manager EMAIL PROPERTY_ID")
		}
		email := strings.ToLower(strings.TrimSpace(args[1]))
		if !validEmail(email) || !validID(args[2]) {
			return errors.New("provide an email address and a property ID")
		}
		invite, err := issueInvitation(ctx, db, email, "manager", args[2], nil)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(invite)
	case "schedule":
		return runSchedules(ctx, db, time.Now().UTC())
	case "serve":
		return serve(ctx, db)
	default:
		return errors.New("usage: reve migrate | seed | serve | schedule | invite-manager EMAIL PROPERTY_ID")
	}
}

func serve(ctx context.Context, db *pgxpool.Pool) error {
	localHTTP := os.Getenv("REVE_LOCAL_HTTP") == "1"
	address := os.Getenv("REVE_ADDR")
	if address == "" {
		address = "127.0.0.1:8080"
	}
	if localHTTP {
		host, _, err := net.SplitHostPort(address)
		if err != nil || !net.ParseIP(host).IsLoopback() {
			return errors.New("REVE_LOCAL_HTTP=1 requires a loopback REVE_ADDR")
		}
	}
	googleSignIn, err := configuredGoogleSignIn(ctx, localHTTP)
	if err != nil {
		return err
	}
	trigger, err := configuredScheduleTrigger(ctx)
	if err != nil {
		return err
	}
	objects, err := configuredStore(ctx, localHTTP)
	if err != nil {
		return err
	}
	webDir := os.Getenv("REVE_WEB_DIR")
	if webDir == "" {
		webDir = "web/dist"
	}
	sender, err := configuredPush(ctx)
	if err != nil {
		return err
	}
	if sender != nil {
		dispatch, stopDispatch := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			dispatchNotifications(dispatch, db, sender)
		}()
		defer func() {
			stopDispatch()
			<-done
		}()
	}
	scheduler, stopScheduler := context.WithCancel(ctx)
	stopped := make(chan struct{})
	go func() { defer close(stopped); dispatchSchedules(scheduler, db) }()
	defer func() { stopScheduler(); <-stopped }()
	handler := (&app{sendContact: configuredContactMail(), db: db, objects: objects, localHTTP: localHTTP, webDir: webDir, pushEnabled: sender != nil, google: googleSignIn, scheduler: trigger}).handler()
	server := &http.Server{Addr: address, Handler: handler, ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
	result := make(chan error, 1)
	go func() { result <- server.ListenAndServe() }()
	slog.Info("listening", "address", address)
	select {
	case err := <-result:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			server.Close()
			return err
		}
		if err := <-result; err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve: %w", err)
		}
		return nil
	}
}
