package integration

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/reve-llc/reve/server/agreement"
	"github.com/reve-llc/reve/server/reconciliation"
	"github.com/xuri/excelize/v2"
)

type Files struct{}

var decimal = regexp.MustCompile(`^(-?)([0-9]{1,10})(?:\.([0-9]{1,2}))?$`)
var currency = regexp.MustCompile(`^[A-Z]{3}$`)

func Money(s string) (int64, error) {
	m := decimal.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, errors.New("use a decimal with up to two places")
	}
	n, _ := strconv.ParseInt(m[2]+(m[3] + "00")[:2], 10, 64)
	if n > agreement.Max {
		return 0, errors.New("amount too large")
	}
	if m[1] == "-" {
		n = -n
	}
	return n, nil
}

func (t *Transaction) Validate() error {
	t.Reference = reconciliation.Normalize(t.Reference)
	t.Counterparty = strings.Join(strings.Fields(t.Counterparty), " ")
	t.Currency = reconciliation.Normalize(t.Currency)
	t.Kind = strings.ToLower(strings.TrimSpace(t.Kind))
	if _, err := time.Parse(time.DateOnly, t.Date); err != nil || !currency.MatchString(t.Currency) || t.Reference == "" || strings.HasPrefix(t.Reference, "MOCK:") || t.Counterparty == "" || t.Amount == 0 || t.Amount > agreement.Max || t.Amount < -agreement.Max || t.Deduction < 0 || t.Deduction > agreement.Max || t.Deduction > 0 && t.Kind != "booking" {
		return errors.New("check date, currency, amount, deduction, counterparty and reference")
	}
	switch t.Kind {
	case "expense", "reimbursement", "distribution":
		if t.Amount > 0 {
			return errors.New("expenses, reimbursements and distributions must be negative")
		}
	case "income", "contribution":
		if t.Amount < 0 {
			return errors.New("income and contributions must be positive")
		}
	// Booking payouts can include a net debit for a guest refund.
	case "booking", "refund", "opening", "transfer", "card repayment":
	default:
		return errors.New("unknown transaction kind")
	}
	return nil
}

func (Files) Statement(name string, data []byte) ([]Transaction, error) {
	var rows [][]string
	var err error
	switch strings.ToLower(filepath.Ext(name)) {
	case ".csv":
		rows, err = csv.NewReader(bytes.NewReader(data)).ReadAll()
	case ".xlsx":
		opts := excelize.Options{UnzipSizeLimit: 32 << 20, UnzipXMLSizeLimit: 8 << 20, RawCellValue: true}
		f, e := excelize.OpenReader(bytes.NewReader(data), opts)
		if e != nil {
			return nil, e
		}
		defer f.Close()
		rows, err = f.GetRows(f.GetSheetName(0), opts)
	default:
		return nil, errors.New("select a CSV or XLSX statement")
	}
	if err != nil || len(rows) < 2 || len(rows) > 5001 {
		return nil, errors.New("provide a header and 1–5000 rows")
	}
	header := map[string]int{}
	for n, h := range rows[0] {
		header[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))] = n
	}
	var out []Transaction
	for n, r := range rows[1:] {
		get := func(k string) string {
			if i, ok := header[k]; ok && i < len(r) {
				return strings.TrimSpace(r[i])
			}
			return ""
		}
		t := Transaction{Date: get("date"), Currency: get("currency"), Kind: get("kind"), Reference: get("reference"), Counterparty: get("counterparty")}
		if serial, e := strconv.Atoi(t.Date); e == nil && serial > 0 && serial < 100000 {
			t.Date = time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).AddDate(0, 0, serial).Format(time.DateOnly)
		}
		for _, form := range []string{"02/01/2006", "2006/01/02"} {
			if d, e := time.Parse(form, t.Date); e == nil {
				t.Date = d.Format(time.DateOnly)
			}
		}
		t.Amount, err = Money(get("amount"))
		if err == nil && get("deduction") != "" {
			t.Deduction, err = Money(get("deduction"))
		}
		if t.Kind == "" {
			t.Kind = "expense"
			if t.Amount > 0 {
				t.Kind = "income"
			}
		}
		if err == nil {
			err = t.Validate()
		}
		if err != nil {
			return nil, fmt.Errorf("row %d: %w", n+2, err)
		}
		out = append(out, t)
	}
	return out, nil
}

var whatsapp = regexp.MustCompile(`^\[?(\d{1,4}[/.-]\d{1,2}[/.-]\d{1,4},? [^\]]*?\d(?:[ \x{202f}]?[apAP]\.?[mM]\.?)?)(?:\] | - )([^:]+): ?(.*)$`)
var attachment = regexp.MustCompile(`(?:<attached: )?([^<>\n]+\.[a-zA-Z0-9]{2,5})(?:>| \(file attached\))$`)

func (Files) Conversation(data []byte) ([]Message, error) {
	var out []Message
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r", ""), "\n") {
		line = strings.ReplaceAll(line, "\u200e", "")
		m := whatsapp.FindStringSubmatch(line)
		if m == nil {
			if len(out) > 0 {
				out[len(out)-1].Text += "\n" + line
			}
			continue
		}
		msg := Message{Timestamp: m[1], Author: m[2], Text: m[3]}
		if a := attachment.FindStringSubmatch(m[3]); a != nil {
			msg.Attachment = a[1]
		}
		out = append(out, msg)
	}
	if len(out) == 0 {
		return nil, errors.New("no timestamped messages")
	}
	return out, nil
}

func (Files) Extract(ctx context.Context, name string, data []byte) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	run := func(data []byte, tool string, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, tool, args...)
		cmd.Stdin = bytes.NewReader(data)
		return cmd.Output()
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".txt":
		return string(data), nil
	case ".pdf":
		txt, err := run(data, "pdftotext", "-f", "1", "-l", "31", "-", "-")
		if err != nil {
			return "", err
		}
		pages := bytes.Split(bytes.TrimSuffix(txt, []byte{12}), []byte{12})
		if len(pages) > 30 {
			return "", errors.New("split PDFs into batches of up to 30 pages")
		}
		for i, page := range pages {
			if len(bytes.TrimSpace(page)) > 0 {
				continue
			}
			png, err := run(data, "pdftoppm", "-f", strconv.Itoa(i+1), "-singlefile", "-scale-to", "1800", "-png", "-")
			if err != nil {
				return "", err
			}
			pages[i], err = run(png, "tesseract", "stdin", "stdout", "-l", "eng+spa")
			if err != nil {
				return "", err
			}
		}
		return string(bytes.Join(pages, []byte("\n\f\n"))), nil
	case ".png", ".jpg", ".jpeg", ".webp":
	default:
		return "", errors.New("unsupported document")
	}
	text, err := run(data, "tesseract", "stdin", "stdout", "-l", "eng+spa")
	return string(text), err
}
