package main

import (
	"context"
	"encoding/json"
	"net/url"
	"os"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

// A deployment binding attests that an operator verified this Admin's
// access to this provider account. The browser cannot supply a grant,
// select a poll endpoint or retrieve its credential.
type bookingSourceConfig struct {
	AdminID       string           `json:"adminId"`
	Account       b.BookingAccount `json:"account"`
	Calendar      bool             `json:"calendar"`
	EmailSender   string           `json:"emailSender"`
	EmailDomain   string           `json:"emailDomain"`
	EmailRelayKey string           `json:"emailRelayKey"`
	APIURL        string           `json:"apiUrl"`
	APIToken      string           `json:"apiToken"`
}

func bookingSource(admin string, account b.BookingAccount) bookingSourceConfig {
	var bindings []bookingSourceConfig
	if json.Unmarshal([]byte(os.Getenv("REVE_BOOKING_SOURCES")), &bindings) != nil {
		return bookingSourceConfig{}
	}
	var match bookingSourceConfig
	for _, cfg := range bindings {
		if cfg.AdminID == admin && cfg.Account == account {
			if match.AdminID != "" {
				return bookingSourceConfig{}
			}
			match = cfg
		}
	}
	return match
}

func (cfg bookingSourceConfig) capabilities(method b.ConnectionMethod) []b.Capability {
	var read b.Operation
	switch method {
	case b.Calendar:
		if !cfg.Calendar {
			return nil
		}
		read = b.OpAvailability
	case b.Email:
		if !cfg.approvedRelay() {
			return nil
		}
		read = b.OpReservations
	case b.OfficialAPI:
		u, err := url.Parse(cfg.APIURL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" ||
			(u.Port() != "" && u.Port() != "443") || cfg.APIToken == "" {
			return nil
		}
		read = b.OpReservations
	default:
		return nil
	}
	return []b.Capability{
		{Operation: b.OpSync, Available: true, RequiredGrant: string(b.OpSync)},
		{Operation: read, Available: true, RequiredGrant: string(read)},
	}
}

func (in bookingChange) authorizeProduction(ctx context.Context, tx pgx.Tx, admin string) error {
	caps := bookingSource(admin, in.Account).capabilities(in.Method)
	if len(caps) == 0 {
		return workConflict("No approved production source for this account and method. Check access with the operator.")
	}
	_, err := tx.Exec(ctx, `INSERT INTO booking_methods(connection_id,method,connector,grants,health)
        VALUES ($1,$2,'production',$3,'healthy')
        ON CONFLICT(connection_id,method,connector) DO UPDATE
        SET grants=excluded.grants,health=excluded.health,revoked_at=NULL`, in.ConnectionID, in.Method, []string{caps[0].RequiredGrant, caps[1].RequiredGrant})
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO booking_streams(connection_id,method,connector,kind,next_poll_at)
        VALUES ($1,$2,'production',$3,CASE WHEN $2='api' THEN now() END)
        ON CONFLICT(connection_id,method,connector,kind) DO NOTHING`, in.ConnectionID, in.Method, caps[1].Operation)
	return err
}
