package main

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

func (v *listingEditor) save(ctx context.Context, tx pgx.Tx, in listingCommand) error {
	h := v.scope
	if h.account.Channel == b.Direct && h.mapping == "" {
		if in.UnitID != "" {
			if !validID(in.UnitID) {
				return pgx.ErrNoRows
			}
			if err := tx.QueryRow(ctx, `SELECT id FROM booking_units WHERE id=$1 AND property_id=$2 AND simulated=$3`, in.UnitID, h.property, h.simulated).Scan(&v.UnitID); err != nil {
				return err
			}
		} else {
			v.UnitID = ""
		}
	}
	if in.Content.Fields == nil || len(in.Content.Photos) > 8 {
		return invalidBooking("Include the listing fields and up to eight photos.")
	}
	if len(in.Content.Translations) > 0 && (v.target != "direct" && v.target != "native" || !validTranslations(in.Content)) {
		return invalidBooking("Check the language and translated listing fields.")
	}
	for key, value := range in.Content.Fields {
		if !slices.Contains(listingFields, key) || len(value) > 4000 || strings.ContainsRune(value, 0) {
			return invalidBooking("Use supported listing fields up to 4000 bytes each.")
		}
	}
	for i, id := range in.Content.Photos {
		if slices.Contains(in.Content.Photos[:i], id) {
			return invalidBooking("Remove the duplicate photo.")
		}
		if pilot, ok := directListings[h.property]; ok && pilot.slug == id && v.target != "native" {
			continue
		}
		if !validID(id) || strings.ToLower(id) != id {
			return pgx.ErrNoRows
		}
		if err := tx.QueryRow(ctx, "SELECT id FROM booking_listing_photos WHERE id=$1 AND property_id=$2 AND admin_id=$3", id, h.property, h.admin).Scan(&id); err != nil {
			return err
		}
	}
	// Imports can change without advancing the draft revision. Only the
	// conflicting fields require decisions. Never apply the whole import.
	for key, value := range v.Source {
		if in.Observed != nil && in.Observed[key] != value {
			return workConflict("The channel changed. Refresh the listing and compare before saving.")
		}
		if v.Baseline[key] != value {
			if in.Observed[key] != value || in.Choices[key] != "local" && in.Choices[key] != "channel" {
				return workConflict("The channel changed. Compare its latest fields before saving.")
			}
			if in.Choices[key] == "channel" {
				in.Content.Fields[key] = value
			}
		}
	}
	if in.Content.Photos == nil {
		in.Content.Photos = []string{}
	}
	v.Content = in.Content
	v.Baseline = maps.Clone(v.Source)
	return nil
}

func nextSalesState(action, current string) string {
	switch action {
	case "create":
		if current == "unknown" {
			return "draft"
		}
	case "publish":
		if current == "unknown" || current == "draft" || current == "unlisted" {
			return "published"
		}
	case "edit":
		if current == "published" || current == "paused" || current == "draft" {
			return current
		}
	case "pause":
		if current == "published" || current == "unknown" {
			return "paused"
		}
	case "resume":
		if current == "paused" {
			return "published"
		}
	case "unlist":
		if current != "unlisted" {
			return "unlisted"
		}
	}
	return ""
}

