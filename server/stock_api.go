package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Both clients render the same allowed transitions. Rebuild the offers under
// the company lock on POST, never trusting fields or choices from a client.
type stockChoice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type stockField struct {
	LabelParts    []stockPart   `json:"labelParts,omitempty"`
	SystemChoices bool          `json:"systemChoices,omitempty"`
	Key           string        `json:"key"`
	Label         string        `json:"label"`
	Type          string        `json:"type"`
	Value         string        `json:"value"`
	Optional      bool          `json:"optional,omitempty"`
	Choices       []stockChoice `json:"choices,omitempty"`
	Max           int           `json:"max,omitempty"`
}
type stockAction struct {
	Action string       `json:"action"`
	Label  string       `json:"label"`
	Fields []stockField `json:"fields"`
	apply  func() error
}

// Only Label is application copy. Text can contain names, instructions,
// references or private notes, even when it matches a known label.
type stockPart struct {
	Label    string `json:"label,omitempty"`
	Text     string `json:"text,omitempty"`
	Number   string `json:"number,omitempty"`
	Currency string `json:"currency,omitempty"`
}

func stockLabel(label string) stockPart { return stockPart{Label: label} }
func stockText(text string) stockPart   { return stockPart{Text: text} }
func stockCount(label string, n int) stockPart {
	return stockPart{Label: label, Number: strconv.Itoa(n)}
}
func stockPrice(label string, cents int64, code string) stockPart {
	return stockPart{Label: label, Number: stockMoney(cents), Currency: code}
}
func stockTiming(deadline, due string) []stockPart {
	if due == "Schedule arrival" || (due == "" && deadline == "urgent") {
		return []stockPart{stockLabel(deadline), stockLabel("Schedule arrival")}
	}
	return []stockPart{{Label: deadline, Text: due}}
}

type stockRow struct {
	TitleParts  []stockPart   `json:"titleParts,omitempty"`
	DetailParts []stockPart   `json:"detailParts,omitempty"`
	Company     string        `json:"company"`
	Revision    int64         `json:"revision"`
	Section     string        `json:"section"`
	Subject     string        `json:"subject"`
	Title       string        `json:"title"`
	Detail      string        `json:"detail"`
	Photo       string        `json:"photo,omitempty"`
	Actions     []stockAction `json:"actions"`
}
type stockCommand struct {
	Company   string            `json:"company"`
	Revision  int64             `json:"revision"`
	Operation string            `json:"operationId"`
	Subject   string            `json:"subject"`
	Action    string            `json:"action"`
	Values    map[string]string `json:"values"`
}
type stockSession struct {
	context.Context
	tx                pgx.Tx
	app               *app
	actor             user
	admin             bool
	family, job, zone string
	stockCommand
	rows []stockRow
}

func (s *stockSession) row(q string, args ...any) pgx.Row {
	return s.tx.QueryRow(s.Context, q, args...)
}
func (s *stockSession) exec(q string, args ...any) error {
	_, err := s.tx.Exec(s.Context, q, args...)
	return err
}
func stockQuery[T any](s *stockSession, q string, args ...any) ([]T, error) {
	rows, err := s.tx.Query(s.Context, q, args...)
	return collect(rows, err, pgx.RowToStructByPos[T])
}
func (s *stockSession) add(section, id, title, detail string) *stockRow {
	s.rows = append(s.rows, stockRow{Company: s.Company, Revision: s.Revision, Section: section, Subject: id, Title: title, Detail: detail, Actions: []stockAction{}})
	return &s.rows[len(s.rows)-1]
}
func (r *stockRow) offer(action, label string, apply func() error, fields ...stockField) {
	if fields == nil {
		fields = []stockField{}
	}
	r.Actions = append(r.Actions, stockAction{action, label, fields, apply})
}
func field(k, l, v string) stockField  { return stockField{Key: k, Label: l, Value: v, Type: "text"} }
func optional(f stockField) stockField { f.Optional = true; return f }
func quantity(k, l string, v, max int) stockField {
	f := field(k, l, strconv.Itoa(v))
	f.Type = "number"
	f.Max = max
	return f
}
func choose(k, l string, choices []stockChoice, v string) stockField {
	f := field(k, l, v)
	f.Type = "select"
	f.Choices = choices
	return f
}
func options(k, l, v string, names ...string) stockField {
	var c []stockChoice
	for _, n := range names {
		c = append(c, stockChoice{n, n})
	}
	f := choose(k, l, c, v)
	f.SystemChoices = true
	return f
}
func photoField(label string) stockField {
	return stockField{Key: "photo", Label: label, Type: "photo"}
}
func (s *stockSession) number(k string) int { n, _ := strconv.Atoi(s.Values[k]); return n }

