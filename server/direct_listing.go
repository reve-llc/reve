package main

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

// Bundled demo homes have fallback rates before their first public edit.
type directListing struct {
	slug, name string
	capacity   int
	nightly    int64
}

var directListings = map[string]directListing{
	casaID:  {"mare", "Casa Maré", 6, 32500},
	villaID: {"jacaranda", "Villa Jacaranda", 10, 62500},
}

func (in bookingChange) publishDirect(ctx context.Context, tx pgx.Tx, admin string, properties []string) error {
	if _, ok := directListings[in.PropertyID]; !ok {
		return pgx.ErrNoRows
	}
	return in.publishDirectListing(ctx, tx, admin, properties, false)
}

func (in bookingChange) publishDirectListing(ctx context.Context, tx pgx.Tx, admin string, properties []string, native bool) error {
	l, pilot := directListings[in.PropertyID]
	if !pilot || native {
		l.slug = directHandle(in.PropertyID, native)
		l.name = "Direct stay"
	}
	if !slices.Contains(properties, in.PropertyID) {
		return pgx.ErrNoRows
	}
	var key []byte
	if native {
		if !directSales(admin, in.PropertyID, in.UnitID) {
			return workConflict("Choose an approved physical unit before opening Direct sales.")
		}
		key = randBytes()
	}
	err := tx.QueryRow(ctx, `INSERT INTO booking_connections(manager_id,simulated,channel,external_id,direct_quote_key)
        VALUES ($1,NOT $3,'direct',$2,$4) ON CONFLICT DO NOTHING RETURNING id`, admin, l.slug, native, key).Scan(&in.ConnectionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return workConflict("This listing already has a direct account. Check its settings.")
	}
	if err != nil {
		return err
	}
	// Avoid accidentally creating a second unit that doubles capacity.
	if in.UnitID == "" {
		err = tx.QueryRow(ctx, `INSERT INTO booking_units(property_id,name) SELECT $1,'Whole property'
            WHERE NOT EXISTS(SELECT FROM booking_units WHERE property_id=$1 AND simulated) RETURNING id`, in.PropertyID).Scan(&in.UnitID)
		if errors.Is(err, pgx.ErrNoRows) {
			return workConflict("Choose an existing unit for this property.")
		}
		if err != nil {
			return err
		}
	}
	if !validID(in.UnitID) {
		return pgx.ErrNoRows
	}
	err = tx.QueryRow(ctx, `INSERT INTO booking_listings(connection_id,listing_id,external_unit_id,title,unit_name,amenities,review_property_id,state,sales_state)
        SELECT $1,$2,'home',$3,name,'{}',property_id,'confirmed',CASE WHEN $6 THEN 'published' ELSE 'draft' END FROM booking_units WHERE id=$4 AND property_id=$5 AND simulated=$7 RETURNING id`,
		in.ConnectionID, l.slug, l.name, in.UnitID, in.PropertyID, pilot && !native, !native).Scan(&in.Key)
	if err != nil {
		return err
	}
	if err = in.confirm(ctx, tx, admin); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO booking_policy(connection_id,property_id,simulator,revision) VALUES($1,$2,$3,1)`, in.ConnectionID, in.PropertyID, !native); err != nil {
		return err
	}
	method := b.Simulation
	if native {
		method = b.Native
	}
	for _, op := range directWrites {
		if _, err = tx.Exec(ctx, `INSERT INTO booking_rules(connection_id,property_id,operation,method,mode,daily_limit) VALUES($1,$2,$3,$4,'manual',0)`, in.ConnectionID, in.PropertyID, op, method); err != nil {
			return err
		}
	}
	p := bookingPolicy{admin: admin, property: in.PropertyID, connection: in.ConnectionID}
	return p.audit(ctx, tx, "publish_direct", map[string]any{"unitId": in.UnitID, "method": method, "manual": directWrites})
}

type directSource struct {
	native                                          bool
	key                                             []byte
	connection, admin, property, unit, today, state string
	content                                         *b.ListingContent
}

func directAccount(ctx context.Context, tx pgx.Tx, slug string) (directSource, error) {
	var s directSource
	err := tx.QueryRow(ctx, `SELECT NOT c.simulated,c.direct_quote_key,c.id,c.manager_id,u.property_id,u.id,l.sales_state,l.published_content,
        (clock_timestamp() AT TIME ZONE coalesce(nullif(a.settings->>'zone',''),j.zone,'America/Santo_Domingo'))::date::text
        FROM booking_connections c JOIN booking_listings l ON l.connection_id=c.id AND l.state='confirmed'
        JOIN booking_mappings m ON m.listing_key=l.id AND m.ended_at IS NULL
        JOIN booking_units u ON u.id=m.unit_id AND u.simulated=c.simulated AND u.property_id=l.review_property_id
        JOIN property_members pm ON pm.property_id=u.property_id AND pm.user_id=c.manager_id
        JOIN users z ON z.id=c.manager_id AND z.role='manager'
        JOIN booking_policy p ON p.connection_id=c.id AND p.property_id=u.property_id AND p.simulator=c.simulated
        LEFT JOIN property_automation a ON a.property_id=u.property_id AND a.manager_id=c.manager_id
        LEFT JOIN job_profiles j ON j.manager_id=a.manager_id AND j.name=coalesce(a.profile,'Default')
        WHERE (c.simulated OR c.direct_quote_key IS NOT NULL) AND c.channel='direct' AND c.external_id=$1 AND l.listing_id=$1`, slug).Scan(&s.native, &s.key, &s.connection, &s.admin, &s.property, &s.unit, &s.state, &s.content, &s.today)
	if err == nil && (slug == "" || directHandle(s.property, s.native) != slug) {
		return s, pgx.ErrNoRows
	}
	return s, err
}

type directDates struct {
	Listing   string `json:"listing"`
	Arrival   string `json:"arrival"`
	Departure string `json:"departure"`
	Guests    int    `json:"guests"`
}

func (d directDates) nights() int {
	a, e1 := time.Parse(time.DateOnly, d.Arrival)
	b, e2 := time.Parse(time.DateOnly, d.Departure)
	if e1 != nil || e2 != nil || !b.After(a) || d.Guests < 1 || d.Guests > 10 {
		return 0
	}
	return int(b.Sub(a) / (24 * time.Hour))
}

type directNight struct {
	Night string `json:"night"`
	Rate  int64  `json:"rate"`
	Fee   int64  `json:"fee"`
}

type directQuote struct {
	QuoteID   string     `json:"quoteId,omitempty"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	inventoryMoney
	Nights []directNight `json:"nights,omitempty"`
}