func (v *listingEditor) change(ctx context.Context, tx pgx.Tx, props []string, in listingCommand) error {
	h := v.scope
	if v.Requested != "" {
		return v.readback(ctx, tx, in)
	}
	if in.Action == "save" {
		return v.save(ctx, tx, in)
	}
	next := nextSalesState(in.Action, v.Verified)
	if !slices.Contains(v.Allowed, in.Action) || next == "" || !in.Checked || h.account.Channel == b.Direct && v.key == "" && in.Action != "publish" {
		return workConflict("Check the current sales state, account permissions and checklist first.")
	}
	if in.Action == "create" || in.Action == "publish" || in.Action == "edit" {
		if len(v.validate()) != 0 {
			return workConflict("Resolve the listing fields and save the draft first.")
		}
		if !maps.Equal(v.Source, v.Baseline) {
			return workConflict("Compare the changed channel fields before continuing.")
		}
	}
	if h.account.Channel == b.Direct {
		if v.key == "" {
			c := bookingChange{PropertyID: h.property, UnitID: v.UnitID}
			if err := c.publishDirectListing(ctx, tx, h.admin, props, !h.simulated); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `SELECT l.id,l.listing_id,l.external_unit_id,m.unit_id FROM booking_listings l
				JOIN booking_mappings m ON m.listing_key=l.id AND m.ended_at IS NULL JOIN booking_connections c ON c.id=l.connection_id
				WHERE c.manager_id=$1 AND c.channel='direct' AND c.simulated=$3 AND c.external_id=$2`, h.admin, h.account.ExternalID, h.simulated).Scan(&v.key, &v.ListingID, &v.ExternalUnitID, &v.UnitID); err != nil {
				return err
			}
		}
		v.Verified = next
		return v.commitSales(ctx, tx, in.Action)
	}
	if h.mapping != "" {
		var pending bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_host_actions WHERE mapping_id=$1 AND feature BETWEEN 7 AND 12
			AND started_at IS NOT NULL AND checked_at IS NULL)`, h.mapping).Scan(&pending); err != nil {
			return err
		}
		if pending {
			return workConflict("Verify the outstanding host guide action first.")
		}
	}
	v.Requested = in.Action
	v.Receipt = ""
	return tx.QueryRow(ctx, "SELECT gen_random_uuid()").Scan(&v.Operation)
}

func (v *listingEditor) readback(ctx context.Context, tx pgx.Tx, in listingCommand) error {
	if !slices.Contains(v.Allowed, v.Requested) {
		return workConflict("Restore the original permission before checking this action.")
	}
	if in.Operation != v.Operation || !in.Checked || !bookingText(in.Receipt) || in.Action != "verify" && in.Action != "unchanged" {
		return workConflict("Check the original operation on the channel and record its receipt. Do not repeat it.")
	}
	action := v.Requested
	if action != "create" && (in.Listing != v.ListingID || in.Room != v.ExternalUnitID) {
		return invalidBooking("Check the listing and unit IDs against the original assignment.")
	}
	v.Receipt = in.Receipt
	v.Requested = ""
	if in.Action == "unchanged" {
		if in.State != v.Verified || action == "create" && (in.Listing != "" || in.Room != "") {
			return invalidBooking("Confirm the previous state or check the listing again.")
		}
		return nil
	}
	next := nextSalesState(action, v.Verified)
	if next == "" || in.State != next {
		return invalidBooking("The reported status does not match the requested change.")
	}
	if action == "create" {
		if err := v.bindCreated(ctx, tx, in); err != nil {
			return err
		}
	}
	if action == "edit" || action == "publish" {
		for key, value := range v.Source {
			if v.Baseline[key] != value && v.Content.Fields[key] != value {
				return workConflict("A channel field changed during the check. Compare the current listing before confirming.")
			}
		}
		if in.Observed["title"] != v.Content.Fields["title"] || in.Observed["nightly"] != v.Content.Fields["nightly"] {
			return invalidBooking("Match the title and nightly price to the saved revision.")
		}
	}
	v.Verified = next
	return v.commitSales(ctx, tx, action)
}

// Bind new IDs once, under the account lock. A previously discovered
// assignment can only be reused on the exact same physical unit.
func (v *listingEditor) bindCreated(ctx context.Context, tx pgx.Tx, in listingCommand) error {
	h := v.scope
	if !bookingText(in.Listing) || !bookingText(in.Room) || in.Observed["title"] != v.Content.Fields["title"] {
		return invalidBooking("Look up the created draft and check its exact title and IDs.")
	}
	if !h.simulated && bookingSource(h.admin, h.account).mappingProblem(in.Listing, in.Room, "", h.property, h.unit) != "" {
		return pgx.ErrNoRows
	}
	var existing string
	err := tx.QueryRow(ctx, `SELECT l.id FROM booking_listings l JOIN booking_mappings m ON m.listing_key=l.id
		WHERE l.connection_id=$1 AND m.unit_id=$2 AND m.ended_at IS NULL`, h.connection, h.unit).Scan(&existing)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	err = tx.QueryRow(ctx, `INSERT INTO booking_listings AS l(connection_id,listing_id,external_unit_id,title,unit_name,amenities,review_property_id,state)
		SELECT $1,$2,$3,$4,u.name,'{}',u.property_id,'pending' FROM booking_units u WHERE u.id=$5
		ON CONFLICT(connection_id,listing_id,external_unit_id) DO UPDATE SET listing_id=l.listing_id
		WHERE l.review_property_id=excluded.review_property_id AND l.state<>'conflict' AND l.sales_state='unknown'
		AND NOT EXISTS(SELECT FROM booking_mappings WHERE listing_key=l.id AND unit_id<>$5) RETURNING id`,
		h.connection, in.Listing, in.Room, v.Content.Fields["title"], h.unit).Scan(&v.key)
	if errors.Is(err, pgx.ErrNoRows) || existing != "" && existing != v.key {
		return workConflict("Check the existing assignment. A second listing cannot be created.")
	}
	if err != nil {
		return err
	}
	c := bookingChange{fromCreation: true, ConnectionID: h.connection, PropertyID: h.property, UnitID: h.unit, Key: v.key}
	if existing == "" {
		if err = c.retireAssignment(ctx, tx, "", h.admin); err != nil {
			return err
		}
		if err = c.confirm(ctx, tx, h.admin); err != nil {
			return err
		}
	}
	if err = tx.QueryRow(ctx, "SELECT id FROM booking_mappings WHERE listing_key=$1 AND ended_at IS NULL", v.key).Scan(&h.mapping); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "UPDATE booking_connections SET revision=revision+1 WHERE id=$1", h.connection); err != nil {
		return err
	}
	v.ListingID, v.ExternalUnitID = in.Listing, in.Room
	v.Baseline = map[string]string{"title": v.Content.Fields["title"], "amenities": v.Content.Fields["amenities"]}
	copy := v.ListingRevision
	copy.Verified = "draft"
	copy.Revision = 1
	_, err = tx.Exec(ctx, `INSERT INTO booking_listing_revisions(admin_id,property_id,target,revision,action,snapshot)
		VALUES($1,$2,$3,1,'created',$4) ON CONFLICT DO NOTHING`, h.admin, h.property, h.mapping, copy)
	return err
}

func (v *listingEditor) commitSales(ctx context.Context, tx pgx.Tx, action string) error {
	if action == "publish" || action == "edit" || action == "create" {
		title, amenities := v.Content.Fields["title"], v.Content.Fields["amenities"]
		if v.scope.account.Channel != b.Direct {
			v.Source = map[string]string{"title": title, "amenities": amenities}
			v.Baseline = maps.Clone(v.Source)
		}
		_, err := tx.Exec(ctx, `UPDATE booking_listings SET sales_state=$2,published_content=$3,title=$4,amenities=$5 WHERE id=$1`, v.key, v.Verified, publication(v.Content), title, strings.Split(amenities, ", "))
		return err
	}
	_, err := tx.Exec(ctx, "UPDATE booking_listings SET sales_state=$2 WHERE id=$1", v.key, v.Verified)
	return err
}

// Call under the reservation unit lock. Continue ingesting inbound stays and
// permit changes, messages, refunds and cancellations for current guests.
func checkListingSales(ctx context.Context, tx pgx.Tx, connection, unit, mapping string) error {
	var closed bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_listings l JOIN booking_mappings m ON m.listing_key=l.id
		WHERE l.connection_id=$1 AND m.unit_id=$2 AND m.ended_at IS NULL AND ($3='' OR m.id::text=$3)
		AND l.sales_state IN ('draft','paused','unlisted'))`, connection, unit, mapping).Scan(&closed)
	if err == nil && closed {
		return workConflict("New sales are closed for this listing. Check Property listings.")
	}
	return err
}

