package main

import (
	"bytes"
	"context"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

func (n nightlySupply) write(id string, f nightlyField, fields map[string]string) channel.HostWrite {
	h := n.scope
	w := channel.HostWrite{ID: id, Account: h.account.ExternalID, Operation: b.Operation(fields["operation"]), Property: h.listing, Room: h.room, Arrival: fields["arrival"], Departure: fields["departure"]}
	if f.Field == "remaining" {
		count, _ := strconv.Atoi(fields["value"])
		w.Quantity = &count
		return w
	}
	p := f.Plan
	w.Amount, _ = strconv.ParseInt(strings.TrimPrefix(fields["value"], p.Currency+" "), 10, 64)
	switch h.account.Channel {
	case b.Agoda:
		w.AgodaPlan = &channel.AgodaPlan{ID: p.ID, Currency: p.Currency}
	case b.Expedia:
		w.Room, w.Allocation, w.Type = "", h.room, p.RoomType
		w.Plan = &channel.ExpediaPlan{ID: p.ID, Currency: p.Currency, Model: p.Model, Occupancy: p.Occupancy}
	case b.BookingCom:
		w.BookingPlan = &channel.RatePlan{ID: p.ID, Currency: p.Currency, Occupancy: p.Occupancy}
	}
	return w
}

// Only the request that committed the intent can send. Later loads, even
// after a process failure, can perform a lookup or a human comparison.
func (n nightlySupply) deliver(ctx context.Context, tx pgx.Tx, s inventorySnapshot, in inventoryChange, f nightlyField, send bool) error {
	if f.Latest != in.ID || !f.Pending || !f.Check {
		return workConflict("Check the original receipt and current status permission.")
	}
	var endpoint, hash []byte
	var fields map[string]string
	if err := tx.QueryRow(ctx, `SELECT bridge_hash,request_hash,fields FROM booking_host_actions
        WHERE id=$1 AND mapping_id=$2 AND checked_at IS NULL FOR UPDATE`, in.ID, n.scope.mapping).Scan(&endpoint, &hash, &fields); err != nil {
		return err
	}
	w := n.write(in.ID, f, fields)
	if !bytes.Equal(endpoint, tokenHash(n.cfg.APIURL)) || !bytes.Equal(hash, w.Hash()) || send && (!f.API || w.Operation != f.write) {
		return workConflict("Access or the requested change has changed. Check the original operation.")
	}
	receipt := w.Submit(ctx, calendarClient, n.cfg.APIURL, n.cfg.APIToken, !send, hash)
	if !bookingText(receipt) {
		return nil
	}
	return n.finish(ctx, tx, s, in.ID, f.Field, "", receipt, "verified")
}

func (n nightlySupply) finish(ctx context.Context, tx pgx.Tx, s inventorySnapshot, id, key, observed, receipt, outcome string) error {
	var value string
	err := tx.QueryRow(ctx, `UPDATE booking_host_actions SET checked_at=clock_timestamp(),outcome=$3,receipt=$4,observed_value=NULLIF($5,'')
        WHERE mapping_id=$1 AND id=$2 AND checked_at IS NULL RETURNING fields->>'value'`, n.scope.mapping, id, outcome, receipt, observed).Scan(&value)
	if err != nil || key != "remaining" || outcome != "verified" {
		return err
	}
	var verification string
	err = tx.QueryRow(ctx, `INSERT INTO booking_closure_verifications(mapping_id,night,actor,evidence)
        VALUES($1,$2,$3,$4) RETURNING id`, n.scope.mapping, s.Night, n.scope.admin, receipt).Scan(&verification)
	if err != nil {
		return err
	}
	// Do not replace a separately observed, unowned channel block even
	// when a delayed release receipt reports success.
	_, err = tx.Exec(ctx, `INSERT INTO booking_inventory_observations AS o(mapping_id,night,field,value,revision,verification_id)
        VALUES($1,$2,'remaining',$3,1,$4) ON CONFLICT(mapping_id,night,field) DO UPDATE
        SET value=excluded.value,revision=o.revision+1,verification_id=excluded.verification_id,observed_at=clock_timestamp()
        WHERE o.value<>'0' OR o.verification_id IS NOT NULL`, n.scope.mapping, s.Night, value, verification)
	return err
}
