package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

type notificationSender interface {
	send(ctx context.Context, installationID, notificationID string) error
}

var fcmInstallationPattern = regexp.MustCompile(`^[!-~]+$`)
var fcmProjectPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{4,28}[a-z0-9]$`)
var errUnregisteredDevice = errors.New("push device is no longer registered")

func androidSessionHash(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	token := requestToken(r)
	if r.Header.Get("Authorization") == "" || !validToken(token) {
		writeError(w, http.StatusForbidden, "Use the Android app to manage push notifications.")
		return nil, false
	}
	return tokenHash(token), true
}

func (a *app) registerPushDevice(w http.ResponseWriter, r *http.Request, account user) {
	sessionHash, ok := androidSessionHash(w, r)
	if !ok {
		return
	}
	if !a.pushEnabled {
		writeError(w, http.StatusServiceUnavailable, "Push notifications are unavailable on this workspace.")
		return
	}
	var input struct {
		InstallationID string `json:"installationId"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if len(input.InstallationID) > 256 || !fcmInstallationPattern.MatchString(input.InstallationID) {
		writeError(w, http.StatusBadRequest, "Use a valid Android push registration.")
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		var session []byte
		if err := tx.QueryRow(ctx, `SELECT token_hash FROM sessions
			WHERE token_hash=$1 AND EXISTS (SELECT FROM users a JOIN users b
                ON coalesce(a.login_id,a.id)=coalesce(b.login_id,b.id) WHERE a.id=user_id AND b.id=$2)
                AND expires_at>now() FOR UPDATE`, sessionHash, account.ID).Scan(&session); err != nil {
			return err
		}
		// Rebinding an installation or changing its ID discards deliveries addressed to the old registration.
		if _, err := tx.Exec(ctx, `DELETE FROM android_push_devices
			WHERE (session_hash=$1 AND (installation_id<>$2 OR recipient_id IS DISTINCT FROM $3)) OR (session_hash<>$1 AND installation_id=$2)`, sessionHash, input.InstallationID, account.ID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO android_push_devices(session_hash,installation_id,recipient_id) VALUES($1,$2,$3)
			ON CONFLICT (session_hash) DO UPDATE SET refreshed_at=now()`, sessionHash, input.InstallationID, account.ID)
		return err
	})
	var conflict *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, http.StatusUnauthorized, "Sign in to continue.")
	case errors.As(err, &conflict) && conflict.Code == "23505":
		writeError(w, http.StatusConflict, "The Android registration changed. Try again.")
	case err != nil:
		serverError(w, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *app) removePushDevice(w http.ResponseWriter, r *http.Request, _ user) {
	sessionHash, ok := androidSessionHash(w, r)
	if !ok {
		return
	}
	// Share the session lock with registration so the two mutations have one order.
	err := pgx.BeginFunc(r.Context(), a.db, func(tx pgx.Tx) error {
		var session []byte
		if err := tx.QueryRow(r.Context(), `SELECT token_hash FROM sessions WHERE token_hash=$1 FOR UPDATE`, sessionHash).
			Scan(&session); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), `DELETE FROM android_push_devices WHERE session_hash=$1`, sessionHash)
		return err
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type fcmSender struct {
	client   *http.Client
	endpoint string
}

func configuredPush(ctx context.Context) (notificationSender, error) {
	project := os.Getenv("REVE_FCM_PROJECT_ID")
	if project == "" {
		return nil, nil
	}
	if !fcmProjectPattern.MatchString(project) {
		return nil, errors.New("REVE_FCM_PROJECT_ID must be a Firebase project ID")
	}
	boundedClient := &http.Client{Timeout: 5 * time.Second}
	credentialsContext := context.WithValue(ctx, oauth2.HTTPClient, boundedClient)
	client, err := google.DefaultClient(credentialsContext, "https://www.googleapis.com/auth/firebase.messaging")
	if err != nil {
		return nil, errors.New("could not load Google application default credentials for push notifications")
	}
	client.Timeout = 8 * time.Second
	return fcmSender{client: client, endpoint: "https://fcm.googleapis.com/v1/projects/" + project + "/messages:send"}, nil
}

type fcmSendError struct {
	status     int
	retryAfter time.Duration
}

func (e *fcmSendError) Error() string { return fmt.Sprintf("FCM status %d", e.status) }

func (f fcmSender) send(ctx context.Context, installationID, notificationID string) error {
	payload, err := json.Marshal(map[string]any{"message": map[string]any{
		"fid":     installationID,
		"data":    map[string]string{"notificationId": notificationID},
		"android": map[string]string{"priority": "high", "ttl": "86400s"},
	}})
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, f.endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := f.client.Do(request)
	if err != nil {
		return errors.New("could not reach FCM")
	}
	defer response.Body.Close()
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		return nil
	}
	var failure struct {
		Error struct {
			Details []struct {
				ErrorCode string `json:"errorCode"`
			} `json:"details"`
		} `json:"error"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 16<<10)).Decode(&failure) == nil {
		for _, detail := range failure.Error.Details {
			if detail.ErrorCode == "UNREGISTERED" {
				return errUnregisteredDevice
			}
		}
	}
	return &fcmSendError{status: response.StatusCode, retryAfter: parsePushRetryAfter(response.Header.Get("Retry-After"), time.Now())}
}