var invalidStock = workConflict("Check the selected records, quantities and amounts. Refresh if the work changed.")

func (s *stockSession) validate(action stockAction) error {
	allowed := map[string]bool{}
	for _, f := range action.Fields {
		allowed[f.Key] = true
		v := strings.TrimSpace(s.Values[f.Key])
		s.Values[f.Key] = v
		if v == "" && f.Optional {
			continue
		}
		if v == "" || (len(v) > 500 && f.Type != "photo") {
			return workConflict("Check " + f.Label + ".")
		}
		switch f.Type {
		case "number":
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 || n > f.Max {
				return invalidStock
			}
		case "select", "multi":
			ids := []string{v}
			if f.Type == "multi" {
				ids = strings.Split(v, ",")
			}
			for _, id := range ids {
				if !slices.ContainsFunc(f.Choices, func(c stockChoice) bool { return c.ID == id }) {
					return invalidStock
				}
			}
		}
	}
	for k := range s.Values {
		if !allowed[k] {
			return invalidStock
		}
	}
	return nil
}

func (a *app) stockEndpoint(family string) accountHandler {
	return func(w http.ResponseWriter, r *http.Request, u user) {
		if u.Role != "manager" && u.Role != "worker" {
			missing(w)
			return
		}
		ctx := r.Context()
		s := stockSession{Context: ctx, actor: u, app: a, family: family, job: r.URL.Query().Get("job"), rows: []stockRow{}}
		if s.job != "" && !validID(s.job) {
			missing(w)
			return
		}
		if r.Method == "POST" {
			if family == "stock" || family == "fulfillment" {
				// Catalog images and purchase receipts travel inside the JSON body.
				_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(2 * time.Minute))
			}
			if !readJSONLimit(w, r, &s.stockCommand, 12<<20) {
				return
			}
			if !validID(s.Company) || !validID(s.Operation) || s.Values == nil {
				writeError(w, 400, "Provide an operation and company.")
				return
			}
			err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error { s.tx = tx; return s.commit() })
			var pg *pgconn.PgError
			if errors.As(err, &pg) && (pg.Code == "23505" || pg.Code == "23514") {
				err = workConflict("This record already exists or changed. Refresh to continue.")
			}
			writeRecord(w, map[string]string{"operationId": s.Operation}, err)
			return
		}
		err := pgx.BeginTxFunc(ctx, a.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
			s.tx = tx
			groups, err := stockQuery[stockChoice](&s, `SELECT DISTINCT coalesce(site.company,p.id)::text,p.name FROM properties p
 JOIN property_members m ON m.property_id=p.id LEFT JOIN stock_sites site ON site.property=p.id
 WHERE m.user_id=$1 AND (site.company IS NOT NULL OR $2) ORDER BY 2`, u.ID, u.Role == "manager")
			if err != nil {
				return err
			}
			seen := map[string]bool{}
			for _, g := range groups {
				if seen[g.ID] {
					continue
				}
				seen[g.ID] = true
				s.stockCommand = stockCommand{Company: g.ID}
				if err = s.load(); err != nil {
					return err
				}
			}
			return nil
		})
		writeRecord(w, s.rows, err)
	}
}

