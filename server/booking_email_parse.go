package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/http"
	"net/mail"
	"net/textproto"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

const emailLimit = 4 << 20

type emailFile struct {
	MediaType string
	Content   []byte
}

type emailParts struct {
	count int
	text  string
	files []emailFile
}

var unsupportedEmail = errors.New("Check the plain text template and supported file types.")
var emailKey = regexp.MustCompile(`^[A-Za-z0-9._@+/-]{1,160}$`)

func readBookingMail(raw []byte, sender string) (*mail.Message, string, error) {
	// Bound the top-level header map before handing it to net/mail.
	header := raw[:min(len(raw), 64<<10)]
	if !bytes.Contains(header, []byte("\r\n\r\n")) && !bytes.Contains(header, []byte("\n\n")) {
		return nil, "", invalidBooking("Supply complete message headers within 64 KiB.")
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil || len(msg.Header["From"]) != 1 || len(msg.Header["Message-Id"]) != 1 {
		return nil, "", invalidBooking("Supply one sender and one Message-ID.")
	}
	from, err := mail.ParseAddress(msg.Header.Get("From"))
	if err != nil || from.Address != sender {
		return nil, "", invalidBooking("The sender does not match the authorized source.")
	}
	id := msg.Header.Get("Message-ID")
	if len(id) < 3 || id[0] != '<' || id[len(id)-1] != '>' || !emailKey.MatchString(id[1:len(id)-1]) || strings.Count(id, "@") != 1 {
		return nil, "", invalidBooking("Supply a valid Message-ID.")
	}
	return msg, id, nil
}

// Decode only a single plain text body. Ignore HTML alternatives. Never
// evaluate remote content, provider file names or nested forwarded messages.
func (p *emailParts) read(h textproto.MIMEHeader, body io.Reader, depth int) error {
	p.count++
	if p.count > 24 || depth > 3 || len(h["Content-Type"]) > 1 || len(h["Content-Disposition"]) > 1 || len(h["Content-Transfer-Encoding"]) > 1 {
		return unsupportedEmail
	}
	ct := h.Get("Content-Type")
	if ct == "" {
		ct = "text/plain"
	}
	media, params, err := mime.ParseMediaType(ct)
	if err != nil {
		return unsupportedEmail
	}
	var disposition string
	if value := h.Get("Content-Disposition"); value != "" {
		disposition, _, err = mime.ParseMediaType(value)
		if err != nil {
			return unsupportedEmail
		}
	}
	switch strings.ToLower(h.Get("Content-Transfer-Encoding")) {
	case "", "7bit", "8bit", "binary":
	case "base64":
		body = base64.NewDecoder(base64.StdEncoding, body)
	case "quoted-printable":
		body = quotedprintable.NewReader(body)
	default:
		return unsupportedEmail
	}
	if media == "multipart/mixed" || media == "multipart/alternative" {
		if params["boundary"] == "" || disposition == "attachment" {
			return unsupportedEmail
		}
		r := multipart.NewReader(body, params["boundary"])
		for i := 0; i < 12; i++ {
			part, err := r.NextRawPart()
			if err == io.EOF {
				return nil
			}
			if err != nil || p.read(part.Header, part, depth+1) != nil {
				return unsupportedEmail
			}
		}
		return unsupportedEmail
	}
	if media == "text/html" && disposition != "attachment" {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(body, (1<<20)+1))
	if err != nil || len(data) == 0 || len(data) > 1<<20 {
		return unsupportedEmail
	}
	if media == "text/plain" && disposition != "attachment" && params["name"] == "" {
		charset := strings.ToLower(params["charset"])
		if p.text != "" || len(data) > 16<<10 || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 ||
			(charset != "" && charset != "utf-8" && charset != "us-ascii") {
			return unsupportedEmail
		}
		p.text = string(data)
		return nil
	}
	if len(p.files) >= 4 || (media != "image/jpeg" && media != "image/png" && media != "application/pdf") || http.DetectContentType(data) != media {
		return unsupportedEmail
	}
	p.files = append(p.files, emailFile{media, data})
	return nil
}

// bookingNotice is the normalized, inbound-only notification. An amount is a
// claim or payout observation in minor units, never a journal instruction.
type bookingNotice struct {
	Participant                               string `json:",omitempty"`
	RoomType                                  string `json:",omitempty"`
	Kind, Record, Reference, Listing, Unit    string
	Revision                                  int64
	State, Arrival, Departure, Text, Currency string
	Amount                                    int64
	Stage                                     string `json:",omitempty"`
	Inquiry                                   bool   `json:",omitempty"`
	Thread                                    string `json:",omitempty"`
	Author                                    string `json:",omitempty"`
	SentAt                                    string `json:",omitempty"`
	ReplyUntil                                string `json:",omitempty"`
	RetainUntil                               string `json:",omitempty"`
}

// Each format describes one approved, plain-text relay template. These
// field names must be verified on the account before enabling a binding.
// Never infer a channel, an account or a revision from the subject line.
type reservationMailFormat struct {
	version, reference, arrival, departure string
}

var reservationMailFormats = map[integration.Channel]reservationMailFormat{
	integration.Airbnb:     {"airbnb/v1", "confirmation code", "check-in", "check-out"},
	integration.BookingCom: {"booking.com/v1", "reservation number", "arrival", "departure"},
	integration.Vrbo:       {"vrbo/v1", "reservation id", "check-in", "check-out"},
	integration.Expedia:    {"expedia/v1", "itinerary number", "arrival", "departure"},
	integration.Agoda:      {"agoda/v1", "booking id", "check-in", "check-out"},
}

func parseBookingNotice(text string, route mailRoute) (bookingNotice, error) {
	var n bookingNotice
	fields := map[string]string{}
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		if !ok || fields[key] != "" || value == "" {
			return n, unsupportedEmail
		}
		fields[key] = value
	}
	take := func(key string) string { v := fields[key]; delete(fields, key); return v }
	n.Kind, n.Listing, n.Unit = take("notification"), take("listing"), take("unit")
	format := reservationMailFormat{"synthetic/v1", "reservation", "arrival", "departure"}
	if !route.Simulated {
		var ok bool
		format, ok = reservationMailFormats[route.Account.Channel]
		if !ok || take("template") != format.version {
			return n, errors.New("Check the channel and template version with the relay operator before retrying.")
		}
		if take("account") != route.Account.ExternalID {
			return n, errors.New("Check which account forwarded this notification. Do not change the unit mapping.")
		}
		profile, _ := channel.Lookup(route.Account.Channel)
		if route.Account.Channel == integration.Vrbo && (n.Kind == "pre-approval" || n.Kind == "request" || n.Kind == "inquiry") {
			n.Stage, n.Inquiry, n.Kind = n.Kind, true, "message"
		} else if profile.Guided() && (n.Kind == "inquiry" || n.Kind == "message") {
			n.Inquiry = n.Kind == "inquiry"
			n.Kind = "message"
		} else if n.Kind != "confirmation" && n.Kind != "change" && n.Kind != "amendment" && n.Kind != "cancellation" {
			return n, unsupportedEmail
		}
	}
	n.Reference = take(format.reference)
	if !route.Simulated && (route.Account.Channel == integration.BookingCom || route.Account.Channel == integration.Expedia) && n.Reference != "" {
		key := "room reservation id"
		if route.Account.Channel == integration.Expedia {
			key = "room stay id"
			if n.Kind != "message" {
				n.RoomType = take("room type id")
				if n.RoomType != "" && !channel.BookingID.MatchString(n.RoomType) {
					return n, unsupportedEmail
				}
				if n.RoomType != "" && n.Unit == "" {
					n.Unit = "?"
				}
			}
		}
		n.Reference = channel.BookingReference(n.Reference, take(key))
		if n.Reference == "" {
			return n, unsupportedEmail
		}
	}
	var err error
	n.Revision, err = strconv.ParseInt(take("revision"), 10, 64)
	if err != nil || n.Revision < 1 || !bookingText(n.Listing) || !bookingText(n.Unit) || (n.Reference != "" && !emailKey.MatchString(n.Reference)) {
		return n, unsupportedEmail
	}
	switch n.Kind {
	case "confirmation", "change", "amendment", "cancellation":
		if !route.Simulated && route.Account.Channel == integration.Vrbo {
			n.Thread = take("thread")
			if n.Thread != "" && !emailKey.MatchString(n.Thread) {
				return n, unsupportedEmail
			}
		}
		n.Record, n.State = n.Reference, "confirmed"
		if n.Kind == "cancellation" {
			n.State = "cancelled"
		}
		n.Arrival, n.Departure = take(format.arrival), take(format.departure)
		n.Kind = "reservation"
		if !n.observation(1, "check").valid(integration.OpReservations) {
			return n, unsupportedEmail
		}
	case "message", "claim", "payout":
		if n.Kind == "message" {
			n.Thread, n.Author, n.SentAt = take("thread"), take("author"), take("sent-at")
			if !route.Simulated {
				n.Participant = take("participant-id")
				if n.Participant != "" && !emailKey.MatchString(n.Participant) {
					return n, unsupportedEmail
				}
			}
			n.ReplyUntil, n.RetainUntil = take("reply-until"), take("retain-until")
			if !route.Simulated && (!emailKey.MatchString(n.Thread) || !bookingText(n.Author) || n.SentAt == "" || n.Inquiry && n.Reference != "") {
				return n, unsupportedEmail
			}
		}
		n.Record = take("record")
		n.Text = take("text")
		if !emailKey.MatchString(n.Record) || len(n.Text) > 4000 || (n.Kind != "payout" && n.Text == "") {
			return n, unsupportedEmail
		}
		if n.Kind == "payout" || n.Kind == "claim" && fields["amount"] != "" {
			n.Currency = take("currency")
			n.Amount, err = integration.Money(take("amount"))
			if err != nil || n.Amount <= 0 || (n.Currency != "USD" && n.Currency != "DOP") {
				return n, unsupportedEmail
			}
		}
	default:
		return n, unsupportedEmail
	}
	if len(fields) > 0 {
		return n, unsupportedEmail
	}
	return n, nil
}

func (n bookingNotice) observation(position int64, key string) bookingObservation {
	return bookingObservation{Position: position, EventID: key, RecordID: n.Record, Reference: n.Reference, Revision: n.Revision,
		ListingID: n.Listing, ExternalUnitID: n.Unit, Arrival: n.Arrival, Departure: n.Departure, State: n.State}
}