func parsePushRetryAfter(header string, now time.Time) time.Duration {
	if seconds, err := strconv.Atoi(strings.TrimSpace(header)); err == nil && seconds > 0 {
		return time.Duration(min(seconds, 86400)) * time.Second
	}
	if at, err := http.ParseTime(header); err == nil {
		return max(0, min(at.Sub(now), 24*time.Hour))
	}
	return 0
}

func sendNextNotification(ctx context.Context, db *pgxpool.Pool, sender notificationSender) (bool, error) {
	var handled bool
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var notificationID, deviceID, installationID string
		var obsolete bool
		var expiresAt time.Time
		var attempts int
		// Hold the device row until the provider returns so opt-out waits for
		// a send already in progress. NO KEY UPDATE allows new events to enqueue.
		err := tx.QueryRow(ctx, `SELECT d.id FROM notification_push_outbox q
			JOIN android_push_devices d ON d.id=q.device_id
			WHERE q.next_attempt_at<=now() ORDER BY q.next_attempt_at,q.notification_id
			LIMIT 1 FOR NO KEY UPDATE OF d SKIP LOCKED`).Scan(&deviceID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		// Recheck after locking, using a fresh statement snapshot. A previous
		// dispatcher might have finished between the first scan and its lock.
		err = tx.QueryRow(ctx, `SELECT q.notification_id,d.installation_id,q.attempts,
			n.created_at<=now()-interval '1 day' OR s.expires_at<=now() OR d.refreshed_at<=now()-interval '30 days' OR NOT EXISTS (
                SELECT FROM users origin JOIN users recipient ON coalesce(origin.login_id,origin.id)=coalesce(recipient.login_id,recipient.id)
                WHERE origin.id=s.user_id AND recipient.id=n.recipient_id)
            OR NOT (`+notificationAudience+`),
			n.created_at+interval '1 day'
			FROM notification_push_outbox q
			JOIN android_push_devices d ON d.id=q.device_id JOIN notifications n ON n.id=q.notification_id
			JOIN sessions s ON s.token_hash=d.session_hash AND coalesce(d.recipient_id,s.user_id)=n.recipient_id
			WHERE q.device_id=$1 AND q.next_attempt_at<=now()
			ORDER BY q.next_attempt_at,q.notification_id LIMIT 1 FOR KEY SHARE OF n`, deviceID).
			Scan(&notificationID, &installationID, &attempts, &obsolete, &expiresAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		handled = true
		var deliveryErr error
		if !obsolete {
			delivery, cancel := context.WithTimeout(ctx, 12*time.Second)
			deliveryErr = sender.send(delivery, installationID, notificationID)
			cancel()
		}
		if errors.Is(deliveryErr, errUnregisteredDevice) {
			_, err = tx.Exec(ctx, `DELETE FROM android_push_devices WHERE id=$1`, deviceID)
			return err
		}
		if deliveryErr == nil {
			_, err = tx.Exec(ctx, `DELETE FROM notification_push_outbox WHERE notification_id=$1 AND device_id=$2`,
				notificationID, deviceID)
			return err
		}
		delay := time.Minute * time.Duration(1<<min(attempts, 6))
		var httpError *fcmSendError
		if errors.As(deliveryErr, &httpError) {
			delay = max(delay, httpError.retryAfter)
		}
		slog.Warn("Android notification delivery deferred", "error", deliveryErr)
		_, err = tx.Exec(ctx, `UPDATE notification_push_outbox SET attempts=attempts+1,
			next_attempt_at=LEAST(now()+($3*interval '1 second'),$4::timestamptz)
			WHERE notification_id=$1 AND device_id=$2`, notificationID, deviceID,
			int64(delay.Seconds()), expiresAt)
		return err
	})
	return handled, err
}

func dispatchNotifications(ctx context.Context, db *pgxpool.Pool, sender notificationSender) {
	for ctx.Err() == nil {
		handled, err := sendNextNotification(ctx, db, sender)
		if err != nil && ctx.Err() == nil {
			slog.Error("could not process Android notification delivery", "error", err)
		}
		if handled && err == nil {
			continue
		}
		timer := time.NewTimer(2 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
}
