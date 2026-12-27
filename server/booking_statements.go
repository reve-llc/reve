package main

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

// Permission to transcribe a statement is independent of calendar access,
// reservation reads and any network transport.
type statementGrant struct {
	Consent    string        `json:"consent"`
	Operations []b.Operation `json:"operations"`
}

type statementStay struct {
	ID                    string `json:"id"`
	Property              string `json:"propertyId"`
	Label                 string `json:"label"`
	Revision              int64  `json:"revision"`
	Mapping               string `json:"mapping"`
	State                 string `json:"state"`
	Production            bool   `json:"production"`
	Direct                bool   `json:"direct"`
	Payout                bool   `json:"payout"`
	Settlement            bool   `json:"settlement"`
	authority, connection string
}

// A production statement needs one unambiguous, current physical assignment.
// A calendar block without a canonical reservation cannot enter a statement.
func statementStays(ctx context.Context, tx pgx.Tx, admin string, props []string, id string) ([]statementStay, error) {
	query := `SELECT s.id,u.property_id,p.name||' · '||u.name||' · '||c.channel||' · '||substr(s.identity,6),
 s.revision,m.id,s.state,NOT c.simulated,c.direct_quote_key IS NOT NULL,c.id,c.channel,c.external_id,
 l.listing_id,l.external_unit_id,u.id
 FROM booking_sync_stays s JOIN booking_connections c ON c.id=s.connection_id
 JOIN booking_units u ON u.id=s.unit_id JOIN properties p ON p.id=u.property_id
 JOIN booking_listings l ON l.connection_id=c.id AND l.state='confirmed'
 JOIN booking_mappings m ON m.listing_key=l.id AND m.ended_at IS NULL AND m.unit_id=u.id
 WHERE ` + managedBookingConnection + ` AND p.id=ANY($2::uuid[]) AND s.kind='reservation.read' AND l.review_property_id=p.id
 AND (c.simulated OR c.direct_quote_key IS NOT NULL OR EXISTS(
      SELECT FROM booking_methods bm WHERE bm.connection_id=c.id AND bm.revoked_at IS NULL))
 AND (c.simulated OR c.direct_quote_key IS NOT NULL OR EXISTS(
     SELECT FROM booking_current_sources e WHERE e.stay_id=s.id AND e.connection_id=c.id
     AND e.mapping_id=m.id AND e.kind='reservation.read'))
 AND ($3='' OR s.id=nullif($3,'')::uuid) ORDER BY s.arrival DESC,s.id,m.id`
	if id != "" {
		query += " FOR UPDATE OF c,u,s,m"
	}
	rows, err := tx.Query(ctx, query, admin, props, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []statementStay{}
	var last string
	configs := map[b.BookingAccount]bookingSourceConfig{}
	for rows.Next() {
		var v statementStay
		var a b.BookingAccount
		var listing, room, unit string
		if err = rows.Scan(&v.ID, &v.Property, &v.Label, &v.Revision, &v.Mapping, &v.State, &v.Production, &v.Direct, &v.connection, &a.Channel, &a.ExternalID, &listing, &room, &unit); err != nil {
			return nil, err
		}
		if last == v.ID {
			if v.Production && len(result) > 0 && result[len(result)-1].ID == v.ID {
				result = result[:len(result)-1]
			}
			continue
		}
		last = v.ID
		v.Payout, v.Settlement = true, true
		if v.Production {
			v.authority = "Direct Reve"
			if !v.Direct {
				cfg, ok := configs[a]
				if !ok {
					cfg = bookingSource(admin, a)
					configs[a] = cfg
				}
				grant := cfg.Statements[v.Mapping]
				profile, _ := channel.Lookup(a.Channel)
				if !profile.Guided() || !bookingText(grant.Consent) || !slices.Contains(grant.Operations, b.OpFinancialLines) ||
					!cfg.statementMapping(listing, room, unit, v) {
					continue
				}
				v.authority = grant.Consent
				v.Payout = slices.Contains(grant.Operations, b.OpPayouts)
				v.Settlement = v.Payout && slices.Contains(grant.Operations, b.OpSettlements)
			}
			v.Label += " · Production"
		} else {
			v.Label += " · Demo"
		}
		result = append(result, v)
	}
	return result, rows.Err()
}

func (cfg bookingSourceConfig) statementMapping(listing, room, unit string, v statementStay) bool {
	if cfg.mappingProblem(listing, room, v.Mapping, v.Property, unit) != "" {
		return false
	}
	switch cfg.Account.Channel {
	case b.Vrbo:
		return bookingText(cfg.rentalAccess(v.Mapping, listing, room).Owner)
	case b.Expedia:
		return cfg.lodging(v.Mapping, listing, room).Type != ""
	case b.Agoda:
		return cfg.agodaRoom(v.Mapping, listing, room).Room != ""
	}
	return true
}

func (f *financeWork) statementStay(id string, op b.Operation) (statementStay, error) {
	var empty statementStay
	props, err := bookingProperties(f.Context, f.Tx, f.user.ID)
	if err != nil {
		return empty, err
	}
	stays, err := statementStays(f.Context, f.Tx, f.user.ID, props, id)
	if err != nil {
		return empty, err
	}
	if len(stays) != 1 {
		return empty, pgx.ErrNoRows
	}
	v := stays[0]
	if !v.Production {
		return v, f.financeGrant(v.connection, v.Property, op)
	}
	if op == b.OpPayouts && !v.Payout || op == b.OpSettlements && !v.Settlement {
		return empty, financeProblem("Verify permission for " + string(op) + " on every selected stay.")
	}
	return v, nil
}

func (f *financeWork) verifyPart(line string, op b.Operation) (bool, error) {
	var stay, property, connection, mapping string
	err := f.row(`SELECT l.stay_id,l.property_id,l.connection_id,coalesce(x.mapping_id::text,'')
    FROM booking_financial_lines l LEFT JOIN booking_statement_checks x ON x.line_id=l.id WHERE l.id=$1`, line).Scan(&stay, &property, &connection, &mapping)
	if err != nil {
		return false, err
	}
	s, err := f.statementStay(stay, op)
	if err != nil {
		return false, err
	}
	if s.Property != property || s.connection != connection || s.Production && mapping != s.Mapping {
		return false, invalidFinance
	}
	return s.Production, nil
}

func (f *financeWork) verifyLine(s statementStay) error {
	a, t := f.Booking, f.Record
	if !s.Production {
		return nil
	}
	if a.Revision != s.Revision || a.Mapping != s.Mapping || !bookingText(f.Note) {
		return financeProblem("Refresh the stay and provide evidence for this revision.")
	}
	var currency string
	var quoted, charged, refunded int64
	var mixed bool
	err := f.row(`SELECT coalesce((SELECT currency FROM booking_quote_changes WHERE stay_id=$1 ORDER BY revision DESC LIMIT 1),''),
 coalesce((SELECT quoted FROM booking_quote_changes WHERE stay_id=$1 ORDER BY revision DESC LIMIT 1),0),
 coalesce(sum(amount) FILTER(WHERE kind IN ('gross','direct') AND stage=$2),0),
 -coalesce(sum(amount) FILTER(WHERE kind='refund' AND stage=$2),0),
 coalesce(bool_or(currency<>$3),false)
 FROM booking_financial_lines WHERE stay_id=$1`, s.ID, a.Stage, t.Currency).Scan(&currency, &quoted, &charged, &refunded, &mixed)
	if err != nil {
		return err
	}
	if mixed || currency != "" && t.Currency != currency {
		return financeProblem("Use the stay currency. Convert only at payout confirmation.")
	}
	switch a.Kind {
	case "direct", "gross":
		if s.Direct != (a.Kind == "direct") || charged != 0 || quoted > 0 && quoted != t.Amount {
			return financeProblem("Check the original gross amount and stage. Use a separate adjustment for a correction.")
		}
	case "refund":
		if -t.Amount+refunded > charged {
			return financeProblem("Record the charge at this stage first and check the remaining refundable amount.")
		}
	}
	return nil
}
