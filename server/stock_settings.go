package main

import (
	"fmt"
	"strings"
	"time"
)

func multiChoice(key, label string, c []stockChoice, ids []string) stockField {
	f := choose(key, label, c, strings.Join(ids, ","))
	f.Type = "multi"
	return f
}
func (s *stockSession) settings(name string) error {
	v := s.Values
	sites, err := stockQuery[stockChoice](s, "SELECT property,p.name FROM stock_sites JOIN properties p ON p.id=property WHERE company=$1 ORDER BY p.name", s.Company)
	if err != nil {
		return err
	}
	free, err := stockQuery[stockChoice](s, `SELECT p.id,p.name FROM properties p JOIN property_members m ON m.property_id=p.id WHERE m.user_id=$1 AND NOT EXISTS(SELECT FROM stock_sites WHERE property=p.id) ORDER BY 2`, s.actor.ID)
	if err != nil {
		return err
	}
	people, err := s.staff()
	if err != nil {
		return err
	}
	items, err := stockQuery[stockChoice](s, "SELECT id,name FROM stock_catalog WHERE company=$1 ORDER BY name", s.Company)
	if err != nil {
		return err
	}
	rooms, err := stockQuery[stockChoice](s, "SELECT id,name FROM storerooms WHERE company=$1 ORDER BY name", s.Company)
	if err != nil {
		return err
	}
	r := s.add("Setup", s.Company, name, s.zone)
	if len(free) > 0 {
		r.offer("join", "Add property to group", func() error {
			return s.exec("INSERT INTO stock_sites(property,company) VALUES($1,$2)", v["property"], s.Company)
		}, choose("property", "Property", free, ""))
	}
	r.offer("item", "Add catalog item", func() error {
		var photo string
		if v["photo"] != "" {
			var err error
			photo, err = s.photo(false)
			if err != nil {
				return err
			}
		}
		return s.exec("INSERT INTO stock_catalog VALUES($1,$2,$3,$4,$5,$6,$7,$8)", s.Operation, s.Company, v["name"], v["unit"], v["category"], v["instructions"], optionalID(photo), v["placement"] == "With delivery")
	}, field("name", "Item name", ""), field("unit", "Unit", "piece"), field("category", "Category", "Supplies"), field("instructions", "Where and how to place", ""), options("placement", "Place or install", "With delivery", "With delivery", "Separate step"), optional(photoField("Item photo")))
	access := func(r *stockRow, id, title string, properties, staff []string) {
		r.offer("room", "Save storeroom", func() error {
			props := strings.Split(v["sites"], ",")
			workers := []string{}
			if v["staff"] != "" {
				workers = strings.Split(v["staff"], ",")
			}
			if id != "" {
				var invalid bool
				if err := s.row(`SELECT EXISTS(SELECT FROM stock_bins b JOIN stock_targets t ON t.item=b.item WHERE b.room=$1 AND t.property=ANY((SELECT properties FROM storerooms WHERE id=$1)::uuid[]) AND NOT t.property=ANY($2::uuid[]))`, id, props).Scan(&invalid); err != nil {
					return err
				}
				if invalid {
					return workConflict("Keep access for properties with configured targets.")
				}
				return s.exec("UPDATE storerooms SET name=$2,properties=$3,staff=$4 WHERE id=$1", id, v["name"], props, workers)
			}
			return s.exec("INSERT INTO storerooms VALUES($1,$2,$3,$4,$5)", s.Operation, s.Company, v["name"], props, workers)
		}, field("name", "Storeroom name", title), multiChoice("sites", "Properties with access", sites, properties), optional(multiChoice("staff", "Eligible staff", people, staff)))
	}
	access(r, "", "", nil, nil)
	for _, room := range rooms {
		var props, staff []string
		if err := s.row("SELECT properties::text[],staff::text[] FROM storerooms WHERE id=$1", room.ID).Scan(&props, &staff); err != nil {
			return err
		}
		r := s.add("Storage", room.ID, room.Name, fmt.Sprintf("%d properties · %d staff", len(props), len(staff)))
		r.DetailParts = []stockPart{stockCount("Properties", len(props)), stockCount("Staff", len(staff))}
		access(r, room.ID, room.Name, props, staff)
		if len(items) > 0 {
			r.offer("bin", "Configure stock", func() error {
				limit, err := stockAmount(v["limit"], v["currency"])
				if err != nil {
					return err
				}
				if v["auto"] == "Yes" && s.number("refill") == 0 {
					return invalidStock
				}
				var bin string
				err = s.row(`INSERT INTO stock_bins VALUES($1,$2,$3,$4,$5,$6,$7,$8)
 ON CONFLICT(room,item) DO UPDATE SET minimum=excluded.minimum,refill=excluded.refill,automatic=excluded.automatic,currency=excluded.currency,purchase_limit=excluded.purchase_limit RETURNING id`, s.Operation, room.ID, v["item"], s.number("minimum"), s.number("refill"), v["auto"] == "Yes", v["currency"], limit).Scan(&bin)
				if err != nil {
					return err
				}
				if bin != s.Operation && s.number("opening") > 0 {
					return workConflict("Use a correction to change an existing balance.")
				}
				if s.number("opening") > 0 {
					return s.exec("INSERT INTO stock_lots(bin,available) VALUES($1,$2)", bin, s.number("opening"))
				}
				return nil
			}, choose("item", "Item", items, ""), quantity("opening", "Initial stock (new items only)", 0, 10000), quantity("minimum", "Minimum", 0, 10000), quantity("refill", "Replenish by", 0, 10000), options("auto", "Automatic restock", "No", "No", "Yes"), field("currency", "Currency", "DOP"), field("limit", "Automatic purchase limit · 0 requires approval", "0.00"))
		}
	}
	catalog, err := stockQuery[struct{ ID, Name, Detail, Photo string }](s, "SELECT id,name,category||' · '||unit||' · '||instructions,coalesce(photo::text,'') FROM stock_catalog WHERE company=$1 ORDER BY name", s.Company)
	if err != nil {
		return err
	}
	for _, item := range catalog {
		s.add("Catalog", item.ID, item.Name, item.Detail).Photo = item.Photo
	}
	if err = s.binRows(); err != nil {
		return err
	}
	for _, site := range sites {
		var enabled bool
		if err = s.row("SELECT enabled FROM stock_sites WHERE property=$1", site.ID).Scan(&enabled); err != nil {
			return err
		}
		state := "Setup · counts inactive"
		if enabled {
			state = "Inventory enabled"
		}
		r := s.add("Property targets", site.ID, site.Name, state)
		r.DetailParts = []stockPart{stockLabel(state)}
		eligible, err := stockQuery[stockChoice](s, `SELECT DISTINCT c.id,c.name FROM stock_catalog c JOIN stock_bins b ON b.item=c.id JOIN storerooms r ON r.id=b.room WHERE $1=ANY(r.properties) ORDER BY 2`, site.ID)
		if err != nil {
			return err
		}
		if len(eligible) > 0 {
			r.offer("target", "Set target and initial count", func() error {
				return s.exec("INSERT INTO stock_targets(id,property,item,location,expected,found,deadline,hold) VALUES($1,$2,$3,$4,$5,$6,'flexible',false)", s.Operation, site.ID, v["item"], v["location"], s.number("expected"), s.number("found"))
			}, choose("item", "Item", eligible, ""), field("location", "Room or location", ""), quantity("expected", "Expected", 1, 10000), quantity("found", "Found", 0, 10000))
		}
		targets, err := s.targets(site.ID)
		if err != nil {
			return err
		}
		if !enabled && len(targets) > 0 {
			r.offer("enable", "Enable inventory", func() error { return s.exec("UPDATE stock_sites SET enabled=true WHERE property=$1", site.ID) })
		}
		for _, t := range targets {
			r := s.add("Property targets", t.ID, site.Name+" · "+t.label(), t.detail())
			r.DetailParts = t.detailParts()
			r.Photo = t.Photo
			hold := "Warn"
			if t.Hold {
				hold = "Hold"
			}
			r.offer("policy", "Edit target", func() error {
				var due *time.Time
				if v["due"] != "" {
					loc, err := time.LoadLocation(s.zone)
					if err != nil {
						return err
					}
					d, err := time.ParseInLocation("2006-01-02 15:04", v["due"], loc)
					if err != nil {
						return workConflict("Enter the date and time as YYYY-MM-DD HH:MM.")
					}
					due = &d
				}
				if v["deadline"] == "strict" && due == nil {
					return workConflict("Set a deadline.")
				}
				return s.exec("UPDATE stock_targets SET expected=$2,deadline=$3,due=$4,hold=$5,exception=NULL WHERE id=$1", t.ID, s.number("expected"), v["deadline"], due, v["hold"] == "Hold")
			}, quantity("expected", "Expected", t.Expected, 10000), options("deadline", "Timing", t.Deadline, "flexible", "strict", "urgent"), optional(field("due", "YYYY-MM-DD HH:MM · "+s.zone, t.Override)), options("hold", "Guest readiness", hold, "Warn", "Hold"))
			r.offer("correct", "Correct count", func() error { return s.count(t.ID, s.number("found"), 0) }, quantity("found", "Actual quantity", t.Found, 100000), field("reason", "Why did the count change?", ""))
			if t.Hold && t.Expected > t.Found && !t.Exception {
				r.offer("except", "Allow readiness", func() error { return s.exec("UPDATE stock_targets SET exception=$2 WHERE id=$1", t.ID, s.Operation) }, field("reason", "Reason for this exception", ""))
			}
		}
	}
	if err = s.claimRows(); err != nil {
		return err
	}
	history, err := stockQuery[struct{ ID, WhenActor, Action, Record string }](s, `SELECT m.operation,to_char(m.recorded AT TIME ZONE $2,'YYYY-MM-DD HH24:MI')||' · '||u.name,m.action,(details->>'title')||' '||coalesce(details->>'quantity',details->>'found','')||' '||coalesce(details->>'reason','') FROM stock_movements m JOIN users u ON u.id=m.actor WHERE company=$1 ORDER BY revision DESC LIMIT 100`, s.Company, s.zone)
	if err != nil {
		return err
	}
	for _, e := range history {
		r := s.add("History", e.ID, e.WhenActor+" · "+e.Action+" · "+e.Record, "")
		r.TitleParts = []stockPart{stockText(e.WhenActor), stockLabel(stockActionLabels[e.Action]), stockText(e.Record)}
	}
	return nil
}

