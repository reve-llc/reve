package main

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

// The original mapping survives unlisting. Never borrow permissions from a
// replacement listing, another account or another mapping of the same unit.
func productionGuestScopes(ctx context.Context, tx pgx.Tx, admin, id string) ([]hostScope, error) {
	props, err := bookingProperties(ctx, tx, admin)
	if err != nil {
		return nil, err
	}
	lock := ""
	if id != "" {
		if !validID(id) {
			return nil, pgx.ErrNoRows
		}
		lock = " FOR UPDATE OF c,u"
	}
	rows, err := tx.Query(ctx, `SELECT c.id,c.channel,c.external_id,m.id,u.property_id,u.id,l.listing_id,l.external_unit_id
		FROM booking_connections c JOIN booking_listings l ON l.connection_id=c.id
		JOIN booking_mappings m ON m.listing_key=l.id JOIN booking_units u ON u.id=m.unit_id
		WHERE `+managedBookingConnection+` AND NOT c.simulated AND u.property_id=ANY($2::uuid[])
		AND l.review_property_id=u.property_id AND l.state='confirmed' AND m.ended_at IS NULL
		AND EXISTS(SELECT FROM guest_threads t WHERE t.host_mapping=m.id AND t.connection_id=c.id AND t.unit_id=u.id
			AND ($3='' OR t.id=nullif($3,'')::uuid) AND NOT t.purged AND t.retain_until>now())`+lock, admin, props, id)
	return collect(rows, err, func(row pgx.CollectableRow) (hostScope, error) {
		h := hostScope{admin: admin}
		err := row.Scan(&h.connection, &h.account.Channel, &h.account.ExternalID, &h.mapping, &h.property, &h.unit, &h.listing, &h.room)
		h.profile, _ = channel.Lookup(h.account.Channel)
		return h, err
	})
}

type productionThread struct {
	guestThread
	Participant    string
	Endpoint       []byte
	More           bool
	ExplicitWindow bool
	MessageIDs     []string
}

func (v hostView) guestMethods(kind b.Operation) []b.ConnectionMethod {
	var methods []b.ConnectionMethod
	for _, method := range v.Methods[b.OpMessages] {
		if slices.Contains(v.Methods[kind], method) && (method != b.Email || v.Rental == nil || v.Rental.Inbox) {
			methods = append(methods, method)
		}
	}
	return methods
}

// Apply provenance before counting, searching or reading messages. A
// corroborated record stays visible while either original route is allowed.
func (h hostScope) readableGuests(ctx context.Context, tx pgx.Tx, v hostView, id, search string) ([]productionThread, error) {
	var agoda []string
	if v.Agoda != nil {
		for name := range v.Agoda.access.Threads {
			if v.Agoda.access.Thread(name).State != "" {
				agoda = append(agoda, name)
			}
		}
	}
	rows, err := tx.Query(ctx, `SELECT false,t.id,c.id,u.id,p.id,p.name,u.name,c.channel,t.external_id,t.guest,a.name,t.reference,
		'',coalesce(s.id::text,''),coalesce(s.state,''),t.reply_until,t.retain_until,t.guest='' OR t.source_conflict,
		g.unread,greatest(g.latest,r.latest),t.participant,CASE WHEN NOT t.source_more THEN t.source_endpoint END,t.source_more,t.window_at IS NOT NULL,g.ids
		FROM guest_threads t JOIN booking_connections c ON c.id=t.connection_id JOIN users a ON a.id=c.manager_id
		JOIN booking_units u ON u.id=t.unit_id JOIN properties p ON p.id=u.property_id
		LEFT JOIN booking_sync_stays s ON s.connection_id=c.id AND s.identity='stay:'||t.reference
			AND s.kind='reservation.read' AND s.unit_id=u.id AND EXISTS(
				SELECT FROM booking_current_sources e WHERE e.mapping_id=t.host_mapping AND e.stay_id=s.id AND e.kind='reservation.read')
		JOIN LATERAL (SELECT array_agg(m.id) AS ids, count(*) FILTER(WHERE m.read_at IS NULL) AS unread,
			max(m.sent_at) AS latest, bool_or(strpos(lower(m.body),lower($9))>0) AS matched
			FROM guest_messages m WHERE m.thread_id=t.id AND EXISTS(SELECT FROM guest_message_sources x WHERE x.message_id=m.id
				AND CASE WHEN t.reference='' THEN x.source=ANY($4::text[]) ELSE x.source=ANY($5::text[]) END)) g ON g.ids IS NOT NULL
		JOIN LATERAL (SELECT max(a.prepared_at) AS latest, bool_or(strpos(lower(a.fields->>'draft'),lower($9))>0) AS matched
			FROM booking_host_actions a WHERE a.thread_id=t.id AND a.mapping_id=t.host_mapping AND a.reply_policy IS NOT NULL) r ON true
		WHERE t.connection_id=$1 AND t.unit_id=$2 AND t.host_mapping=$3 AND NOT t.ambiguous
			AND NOT t.purged AND t.retain_until>clock_timestamp() AND ($6 OR t.external_id=ANY($7::text[]))
			AND ($8='' OR t.id=nullif($8,'')::uuid)
			AND ($9='' OR g.matched OR r.matched OR strpos(lower(concat_ws(' ',p.name,u.name,c.channel,t.guest,t.external_id,t.reference)),lower($9))>0)`,
		h.connection, h.unit, h.mapping, v.guestMethods(b.OpInquiries), v.guestMethods(b.OpConversations), v.Agoda == nil, agoda, id, search)
	return collect(rows, err, pgx.RowToStructByPos[productionThread])
}

