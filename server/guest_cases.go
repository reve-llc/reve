package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

var caseCategories = map[string][]string{
	"guest": {"incorrect_listing", "missing_amenities", "cleaning", "access", "maintenance", "cancellation_dispute", "partial_refund", "full_refund", "payment_dispute"},
	"host":  {"damage", "missing_equipment", "excessive_cleaning", "unauthorized_guests", "late_checkout", "house_rule_violation", "additional_services", "damage_deposit"},
}

type guestCase struct {
	Received     bool       `json:"received"`
	Mapping      string     `json:"mappingId,omitempty"`
	Production   bool       `json:"production"`
	StayRevision int64      `json:"stayRevision,omitempty"`
	ID           string     `json:"id"`
	PropertyID   string     `json:"propertyId"`
	ConnectionID string     `json:"connectionId"`
	UnitID       string     `json:"unitId"`
	ThreadID     string     `json:"threadId"`
	StayID       string     `json:"stayId"`
	Property     string     `json:"property"`
	Unit         string     `json:"unit"`
	Channel      string     `json:"channel"`
	Admin        string     `json:"admin"`
	CreatedAt    time.Time  `json:"createdAt"`
	Kind         string     `json:"kind"`
	Category     string     `json:"category"`
	Severity     string     `json:"severity"`
	Responsible  string     `json:"responsible"`
	Summary      string     `json:"summary"`
	RuleVersion  string     `json:"ruleVersion"`
	SubmitUntil  time.Time  `json:"submitUntil"`
	RespondUntil *time.Time `json:"respondUntil,omitempty"`
	DisputeUntil *time.Time `json:"disputeUntil,omitempty"`
	Basis        string     `json:"basis"`
	Remedy       string     `json:"remedy"`
	Currency     string     `json:"currency"`
	Requested    int64      `json:"requested"`
	Approved     *int64     `json:"approved"`
	State        string     `json:"state"`
	ExternalID   string     `json:"externalId"`
	Settlement   string     `json:"settlement"`
	Revision     int64      `json:"revision"`
}

const caseSelect = `SELECT EXISTS(SELECT FROM guest_case_events e WHERE e.case_id=k.id AND e.action='open'
        AND k.host_mapping IS NOT NULL AND e.request->>'externalId'<>''),coalesce(k.host_mapping::text,''),NOT c.simulated,coalesce(k.stay_revision,0),k.id,k.property_id,k.connection_id,k.unit_id,coalesce(k.thread_id::text,''),coalesce(k.stay_id::text,''),
	p.name,u.name,c.channel,a.name,k.created_at,k.kind,k.category,k.severity,k.responsible,k.summary,k.rule_version,
	k.submit_until,k.respond_until,k.dispute_until,k.basis,k.remedy,k.currency,k.requested,k.approved,k.state,
	coalesce(k.external_id,''),k.settlement,k.revision
	FROM guest_cases k JOIN properties p ON p.id=k.property_id JOIN booking_units u ON u.id=k.unit_id AND u.property_id=p.id
	JOIN booking_connections c ON c.id=k.connection_id JOIN users a ON a.id=c.manager_id `

// All reads and writes require the connecting Admin, current membership
// and a confirmed listing for this exact unit. Lock in booking-policy order.
func loadGuestCase(ctx context.Context, tx pgx.Tx, admin, id string) (guestCase, bookingPolicy, error) {
	var k guestCase
	var p bookingPolicy
	if !validID(id) {
		return k, p, pgx.ErrNoRows
	}
	var connection, property, unit, mapping string
	err := tx.QueryRow(ctx, `SELECT connection_id,property_id,unit_id,coalesce(host_mapping::text,'') FROM guest_cases WHERE id=$1 AND created_by=$2`, id, admin).Scan(&connection, &property, &unit, &mapping)
	if err != nil {
		return k, p, err
	}
	p, err = loadServicePolicy(ctx, tx, admin, connection, property, unit, mapping, b.OpClaims)
	if err != nil {
		return k, p, err
	}
	if err = lockReservationUnit(ctx, tx, p, unit); err != nil {
		return k, p, err
	}
	rows, err := tx.Query(ctx, caseSelect+` WHERE k.id=$1 FOR UPDATE OF k`, id)
	if err != nil {
		return k, p, err
	}
	k, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[guestCase])
	return k, p, err
}