// Apply the published base price unless a night has an explicit override.
// A mixed-currency quote needs a human decision. Never infer an FX rate.
func (s directSource) quote(ctx context.Context, tx pgx.Tx, d directDates, ref, except string) (directQuote, error) {
	var q directQuote
	l, pilot := directListings[s.property]
	currency := "USD"
	if s.content != nil {
		fields := s.content.Fields
		l.slug = directHandle(s.property, s.native)
		l.capacity, _ = strconv.Atoi(fields["capacity"])
		l.nightly, _ = b.Money(fields["nightly"])
		currency = fields["currency"]
	}
	if ((!pilot || s.native) && s.content == nil) || l.nightly <= 0 || (currency != "USD" && currency != "DOP") {
		return q, workConflict("Check the published rate before requesting dates.")
	}
	start, _ := time.Parse(time.DateOnly, s.today)
	nights := d.nights()
	unavailable := workConflict("These dates or guest count are unavailable. Search again.")
	if d.Listing != l.slug || d.Guests > l.capacity || nights == 0 || d.Arrival < s.today || d.Departure > start.AddDate(0, 0, 60).Format(time.DateOnly) {
		return q, unavailable
	}
	c := reservationCommand{UnitID: s.unit, Arrival: d.Arrival, Departure: d.Departure, Reference: ref}
	if err := c.checkAvailability(ctx, tx, bookingPolicy{connection: s.connection}, except); err != nil {
		return q, err
	}
	rows, err := tx.Query(ctx, `SELECT coalesce(n.settings,'{}') FROM generate_series(0,$4::int) i
        LEFT JOIN booking_inventory_nights n ON n.unit_id=$1 AND n.night=$2::date+i
        WHERE $2::date+i<=$3::date ORDER BY i`, s.unit, d.Arrival, d.Departure, nights)
	days, err := collect(rows, err, pgx.RowTo[inventorySettings])
	if err != nil {
		return q, err
	}
	arrival, _ := time.Parse(time.DateOnly, d.Arrival)
	for i, v := range days {
		if i == 0 && v.Arrival != nil && *v.Arrival || i == nights && v.Departure != nil && *v.Departure {
			return q, unavailable
		}
		if i == nights {
			break
		}
		if v.Minimum != nil && nights < *v.Minimum {
			return q, unavailable
		}
		if v.Rate == nil {
			v.Rate = &inventoryMoney{Currency: currency, Amount: l.nightly}
		}
		if v.Rate.Amount <= 0 || s.native && v.Rate.Currency != currency {
			return q, unavailable
		}
		night := directNight{Night: arrival.AddDate(0, 0, i).Format(time.DateOnly), Rate: v.Rate.Amount}
		if v.Fee != nil {
			night.Fee = v.Fee.Amount
		}
		q.Nights = append(q.Nights, night)
		for _, x := range []*inventoryMoney{v.Rate, v.Fee} {
			if x == nil || x.Amount == 0 {
				continue
			}
			if q.Currency != "" && q.Currency != x.Currency {
				return q, unavailable
			}
			q.Currency = x.Currency
			q.Amount += x.Amount
		}
	}
	if q.Amount < 1 || q.Amount > 999999999999 {
		return q, unavailable
	}
	return q, nil
}