type stockTarget struct {
	ID, Name, Location, Unit, Deadline, Due, Override, Photo string
	Expected, Found                                          int
	Hold, Exception                                          bool
}

func (s *stockSession) targets(property string) ([]stockTarget, error) {
	return stockQuery[stockTarget](s, `SELECT t.id,c.name,t.location,c.unit,t.deadline,coalesce(to_char(t.effective_due AT TIME ZONE $2,'YYYY-MM-DD HH24:MI'),''),coalesce(to_char(t.due AT TIME ZONE $2,'YYYY-MM-DD HH24:MI'),''),coalesce(c.photo::text,''),t.expected,t.found,t.hold,t.exception IS NOT NULL FROM stock_schedule t JOIN stock_catalog c ON c.id=t.item WHERE t.property=$1 ORDER BY t.location,c.name`, property, s.zone)
}
func (t stockTarget) label() string { return t.Location + " · " + t.Name + " (" + t.Unit + ")" }
func (t stockTarget) readiness() string {
	state := "Warning"
	if t.Hold {
		state = "Holds readiness"
	}
	if t.Exception {
		state = "Admin exception"
	}
	return state
}
func (t stockTarget) detailParts() []stockPart {
	return append([]stockPart{stockCount("Expected", t.Expected), stockCount("Found", t.Found), stockLabel(t.readiness())}, stockTiming(t.Deadline, t.Due)...)
}
func (t stockTarget) detail() string {
	state := t.readiness()
	if t.Deadline == "urgent" && t.Due == "" {
		t.Due = "Schedule arrival"
	}
	return fmt.Sprintf("Expected %d · Found %d · %s · %s %s", t.Expected, t.Found, state, t.Deadline, t.Due)
}
func (s *stockSession) count(id string, n, attempt int) error {
	if err := s.exec("INSERT INTO stock_counts VALUES($1,$2,$3,$4,$5)", s.Operation, id, optionalID(s.job), attempt, n); err != nil {
		return err
	}
	return s.exec("UPDATE stock_targets SET found=$2,exception=CASE WHEN found=$2 THEN exception END WHERE id=$1", id, n)
}
func (s *stockSession) countRows() error {
	type visit struct {
		Property, Name string
		Attempt        int
		Done           bool
	}
	visits, err := stockQuery[visit](s, `SELECT j.property_id,p.name,coalesce(w.attempt,1),coalesce(w.state,'') IN ('completed','exception') FROM jobs j JOIN job_plans plan ON plan.job_id=j.id JOIN properties p ON p.id=j.property_id JOIN stock_sites site ON site.property=p.id LEFT JOIN job_work w ON w.job_id=j.id WHERE j.id=$1 AND site.company=$2 AND site.enabled AND j.withdrawn_at IS NULL AND (plan.checkin_mode IS NOT NULL OR plan.checkout_access_method IS NOT NULL) AND (j.worker_id=$3 OR $4) AND EXISTS(SELECT FROM property_members WHERE property_id=p.id AND user_id=$3)`, s.job, s.Company, s.actor.ID, s.admin)
	if err != nil {
		return err
	}
	for _, j := range visits {
		targets, err := s.targets(j.Property)
		if err != nil {
			return err
		}
		var fields []stockField
		for _, t := range targets {
			var counted bool
			if err = s.row("SELECT EXISTS(SELECT FROM stock_counts WHERE target=$1 AND job=$2 AND attempt=$3)", t.ID, s.job, j.Attempt).Scan(&counted); err != nil {
				return err
			}
			if !counted {
				f := quantity(t.ID, t.label()+" · Expected "+fmt.Sprint(t.Expected), t.Expected, 10000)
				f.LabelParts = []stockPart{stockText(t.label()), stockCount("Expected", t.Expected)}
				fields = append(fields, f)
			}
			if t.Found < t.Expected || counted {
				r := s.add("Visit stock", t.ID, t.label(), t.detail())
				r.DetailParts = t.detailParts()
				r.Photo = t.Photo
			}
		}
		if len(fields) > 0 && !j.Done && s.actor.Role == "worker" {
			r := s.add("Visit stock", s.job, j.Name+" · Count supplies", "Confirm expected quantities or change what you found.")
			r.TitleParts = []stockPart{stockText(j.Name), stockLabel("Count supplies")}
			r.DetailParts = []stockPart{stockLabel(r.Detail)}
			r.offer("count", "Confirm count", func() error {
				var current int
				if err := s.row(`SELECT coalesce(w.attempt,1) FROM jobs j LEFT JOIN job_work w ON w.job_id=j.id WHERE j.id=$1 AND j.worker_id=$2 AND j.withdrawn_at IS NULL AND coalesce(w.state,'in_progress')='in_progress' FOR UPDATE OF j`, s.job, s.actor.ID).Scan(&current); err != nil {
					return err
				}
				if current != j.Attempt {
					return invalidStock
				}
				if err := requireDeliveryAccess(s.Context, s.tx, s.job, ""); err != nil {
					return err
				}
				for _, f := range fields {
					if err := s.count(f.Key, s.number(f.Key), current); err != nil {
						return err
					}
				}
				return nil
			}, fields...)
		}
	}
	return nil
}