type productionGuest struct {
	hostScope
	access hostView
	productionThread
}

func productionGuests(ctx context.Context, tx pgx.Tx, admin, id, search string) ([]productionGuest, error) {
	scopes, err := productionGuestScopes(ctx, tx, admin, id)
	if err != nil {
		return nil, err
	}
	var guests []productionGuest
	for _, h := range scopes {
		if !h.profile.Guided() || bookingSource(admin, h.account).mappingProblem(h.listing, h.room, h.mapping, h.property, h.unit) != "" {
			continue
		}
		var v hostView
		if err := h.access(ctx, tx, &v); err != nil {
			return nil, err
		}
		threads, err := h.readableGuests(ctx, tx, v, id, search)
		if err != nil {
			return nil, err
		}
		for _, t := range threads {
			t.Production = true
			guests = append(guests, productionGuest{h, v, t})
		}
	}
	return guests, nil
}

func listGuestInbox(ctx context.Context, tx pgx.Tx, admin, search string) ([]guestThread, error) {
	threads, err := guestThreads(ctx, tx, admin, "", search)
	if err != nil {
		return nil, err
	}
	external, err := productionGuests(ctx, tx, admin, "", search)
	if err != nil {
		return nil, err
	}
	for _, g := range external {
		threads = append(threads, g.guestThread)
	}
	slices.SortStableFunc(threads, func(a, b guestThread) int {
		if a.Latest == nil {
			if b.Latest == nil {
				return 0
			}
			return 1
		}
		if b.Latest == nil {
			return -1
		}
		return b.Latest.Compare(*a.Latest)
	})
	return threads, nil
}

func (g productionGuest) methods(files bool) []b.ConnectionMethod {
	kind := b.OpConversations
	if g.Reference == "" {
		kind = b.OpInquiries
	}
	methods := g.access.guestMethods(kind)
	if !files {
		return methods
	}
	if g.access.Agoda != nil && !g.access.Agoda.access.Thread(g.ExternalID).Files {
		return nil
	}
	return slices.DeleteFunc(methods, func(m b.ConnectionMethod) bool { return !slices.Contains(g.access.Methods[b.OpAttachment], m) })
}

func (g productionGuest) download(ctx context.Context, tx pgx.Tx, file string, content *[]byte) error {
	if !validID(file) {
		return pgx.ErrNoRows
	}
	return tx.QueryRow(ctx, `SELECT f.content FROM guest_files f WHERE f.id=$1 AND f.message_id=ANY($2::uuid[])
		AND EXISTS(SELECT FROM guest_file_sources x WHERE x.file_id=f.id AND x.source=ANY($3::text[]))`, file, g.MessageIDs, g.methods(true)).Scan(content)
}

