package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/mail"
	"net/textproto"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/reve-llc/reve/server/integration"
)

var relayDomain = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

func (cfg bookingSourceConfig) approvedRelay() bool {
	addr, err := mail.ParseAddress(cfg.EmailSender)
	_, supported := reservationMailFormats[cfg.Account.Channel]
	return supported && err == nil && addr.Address == cfg.EmailSender && validEmail(cfg.EmailSender) &&
		len(cfg.EmailDomain) <= 200 && relayDomain.MatchString(cfg.EmailDomain) &&
		len(strings.TrimSpace(cfg.EmailRelayKey)) >= 32
}

type mailRoute struct {
	Account             integration.BookingAccount
	Simulated           bool
	Sender, Domain, Key string
}

func loadMailRoute(ctx context.Context, tx pgx.Tx, id, admin string) (mailRoute, error) {
	var route mailRoute
	if err := tx.QueryRow(ctx, `SELECT channel,external_id,simulated FROM booking_connections WHERE id=$1`, id).
		Scan(&route.Account.Channel, &route.Account.ExternalID, &route.Simulated); err != nil {
		return route, err
	}
	if route.Simulated {
		route.Domain = "relay.example.test"
	} else {
		cfg := bookingSource(admin, route.Account)
		if !cfg.approvedRelay() {
			return route, pgx.ErrNoRows
		}
		route.Domain, route.Sender, route.Key = cfg.EmailDomain, cfg.EmailSender, cfg.EmailRelayKey
	}
	return route, nil
}

func (route mailRoute) accepts(sender, address string) bool {
	return (route.Simulated || route.Sender == sender) && strings.HasSuffix(address, "@"+route.Domain)
}

// The trusted mail gateway signs its independently authenticated envelope and
// the exact MIME payload. The bearer shown to the Admin cannot attest origin.
// No field from the received email is used to construct this envelope.
func (route mailRoute) origin(h http.Header, id, sender, address string, raw []byte) (string, error) {
	for _, key := range []string{"Authorization", "Content-Type", "X-Reve-Verified-From", "X-Reve-Recipient", "X-Reve-Origin", "X-Reve-Signature"} {
		if len(h.Values(key)) > 1 {
			return "", pgx.ErrNoRows
		}
	}
	recipient, origin := h.Get("X-Reve-Recipient"), h.Get("X-Reve-Origin")
	// Preserve the normalized simulator fixtures from the original pilot.
	if route.Simulated && recipient == "" && origin == "" {
		return "verified", nil
	}
	if recipient != address || (origin != "verified" && origin != "test" && origin != "unverified") {
		return "", pgx.ErrNoRows
	}
	if !route.Simulated {
		sig, err := hex.DecodeString(h.Get("X-Reve-Signature"))
		mac := hmac.New(sha256.New, []byte(route.Key))
		mac.Write([]byte(strings.Join([]string{"reve-mail-v1", id, string(route.Account.Channel), route.Account.ExternalID, address, sender, origin, ""}, "\n")))
		mac.Write(raw)
		if err != nil || !hmac.Equal(sig, mac.Sum(nil)) {
			return "", pgx.ErrNoRows
		}
	}
	return origin, nil
}

func recordRelayCheck(ctx context.Context, tx pgx.Tx, id, origin, sender string, raw []byte) error {
	problem := "Original sender not verified. Check forwarding and confirm the reservation directly with the channel."
	if origin == "test" {
		problem = "Send only the plain text “Reve forwarding test” from the approved test route."
		msg, _, err := readBookingMail(raw, sender)
		var parts emailParts
		if err == nil && parts.read(textproto.MIMEHeader(msg.Header), msg.Body, 0) == nil &&
			len(parts.files) == 0 && strings.TrimSpace(parts.text) == "Reve forwarding test" {
			problem = ""
		}
	}
	_, err := tx.Exec(ctx, `UPDATE booking_email_sources SET problem=$2,
		tested_at=CASE WHEN $2='' THEN now() ELSE tested_at END WHERE connection_id=$1`, id, problem)
	return err
}

func expireBookingEmail(ctx context.Context, db *pgxpool.Pool, now time.Time) error {
	_, err := db.Exec(ctx, `UPDATE booking_email_deliveries SET original=NULL
		WHERE original IS NOT NULL AND received_at<=$1::timestamptz-interval '30 days'`, now)
	return err
}
