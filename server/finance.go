package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/reve-llc/reve/server/agreement"
	"github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/payment"
	"github.com/reve-llc/reve/server/reconciliation"
)

type sourceMapping struct {
	Counterparty string `json:"counterparty"`
	Kind         string `json:"kind"`
	Property     string `json:"property"`
	Owner        string `json:"owner"`
	Category     string `json:"category"`
}

type financeCommand struct {
	Booking      *bookingAllocation      `json:"booking,omitempty"`
	Mappings     []sourceMapping         `json:"mappings"`
	Participants map[string]string       `json:"participants"`
	Bills        []string                `json:"bills"`
	Operation    string                  `json:"operation"`
	Action       string                  `json:"action"`
	ID           string                  `json:"id"`
	IDs          []string                `json:"ids"`
	Property     string                  `json:"property"`
	Owner        string                  `json:"owner"`
	Account      string                  `json:"account"`
	Start        string                  `json:"start"`
	End          string                  `json:"end"`
	Mode         string                  `json:"mode"`
	Workflow     string                  `json:"workflow"`
	Filename     string                  `json:"filename"`
	File         []byte                  `json:"file"`
	Note         string                  `json:"note"`
	Terms        agreement.Terms         `json:"terms"`
	Record       integration.Transaction `json:"record"`
	Rule         payment.Rule            `json:"rule"`
	Parts        []reconciliation.Split  `json:"parts"`
}

type financeWork struct {
	context.Context
	pgx.Tx
	user user
	financeCommand
	preview *sourcePreview
	mapped  map[[2]string]sourceMapping
}
type financeProblem string

func (p financeProblem) Error() string { return string(p) }

const invalidFinance = financeProblem("Check the selected record, amounts, permissions and workflow status.")

func (f *financeWork) exec(sql string, args ...any) error {
	tag, err := f.Exec(f.Context, sql, args...)
	if err == nil && tag.RowsAffected() == 0 {
		return invalidFinance
	}
	return err
}
func (f *financeWork) row(sql string, args ...any) pgx.Row {
	return f.QueryRow(f.Context, sql, args...)
}
func (f *financeWork) event(id, rule, outcome string) error {
	return f.exec(`INSERT INTO finance_events(operation,event,rule,outcome) VALUES($1,$2,nullif($3,'')::uuid,$4)`, f.Operation, id, rule, outcome)
}
func (f *financeWork) member(property, profile, role string) bool {
	var allowed bool
	return validID(property) && validID(profile) && f.row(`SELECT EXISTS(SELECT FROM property_members m JOIN users u ON u.id=m.user_id WHERE m.property_id=$1 AND u.id=$2 AND u.role=$3)`, property, profile, role).Scan(&allowed) == nil && allowed
}