func (a *app) directSearch(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	v := r.URL.Query()
	guests, _ := strconv.Atoi(v.Get("guests"))
	d := directDates{Arrival: v.Get("arrival"), Departure: v.Get("departure"), Guests: guests}
	if d.nights() == 0 || d.nights() > 60 {
		writeError(w, 400, "Choose valid dates within 60 days and a group of 1 to 10.")
		return
	}
	result := map[string]directQuote{}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, "SELECT c.external_id"+directCatalog+" AND l.sales_state='published'")
		slugs, err := collect(rows, err, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, slug := range slugs {
			s, err := directAccount(ctx, tx, slug)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			if !s.open() {
				continue
			}
			d.Listing = slug
			q, err := s.quote(ctx, tx, d, "", "")
			var blocked *workFault
			if errors.As(err, &blocked) {
				continue
			}
			if err != nil {
				return err
			}
			if s.native {
				q.issue(s, d, "")
			} else if v.Get("breakdown") != "1" {
				q.Nights = nil
			}
			result[slug] = q
		}
		return nil
	})
	writeRecord(w, result, err)
}

func (p bookingPolicy) direct() bool {
	return len(p.Choices) > 0 && p.Choices[0].Account.Channel == b.Direct
}

// Called under the regular reservation locks, including on later Admin
// approval. Never silently replace the amount presented to the guest.
func (c reservationCommand) recheckDirect(ctx context.Context, tx pgx.Tx, p bookingPolicy, except string) error {
	d := directDates{Listing: directHandle(p.property, p.Native), Arrival: c.Arrival, Departure: c.Departure}
	var original inventoryMoney
	var prior []directNight
	var contact, current bool
	var policies string
	err := tx.QueryRow(ctx, `SELECT d.guests,d.amount,d.currency,d.quoted_nights,coalesce(d.policies,''),coalesce(d.quote_expires_at>clock_timestamp(),false),
        t.retain_until>=($4::date+30)::timestamp AT TIME ZONE coalesce(nullif(a.settings->>'zone',''),j.zone,'America/Santo_Domingo')
        FROM direct_trips d JOIN booking_inquiries i ON i.id=d.inquiry_id
        JOIN guest_threads t ON t.connection_id=i.connection_id AND t.external_id=i.thread_id AND NOT t.purged
        LEFT JOIN property_automation a ON a.property_id=$5 AND a.manager_id=$6
        LEFT JOIN job_profiles j ON j.manager_id=a.manager_id AND j.name=coalesce(a.profile,'Default')
        WHERE i.connection_id=$1 AND i.unit_id=$2 AND (i.id=$3 OR i.stay_id=$3)`, p.connection, c.UnitID, c.Target, c.Departure, p.property, p.admin).Scan(&d.Guests, &original.Amount, &original.Currency, &prior, &policies, &current, &contact)
	if err != nil {
		return err
	}
	if !contact {
		return workConflict("Request new dates in a new inquiry so the conversation stays available after checkout.")
	}
	s, err := directAccount(ctx, tx, d.Listing)
	if err != nil {
		return err
	}
	if s.connection != p.connection || s.unit != c.UnitID {
		return pgx.ErrNoRows
	}
	if c.Kind == "request" && !s.open() || s.native && c.Kind == "accept" && !directSales(s.admin, s.property, s.unit) {
		return workConflict("New requests are closed. You can still message the property.")
	}
	if s.native && (c.Kind == "request" && !current || c.Kind != "modify" && (s.content == nil || s.content.Fields["policies"] != policies)) {
		return workConflict("The quote expired or the policies changed. Request a new quote.")
	}
	q, err := s.quote(ctx, tx, d, c.Reference, except)
	if err != nil {
		return err
	}
	// A different rate and offsetting fee can leave the total unchanged.
	// Moving a stay to new dates still requires the original agreed total.
	if q.inventoryMoney != original || c.Kind != "modify" && prior != nil && !slices.Equal(prior, q.Nights) {
		return workConflict("The price changed. Ask the guest to request a new quote.")
	}
	return nil
}