func (s *stockSession) load() error {
	s.admin = false
	var name string
	err := s.row(`SELECT p.name,coalesce(g.zone,''),coalesce(g.revision,0),$3 AND NOT EXISTS(
 SELECT FROM stock_sites site WHERE site.company=p.id AND NOT EXISTS(SELECT FROM property_members m WHERE m.property_id=site.property AND m.user_id=$1))
 FROM properties p LEFT JOIN stock_groups g ON g.id=p.id WHERE p.id=$2 AND EXISTS(
 SELECT FROM property_members m LEFT JOIN stock_sites site ON site.property=m.property_id
 WHERE m.user_id=$1 AND coalesce(site.company,m.property_id)=p.id)`, s.actor.ID, s.Company, s.actor.Role == "manager").Scan(&name, &s.zone, &s.Revision, &s.admin)
	if err != nil {
		return err
	}
	if s.zone == "" {
		if s.admin && s.family == "stock" && s.job == "" {
			r := s.add("Setup", s.Company, name, "Start a company group here or add this property to an existing group.")
			r.DetailParts = []stockPart{stockLabel(r.Detail)}
			r.offer("setup", "Set up storage", func() error {
				zone := s.Values["zone"]
				if _, err := time.LoadLocation(zone); err != nil || zone == "Local" {
					return workConflict("Use a business time zone such as America/Santo_Domingo.")
				}
				if err := s.exec("INSERT INTO stock_groups(id,zone) VALUES($1,$2)", s.Company, zone); err != nil {
					return err
				}
				return s.exec("INSERT INTO stock_sites(property,company) VALUES($1,$1)", s.Company)
			}, field("zone", "Business time zone", "America/Santo_Domingo"))
		}
		return nil
	}
	switch s.family {
	case "workday", "pocket-money":
		return s.moneyRows(name)
	case "fulfillment":
		return s.taskRows()
	case "stock":
		if s.job != "" {
			return s.countRows()
		}
		if s.admin {
			return s.settings(name)
		}
	}
	return nil
}

