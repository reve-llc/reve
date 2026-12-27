package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	ical "github.com/emersion/go-ical"
)

const calendarUIDDomain = "@calendar.reve.invalid"

var invalidCalendar = errors.New("Check the feed. It must contain a complete iCalendar with individual all-day events and valid revisions.")

type calendarEvent struct {
	operation                      string
	Key, Arrival, Departure, State string
	Reference                      string `json:"-"`
	Sequence                       int
	Modified                       int64
}

func calendarDate(p *ical.Prop) (string, error) {
	if p == nil || p.Params.Get("TZID") != "" || (p.Params.Get("VALUE") != "" && !strings.EqualFold(p.Params.Get("VALUE"), "DATE")) {
		return "", invalidCalendar
	}
	day, err := time.Parse("20060102", p.Value)
	if err != nil || day.Year() < 1 {
		return "", invalidCalendar
	}
	return day.Format(time.DateOnly), nil
}

// DATE values are already local to the property. Do not convert them to
// instants or try to infer reservation IDs from a summary or guest name.
func readCalendar(data []byte, mapping string) ([]calendarEvent, error) {
	feed := decodeCalendar(data, mapping)
	if feed.problem != "" {
		return nil, invalidCalendar
	}
	return feed.events, nil
}

type calendarFeed struct {
	start, end, problem string
	events              []calendarEvent
}

func decodeCalendar(data []byte, mapping string) calendarFeed {
	if len(bytes.TrimSpace(data)) == 0 {
		return calendarFeed{problem: "empty_response"}
	}
	decoder := ical.NewDecoder(bytes.NewReader(data))
	cal, err := decoder.Decode()
	var feed calendarFeed
	if err != nil {
		// A cut-off transport may still contain complete events. Decode
		// the intact prefix only, and never apply a release from it.
		last := bytes.LastIndex(bytes.ToUpper(data), []byte("\nEND:VEVENT"))
		if last < 0 {
			return calendarFeed{problem: "malformed"}
		}
		prefix := data[:last+len("\nEND:VEVENT")]
		cal, err = ical.NewDecoder(io.MultiReader(bytes.NewReader(prefix), strings.NewReader("\r\nEND:VCALENDAR\r\n"))).Decode()
		if err != nil {
			return calendarFeed{problem: "malformed"}
		}
		feed.problem = "partial"
	} else if _, err = decoder.Decode(); err != io.EOF {
		feed.problem = "partial"
	}
	version := cal.Props.Get("VERSION")
	if version == nil || version.Value != "2.0" || len(cal.Props.Values("VERSION")) != 1 || len(cal.Props.Values("METHOD")) > 1 || len(cal.Children) > 1000 {
		return calendarFeed{problem: "malformed"}
	}
	const start, end = "X-REVE-COVERAGE-START", "X-REVE-COVERAGE-END"
	if cal.Props.Get(start) != nil || cal.Props.Get(end) != nil {
		from, startErr := calendarDate(cal.Props.Get(start))
		to, endErr := calendarDate(cal.Props.Get(end))
		if startErr != nil || endErr != nil || to <= from || len(cal.Props.Values(start)) != 1 || len(cal.Props.Values(end)) != 1 {
			feed.problem = "partial"
		} else {
			feed.start, feed.end = from, to
		}
	}
	method, _ := cal.Props.Text("METHOD")
	for _, component := range cal.Children {
		if component.Name == "VTIMEZONE" {
			continue
		}
		e, err := decodeCalendarEvent(component, method, mapping)
		if err != nil {
			feed.problem = "partial"
		} else if e.Key != "" {
			feed.events = append(feed.events, e)
		}
	}
	if feed.problem == "partial" && len(feed.events) == 0 {
		feed.problem = "malformed"
	}
	return feed
}

