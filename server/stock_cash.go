package main

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

type workdayHold string

func (h workdayHold) Error() string { return string(h) }

func checkWorkday(ctx context.Context, db queryRow, login string, spending bool) error {
	var missing, suspended, restricted bool
	err := db.QueryRow(ctx, `SELECT
 EXISTS(SELECT FROM active_cash a JOIN stock_groups g ON g.id=a.company WHERE a.person=$1 AND NOT EXISTS(
 SELECT FROM cash_declarations d WHERE d.account=a.id AND d.business_day=(now() AT TIME ZONE g.zone)::date)),
 EXISTS(SELECT FROM pending_cash d JOIN active_cash a ON a.id=d.account WHERE a.person=$1 AND d.restriction='Suspend work'),
 EXISTS(SELECT FROM pending_cash d JOIN active_cash a ON a.id=d.account WHERE a.person=$1 AND d.restriction='Restrict spending')`, login).Scan(&missing, &suspended, &restricted)
	if err != nil {
		return err
	}
	if missing {
		return workdayHold("Start your working day. Confirm pocket money online in Supplies before working.")
	}
	if suspended || restricted && spending {
		return workdayHold("A cash difference needs independent Admin review before you continue.")
	}
	return nil
}

// Finance uses hundredths. Reject other currency scales instead of rounding.
func stockAmount(raw, code string) (int64, error) {
	if norm, c, ok := normalizeSpendingAmount("1", code); !ok || c != code || norm != "1.00" {
		return 0, workConflict("Choose an ISO currency with two decimal places.")
	}
	if raw == "0" || raw == "0.00" || raw == "0.0" {
		return 0, nil
	}
	v, _, ok := normalizeSpendingAmount(raw, code)
	if !ok || len(v) > 13 {
		return 0, invalidStock
	}
	return strconv.ParseInt(strings.ReplaceAll(v, ".", ""), 10, 64)
}
func stockMoney(n int64) string {
	if n < 0 {
		return "-" + stockMoney(-n)
	}
	return fmt.Sprintf("%d.%02d", n/100, n%100)
}
func (s *stockSession) staff() ([]stockChoice, error) {
	return stockQuery[stockChoice](s, `SELECT DISTINCT coalesce(u.login_id,u.id),u.name FROM stock_sites site JOIN property_members m ON m.property_id=site.property JOIN users u ON u.id=m.user_id WHERE site.company=$1 AND u.role IN ('worker','manager') ORDER BY 2`, s.Company)
}
func (s *stockSession) ledger(account string, amount int64) error {
	return s.exec("INSERT INTO cash_ledger(operation,account,amount) VALUES($1,$2,$3)", s.Operation, account, amount)
}

type cashBalance struct {
	ID, Person, Name, Currency, Day string
	Amount                          int64
	Confirmed                       bool
}