func (s *stockSession) commit() error {
	payload, _ := json.Marshal([]any{s.family, s.job, s.stockCommand})
	fingerprint := sha256.Sum256(payload)
	// A property can still be unconfigured, so serialize setup as well.
	if err := s.exec("SELECT pg_advisory_xact_lock(hashtextextended($1, 510))", strings.ToLower(s.Company)); err != nil {
		return err
	}
	var prev []byte
	err := s.row("SELECT fingerprint FROM stock_movements WHERE operation=$1 AND actor=$2", s.Operation, s.actor.ID).Scan(&prev)
	if err == nil {
		if !bytes.Equal(prev, fingerprint[:]) {
			return workConflict("This operation was used for different work.")
		}
		return nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	revision := s.Revision
	if err = s.load(); err != nil {
		return err
	}
	if revision != s.Revision {
		return workConflict("Stock changed. Refresh and check the remaining quantities.")
	}
	for _, r := range s.rows {
		if r.Subject != s.Subject {
			continue
		}
		for _, action := range r.Actions {
			if action.Action != s.Action {
				continue
			}
			if err = s.validate(action); err != nil {
				return err
			}
			if s.family != "workday" {
				if err = checkWorkday(s.Context, s.tx, s.actor.loginID, slices.Contains([]string{"purchase", "authorize", "spending", "issue", "transfer", "card"}, s.Action)); err != nil {
					return err
				}
			}
			if s.Action == "setup" {
				if err = action.apply(); err != nil {
					return err
				}
			}
			details := map[string]string{"title": r.Title, "job": s.job}
			for k, v := range s.Values {
				if k != "photo" {
					details[k] = v
				}
			}
			if err = s.exec(`INSERT INTO stock_movements(operation,company,actor,revision,action,subject,details,fingerprint)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, s.Operation, s.Company, s.actor.ID, s.Revision+1, s.Action, s.Subject, details, fingerprint[:]); err != nil {
				return err
			}
			if err = s.exec("SELECT set_config('reve.stock_operation',$1,true)", s.Operation); err != nil {
				return err
			}
			if s.Action != "setup" {
				if err = action.apply(); err != nil {
					return err
				}
			}
			if s.family == "stock" || s.family == "fulfillment" {
				if err = s.rebalance(); err != nil {
					return err
				}
			}
			return s.exec("UPDATE stock_groups SET revision=revision+1 WHERE id=$1", s.Company)
		}
	}
	return invalidStock
}

func (s *stockSession) photo(private bool) (string, error) {
	data, err := base64.StdEncoding.DecodeString(s.Values["photo"])
	if err != nil || len(data) == 0 || len(data) > 8<<20 {
		return "", workConflict("Use a JPEG or PNG up to 8 MB.")
	}
	mime := http.DetectContentType(data)
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 100000000 || (mime != "image/jpeg" && mime != "image/png") {
		return "", workConflict("Use a valid JPEG or PNG.")
	}
	if s.app.objects == nil {
		return "", workConflict("Photo storage is unavailable.")
	}
	key := fmt.Sprintf("evidence/stock/%s/%s/%x", s.Company, s.Operation, sha256.Sum256(data))
	ctx, cancel := context.WithTimeout(s.Context, 30*time.Second)
	defer cancel()
	if err = s.app.objects.put(ctx, key, mime, bytes.NewReader(data), int64(len(data))); err != nil {
		return "", err
	}
	var id string
	err = s.row("INSERT INTO media(property_id,object_key,content_type,private_to_worker) VALUES($1,$2,$3,CASE WHEN $4 THEN $5::uuid END) RETURNING id", s.Company, key, mime, private, s.actor.ID).Scan(&id)
	return id, err
}

// Receipts stay private even when a company's properties have different
// managers. A catalog example is also visible on the assigned visit.
func (a *app) stockPhoto(w http.ResponseWriter, r *http.Request, u user) {
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	var key, mime string
	err := a.db.QueryRow(r.Context(), `SELECT m.object_key,m.content_type FROM media m
 LEFT JOIN stock_catalog c ON c.photo=m.id
 LEFT JOIN stock_purchases sale ON sale.receipt=m.id
 JOIN stock_groups g ON g.id=m.property_id
 WHERE m.id=$1 AND (c.id IS NOT NULL OR sale.operation IS NOT NULL) AND (
 ($3='manager' AND NOT EXISTS(SELECT FROM stock_sites s WHERE s.company=g.id AND NOT EXISTS(
 SELECT FROM property_members pm WHERE pm.property_id=s.property AND pm.user_id=$2)))
 OR m.private_to_worker=$2
 OR ($3 IN ('worker','manager') AND EXISTS(SELECT FROM stock_bins b JOIN storerooms room ON room.id=b.room
 JOIN property_members pm ON pm.property_id=ANY(room.properties) WHERE b.item=c.id AND pm.user_id=$2 AND
 ($4=ANY(room.staff) OR EXISTS(SELECT FROM jobs j WHERE j.property_id=pm.property_id AND j.worker_id=$2 AND j.withdrawn_at IS NULL)))))`, id, u.ID, u.Role, u.loginID).Scan(&key, &mime)
	if err != nil {
		writeRecord(w, nil, err)
		return
	}
	a.serveMedia(w, r, key, mime)
}

// Older stock movements store the action ID only.
var stockActionLabels = map[string]string{
	"adjust":        "Correct balance",
	"assign":        "Assign or reassign",
	"authorize":     "Approve purchase limit",
	"bin":           "Configure stock",
	"cancel":        "Cancel purchase",
	"card":          "Assign company card",
	"claim":         "Claim",
	"collect":       "Collect",
	"confirm":       "Confirm amount",
	"correct":       "Correct count",
	"count":         "Confirm count",
	"declare":       "Enter different amount",
	"deliver":       "Confirm delivery",
	"depart":        "In transit",
	"enable":        "Enable inventory",
	"except":        "Allow readiness",
	"handoff":       "Release for handoff",
	"issue":         "Issue cash",
	"item":          "Add catalog item",
	"join":          "Add property to group",
	"link":          "Fulfill from inventory",
	"loss":          "Record loss",
	"match":         "Reconcile company payment",
	"open":          "Open cash balance",
	"place":         "Confirm placement",
	"policy":        "Edit target",
	"purchase":      "Record purchase",
	"receive":       "Add stock",
	"removeRule":    "Remove rule",
	"return":        "Return to storage",
	"returnCash":    "Return cash",
	"review":        "Record decision",
	"revoke":        "Revoke card",
	"room":          "Save storeroom",
	"rule":          "Save discrepancy rule",
	"setup":         "Set up storage",
	"spending":      "Request Owner approval",
	"start":         "Start work",
	"target":        "Set target and initial count",
	"transfer":      "Transfer",
	"transferStock": "Transfer stock",
}
