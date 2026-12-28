package main

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

func (cfg bookingSourceConfig) rentalAccess(mapping, listing, room string) channel.VrboAccess {
	a := cfg.Vrbo[mapping]
	if a.Owner != cfg.Account.ExternalID || a.Listing != listing || a.Unit != room {
		return channel.VrboAccess{}
	}
	return a
}

func (cfg bookingSourceConfig) managerWebhooks() bool {
	for _, id := range cfg.Approval.Mappings {
		if !cfg.Vrbo[id].AllowsManager(b.OpNotifications) {
			return false
		}
	}
	return true
}

// Recheck the exact rental before issuing or using a calendar capability.
// A method can be authorized before the first listing is mapped.
func checkRentalCalendar(ctx context.Context, tx pgx.Tx, connection, mapping string) error {
	var admin, listing, unit, property, physical string
	var account b.BookingAccount
	var simulated bool
	err := tx.QueryRow(ctx, `SELECT c.manager_id,c.channel,c.external_id,c.simulated,l.listing_id,l.external_unit_id,l.review_property_id,m.unit_id
		FROM booking_connections c JOIN booking_listings l ON l.connection_id=c.id
		JOIN booking_mappings m ON m.listing_key=l.id
		WHERE c.id=$1 AND m.id=$2 AND m.ended_at IS NULL AND l.state='confirmed'`, connection, mapping).
		Scan(&admin, &account.Channel, &account.ExternalID, &simulated, &listing, &unit, &property, &physical)
	if err == nil && !simulated && bookingSource(admin, account).mappingProblem(listing, unit, mapping, property, physical) != "" {
		return pgx.ErrNoRows
	}
	if err == nil && !simulated && account.Channel == b.Agoda && !bookingSource(admin, account).agodaRoom(mapping, listing, unit).Calendar {
		return pgx.ErrNoRows
	}
	if err == nil && !simulated && account.Channel == b.Expedia && !bookingSource(admin, account).lodging(mapping, listing, unit).Calendar {
		return pgx.ErrNoRows
	}
	if err != nil || simulated || account.Channel != b.Vrbo {
		return err
	}
	if !bookingSource(admin, account).rentalAccess(mapping, listing, unit).Calendar {
		return pgx.ErrNoRows
	}
	return nil
}

type rentalView struct {
	Owner    bool          `json:"owner"`
	Calendar bool          `json:"calendar"`
	Inbox    bool          `json:"inbox"`
	Manual   []b.Operation `json:"manual"`
	Manager  bool          `json:"manager"`
}

func (h hostScope) rental() channel.VrboAccess {
	return bookingSource(h.admin, h.account).rentalAccess(h.mapping, h.listing, h.room)
}