func (g productionGuest) view(ctx context.Context, tx pgx.Tx) (guestView, error) {
	v := guestView{guestThread: g.guestThread, Destination: g.profile.Guide.Inbox, Listing: g.listing, Allocation: g.room,
		CanRefresh: slices.Contains(g.methods(false), b.OfficialAPI), SourceMore: g.More && slices.Contains(g.methods(false), b.OfficialAPI)}
	route, err := g.route(ctx, tx, "")
	if err != nil {
		return v, err
	}
	v.Method, v.Mode, v.DailyLimit, v.ReplyReason = route.Method, route.Mode, route.DailyLimit, route.Reason
	v.FileReason = "Text only. Check file permissions in the channel inbox before sharing attachments."
	if g.access.Agoda != nil && len(g.methods(true)) == 0 {
		v.FileReason = "File access unavailable. Omit attachments and check Agoda YCS."
	}
	rows, err := tx.Query(ctx, `SELECT m.id,m.external_id,m.revision,m.author,m.sent_at,m.body,
		(SELECT string_agg(x.source,' + ' ORDER BY x.source) FROM guest_message_sources x
			WHERE x.message_id=m.id AND x.source=ANY($2::text[])), ''::text,'received'::text,''::text,''::text,
		ARRAY(SELECT json_build_object('id',f.id,'mediaType',f.media_type) FROM guest_files f
			WHERE f.message_id=m.id AND EXISTS(SELECT FROM guest_file_sources x WHERE x.file_id=f.id AND x.source=ANY($3::text[])) ORDER BY f.id)
		FROM guest_messages m WHERE m.id=ANY($1::uuid[])
		UNION ALL SELECT a.id,'reply:'||a.id,1,u.name,a.prepared_at,a.fields->>'draft','reply',a.id::text,
		coalesce(a.outcome, CASE WHEN a.bridge_hash IS NOT NULL THEN 'uncertain' WHEN a.started_at IS NOT NULL THEN 'checking'
			WHEN a.reply_policy->>'mode'='assisted' THEN 'approval' ELSE a.reply_policy->>'mode' END),
		a.reply_policy->>'method',coalesce(a.receipt,''),ARRAY[]::json[]
		FROM booking_host_actions a JOIN users u ON u.id=a.actor WHERE a.thread_id=$4 AND a.mapping_id=$5 AND a.reply_policy IS NOT NULL
		ORDER BY 5,2,3`, g.MessageIDs, g.methods(false), g.methods(true), g.ID, g.mapping)
	v.Messages, err = collect(rows, err, pgx.RowToStructByPos[guestMessage])
	return v, err
}

func (a *app) externalGuest(ctx context.Context, tx pgx.Tx, admin, id, file, action string, in guestReply, send **channel.HostWrite, content *[]byte) (any, error) {
	guests, err := productionGuests(ctx, tx, admin, id, "")
	if err != nil {
		return nil, err
	}
	if len(guests) != 1 {
		return nil, pgx.ErrNoRows
	}
	g := guests[0]
	if file != "" {
		return nil, g.download(ctx, tx, file, content)
	}
	switch action {
	case "":
	case "read":
		_, err = tx.Exec(ctx, `UPDATE guest_messages SET read_at=now() WHERE id=ANY($1::uuid[]) AND read_at IS NULL`, g.MessageIDs)
	case "refresh":
		err = g.refreshGuestSource(ctx, tx, g.access, id)
	default:
		err = g.reply(ctx, tx, action, in, send)
	}
	if err != nil {
		return nil, err
	}
	if action == "read" || action == "refresh" {
		return a.externalGuest(ctx, tx, admin, id, "", "", guestReply{}, send, content)
	}
	return g.view(ctx, tx)
}

func (h hostScope) guideGuest(ctx context.Context, tx pgx.Tx, v hostView, target string) (productionGuest, error) {
	guests, err := h.readableGuests(ctx, tx, v, "", "")
	if err != nil {
		return productionGuest{}, err
	}
	for _, t := range guests {
		if t.ExternalID == target {
			return productionGuest{h, v, t}, nil
		}
	}
	return productionGuest{}, workConflict("Verify current read permission for this conversation.")
}