type caseCommand struct {
	Mapping         string     `json:"mappingId,omitempty"`
	Listing         string     `json:"listing,omitempty"`
	Room            string     `json:"room,omitempty"`
	External        string     `json:"externalId,omitempty"`
	Receipt         string     `json:"receipt,omitempty"`
	Deadline        *time.Time `json:"deadline,omitempty"`
	ID              string     `json:"id"`
	Action          string     `json:"action"`
	Revision        int64      `json:"revision"`
	ConnectionID    string     `json:"connectionId,omitempty"`
	PropertyID      string     `json:"propertyId,omitempty"`
	UnitID          string     `json:"unitId,omitempty"`
	ThreadID        string     `json:"threadId,omitempty"`
	StayID          string     `json:"stayId,omitempty"`
	Kind            string     `json:"kind,omitempty"`
	Category        string     `json:"category,omitempty"`
	Severity        string     `json:"severity,omitempty"`
	Responsible     string     `json:"responsible,omitempty"`
	Note            string     `json:"note,omitempty"`
	Basis           string     `json:"basis,omitempty"`
	Remedy          string     `json:"remedy,omitempty"`
	Currency        string     `json:"currency,omitempty"`
	Amount          *int64     `json:"amount,omitempty"`
	InspectionEvent string     `json:"inspectionEvent,omitempty"`
	WorkerClaimID   string     `json:"workerClaimId,omitempty"`
	ProposalID      string     `json:"proposalId,omitempty"`
	Lost            bool       `json:"lost,omitempty"`
}