func (s *stockSession) claimRows() error {
	type claim struct {
		ID, Title string
		Targets   []stockChoice
		Quantity  int
	}
	claims, err := stockQuery[claim](s, `SELECT c.id,p.name||' · '||(c.items->0->>'name'),
 (SELECT jsonb_agg(jsonb_build_object('id',t.id,'name',t.location||' · '||i.name)) FROM stock_targets t JOIN stock_catalog i ON i.id=t.item WHERE t.property=c.property_id AND lower(i.name)=lower(c.items->0->>'name')),
 (c.items->0->>'quantity')::integer FROM worker_claims c JOIN stock_sites site ON site.property=c.property_id JOIN properties p ON p.id=c.property_id
 WHERE site.company=$1 AND site.enabled AND c.kind='supplies' AND jsonb_array_length(c.items)=1 AND c.resolution IS NULL AND c.spending_request_id IS NULL AND c.follow_up_job_id IS NULL AND c.picked IS NULL AND NOT EXISTS(SELECT FROM stock_claim_links WHERE claim=c.id)`, s.Company)
	if err != nil {
		return err
	}
	for _, c := range claims {
		if len(c.Targets) == 0 {
			continue
		}
		r := s.add("Supply claims", c.ID, c.Title, fmt.Sprintf("%d requested", c.Quantity))
		r.DetailParts = []stockPart{stockCount("Requested", c.Quantity)}
		r.offer("link", "Fulfill from inventory", func() error {
			var found int
			if err := s.row("SELECT 1 FROM worker_claims WHERE id=$1 AND resolution IS NULL AND spending_request_id IS NULL AND follow_up_job_id IS NULL AND picked IS NULL FOR UPDATE", c.ID).Scan(&found); err != nil {
				return err
			}
			err := s.row(`UPDATE stock_targets SET found=least(found,expected-$2),exception=NULL WHERE id=$1 AND expected>=$2 RETURNING found`, s.Values["target"], c.Quantity).Scan(&found)
			if err != nil {
				return err
			}
			return s.exec("INSERT INTO stock_claim_links VALUES($1,$2,$3)", c.ID, s.Values["target"], s.Operation)
		}, choose("target", "Location", c.Targets, ""))
	}
	return nil
}
