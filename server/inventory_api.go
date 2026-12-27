package main

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

type inventoryChange struct {
	ID           string            `json:"id"`
	Plan         nightlyPlan       `json:"plan"`
	Field        string            `json:"field"`
	Value        string            `json:"value"`
	Latest       string            `json:"latest"`
	Listing      string            `json:"listing"`
	Room         string            `json:"room"`
	Action       string            `json:"action"`
	Revision     int64             `json:"revision"`
	Settings     inventorySettings `json:"settings"`
	Mapping      string            `json:"mappingId"`
	Verification string            `json:"verification"`
	Evidence     string            `json:"evidence"`
	Decision     string            `json:"decision"`
}

func (a *app) inventory(w http.ResponseWriter, r *http.Request, u user) {
	w.Header().Set("Cache-Control", "private, no-store")
	if u.Role != "manager" {
		writeError(w, http.StatusForbidden, "Only Admins manage booking inventory.")
		return
	}
	if r.Header.Get("X-Reve-Profile") != u.ID {
		writeError(w, http.StatusConflict, "Reload your current workspace.")
		return
	}
	property, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	unit, night := r.URL.Query().Get("unitId"), r.URL.Query().Get("night")
	date, err := time.Parse(time.DateOnly, night)
	if !validID(unit) || err != nil || date.Year() < 1 {
		writeError(w, http.StatusBadRequest, "Choose a mapped unit and a property-local date.")
		return
	}
	var in inventoryChange
	if r.Method == http.MethodPost && !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	var view inventoryNight
	deliver, send := false, false
	run := func(tx pgx.Tx) error {
		props, err := bookingProperties(ctx, tx, u.ID)
		if err != nil {
			return err
		}
		// Lock all connections in UUID order before the shared unit.
		rows, err := tx.Query(ctx, inventoryTargets+` AND `+managedBookingConnection+` AND u.property_id=$3 AND u.id=$4 AND u.property_id=ANY($2::uuid[]) ORDER BY c.id,m.id FOR UPDATE OF c`, u.ID, props, property, unit)
		targets, err := collect(rows, err, pgx.RowToStructByPos[inventoryTarget])
		if err != nil {
			return err
		}
		if len(targets) == 0 {
			return pgx.ErrNoRows
		}
		// Preserve the global connection lock order above. Apply a native
		// rate edit before taking the other channel snapshots for this response.
		if in.Action == "direct_price" {
			i := slices.IndexFunc(targets, func(t inventoryTarget) bool { return t.Native && t.Mapping == in.Mapping })
			if i < 0 {
				return pgx.ErrNoRows
			}
			targets[i], targets[0] = targets[0], targets[i]
		}
		applied := r.Method == http.MethodGet
		for i, t := range targets {
			p, err := t.lock(ctx, tx)
			if err != nil {
				return err
			}
			if i == 0 {
				if err = refreshUnitProtection(ctx, tx, unit); err != nil {
					return err
				}
			}
			s, err := t.snapshot(ctx, tx, night)
			if err != nil {
				return err
			}
			var supply *nightlySupply
			if t.Production && !t.Native {
				n, err := t.supply(ctx, tx, s)
				if err != nil {
					return err
				}
				supply = &n
			}
			switch {
			case r.Method == http.MethodGet:
			case in.Action == "verify_closure":
				if in.Mapping == t.Mapping {
					if supply != nil && len(supply.Fields) > 0 && supply.Fields[0].Pending {
						return workConflict("Verify the original availability action first.")
					}
					if err = in.verifyClosure(ctx, tx, p, t, s); err != nil {
						return err
					}
					applied = true
				}
			case t.Production && in.Action == "direct_price":
				if t.Native && in.Mapping == t.Mapping {
					if in.Settings.Maintenance != nil || in.Settings.Hold != nil {
						return invalidBooking("Use the unit controls for blocks.")
					}
					if err := in.edit(ctx, tx, p, unit, s); err != nil {
						return err
					}
					applied = true
				}
			case t.Production && in.Action == "edit":
				if in.Settings != (inventorySettings{Hold: in.Settings.Hold, Maintenance: in.Settings.Maintenance}) {
					return workConflict("Choose one listing, plan and field.")
				}
				if i == 0 {
					if err = in.edit(ctx, tx, p, unit, s); err != nil {
						return err
					}
				}
				applied = true
			case t.Production && (in.Action == "manual" || in.Action == "dispatch" || in.Action == "readback" || in.Action == "observe" || in.Action == "check"):
				if in.Mapping == t.Mapping && !t.Native {
					if in.Settings != (inventorySettings{}) {
						return invalidBooking("Send a single field for the selected plan.")
					}
					send, err = supply.change(ctx, tx, s, in, deliver)
					if err != nil {
						return err
					}
					applied = true
				}
			case t.Production:
				return workConflict("Select a supported production action.")
			case in.Action == "edit" || in.Action == "sync":
				if i == 0 && in.Action == "edit" {
					if err := in.edit(ctx, tx, p, unit, s); err != nil {
						return err
					}
					s, err = t.snapshot(ctx, tx, night)
					if err != nil {
						return err
					}
				}
				if err := s.sync(ctx, tx, p, t.Mapping); err != nil {
					slog.Error("inventory sync", "error", err)
				}
				applied = true
			case in.Action == "decide" || in.Action == "approve" || in.Action == "decline":
				for _, d := range s.differences(p, t.Mapping) {
					if in.Decision == "" || in.Decision != d.Decision {
						continue
					}
					if err := d.apply(ctx, tx, p, in.Action); err != nil {
						return err
					}
					applied = true
				}
			default:
				return invalidBooking("Choose an inventory action.")
			}
			if applied && r.Method == http.MethodPost {
				s, err = t.snapshot(ctx, tx, night)
				if err != nil {
					return err
				}
			}
			if i == 0 {
				view = s.inventoryNight
			}
			if t.Production && !t.Native && applied && r.Method == http.MethodPost {
				n, err := t.supply(ctx, tx, s)
				if err != nil {
					return err
				}
				supply = &n
			}
			channel := inventoryChannel{Native: t.Native, Supply: supply, Mapping: t.Mapping, Name: t.Name, Unrouted: s.Unrouted}
			for _, d := range s.differences(p, t.Mapping) {
				if supply != nil && d.Key == "remaining" && len(supply.Fields) > 0 && supply.Fields[0].Pending {
					d.Status, d.Reason, d.Verification = "pending", "Check the outstanding channel action before another change.", ""
					if d.Closure != "" {
						d.Closure = "pending"
					}
				}
				channel.Fields = append(channel.Fields, d.inventoryField)
			}
			view.Channels = append(view.Channels, channel)
		}
		if !applied {
			return workConflict("The inventory decision changed. Reload this night.")
		}
		if r.Method == http.MethodPost {
			if err = refreshUnitProtection(ctx, tx, unit); err != nil {
				return err
			}
		}
		if err = tx.QueryRow(ctx, `SELECT ARRAY(SELECT DISTINCT reason FROM booking_unit_protections WHERE unit_id=$1 AND recovered_at IS NULL ORDER BY reason)`, unit).Scan(&view.Protection); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT count(*) FROM booking_units u
            WHERE u.property_id=$1 AND u.simulated=$3 AND EXISTS(SELECT FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key
                WHERE m.unit_id=u.id AND l.state='confirmed' AND m.ended_at IS NULL)
            AND NOT EXISTS(SELECT FROM booking_calendar_stays WHERE unit_id=u.id AND arrival<=$2 AND departure>$2
                AND state NOT IN ('cancelled','no_show'))
            AND NOT EXISTS(SELECT FROM booking_guarded_dates WHERE unit_id=u.id AND arrival<=$2 AND departure>$2)
            AND NOT EXISTS(SELECT FROM booking_inventory_nights WHERE unit_id=u.id AND night=$2
                AND (settings @> '{"maintenance":true}' OR settings @> '{"hold":true}'))`, property, night, !targets[0].Production).Scan(&view.AvailableUnits)
	}
	err = pgx.BeginFunc(ctx, a.db, run)
	if err == nil && send {
		deliver = true
		err = pgx.BeginFunc(ctx, a.db, run)
	}
	writeRecord(w, view, err)
}

func (in inventoryChange) edit(ctx context.Context, tx pgx.Tx, p bookingPolicy, unit string, s inventorySnapshot) error {
	if err := in.Settings.validate(); err != nil {
		return err
	}
	if s.Revision != in.Revision {
		return workConflict("This night changed. Refresh before saving.")
	}
	tag, err := tx.Exec(ctx, `INSERT INTO booking_inventory_nights AS n(unit_id,night,revision,settings,changed_by)
        VALUES($1,$2,1,$3,$4) ON CONFLICT(unit_id,night) DO UPDATE
        SET revision=n.revision+1,settings=n.settings||excluded.settings,changed_by=excluded.changed_by,
            modified=clock_timestamp() WHERE NOT n.settings @> excluded.settings`, unit, s.Night, in.Settings, p.admin)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	return p.audit(ctx, tx, "inventory", map[string]any{"unitId": unit, "night": s.Night, "revision": s.Revision + 1, "settings": in.Settings})
}

// Record a human check against the locked snapshot. A lost block receipt
// keeps its original operation ID. Never take ownership of an independent
// channel block, and never infer that an exported feed was consumed.
func (in inventoryChange) verifyClosure(ctx context.Context, tx pgx.Tx, p bookingPolicy, t inventoryTarget, s inventorySnapshot) error {
	if !bookingText(in.Evidence) {
		return invalidBooking("Enter the channel confirmation reference.")
	}
	if o := s.Observed["remaining"]; o.Value == "0" && !o.Managed && !o.Manual {
		return workConflict("An independent channel block already holds this night.")
	}
	d := s.differences(p, t.Mapping)[0]
	if in.Verification == "" || in.Verification != d.Verification {
		return workConflict("The closure changed. Check this night again.")
	}
	if s.Uncertain != "" {
		tag, err := tx.Exec(ctx, `UPDATE booking_proposals SET outcome='confirmed'
			WHERE id=$1 AND workflow='inventory' AND connection_id=$2 AND property_id=$3
			AND request->>'mappingId'=$4 AND request->>'night'=$5 AND operation='availability.block'
			AND outcome IN ('pending','confirmed')`, s.Uncertain, p.connection, p.property, t.Mapping, s.Night)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return workConflict("Resolve the original operation before confirming this closure.")
		}
	}
	var id string
	err := tx.QueryRow(ctx, `INSERT INTO booking_closure_verifications(mapping_id,night,actor,evidence,operation_id)
		VALUES($1,$2,$3,$4,NULLIF($5,'')::uuid) RETURNING id`, t.Mapping, s.Night, p.admin, in.Evidence, s.Uncertain).Scan(&id)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO booking_inventory_observations AS o(mapping_id,night,field,value,revision,operation_id,verification_id)
		VALUES($1,$2,'remaining','0',1,NULLIF($3,'')::uuid,$4) ON CONFLICT(mapping_id,night,field) DO UPDATE
		SET value='0',revision=o.revision+1,operation_id=excluded.operation_id,verification_id=excluded.verification_id,
		observed_at=clock_timestamp()`, t.Mapping, s.Night, s.Uncertain, id)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM booking_inventory_retries WHERE mapping_id=$1 AND night=$2 AND field='remaining'`, t.Mapping, s.Night); err != nil {
		return err
	}
	return p.audit(ctx, tx, in.Action, map[string]any{"unitId": t.Unit, "night": s.Night, "mappingId": t.Mapping, "verificationId": id, "previous": d.Closure, "before": d.Closure, "after": "verified", "receipt": id, "operationId": s.Uncertain})
}
