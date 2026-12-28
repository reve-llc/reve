package main

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const chatPageSize = 50

type conversation struct {
	LatestSequence int64   `json:"-" db:"latest_sequence"`
	ID             string  `json:"id" db:"id"`
	PropertyID     string  `json:"propertyId" db:"property_id"`
	PropertyName   string  `json:"propertyName" db:"property_name"`
	JobID          *string `json:"jobId,omitempty" db:"job_id"`
	Subject        string  `json:"subject" db:"subject"`
	UnreadCount    int     `json:"unreadCount" db:"unread_count"`
}

type chatReferenceInput struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

type chatReference struct {
	chatReferenceInput
	Label string  `json:"label"`
	JobID *string `json:"jobId,omitempty"`
}

type chatTarget struct {
	Conversation conversation   `json:"conversation"`
	Reference    *chatReference `json:"reference,omitempty"`
}

type chatMessage struct {
	ID        string         `json:"id" db:"id"`
	Sequence  int64          `json:"sequence" db:"sequence"`
	AuthorID  string         `json:"authorId" db:"author_id"`
	Author    string         `json:"author" db:"author"`
	Text      string         `json:"text" db:"body"`
	CreatedAt time.Time      `json:"createdAt" db:"created_at"`
	Reference *chatReference `json:"reference,omitempty" db:"reference"`
}

type chatPage struct {
	Messages   []chatMessage `json:"messages"`
	HasEarlier bool          `json:"hasEarlier"`
}

type chatDraft struct {
	OperationID string              `json:"operationId"`
	Text        string              `json:"text"`
	Reference   *chatReferenceInput `json:"reference"`
}

const conversationQuery = `SELECT c.id,c.property_id,p.name AS property_name,c.job_id,c.subject,
	COALESCE((SELECT max(m.sequence) FROM chat_messages m WHERE m.conversation_id=c.id),0) AS latest_sequence,
	(SELECT count(*) FROM chat_messages m
	 WHERE m.conversation_id=c.id AND m.author_id<>$1 AND m.sequence>COALESCE(r.through_sequence,0)) AS unread_count
	FROM conversations c JOIN properties p ON p.id=c.property_id LEFT JOIN jobs j ON j.id=c.job_id
	LEFT JOIN chat_reads r ON r.conversation_id=c.id AND r.user_id=$1
	WHERE ` + chatVisible

func (a *app) listConversations(w http.ResponseWriter, r *http.Request, account user) {
	rows, err := a.db.Query(r.Context(), conversationQuery+` ORDER BY
		latest_sequence DESC,
		p.name,c.subject,c.id`, account.ID, account.Role)
	result, err := collect(rows, err, pgx.RowToStructByName[conversation])
	writeRecord(w, result, err)
}

func getChat(ctx context.Context, db jobQueryer, account user, id string, lock bool) (conversation, error) {
	query := conversationQuery + ` AND c.id=$3`
	if lock {
		// Per-thread serialization makes message order match commit order for read cursors.
		query += ` FOR NO KEY UPDATE OF c`
	}
	rows, err := db.Query(ctx, query, account.ID, account.Role, id)
	if err != nil {
		return conversation{}, err
	}
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[conversation])
}

func (a *app) getConversation(w http.ResponseWriter, r *http.Request, account user) {
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	result, err := getChat(r.Context(), a.db, account, id, false)
	writeRecord(w, result, err)
}

// Canonical targets are resolved by the server. The same query supplies link
// labels when reading history, so a changed record cannot expose a stale link.
const chatReferenceQuery = `
	SELECT target.property_id,target.job_id,target.label,target.worker_id FROM (
		SELECT j.property_id,j.id AS job_id,j.title AS label,j.worker_id
		FROM jobs j LEFT JOIN job_work work ON work.job_id=j.id
		WHERE j.id=ref.id AND (ref.kind='job' OR (ref.kind='service' AND work.state='completed'))
		UNION ALL
		SELECT j.property_id,j.id,CASE c.kind WHEN 'supplies' THEN 'Supplies claim' ELSE 'Service claim' END,j.worker_id
		FROM worker_claims c JOIN jobs j ON j.id=c.job_id AND j.worker_id=c.worker_id
		WHERE ref.kind='claim' AND c.id=ref.id
		UNION ALL
		SELECT property_id,NULL::uuid,category || ' · Spending request',NULL::uuid
		FROM spending_requests WHERE ref.kind='spending' AND id=ref.id
		UNION ALL
		SELECT property_id,NULL::uuid,'Income receipt',NULL::uuid
		FROM income_receipts WHERE ref.kind='income' AND id=ref.id
	) target`

func validChatReference(ref *chatReferenceInput) bool {
	if ref == nil {
		return true
	}
	ref.ID = strings.ToLower(ref.ID)
	return validID(ref.ID) && slices.Contains([]string{"job", "service", "claim", "spending", "income"}, ref.Kind)
}