func (s *stockSession) moneyRows(name string) error {
	v := s.Values
	accounts, err := stockQuery[cashBalance](s, `SELECT a.id,a.person,u.name,a.currency,((now() AT TIME ZONE g.zone)::date)::text,
 (SELECT coalesce(sum(amount),0)::bigint FROM cash_ledger WHERE account=a.id),
 EXISTS(SELECT FROM cash_declarations WHERE account=a.id AND business_day=(now() AT TIME ZONE g.zone)::date)
 FROM cash_accounts a JOIN users u ON u.id=a.person JOIN stock_groups g ON g.id=a.company WHERE a.company=$1 AND (a.person=$2 OR $3) ORDER BY u.name,a.currency`, s.Company, s.actor.loginID, s.admin && s.family == "pocket-money")
	if err != nil {
		return err
	}
	if s.family == "workday" {
		for _, a := range accounts {
			if a.Confirmed {
				continue
			}
			r := s.add("Start your working day", a.ID, name+" · "+a.Day, "Expected pocket money · "+stockMoney(a.Amount)+"\u00a0"+a.Currency)
			r.DetailParts = []stockPart{stockPrice("Expected pocket money", a.Amount, a.Currency)}
			r.offer("confirm", "Confirm amount", func() error { return s.declare(a, a.Amount) })
			r.offer("declare", "Enter different amount", func() error {
				n, err := stockAmount(v["amount"], a.Currency)
				if err != nil {
					return err
				}
				return s.declare(a, n)
			}, field("amount", "Actual balance · "+a.Currency, ""), optional(field("reason", "Explanation", "")))
		}
		return nil
	}
	if s.admin {
		staff, err := s.staff()
		if err != nil {
			return err
		}
		person := choose("person", "Entrusted to", staff, "")
		code := field("currency", "Currency", "DOP")
		r := s.add("Cash settings", s.Company, name, s.zone)
		r.offer("open", "Open cash balance", func() error {
			n, err := stockAmount(v["amount"], v["currency"])
			if err != nil {
				return err
			}
			if err = s.exec("INSERT INTO cash_accounts VALUES($1,$2,$3,$4)", s.Operation, s.Company, v["person"], v["currency"]); err != nil {
				return err
			}
			return s.ledger(s.Operation, n)
		}, person, code, field("amount", "Opening balance", "0.00"))
		r.offer("card", "Assign company card", func() error {
			if !regexp.MustCompile(`^[0-9]{4}$`).MatchString(v["last"]) || regexp.MustCompile(`[0-9]{5}`).MatchString(strings.NewReplacer(" ", "", "-", "").Replace(v["reference"])) {
				return workConflict("Use a card nickname and only the last four digits.")
			}
			return s.exec("INSERT INTO company_cards(id,company,person,reference,last_four) VALUES($1,$2,$3,$4,$5)", s.Operation, s.Company, v["person"], v["reference"], v["last"])
		}, person, field("reference", "Card nickname", ""), field("last", "Last four digits", ""))
		r.offer("rule", "Save discrepancy rule", func() error {
			low, err := stockAmount(v["min"], v["currency"])
			if err != nil {
				return err
			}
			high, err := stockAmount(v["max"], v["currency"])
			if err != nil || high < low {
				return invalidStock
			}
			return s.exec(`INSERT INTO cash_rules VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT(company,currency,minimum) DO UPDATE SET maximum=excluded.maximum,explain=excluded.explain,review=excluded.review,restriction=excluded.restriction`, s.Operation, s.Company, v["currency"], low, high, v["explain"] == "Required", v["review"] == "Independent review" || v["restriction"] != "None", v["restriction"])
		}, code, field("min", "From (absolute difference)", "0.00"), field("max", "Through", ""), options("explain", "Explanation", "Required", "Required", "Optional"), options("review", "Adjustment", "Independent review", "Automatic", "Independent review"), options("restriction", "Until reviewed", "Restrict spending", "None", "Restrict spending", "Suspend work"))
		rules, err := stockQuery[stockChoice](s, `SELECT id,currency||' '||(minimum/100.0)::numeric(16,2)||' – '||(maximum/100.0)::numeric(16,2)||' · '||CASE WHEN explain THEN 'Explain · ' ELSE '' END||CASE WHEN review THEN 'Review · '||restriction ELSE 'Automatic' END FROM cash_rules WHERE company=$1 ORDER BY currency,minimum`, s.Company)
		if err != nil {
			return err
		}
		for _, rule := range rules {
			r := s.add("Cash settings", rule.ID, rule.Name, "")
			limits, labels, _ := strings.Cut(rule.Name, " · ")
			r.TitleParts = []stockPart{stockText(limits)}
			for _, label := range strings.Split(labels, " · ") {
				r.TitleParts = append(r.TitleParts, stockLabel(label))
			}
			r.offer("removeRule", "Remove rule", func() error { return s.exec("DELETE FROM cash_rules WHERE id=$1", rule.ID) })
		}
	}
	for _, a := range accounts {
		title := a.Name + " · " + stockMoney(a.Amount) + " " + a.Currency
		r := s.add("Pocket money", a.ID, title, name+" · "+a.Day)
		r.TitleParts = []stockPart{stockText(a.Name), stockPrice("", a.Amount, a.Currency)}
		amount := field("amount", "Amount · "+a.Currency, "")
		note := field("reason", "Reason", "")
		move := func(delta int) error {
			n, err := stockAmount(v["amount"], a.Currency)
			if err != nil || n <= 0 || delta < 0 && n > a.Amount {
				return invalidStock
			}
			return s.ledger(a.ID, n*int64(delta))
		}
		if s.admin {
			if a.Person != s.actor.loginID {
				r.offer("adjust", "Correct balance", func() error {
					n, err := stockAmount(v["amount"], a.Currency)
					if err != nil || n == a.Amount {
						return invalidStock
					}
					return s.ledger(a.ID, n-a.Amount)
				}, field("amount", "Correct balance · "+a.Currency, ""), field("reason", "Reason for correction", ""))
			}
			r.offer("issue", "Issue cash", func() error { return move(1) }, amount, note)
			var others []stockChoice
			for _, other := range accounts {
				if other.ID != a.ID && other.Currency == a.Currency {
					others = append(others, stockChoice{other.ID, other.Name})
				}
			}
			if len(others) > 0 {
				r.offer("transfer", "Transfer", func() error {
					if err := move(-1); err != nil {
						return err
					}
					n, _ := stockAmount(v["amount"], a.Currency)
					return s.ledger(v["to"], n)
				}, choose("to", "To", others, ""), amount, note)
			}
		}
		r.offer("returnCash", "Return cash", func() error { return move(-1) }, amount, note)
	}
	cards, err := stockQuery[stockChoice](s, `SELECT c.id,u.name||' · '||reference||' •••• '||last_four FROM company_cards c JOIN users u ON u.id=c.person WHERE company=$1 AND active AND (person=$2 OR $3)`, s.Company, s.actor.loginID, s.admin)
	if err != nil {
		return err
	}
	for _, c := range cards {
		r := s.add("Company cards", c.ID, c.Name, name)
		if s.admin {
			r.offer("revoke", "Revoke card", func() error { return s.exec("UPDATE company_cards SET active=false WHERE id=$1", c.ID) })
		}
	}
	type pending struct {
		ID, Account, Person, Title, Currency, Restriction, Reason string
		Expected, Reported                                        int64
	}
	reviews, err := stockQuery[pending](s, `SELECT d.id,d.account,d.person,u.name||' · '||d.business_day,
 d.currency,d.restriction,coalesce(m.details->>'reason',''),d.expected,d.reported
 FROM pending_cash d JOIN users u ON u.id=d.person JOIN stock_movements m ON m.operation=d.id WHERE d.company=$1 AND (d.person=$2 OR $3)`, s.Company, s.actor.loginID, s.admin)
	if err != nil {
		return err
	}
	for _, d := range reviews {
		delta := d.Reported - d.Expected
		r := s.add("Cash review", d.ID, d.Title, "Expected "+stockMoney(d.Expected)+" · Reported "+stockMoney(d.Reported)+" "+d.Currency+" · "+d.Restriction+" · "+d.Reason+" · Difference "+stockMoney(delta))
		r.DetailParts = []stockPart{stockPrice("Expected", d.Expected, d.Currency), stockPrice("Reported", d.Reported, d.Currency), stockLabel(d.Restriction), stockText(d.Reason), stockPrice("Difference", delta, d.Currency)}
		if s.admin && s.actor.loginID != d.Person {
			r.offer("review", "Record decision", func() error {
				accept := v["decision"] == "Adjust"
				if err := s.exec("INSERT INTO cash_reviews VALUES($1,$2,$3)", s.Operation, d.ID, accept); err != nil {
					return err
				}
				if accept {
					return s.ledger(d.Account, delta)
				}
				return nil
			}, options("decision", "Decision", "", "Adjust", "Keep expected balance"), field("reason", "Decision note", ""))
		}
	}
	declarations, err := stockQuery[struct {
		ID, PersonDay, Currency string
		Expected, Reported      int64
		State                   string
	}](s, `SELECT d.id,u.name||' · '||d.business_day,a.currency,d.expected,d.reported,
 CASE WHEN r.accepted THEN 'Adjusted' WHEN r.accepted=false THEN 'Kept expected balance' WHEN d.pending THEN 'Review pending' WHEN d.reported=d.expected THEN 'Confirmed' ELSE 'Automatic adjustment' END
 FROM cash_declarations d JOIN cash_accounts a ON a.id=d.account JOIN users u ON u.id=a.person LEFT JOIN cash_reviews r ON r.declaration=d.id WHERE a.company=$1 AND (a.person=$2 OR $3) ORDER BY d.business_day DESC LIMIT 100`, s.Company, s.actor.loginID, s.admin)
	if err != nil {
		return err
	}
	for _, e := range declarations {
		delta := e.Reported - e.Expected
		title := e.PersonDay + " · " + e.Currency + " · Expected " + stockMoney(e.Expected) + " · Reported " + stockMoney(e.Reported) + " · Difference " + stockMoney(delta) + " · " + e.State
		s.add("Cash confirmations", e.ID, title, "").TitleParts = []stockPart{stockText(e.PersonDay), stockText(e.Currency), stockPrice("Expected", e.Expected, ""), stockPrice("Reported", e.Reported, ""), stockPrice("Difference", delta, ""), stockLabel(e.State)}
	}
	history, err := stockQuery[struct {
		ID, Person, Action  string
		Amount              int64
		Currency, ActorDate string
	}](s, `SELECT m.operation,u.name,m.action,l.amount,a.currency,actor.name||' · '||to_char(m.recorded AT TIME ZONE $4,'YYYY-MM-DD HH24:MI') FROM cash_ledger l JOIN cash_accounts a ON a.id=l.account JOIN users u ON u.id=a.person JOIN stock_movements m ON m.operation=l.operation JOIN users actor ON actor.id=m.actor WHERE a.company=$1 AND (a.person=$2 OR $3) ORDER BY m.revision DESC LIMIT 100`, s.Company, s.actor.loginID, s.admin, s.zone)
	if err != nil {
		return err
	}
	for _, e := range history {
		title := e.Person + " · " + e.Action + " · " + stockMoney(e.Amount) + " " + e.Currency + " · " + e.ActorDate
		s.add("Cash ledger", e.ID, title, "").TitleParts = []stockPart{stockText(e.Person), stockLabel(stockActionLabels[e.Action]), stockPrice("", e.Amount, e.Currency), stockText(e.ActorDate)}
	}
	return nil
}