func decodeCalendarEvent(component *ical.Component, method, mapping string) (calendarEvent, error) {
	p := component.Props
	if component.Name != "VEVENT" || p.Get("RRULE") != nil || p.Get("RDATE") != nil || p.Get("RECURRENCE-ID") != nil || p.Get("DURATION") != nil {
		return calendarEvent{}, invalidCalendar
	}
	for _, key := range []string{"UID", "DTSTART", "DTEND", "STATUS", "SEQUENCE", "LAST-MODIFIED", "X-REVE-RESERVATION-ID", "TRANSP"} {
		if len(p.Values(key)) > 1 {
			return calendarEvent{}, invalidCalendar
		}
	}
	uid, err := p.Text("UID")
	if err != nil || strings.TrimSpace(uid) == "" || len(uid) > 1024 {
		return calendarEvent{}, invalidCalendar
	}
	if strings.HasSuffix(uid, calendarUIDDomain) {
		return calendarEvent{}, nil
	}
	e := calendarEvent{Key: calendarRecordKey(mapping, uid), State: "blocked", Sequence: -1}
	if id, ok := strings.CutPrefix(uid, "reve-inventory-"); ok && validID(id) {
		e.operation = id
	}
	if seq := p.Get("SEQUENCE"); seq != nil {
		value, err := strconv.ParseInt(seq.Value, 10, 32)
		if err != nil || value < 0 {
			return calendarEvent{}, invalidCalendar
		}
		e.Sequence = int(value)
	}
	if mod := p.Get("LAST-MODIFIED"); mod != nil {
		at, err := time.Parse("20060102T150405Z", mod.Value)
		if err != nil {
			return calendarEvent{}, invalidCalendar
		}
		e.Modified = at.Unix()
	}
	if ref := p.Get("X-REVE-RESERVATION-ID"); ref != nil {
		if !bookingText(ref.Value) {
			return calendarEvent{}, invalidCalendar
		}
		e.Reference = ref.Value
	}
	status, _ := p.Text("STATUS")
	transparency, _ := p.Text("TRANSP")
	if strings.EqualFold(status, "CANCELLED") || strings.EqualFold(method, "CANCEL") {
		e.State = "cancelled"
	} else if strings.EqualFold(transparency, "TRANSPARENT") {
		return calendarEvent{}, nil
	}
	if e.State != "cancelled" || p.Get("DTSTART") != nil || p.Get("DTEND") != nil {
		e.Arrival, err = calendarDate(p.Get("DTSTART"))
		if err != nil {
			return calendarEvent{}, err
		}
		e.Departure, err = calendarDate(p.Get("DTEND"))
		if err != nil || e.Departure <= e.Arrival {
			return calendarEvent{}, invalidCalendar
		}
	}
	return e, nil
}

type exportedNightRange struct {
	ID, Arrival, Departure, State string
	Modified                      time.Time
	Sequence                      int
}

// Only values generated by Reve (UUIDs, dates and revisions) reach this
// serializer. Keep the same UID when the nights change or are released.
func calendarBytes(rows []exportedNightRange) []byte {
	var b bytes.Buffer
	b.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Reve//Occupancy//EN\r\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "BEGIN:VEVENT\r\nUID:%x%s\r\nDTSTAMP:%s\r\nSEQUENCE:%d\r\n", tokenHash(r.ID)[:16], calendarUIDDomain, r.Modified.UTC().Format("20060102T150405Z"), r.Sequence)
		fmt.Fprintf(&b, "DTSTART;VALUE=DATE:%s\r\nDTEND;VALUE=DATE:%s\r\n", strings.ReplaceAll(r.Arrival, "-", ""), strings.ReplaceAll(r.Departure, "-", ""))
		if r.State == "cancelled" || r.State == "no_show" {
			b.WriteString("STATUS:CANCELLED\r\n")
		}
		b.WriteString("SUMMARY:Unavailable\r\nEND:VEVENT\r\n")
	}
	b.WriteString("END:VCALENDAR\r\n")
	return b.Bytes()
}

func calendarRecordKey(mapping, uid string) string {
	return fmt.Sprintf("ical-%x", tokenHash(mapping+"\x00"+uid))
}
