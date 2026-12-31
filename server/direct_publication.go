package main

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"

	b "github.com/reve-llc/reve/server/integration"
)

// Preserve existing guest URLs. New listings get a stable public handle that
// does not include a workspace ID, a private address or a property name.
func directSlug(property string) string {
	if l, ok := directListings[property]; ok {
		return l.slug
	}
	digest := sha256.Sum256([]byte("reve-rental/" + property))
	return "stay-" + hex.EncodeToString(digest[:16])
}

// Publication is separate from accepting new requests. Existing guests use
// their original trip even after the publication or its photos are withdrawn.
const directCatalog = ` FROM booking_connections c
 JOIN booking_listings l ON l.connection_id=c.id AND l.state='confirmed' AND l.listing_id=c.external_id
 JOIN booking_mappings m ON m.listing_key=l.id AND m.ended_at IS NULL
 JOIN booking_units u ON u.id=m.unit_id AND u.simulated=c.simulated AND u.property_id=l.review_property_id
 JOIN property_members pm ON pm.property_id=u.property_id AND pm.user_id=c.manager_id
 JOIN users z ON z.id=c.manager_id AND z.role='manager'
 WHERE (c.simulated OR c.direct_quote_key IS NOT NULL) AND c.channel='direct'`

func (a *app) publicListings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	rows, err := a.db.Query(r.Context(), `SELECT c.external_id,u.property_id,c.manager_id,u.id,NOT c.simulated,l.sales_state,l.published_content,
        ARRAY(SELECT photo FROM jsonb_array_elements_text(l.published_content->'photos') WITH ORDINALITY images(photo,position)
            WHERE (photo=c.external_id AND photo IN ('mare','jacaranda')) OR EXISTS (
                SELECT FROM booking_listing_photos p WHERE p.id::text=photo AND p.admin_id=c.manager_id AND p.property_id=u.property_id)
            ORDER BY position)`+directCatalog)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	result := make(map[string]*b.ListingContent)
	for rows.Next() {
		var slug, property, admin, unit, state string
		var native bool
		var content *b.ListingContent
		var photos []string
		if err = rows.Scan(&slug, &property, &admin, &unit, &native, &state, &content, &photos); err != nil {
			serverError(w, err)
			return
		}
		if slug != directHandle(property, native) || native && !directSales(admin, property, unit) {
			continue
		}
		if state != "published" {
			// A tombstone hides a bundled pilot card. Never enumerate unpublished homes.
			if _, pilot := directListings[property]; pilot && !native {
				result[slug] = nil
			}
			continue
		}
		if content == nil || native && len(photos) == 0 {
			continue
		}
		// Only explicitly guest-facing fields from the published revision.
		fields := make(map[string]string)
		for _, k := range []string{"title", "description", "location", "capacity", "amenities", "policies", "nightly", "currency"} {
			fields[k] = content.Fields[k]
		}
		result[slug] = &b.ListingContent{Fields: fields, Photos: photos, Translations: content.Translations}
	}
	writeRecord(w, result, rows.Err())
}

func (a *app) publicListingPhoto(w http.ResponseWriter, r *http.Request) {
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	var data []byte
	var admin, property, unit string
	var simulated bool
	err := a.db.QueryRow(r.Context(), `SELECT (SELECT jpeg FROM booking_listing_photos WHERE id=$1),c.manager_id,u.property_id,u.id,c.simulated`+directCatalog+`
   AND l.sales_state='published' AND EXISTS(SELECT FROM booking_listing_photos p WHERE p.id=$1
   AND p.admin_id=c.manager_id AND p.property_id=u.property_id AND (l.published_content->'photos') ? p.id::text) ORDER BY c.simulated DESC`, id).Scan(&data, &admin, &property, &unit, &simulated)
	if err == nil && !simulated && !directSales(admin, property, unit) {
		missing(w)
		return
	}
	writeListingPhoto(w, data, err)
}