func resolveChatReference(ctx context.Context, tx pgx.Tx, ref chatReferenceInput) (chatReference, string, *string, error) {
	result := chatReference{chatReferenceInput: ref}
	var propertyID string
	var workerID *string
	err := tx.QueryRow(ctx, `SELECT target.* FROM (SELECT $1::text AS kind,$2::uuid AS id) ref
		CROSS JOIN LATERAL (`+chatReferenceQuery+`) target`, ref.Kind, ref.ID).
		Scan(&propertyID, &result.JobID, &result.Label, &workerID)
	return result, propertyID, workerID, err
}

func validForChat(scope, kind string) bool {
	if scope == "property" {
		return kind != "claim"
	}
	return scope == "job" && (kind == "job" || kind == "service" || kind == "claim")
}

func (a *app) openConversation(w http.ResponseWriter, r *http.Request, account user) {
	var input struct {
		Scope      string              `json:"scope"`
		PropertyID string              `json:"propertyId"`
		Reference  *chatReferenceInput `json:"reference"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	input.PropertyID = strings.ToLower(input.PropertyID)
	if (input.Scope != "property" && input.Scope != "job") ||
		(input.PropertyID != "" && !validID(input.PropertyID)) || !validChatReference(input.Reference) ||
		(input.Scope == "job" && input.Reference == nil) || (input.PropertyID == "" && input.Reference == nil) {
		writeError(w, http.StatusBadRequest, "Choose a property or job to discuss.")
		return
	}
	var result chatTarget
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		var jobID *string
		propertyID := input.PropertyID
		if ref := input.Reference; ref != nil {
			if !validForChat(input.Scope, ref.Kind) {
				return pgx.ErrNoRows
			}
			reference, sourceProperty, workerID, err := resolveChatReference(ctx, tx, *ref)
			if err != nil {
				return err
			}
			if propertyID != "" && propertyID != sourceProperty {
				return pgx.ErrNoRows
			}
			if input.Scope == "job" {
				jobID = reference.JobID
				if account.Role == "owner" || (account.Role == "worker" && (workerID == nil || *workerID != account.ID)) {
					return pgx.ErrNoRows
				}
			}
			result.Reference = &reference
			propertyID = sourceProperty
		}
		if jobID == nil && account.Role == "worker" {
			return pgx.ErrNoRows
		}
		// The property row also serializes first opens while allowing existing
		// conversation IDs, including older records, to stay addressable.
		var subject string
		err := tx.QueryRow(ctx, `SELECT p.name FROM properties p WHERE p.id=$3 AND `+propertyMember+
			` AND $2 IN ('owner','manager','worker') FOR NO KEY UPDATE OF p`, account.ID, account.Role, propertyID).Scan(&subject)
		if err != nil {
			return err
		}
		if jobID != nil {
			if err := tx.QueryRow(ctx, `SELECT title FROM jobs WHERE id=$1`, jobID).Scan(&subject); err != nil {
				return err
			}
		}
		var id string
		err = tx.QueryRow(ctx, `SELECT id FROM conversations
			WHERE property_id=$1 AND job_id IS NOT DISTINCT FROM $2::uuid ORDER BY id LIMIT 1`, propertyID, jobID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `INSERT INTO conversations(property_id,job_id,subject)
				VALUES($1,$2,$3) RETURNING id`, propertyID, jobID, subject).Scan(&id)
		}
		if err != nil {
			return err
		}
		result.Conversation, err = getChat(ctx, tx, account, id, false)
		return err
	})
	writeRecord(w, result, err)
}

const messagesQuery = `SELECT m.id,m.sequence,m.author_id,u.name AS author,m.body,m.created_at,
	CASE WHEN target.property_id IS NOT NULL THEN jsonb_strip_nulls(jsonb_build_object(
		'kind',m.reference_kind,'id',m.reference_id,'label',target.label,'jobId',target.job_id)) END AS reference
	FROM chat_messages m JOIN users u ON u.id=m.author_id JOIN conversations c ON c.id=m.conversation_id
	CROSS JOIN LATERAL (SELECT m.reference_kind AS kind,m.reference_id AS id) ref
	LEFT JOIN LATERAL (` + chatReferenceQuery + `) target
		ON target.property_id=c.property_id AND (
			(c.job_id IS NULL AND m.reference_kind<>'claim') OR c.job_id=target.job_id)
	WHERE m.conversation_id=$1`

func (a *app) listChatMessages(w http.ResponseWriter, r *http.Request, account user) {
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	var before int64
	if cursor := r.URL.Query().Get("before"); cursor != "" {
		var err error
		before, err = strconv.ParseInt(cursor, 10, 64)
		if err != nil || before <= 0 {
			writeError(w, http.StatusBadRequest, "Choose a valid message position.")
			return
		}
	}
	// The transaction takes one snapshot, so a scope change cannot reveal messages
	// between authorizing the conversation and reading its history.
	var result chatPage
	ctx := r.Context()
	err := pgx.BeginTxFunc(ctx, a.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if _, err := getChat(ctx, tx, account, id, false); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, messagesQuery+` AND ($2=0 OR m.sequence<$2)
			ORDER BY m.sequence DESC LIMIT $3`, id, before, chatPageSize+1)
		result.Messages, err = collect(rows, err, pgx.RowToStructByName[chatMessage])
		if err != nil {
			return err
		}
		result.HasEarlier = len(result.Messages) > chatPageSize
		if result.HasEarlier {
			result.Messages = result.Messages[:chatPageSize]
		}
		slices.Reverse(result.Messages)
		return nil
	})
	writeRecord(w, result, err)
}

func operationMatches(ctx context.Context, tx pgx.Tx, account user, id string, draft chatDraft) (string, error) {
	var messageID, conversationID, body string
	var kind, refID *string
	err := tx.QueryRow(ctx, `SELECT id,conversation_id,body,reference_kind,reference_id
		FROM chat_messages WHERE author_id=$1 AND operation_id=$2`, account.ID, draft.OperationID).
		Scan(&messageID, &conversationID, &body, &kind, &refID)
	if err != nil {
		return "", err
	}
	referenceMatches := draft.Reference == nil && kind == nil && refID == nil ||
		draft.Reference != nil && kind != nil && refID != nil &&
			draft.Reference.Kind == *kind && draft.Reference.ID == *refID
	if conversationID != id || body != draft.Text || !referenceMatches {
		return "", workConflict("This message was already sent with different content.")
	}
	return messageID, nil
}

func (a *app) sendChatMessage(w http.ResponseWriter, r *http.Request, account user) {
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	id = strings.ToLower(id)
	var draft chatDraft
	if !readJSON(w, r, &draft) {
		return
	}
	draft.Text = strings.TrimSpace(draft.Text)
	if !validID(draft.OperationID) || !validChatReference(draft.Reference) ||
		draft.Text == "" || len(draft.Text) > 4000 || strings.ContainsRune(draft.Text, 0) {
		writeError(w, http.StatusBadRequest, "Enter a message of up to 4,000 bytes.")
		return
	}
	var message chatMessage
	var created bool
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		thread, err := getChat(ctx, tx, account, id, true)
		if err != nil {
			return err
		}
		var member string
		if err := tx.QueryRow(ctx, `SELECT user_id FROM property_members
			WHERE property_id=$1 AND user_id=$2 FOR KEY SHARE`, thread.PropertyID, account.ID).Scan(&member); err != nil {
			return err
		}
		messageID, err := operationMatches(ctx, tx, account, id, draft)
		if errors.Is(err, pgx.ErrNoRows) {
			var kind, refID *string
			if ref := draft.Reference; ref != nil {
				reference, propertyID, _, err := resolveChatReference(ctx, tx, *ref)
				if err != nil {
					return err
				}
				if propertyID != thread.PropertyID || (thread.JobID == nil && !validForChat("property", ref.Kind)) ||
					(thread.JobID != nil && (!validForChat("job", ref.Kind) || reference.JobID == nil || *thread.JobID != *reference.JobID)) {
					return pgx.ErrNoRows
				}
				kind, refID = &ref.Kind, &ref.ID
			}
			err = tx.QueryRow(ctx, `INSERT INTO chat_messages
				(conversation_id,author_id,operation_id,body,reference_kind,reference_id)
				VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT (author_id,operation_id) DO NOTHING RETURNING id`,
				id, account.ID, draft.OperationID, draft.Text, kind, refID).Scan(&messageID)
			created = err == nil
			if errors.Is(err, pgx.ErrNoRows) {
				messageID, err = operationMatches(ctx, tx, account, id, draft)
			}
		}
		if err != nil {
			return err
		}
		if created {
			if err := notifyChatAudience(ctx, tx, thread, account.ID, messageID); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, messagesQuery+` AND m.id=$2`, id, messageID)
		if err != nil {
			return err
		}
		message, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[chatMessage])
		return err
	})
	if err != nil {
		var fault *workFault
		if errors.As(err, &fault) {
			writeError(w, fault.status, fault.message)
			return
		}
		writeRecord(w, message, err)
		return
	}
	if created {
		writeJSON(w, http.StatusCreated, message)
	} else {
		writeJSON(w, http.StatusOK, message)
	}
}

func (a *app) readConversation(w http.ResponseWriter, r *http.Request, account user) {
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	var input struct {
		Through int64 `json:"through"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if input.Through <= 0 {
		writeError(w, http.StatusBadRequest, "Choose a valid message position.")
		return
	}
	result, err := a.db.Exec(r.Context(), `INSERT INTO chat_reads(conversation_id,user_id,through_sequence)
		SELECT c.id,$1,m.sequence FROM conversations c JOIN properties p ON p.id=c.property_id
		LEFT JOIN jobs j ON j.id=c.job_id JOIN chat_messages m ON m.conversation_id=c.id
		WHERE c.id=$3 AND m.sequence=$4 AND `+chatVisible+`
		ON CONFLICT (conversation_id,user_id) DO UPDATE
		SET through_sequence=GREATEST(chat_reads.through_sequence,excluded.through_sequence)`, account.ID, account.Role, id, input.Through)
	switch {
	case err != nil:
		serverError(w, err)
	case result.RowsAffected() == 0:
		missing(w)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