func (h hostScope) checkRentalStart(ctx context.Context, tx pgx.Tx, f channel.Feature, fields map[string]string) error {
	r := h.rental()
	var connected bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_methods WHERE connection_id=$1 AND revoked_at IS NULL)`, h.connection).Scan(&connected); err != nil {
		return err
	}
	if !connected || !bookingText(r.Owner) || (f.Number == 18 && fields["decision"] != "create" || fields["thread"] != "") && !r.Inbox {
		return workConflict("Verify current Vrbo rental owner and inbox access first.")
	}
	// The check records a human action. No API or browser write is dispatched.
	ops := f.Operations
	switch f.Number {
	case 11:
		ops = []b.Operation{"listing." + b.Operation(fields["sales"])}
	case 14:
		ops = []b.Operation{"availability." + b.Operation(fields["inventory"])}
	case 18:
		ops = []b.Operation{"reservation." + b.Operation(fields["decision"])}
		if fields["decision"] == "create" {
			break
		}
		var inquiry bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_email_notices n WHERE n.connection_id=$1 AND n.kind='message'
			AND n.record_key=$2 AND n.details->>'Stage' IN ('inquiry','pre-approval'))`, h.connection, fields["request"]).Scan(&inquiry)
		if err != nil {
			return err
		}
		if inquiry {
			return workConflict("An inquiry or pre-approval cannot be accepted as a booking request.")
		}
	case 25, 26, 27:
		var duplicate bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_host_actions WHERE mapping_id=$1 AND feature BETWEEN 25 AND 27
			AND fields->>'thread'=$2 AND started_at IS NOT NULL AND (checked_at IS NULL OR
				(outcome='verified' AND (fields->>'draft'=$3 OR fields->>'media'=$4))))`,
			h.mapping, fields["thread"], fields["draft"], fields["media"]).Scan(&duplicate)
		if err != nil {
			return err
		}
		if duplicate {
			return workConflict("Check delivery in the Vrbo inbox before sending again.")
		}
	case 32:
		d := r.Damage[fields["reference"]]
		amount, err := b.Money(fields["amount"])
		if !bookingText(d.Arrangement) || err != nil || amount > d.Limit || fields["currency"] != d.Currency {
			return workConflict("Verify this rental’s damage deposit, eligible amount and currency in Vrbo.")
		}
		deadline, err := time.Parse(time.RFC3339, fields["deadline"])
		cutoff, cutoffErr := time.Parse(time.RFC3339, d.Deadline)
		checkout, checkoutErr := time.Parse(time.RFC3339, d.Checkout)
		now := time.Now()
		if err != nil || cutoffErr != nil || checkoutErr != nil || checkout.After(now) || !deadline.Equal(cutoff) || !deadline.After(now) ||
			deadline.After(checkout.AddDate(0, 0, 14)) || !d.Filing {
			return workConflict("Check the current Vrbo filing deadline and submission rights for this reservation.")
		}
		var eligible bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_sync_stays s WHERE connection_id=$1 AND unit_id=$2
			AND identity='stay:'||$3 AND state IN ('confirmed','completed') AND departure=$4
			AND NOT EXISTS(SELECT FROM booking_host_actions WHERE stay_id=s.id AND feature=32 AND outcome='verified'))`,
			h.connection, h.unit, fields["reference"], checkout.Format(time.DateOnly)).Scan(&eligible); err != nil {
			return err
		}
		if !eligible {
			return workConflict("Verify the rental status and any existing damage claim in Vrbo.")
		}
	}
	for _, op := range ops {
		if !slices.Contains(r.Manual, op) {
			return workConflict("Check manual permission for " + string(op) + " with the Vrbo rental owner.")
		}
	}
	return nil
}

// Mail may carry an exact traveler thread on a confirmation. Resolve it
// regardless of arrival order. Conflicting identifiers must not redirect a
// conversation or suppress confirmed occupancy.
func linkRentalThread(ctx context.Context, tx pgx.Tx, connection, mapping, thread string) error {
	if err := requireBookingMethod(ctx, tx, connection, b.Email, b.OpConversations); err != nil {
		var denied *b.CapabilityError
		if errors.As(err, &denied) || errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	_, err := tx.Exec(ctx, `WITH refs AS (
		SELECT min(n.record_key) AS code,count(distinct n.record_key) AS total FROM booking_email_notices n
		JOIN booking_source_links e ON e.id=n.event_id
		WHERE n.connection_id=$1 AND n.kind='reservation' AND n.details->>'Thread'=$3 AND e.mapping_id=$2
	)
	UPDATE guest_threads t SET ambiguous=r.total>1 OR (t.reference<>'' AND t.reference<>r.code),
		reference=CASE WHEN t.reference='' AND r.total=1 THEN r.code ELSE t.reference END
	FROM refs r WHERE t.connection_id=$1 AND t.host_mapping=$2 AND t.external_id=$3 AND r.total>0
		AND NOT t.purged AND NOT t.ambiguous AND t.retain_until>now()`, connection, mapping, thread)
	return err
}