func (a *app) finance(w http.ResponseWriter, r *http.Request, u user) {
	if u.Role != "manager" && u.Role != "owner" {
		missing(w)
		return
	}
	if r.Method == "GET" {
		a.financeView(w, r, u)
		return
	}
	var c financeCommand
	if !readJSONLimit(w, r, &c, 12<<20) {
		return
	}
	if err := checkWorkday(r.Context(), a.db, u.loginID, c.Action != "discuss"); err != nil {
		writeRecord(w, nil, err)
		return
	}
	if !validID(c.Operation) || u.Role == "owner" && c.Action != "confirm" && c.Action != "approve" && c.Action != "discuss" {
		missing(w)
		return
	}
	if (strings.HasPrefix(c.Action, "booking.") || c.Action == "rule" && c.Workflow == "booking") && r.Header.Get("X-Reve-Profile") != u.ID {
		writeError(w, 409, "Reload the current workspace.")
		return
	}
	raw, _ := json.Marshal(c)
	fingerprint := sha256.Sum256(raw)
	// Reports sends the stored account verbatim. Storage issues use a
	// generated mixed-case identifier, including in existing posted history.
	if company, storage := strings.CutPrefix(c.Account, "Storage "); c.Action != "close" || !storage || !validID(company) {
		c.Account = reconciliation.Normalize(c.Account)
	}
	c.Note = strings.TrimSpace(c.Note)
	if strings.HasPrefix(c.Account, "MOCK:") || len(c.Account) > 150 {
		writeError(w, 400, "Use a real account identifier.")
		return
	}
	f := financeWork{Context: r.Context(), user: u, financeCommand: c}
	if c.Action == "upload" || c.Action == "statement" {
		if err := f.extract(); err != nil {
			writeError(w, 400, err.Error())
			return
		}
	}
	err := pgx.BeginFunc(r.Context(), a.db, func(tx pgx.Tx) error {
		f.Tx = tx
		tag, err := tx.Exec(f.Context, `INSERT INTO finance_operations(id,actor,action,fingerprint) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, c.Operation, u.ID, c.Action, fingerprint[:])
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var stored []byte
			if err := f.row("SELECT fingerprint FROM finance_operations WHERE id=$1 AND actor=$2", c.Operation, u.ID).Scan(&stored); err != nil || !bytes.Equal(stored, fingerprint[:]) {
				return invalidFinance
			}
			return nil
		}
		if err := f.lockBook(); err != nil {
			return err
		}
		return f.apply()
	})
	var p financeProblem
	var dbErr *pgconn.PgError
	switch {
	case err == nil:
		writeJSON(w, 200, map[string]string{"operation": c.Operation})
	case errors.As(err, &p):
		writeError(w, 409, p.Error())
	case errors.Is(err, pgx.ErrNoRows) || errors.As(err, &dbErr) && (strings.HasPrefix(dbErr.Code, "23") || strings.HasPrefix(dbErr.Code, "22")):
		writeError(w, 409, invalidFinance.Error())
	default:
		serverError(w, err)
	}
}

func (f *financeWork) apply() error {
	c := f.financeCommand
	actor := f.user.ID
	if c.Property != "" && !f.member(c.Property, actor, f.user.Role) {
		return invalidFinance
	}
	switch c.Action {
	case "booking.line":
		return f.bookingLine()
	case "booking.payout":
		return f.proposePayout()
	case "booking.confirm":
		return f.confirmPayout()
	case "booking.withdraw":
		return f.withdrawPayout()
	case "booking.match":
		if c.Booking == nil {
			return invalidFinance
		}
		return f.matchPayout(c.ID, c.Booking.PayoutID, false)
	case "booking.correct":
		return f.correctBooking()
	case "propose":
		if !c.Terms.Valid() || !f.member(c.Property, c.Owner, "owner") {
			return invalidFinance
		}
		return f.exec(`INSERT INTO finance_terms(id,property_id,owner_id,currency,effective,terms) VALUES($1,$2,$3,$4,$5,$6)`, c.Operation, c.Property, c.Owner, c.Record.Currency, c.Start, c.Terms)
	case "confirm":
		if f.user.Role != "owner" {
			return invalidFinance
		}
		return f.exec(`UPDATE finance_terms SET confirmed_at=now() WHERE id=$1 AND owner_id=$2 AND confirmed_at IS NULL AND property_id=$3
            AND independent_review(property_id,'approval',$2,(SELECT actor FROM finance_operations WHERE id=$1))`, c.ID, actor, c.Property)
	case "simulate":
		return f.simulate(&integration.Simulator{Duplicate: true, Offline: c.Mode == "offline"})
	case "close":
		return f.closePeriod()
	case "upload", "statement":
		if c.Action == "statement" && len(f.preview.Rows) == 0 {
			return invalidFinance
		}
		if c.Property == "" || c.Account == "" {
			return invalidFinance
		}
		return f.exec(`INSERT INTO finance_sources(id,manager,property_id,account,filename,original,preview,coverage_start,coverage_end,historical) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, c.Operation, actor, c.Property, c.Account, c.Filename, c.File, f.preview, c.Start, c.End, c.Action == "upload")
	case "import":
		var preview sourcePreview
		var historical bool
		if err := f.row(`UPDATE finance_sources SET approved_at=now() WHERE id=$1 AND manager=$2 AND approved_at IS NULL AND property_id=$3 RETURNING preview,account,historical`, c.ID, actor, c.Property).Scan(&preview, &f.Account, &historical); err != nil {
			return err
		}
		if len(preview.Messages) > 0 {
			if err := f.confirmParticipants(preview.Messages); err != nil {
				return err
			}
		}
		if len(c.Mappings) > 0 {
			if !historical || len(c.Mappings) > len(preview.Rows) {
				return invalidFinance
			}
			f.mapped = make(map[[2]string]sourceMapping)
			groups := make(map[[2]string]bool)
			for _, row := range preview.Rows {
				groups[[2]string{row.Counterparty, row.Kind}] = true
			}
			for _, m := range c.Mappings {
				key := [2]string{m.Counterparty, m.Kind}
				if !groups[key] || strings.TrimSpace(m.Category) == "" || !f.member(m.Property, f.user.ID, "manager") || !f.member(m.Property, m.Owner, "owner") {
					return invalidFinance
				}
				delete(groups, key)
				f.mapped[key] = m
			}
		}
		sort.SliceStable(preview.Rows, func(i, j int) bool { return preview.Rows[i].Date < preview.Rows[j].Date })
		for _, t := range preview.Rows {
			if err := f.insert(t, c.ID, historical); err != nil {
				return err
			}
		}
		if historical {
			return f.event(c.ID, "", "Historical source approved")
		}
		return f.event(c.ID, "", "Live statement approved")
	case "record":
		return f.insert(c.Record, "", false)
	case "settle":
		return f.reconcileBills()
	case "batch":
		if len(c.IDs) == 0 || len(c.IDs) > 100 {
			return invalidFinance
		}
		for _, id := range c.IDs {
			if err := f.post(id, c.Parts, ""); err != nil {
				return err
			}
		}
		return nil
	case "post", "correct":
		return f.post(c.ID, c.Parts, "")
	case "evidence":
		return f.exec(`UPDATE finance_items SET review='Missing evidence' WHERE manager=$1 AND id=$2 AND NOT posted AND id IN (SELECT id FROM finance_visible_items WHERE manager=$1)`, actor, c.ID)
	case "rule":
		return f.saveRule()
	case "bill", "approve", "authorize", "external":
		return f.payment()
	case "discuss":
		if c.Note == "" {
			return invalidFinance
		}
		return f.exec(`INSERT INTO finance_events(operation,event,outcome) SELECT $1,id,$2 FROM finance_journal WHERE property_id=$3 AND id=$4 AND ($5='manager' OR owner_id=$6)`, c.Operation, c.Note, c.Property, c.ID, f.user.Role, actor)
	default:
		return invalidFinance
	}
}

func (f *financeWork) confirmParticipants(messages []integration.Message) error {
	authors := map[string]bool{}
	for _, m := range messages {
		authors[m.Author] = true
	}
	if len(authors) != len(f.Participants) {
		return financeProblem("Identify every participant before approving this conversation.")
	}
	for author := range authors {
		profile := f.Participants[author]
		if profile == "external" {
			profile = ""
		} else if !validID(profile) {
			return invalidFinance
		}
		if err := f.exec(`INSERT INTO finance_participants(source,author,profile,confirmation)
        SELECT $1,$2,NULLIF($3,'')::uuid,$4 WHERE $3='' OR EXISTS(
        SELECT FROM property_members WHERE property_id=$5 AND user_id=NULLIF($3,'')::uuid)`, f.ID, author, profile, f.Operation, f.Property); err != nil {
			return err
		}
	}
	return nil
}

type sourcePreview struct {
	Attachments []string                  `json:"attachments,omitempty"`
	Rows        []integration.Transaction `json:"rows,omitempty"`
	Messages    []integration.Message     `json:"messages,omitempty"`
	Text        string                    `json:"text,omitempty"`
	Candidates  []string                  `json:"candidates,omitempty"`
}

var termsPattern = regexp.MustCompile(`(?im)^.*(?:%|markup|commission|comisión|total|rnc|ncf|invoice|factura|USD|DOP).*$`)

func (f *financeWork) extract() error {
	files := integration.Files{}
	p := &sourcePreview{}
	f.preview = p
	if len(f.File) == 0 || len(f.File) > 8<<20 {
		return errors.New("select a file up to 8 MiB")
	}
	name := strings.ToLower(f.Filename)
	if strings.HasSuffix(name, ".zip") {
		messages, media, err := files.ConversationArchive(f.File)
		if err != nil {
			return err
		}
		p.Messages, p.Attachments = messages, media
		for _, m := range messages {
			if len(p.Candidates) < 100 && termsPattern.MatchString(m.Text) {
				p.Candidates = append(p.Candidates, m.Text)
			}
		}
	} else if strings.HasSuffix(name, ".csv") || strings.HasSuffix(name, ".xlsx") {
		rows, err := files.Statement(name, f.File)
		if err != nil {
			return err
		}
		for _, t := range rows {
			if t.Date < f.Start || t.Date > f.End {
				return errors.New("a transaction falls outside the source dates")
			}
		}
		p.Rows = rows
	} else {
		text, err := files.Extract(f.Context, name, f.File)
		if err != nil || strings.TrimSpace(text) == "" {
			return errors.New("no readable text, check file format and OCR availability")
		}
		p.Candidates = termsPattern.FindAllString(text, 100)
		if messages, err := files.Conversation([]byte(text)); err == nil {
			p.Messages = messages
		} else {
			p.Text = text
		}
	}
	return nil
}
func (f *financeWork) insert(t integration.Transaction, source string, historical bool) error {
	if f.Account == "" {
		return invalidFinance
	}
	if err := t.Validate(); err != nil {
		return financeProblem(err.Error())
	}
	// Serialize a statement import against a concurrent receipt match.
	if _, err := f.Exec(f.Context, "SELECT pg_advisory_xact_lock(hashtextextended(upper($1), 511))", t.Reference); err != nil {
		return err
	}
	var duplicate bool
	if err := f.row(`SELECT EXISTS(SELECT FROM stock_purchases WHERE upper(operation::text)=upper($1)) OR EXISTS(SELECT FROM stock_permissions WHERE upper(spending::text)=upper($1))
 OR EXISTS(SELECT FROM stock_matches m JOIN stock_sites s ON s.company=m.company JOIN property_members pm ON pm.property_id=s.property WHERE pm.user_id=$2 AND m.reference=upper($1))`, t.Reference, f.user.ID).Scan(&duplicate); err != nil {
		return err
	}
	if duplicate {
		return financeProblem("This stock reference is already recorded. Use the original storage issue.")
	}
	var id string
	err := f.row(`INSERT INTO finance_items(manager,operation,source,account,reference,counterparty,booked,currency,amount,deduction,kind)
 VALUES($1,$2,nullif($3,'')::uuid,$4,$5,$6,$7,$8,$9,$10,$11) ON CONFLICT DO NOTHING RETURNING id`, f.user.ID, f.Operation, source, f.Account, t.Reference, t.Counterparty, t.Date, t.Currency, t.Amount, t.Deduction, t.Kind).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = f.row(`SELECT id FROM finance_items WHERE manager=$1 AND account=$2 AND reference=$3 AND currency=$4 AND booked=$5 AND amount=$6 AND deduction=$7 AND kind=$8 AND lower(counterparty)=lower($9)`, f.user.ID, f.Account, t.Reference, t.Currency, t.Date, t.Amount, t.Deduction, t.Kind, t.Counterparty).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return financeProblem("Conflicting statement reference. Check the original before importing.")
		}
		if err != nil {
			return err
		}
		return f.event(id, "", "Duplicate skipped")
	}
	if err != nil {
		return err
	}
	if err := f.checkPeriod(t.Date, t.Currency); err != nil {
		return err
	}
	if historical {
		if m, ok := f.mapped[[2]string{t.Counterparty, t.Kind}]; ok {
			// The importing Admin approves the group. Each row still uses its
			// own source reference, currency, date and confirmed agreement.
			return f.post(id, []reconciliation.Split{{Property: m.Property, Owner: m.Owner, Category: m.Category, Percent: 10000, Evidence: t.Reference}}, "")
		}
		return f.event(id, "", "Historical review")
	}
	return f.match(id, t)
}

func (f *financeWork) terms(property, owner, currency, day string) (string, agreement.Terms, error) {
	var id string
	var t agreement.Terms
	if !f.member(property, f.user.ID, "manager") || !f.member(property, owner, "owner") {
		return "", t, invalidFinance
	}
	err := f.row(`SELECT id,terms FROM finance_terms WHERE property_id=$1 AND owner_id=$2 AND currency=$3 AND effective<=$4 AND confirmed_at IS NOT NULL ORDER BY effective DESC LIMIT 1`, property, owner, currency, day).Scan(&id, &t)
	if err == nil && t.Terminated {
		err = invalidFinance
	}
	return id, t, err
}
func validDay(s string) bool { _, err := time.Parse(time.DateOnly, s); return err == nil }