func (s *stockSession) declare(a cashBalance, reported int64) error {
	delta := reported - a.Amount
	restriction := "None"
	pending := false
	if delta != 0 {
		var explain bool
		err := s.row(`SELECT explain,review,restriction FROM cash_rules WHERE company=$1 AND currency=$2 AND abs($3::bigint) BETWEEN minimum AND maximum ORDER BY minimum DESC LIMIT 1`, s.Company, a.Currency, delta).Scan(&explain, &pending, &restriction)
		if errors.Is(err, pgx.ErrNoRows) {
			explain, pending, restriction = true, true, "Restrict spending"
		} else if err != nil {
			return err
		}
		if explain && s.Values["reason"] == "" {
			return workConflict("Explain the cash difference before continuing.")
		}
	}
	// A later count must not automatically apply an unresolved difference twice.
	if delta != 0 {
		var unresolved bool
		if err := s.row("SELECT EXISTS(SELECT FROM pending_cash WHERE account=$1)", a.ID).Scan(&unresolved); err != nil {
			return err
		}
		if unresolved {
			return workConflict("Ask an independent Admin to resolve the earlier difference first.")
		}
	}
	if err := s.exec("INSERT INTO cash_declarations VALUES($1,$2,$3::text::date,$4,$5,$6,$7)", s.Operation, a.ID, a.Day, a.Amount, reported, restriction, pending); err != nil {
		return err
	}
	if !pending && delta != 0 {
		return s.ledger(a.ID, delta)
	}
	return nil
}