func (v *listingEditor) record(ctx context.Context, tx pgx.Tx, action string) error {
	v.Revision++
	tag, err := tx.Exec(ctx, `INSERT INTO booking_listing_revisions(admin_id,property_id,target,revision,action,snapshot)
		VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, v.scope.admin, v.scope.property, v.target, v.Revision, action, v.ListingRevision)
	if err == nil && tag.RowsAffected() != 1 {
		return workConflict("The listing changed. Compare the latest revision before continuing.")
	}
	return err
}

// Guide receipts change the same sales state as the editor. Keep all draft
// content private and advance the revision even on a pause/resume round trip.
func (h hostScope) recordGuideSales(ctx context.Context, tx pgx.Tx, state string, in hostCommand) error {
	v := listingEditor{scope: h, target: h.mapping}
	props, err := bookingProperties(ctx, tx, h.admin)
	if err != nil {
		return err
	}
	if err = v.load(ctx, tx, props); err != nil {
		return err
	}
	action := "publish"
	if in.Feature == 11 {
		if state == "published" {
			action = "resume"
		} else {
			action = "pause"
		}
	} else if in.Feature == 12 {
		action = "unlist"
	}
	if !slices.Contains(v.Allowed, action) {
		return workConflict("Restore the original listing permissions before recording this receipt.")
	}
	if v.Requested != "" {
		return workConflict("Finish the outstanding listing check first.")
	}
	v.Verified, v.Operation, v.Receipt = state, in.ID, in.Receipt
	if err = v.commitSales(ctx, tx, "guide"); err != nil {
		return err
	}
	return v.record(ctx, tx, "guide")
}
