package main

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

type notification struct {
	ID             string     `json:"id" db:"id"`
	Kind           string     `json:"kind" db:"kind"`
	PropertyID     string     `json:"propertyId" db:"property_id"`
	PropertyName   string     `json:"propertyName" db:"property_name"`
	RecordID       string     `json:"recordId" db:"record_id"`
	ConversationID *string    `json:"conversationId,omitempty" db:"conversation_id"`
	Title          string     `json:"title" db:"title"`
	CreatedAt      time.Time  `json:"createdAt" db:"created_at"`
	ReadAt         *time.Time `json:"readAt,omitempty" db:"read_at"`
}

type notificationPreferenceInput struct {
	IncomeEnabled *bool    `json:"incomeEnabled"`
	ServiceMode   string   `json:"serviceMode"`
	ServiceTypes  []string `json:"serviceTypes"`
}

type notificationPreferences struct {
	IncomeEnabled         bool     `json:"incomeEnabled"`
	ServiceMode           string   `json:"serviceMode"`
	ServiceTypes          []string `json:"serviceTypes"`
	AvailableServiceTypes []string `json:"availableServiceTypes"`
}

func ownerNotifications(w http.ResponseWriter, account user) bool {
	if account.Role != "owner" {
		writeError(w, http.StatusForbidden, "Notifications are available to owners.")
		return false
	}
	return true
}

// Chat recipients can get, acknowledge, and follow their push target without
// expanding the owner property inbox to manager and worker accounts.
const notificationAudience = `(n.kind <> 'chat_message' OR EXISTS (
	SELECT FROM chat_messages message JOIN conversations thread ON thread.id=message.conversation_id
	JOIN users recipient ON recipient.id=n.recipient_id LEFT JOIN jobs assigned ON assigned.id=thread.job_id
	WHERE message.id=n.record_id AND (recipient.role='manager' OR
		(recipient.role='owner' AND thread.job_id IS NULL) OR
		(recipient.role='worker' AND assigned.worker_id=recipient.id AND assigned.withdrawn_at IS NULL))))`

const notificationsQuery = `SELECT n.id,n.kind,n.property_id,p.name AS property_name,
	n.record_id,m.conversation_id,CASE n.kind
		WHEN 'income_received' THEN 'Income received'
		WHEN 'stock_due' THEN 'Supplies due within 24 hours'
 WHEN 'stock_overdue' THEN 'Supplies overdue'
 WHEN 'stock_assigned' THEN 'Supplies assigned'
 WHEN 'stock_handoff' THEN 'Supply handoff'
 WHEN 'schedule_changed' THEN 'Job schedule updated'
		WHEN 'chat_message' THEN 'New chat message'
		ELSE 'Service completed' END AS title,
	n.created_at,n.read_at
	FROM notifications n JOIN properties p ON p.id=n.property_id
	LEFT JOIN chat_messages m ON n.kind='chat_message' AND m.id=n.record_id
	WHERE n.recipient_id=$1 AND ` + notificationAudience

func (a *app) scheduleNotifications(w http.ResponseWriter, r *http.Request, account user) {
	rows, err := a.db.Query(r.Context(), notificationsQuery+` AND (n.kind='schedule_changed' OR n.kind LIKE 'stock_%') AND n.read_at IS NULL ORDER BY n.created_at DESC`, account.ID)
	result, err := collect(rows, err, pgx.RowToStructByName[notification])
	writeRecord(w, result, err)
}

func (a *app) listNotifications(w http.ResponseWriter, r *http.Request, account user) {
	if !ownerNotifications(w, account) {
		return
	}
	rows, err := a.db.Query(r.Context(), notificationsQuery+` ORDER BY n.created_at DESC,n.id DESC`, account.ID)
	result, err := collect(rows, err, pgx.RowToStructByName[notification])
	writeRecord(w, result, err)
}

func (a *app) getNotification(w http.ResponseWriter, r *http.Request, account user) {
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	rows, err := a.db.Query(r.Context(), notificationsQuery+` AND n.id=$2 AND ($3='owner' OR n.kind IN ('chat_message','schedule_changed','stock_assigned','stock_handoff','stock_due','stock_overdue'))`, account.ID, id, account.Role)
	if err != nil {
		serverError(w, err)
		return
	}
	result, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[notification])
	writeRecord(w, result, err)
}