func (in caseCommand) open(ctx context.Context, tx pgx.Tx, admin string) error {
	if in.Action != "open" || in.Revision != 0 || !validID(in.ConnectionID) || !validID(in.PropertyID) || !validID(in.UnitID) ||
		!slices.Contains(caseCategories[in.Kind], in.Category) || !slices.Contains([]string{"minor", "major", "critical"}, in.Severity) ||
		!slices.Contains([]string{"admin", "guest", "host", "channel"}, in.Responsible) || !guestText(in.Note) {
		return invalidBooking("Choose a mapped unit, category, severity and responsibility. Include a summary.")
	}
	p, err := loadServicePolicy(ctx, tx, admin, in.ConnectionID, in.PropertyID, in.UnitID, in.Mapping, b.OpClaims)
	if err != nil {
		return err
	}
	if err = lockReservationUnit(ctx, tx, p, in.UnitID); err != nil {
		return err
	}
	if in.ThreadID != "" {
		t, err := p.caseThread(ctx, tx, in.ThreadID)
		if err != nil {
			return err
		}
		if t.ConnectionID != p.connection || t.UnitID != in.UnitID {
			return pgx.ErrNoRows
		}
		if t.Ambiguous {
			return workConflict("Verify this conversation before opening a case.")
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO guest_cases(id,property_id,connection_id,unit_id,thread_id,created_by,kind,category,severity,responsible,summary,rule_version,submit_until,host_mapping)
		SELECT $1,$2,c.id,$3,nullif($4,'')::uuid,$5,$6,$7,$8,$9,$10,
		CASE WHEN $12<>'' THEN 'channel-verification' WHEN c.channel='airbnb' AND $6='host' THEN 'airbnb-resolution-pilot-1'
		     WHEN c.channel='vrbo' AND $7='damage_deposit' THEN 'vrbo-deposit-pilot-1'
		     ELSE 'general-pilot-1' END,now(),nullif($12,'')::uuid
		FROM booking_connections c WHERE c.id=$11 ON CONFLICT(id) DO NOTHING`,
		in.ID, p.property, in.UnitID, in.ThreadID, admin, in.Kind, in.Category, in.Severity, in.Responsible, in.Note, p.connection, in.Mapping)
	return err
}

type caseView struct {
	Destination string `json:"destination,omitempty"`
	Listing     string `json:"listing,omitempty"`
	Room        string `json:"room,omitempty"`
	guestCase
	History            json.RawMessage              `json:"history"`
	Photos             json.RawMessage              `json:"photos"`
	Claims             json.RawMessage              `json:"claims"`
	Stays              json.RawMessage              `json:"stays"`
	Routes             map[b.Operation]bookingRoute `json:"routes"`
	Pending            *bookingProposal             `json:"pending,omitempty"`
	ReceiptRestriction string                       `json:"receiptRestriction,omitempty"`
	Restriction        string                       `json:"restriction"`
}

func (k guestCase) view(ctx context.Context, tx pgx.Tx, p bookingPolicy) (caseView, error) {
	var damage any
	v := caseView{guestCase: k, Routes: map[b.Operation]bookingRoute{}}
	if p.service != nil {
		v.Destination, v.Listing, v.Room = p.service.profile.Guide.Claims, p.service.listing, p.service.room
		if p.service.account.Channel == b.Vrbo && k.Kind == "host" {
			damage = p.service.rental().Damage
		}
	}
	for _, op := range []b.Operation{b.OpClaims, b.OpClaimStatus, b.OpSubmitClaim, b.OpRespondToClaim, b.OpEscalateClaim} {
		v.Routes[op] = p.Routes[op]
	}
	var err error
	v.Pending, err = k.pending(ctx, tx)
	if err != nil {
		return v, err
	}
	var candidate string
	if k.ThreadID != "" {
		t, err := p.caseThread(ctx, tx, k.ThreadID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return v, err
		}
		if err != nil || t.Ambiguous || t.ConnectionID != k.ConnectionID || t.UnitID != k.UnitID {
			v.ThreadID = ""
			v.Restriction = "The conversation expired or needs review. Use manual follow-up."
		} else {
			candidate = t.StayID
		}
	}
	err = tx.QueryRow(ctx, `SELECT
		(SELECT coalesce(json_agg(json_build_object('revision',e.revision,'action',e.action,'at',e.recorded_at,'actor',a.name,
			'note',e.request->>'note','receipt',e.request->>'receipt','deadline',e.request->>'deadline','amount',e.request->'amount','currency',e.request->>'currency','outcome',e.outcome,'reason',e.reason,
			'inspectionEvent',e.inspection_event,'workerClaimId',e.worker_claim_id) ORDER BY e.revision DESC),'[]')
			FROM guest_case_events e JOIN users a ON a.id=e.actor WHERE e.case_id=$1),
		(SELECT coalesce(json_agg(json_build_object('id',e.operation,'name',j.title,'at',e.created_at) ORDER BY e.created_at DESC),'[]')
			FROM inspection_events e JOIN inspections i ON i.id=e.inspection JOIN jobs j ON j.id=i.job_id
			WHERE j.property_id=$2 AND j.withdrawn_at IS NULL AND octet_length(e.photo)>0),
		(SELECT coalesce(json_agg(json_build_object('id',w.id,'name',j.title,'at',w.created_at) ORDER BY w.created_at DESC),'[]')
			FROM worker_claims w JOIN jobs j ON j.id=w.job_id WHERE w.property_id=$2 AND j.withdrawn_at IS NULL),
		(SELECT coalesce(json_agg(json_build_object('id',s.id,'name',substr(s.identity,6),'state',s.state,'arrival',s.arrival,'damage',$8::jsonb->substr(s.identity,6)) ORDER BY s.arrival DESC),'[]')
			FROM booking_sync_stays s WHERE s.connection_id=$3 AND s.unit_id=$4 AND s.kind='reservation.read'
			AND ($5 OR s.id=nullif($6,'')::uuid) AND ($7='' OR EXISTS(
            SELECT FROM booking_current_sources e WHERE e.mapping_id=nullif($7,'')::uuid AND e.stay_id=s.id AND e.kind='reservation.read')) )`, k.ID, k.PropertyID, k.ConnectionID, k.UnitID, k.ThreadID == "", candidate, k.Mapping, damage).Scan(&v.History, &v.Photos, &v.Claims, &v.Stays)
	if err != nil {
		return v, err
	}
	if p.service != nil && v.Pending != nil {
		v.ReceiptRestriction, err = k.receiptRestriction(ctx, tx, p)
		if err != nil {
			return v, err
		}
	}
	if v.Restriction == "" {
		v.Restriction, err = k.restriction(ctx, tx, p, time.Now())
	}
	return v, err
}

func (a *app) guestCases(w http.ResponseWriter, r *http.Request, u user) {
	w.Header().Set("Cache-Control", "private, no-store")
	if u.Role != "manager" {
		missing(w)
		return
	}
	id, file := r.PathValue("id"), r.PathValue("photo")
	if file == "" && r.Header.Get("X-Reve-Profile") != u.ID {
		writeError(w, 409, "Reload your current workspace.")
		return
	}
	post := r.Method == http.MethodPost
	var in caseCommand
	if post && !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	var result any
	var photo []byte
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		if id == "" && !post {
			props, err := bookingProperties(ctx, tx, u.ID)
			if err != nil {
				return err
			}
			access, err := servicePolicies(ctx, tx, u.ID, "", b.OpClaims)
			if err != nil {
				return err
			}
			rows, err := tx.Query(ctx, caseSelect+` WHERE `+managedBookingConnection+` AND k.created_by=$1 AND p.id=ANY($2::uuid[])
				AND EXISTS(SELECT FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key
					WHERE m.unit_id=u.id AND l.connection_id=c.id AND m.ended_at IS NULL AND l.state='confirmed')
				ORDER BY k.state='resolved',k.created_at DESC`, u.ID, props)
			list, err := collect(rows, err, pgx.RowToStructByPos[guestCase])
			list = slices.DeleteFunc(list, func(k guestCase) bool { return k.Mapping != "" && access[k.Mapping].service == nil })
			result = map[string]any{"cases": list, "categories": caseCategories}
			return err
		}
		if post {
			if !validID(in.ID) {
				return invalidBooking("Use a stable operation ID.")
			}
			if id == "" {
				if err := in.open(ctx, tx, u.ID); err != nil {
					return err
				}
				id = in.ID
			}
		}
		k, p, err := loadGuestCase(ctx, tx, u.ID, id)
		if err != nil {
			return err
		}
		if file != "" {
			if !validID(file) {
				return pgx.ErrNoRows
			}
			return tx.QueryRow(ctx, `SELECT e.photo FROM guest_case_events h JOIN inspection_events e ON e.operation=h.inspection_event
				JOIN inspections i ON i.id=e.inspection JOIN jobs j ON j.id=i.job_id
				WHERE h.case_id=$1 AND e.operation=$2 AND j.property_id=$3 AND j.withdrawn_at IS NULL AND octet_length(e.photo)>0`,
				k.ID, file, k.PropertyID).Scan(&photo)
		}
		if post {
			if err = k.apply(ctx, tx, p, in); err != nil {
				return err
			}
			k, p, err = loadGuestCase(ctx, tx, u.ID, id)
			if err != nil {
				return err
			}
		}
		result, err = k.view(ctx, tx, p)
		return err
	})
	if file != "" && err == nil {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Write(photo)
		return
	}
	writeRecord(w, result, err)
}