func (a *app) readNotification(w http.ResponseWriter, r *http.Request, account user) {
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	result, err := a.db.Exec(r.Context(), `UPDATE notifications n SET read_at=COALESCE(read_at,now())
		WHERE recipient_id=$1 AND id=$2 AND ($3='owner' OR n.kind IN ('chat_message','schedule_changed','stock_assigned','stock_handoff','stock_due','stock_overdue')) AND `+notificationAudience, account.ID, id, account.Role)
	switch {
	case err != nil:
		serverError(w, err)
	case result.RowsAffected() == 0:
		missing(w)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func queryNotificationPreferences(ctx context.Context, db queryRow, propertyID, ownerID string) (notificationPreferences, error) {
	var result notificationPreferences
	err := db.QueryRow(ctx, `SELECT COALESCE(pref.income_enabled,true),COALESCE(pref.service_mode,'none'),
		COALESCE(pref.service_types,'{}'::text[]),
		ARRAY(SELECT service_type FROM (
			VALUES ('cleaning'),('guest_checkin'),('guest_checkout')
		) AS built_in(service_type) UNION
			SELECT COALESCE(t.service_type,'task') FROM jobs j JOIN job_plans plan ON plan.job_id=j.id
			LEFT JOIN checklist_versions v ON v.id=plan.checklist_version_id LEFT JOIN checklist_templates t ON t.id=v.template_id
			WHERE j.property_id=m.property_id
			UNION SELECT service_type FROM property_checklist_settings WHERE property_id=m.property_id
			UNION SELECT unnest(pref.service_types) ORDER BY service_type)
		FROM property_members m
		LEFT JOIN owner_notification_preferences pref ON pref.property_id=m.property_id AND pref.user_id=m.user_id
		WHERE m.property_id=$1 AND m.user_id=$2`, propertyID, ownerID).
		Scan(&result.IncomeEnabled, &result.ServiceMode, &result.ServiceTypes, &result.AvailableServiceTypes)
	return result, err
}

func (a *app) getNotificationPreferences(w http.ResponseWriter, r *http.Request, account user) {
	if !ownerNotifications(w, account) {
		return
	}
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	result, err := queryNotificationPreferences(r.Context(), a.db, id, account.ID)
	writeRecord(w, result, err)
}

func (a *app) setNotificationPreferences(w http.ResponseWriter, r *http.Request, account user) {
	if !ownerNotifications(w, account) {
		return
	}
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	var input notificationPreferenceInput
	if !readJSON(w, r, &input) {
		return
	}
	if input.IncomeEnabled == nil || len(input.ServiceTypes) > 100 ||
		(input.ServiceMode != "none" && input.ServiceMode != "all" && input.ServiceMode != "selected") ||
		(input.ServiceMode == "selected") != (len(input.ServiceTypes) > 0) {
		writeError(w, http.StatusBadRequest, "Choose income alerts and all, selected, or no service alerts.")
		return
	}
	serviceTypes := make([]string, 0, len(input.ServiceTypes))
	for _, service := range input.ServiceTypes {
		key := serviceKey(service)
		if !serviceTypePattern.MatchString(key) {
			writeError(w, http.StatusBadRequest, "Choose a valid service type.")
			return
		}
		serviceTypes = append(serviceTypes, key)
	}
	slices.Sort(serviceTypes)
	serviceTypes = slices.Compact(serviceTypes)
	ctx := r.Context()
	var result notificationPreferences
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		changed, err := tx.Exec(ctx, `INSERT INTO owner_notification_preferences
			(property_id,user_id,income_enabled,service_mode,service_types)
			SELECT property_id,user_id,$3,$4,$5 FROM property_members WHERE property_id=$1 AND user_id=$2
			ON CONFLICT (property_id,user_id) DO UPDATE SET income_enabled=excluded.income_enabled,
				service_mode=excluded.service_mode,service_types=excluded.service_types`,
			id, account.ID, *input.IncomeEnabled, input.ServiceMode, serviceTypes)
		if err != nil {
			return err
		}
		if changed.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		result, err = queryNotificationPreferences(ctx, tx, id, account.ID)
		return err
	})
	writeRecord(w, result, err)
}

// An inbox item and its pending deliveries commit with the original event.
// Replays use the same item, even if an owner has since changed preferences.
func notifyPropertyOwners(ctx context.Context, tx pgx.Tx, propertyID, kind, recordID, serviceType string) error {
	_, err := tx.Exec(ctx, `WITH added AS (
		INSERT INTO notifications (recipient_id,property_id,kind,record_id)
		SELECT m.user_id,m.property_id,$2,$3
		FROM property_members m JOIN users u ON u.id=m.user_id AND u.role='owner'
		LEFT JOIN owner_notification_preferences pref ON pref.user_id=m.user_id AND pref.property_id=m.property_id
		WHERE m.property_id=$1 AND (
			($2='income_received' AND COALESCE(pref.income_enabled,true))
			OR ($2='service_completed' AND (pref.service_mode='all'
				OR (pref.service_mode='selected' AND $4=ANY(pref.service_types))))
		)
		ON CONFLICT (recipient_id,kind,record_id) DO NOTHING RETURNING id,recipient_id
	) `+enqueueNotificationPush, propertyID, kind, recordID, serviceType)
	return err
}

const enqueueNotificationPush = `INSERT INTO notification_push_outbox (notification_id,device_id)
	SELECT added.id,d.id FROM added JOIN android_push_devices d ON d.recipient_id IS NULL OR d.recipient_id=added.recipient_id
    JOIN sessions s ON d.session_hash=s.token_hash AND coalesce(d.recipient_id,s.user_id)=added.recipient_id
	WHERE s.expires_at > now() AND d.refreshed_at > now() - interval '30 days' FOR KEY SHARE OF d`

func notifyChatAudience(ctx context.Context, tx pgx.Tx, thread conversation, authorID, messageID string) error {
	_, err := tx.Exec(ctx, `WITH added AS (
		INSERT INTO notifications (recipient_id,property_id,kind,record_id)
		SELECT m.user_id,m.property_id,'chat_message',$4 FROM property_members m
		JOIN users u ON u.id=m.user_id LEFT JOIN jobs j ON j.id=$3::uuid
		WHERE m.property_id=$1 AND m.user_id<>$2 AND (
			u.role='manager' OR (u.role='owner' AND j.id IS NULL) OR
			(u.role='worker' AND j.worker_id=u.id))
		ON CONFLICT (recipient_id,kind,record_id) DO NOTHING RETURNING id,recipient_id
	) `+enqueueNotificationPush, thread.PropertyID, authorID, thread.JobID, messageID)
	return err
}
