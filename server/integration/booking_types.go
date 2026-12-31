package integration

import "time"

// Channel identifies the origin of a booking, even when a third party
// delivers it or a simulator stands in for that channel.
type Channel string

const (
	BookingCom Channel = "booking.com"
	Airbnb     Channel = "airbnb"
	Vrbo       Channel = "vrbo"
	Expedia    Channel = "expedia"
	Agoda      Channel = "agoda"
	Direct     Channel = "direct"
)

type ConnectionMethod string

const (
	OfficialAPI    ConnectionMethod = "api"
	DelegatedAPI   ConnectionMethod = "delegated_api"
	Browser        ConnectionMethod = "browser"
	Calendar       ConnectionMethod = "calendar"
	Email          ConnectionMethod = "email"
	ChannelManager ConnectionMethod = "channel_manager"
	Simulation     ConnectionMethod = "simulator"
	Native         ConnectionMethod = "native"
)

// BookingAccount scopes external IDs. Two accounts on one channel may reuse
// the same listing ID. Neither a connector nor a display name identifies it.
type BookingAccount struct {
	Channel    Channel `json:"channel"`
	ExternalID string  `json:"externalId"`
}

type BookingConnection struct {
	ID      string             `json:"id"`
	Account BookingAccount     `json:"account"`
	Methods []ConnectionAccess `json:"methods"`
}

// BookingSource describes one observed revision. Connector identifies the
// particular feed, integration or adapter, never a credential or private URL.
type BookingSource struct {
	Account    BookingAccount   `json:"account"`
	Method     ConnectionMethod `json:"method"`
	Connector  string           `json:"connector"`
	ExternalID string           `json:"externalId"`
	Revision   string           `json:"revision"`
}

type Listing struct {
	Publication *ListingRevision `json:"publication,omitempty"`
	Source      BookingSource    `json:"source"`
	Name        string           `json:"name"`
	Amenities   []string         `json:"amenities"`
	Units       []RentableUnit   `json:"units"`
}

type RentableUnit struct {
	Source    BookingSource `json:"source"`
	Name      string        `json:"name"`
	Amenities []string      `json:"amenities"`
}

// PropertyMapping associates a channel listing and its external unit with
// a Reve property and unit. Several listings can map to the same Reve unit.
type PropertyMapping struct {
	Account        BookingAccount `json:"account"`
	ListingID      string         `json:"listingId"`
	ExternalUnitID string         `json:"externalUnitId"`
	PropertyID     string         `json:"propertyId"`
	UnitID         string         `json:"unitId"`
	State          string         `json:"state"`
}

// StayDates are property-local ISO dates with an exclusive checkout.
type StayDates struct {
	CheckIn, CheckOut string
}

type Guest struct {
	Source             BookingSource
	Name, Email, Phone string
}

type Participant struct {
	Source              BookingSource
	GuestID, Name, Role string
}

type Inquiry struct {
	Source                             BookingSource
	ListingID, GuestID, ConversationID string
	Dates                              StayDates
}

type ReservationRequest struct {
	Source                                               BookingSource
	InquiryID, GuestID, ListingID, ExternalUnitID, State string
	Dates                                                StayDates
	ExpiresAt                                            time.Time
}

type Reservation struct {
	Source                             BookingSource
	RequestID, ConversationID, GuestID string
	ListingID, ExternalUnitID, State   string
	Dates                              StayDates
	Charges                            []FinancialLine
}

// An availability block may have no associated stay.
type AvailabilityBlock struct {
	Source                                           BookingSource
	ListingID, ExternalUnitID, ReservationID, Reason string
	Dates                                            StayDates
}

type Availability struct {
	Source                    BookingSource
	ListingID, ExternalUnitID string
	Dates                     StayDates
	Remaining                 int
	Blocks                    []AvailabilityBlock
}

// A nil price field means omitted or unavailable, including on partial writes.
type Pricing struct {
	Source                                BookingSource
	ListingID, ExternalUnitID, RatePlanID string
	Dates                                 StayDates
	Rate                                  *BookingAmount
	Fees                                  []FinancialLine
	MinimumStay                           *int
	ClosedToArrival, ClosedToDeparture    *bool
}

type Conversation struct {
	Source                              BookingSource
	InquiryID, ReservationID, ListingID string
	Participants                        []Participant
	ReplyUntil                          time.Time
}

type GuestMessage struct {
	Source                              BookingSource
	ConversationID, ParticipantID, Text string
	Attachments                         []Attachment
	SentAt                              time.Time
}

// Content is only populated on a permitted file transfer.
type Attachment struct {
	Source          BookingSource
	Name, MediaType string
	Content         []byte
}

// Claim is a guest or host case. It may predate a booking.
type Claim struct {
	Source                                         BookingSource
	ReservationID, ConversationID, FinancialBasis  string
	Initiator, Category, Assignee, Severity, State string
	Requested                                      *BookingAmount
	Evidence                                       []ClaimEvidence
	Deadlines                                      []ClaimDeadline
	Decisions                                      []ClaimDecision
	Settlements                                    []Settlement
}

type ClaimEvidence struct {
	Source         BookingSource
	Kind, RecordID string
}

type ClaimDeadline struct {
	Action string
	DueAt  time.Time
}

type ClaimDecision struct {
	Source                 BookingSource
	Actor, Outcome, Reason string
	Amount                 *BookingAmount
	DecidedAt              time.Time
}

// BookingAmount uses signed integer minor units in one currency.
type BookingAmount struct {
	Amount   int64
	Currency string
}

// FinancialLine identifies a charge, earning, commission, tax, refund,
// deduction, fee or adjustment. Preserve its individual source for replay.
type FinancialLine struct {
	Source                       BookingSource
	ReservationID, ClaimID, Kind string
	Value                        BookingAmount
}

type Settlement struct {
	Source                                  BookingSource
	ReservationID, ClaimID, PayoutID, State string
	Value                                   BookingAmount
	SettledAt                               time.Time
}

type Payout struct {
	Source      BookingSource
	State       string
	Total       BookingAmount
	Lines       []FinancialLine
	Settlements []Settlement
}

type Review struct {
	Source                                   BookingSource
	ReservationID, ListingID, Text, Response string
	Rating, Scale                            int
	ReplyUntil                               time.Time
}

type SyncCheckpoint struct {
	ConnectionID              string
	Method                    ConnectionMethod
	Connector, Stream, Cursor string
	UpdatedAt                 time.Time
}

// IncomingEvent identifies a changed record for retrieval, including
// tombstones. Raw webhook bodies stay inside the adapter.
type IncomingEvent struct {
	Source     BookingSource
	Kind       string
	Record     BookingSource
	OccurredAt time.Time
}

// OutgoingOperation.ID is stable across retries and status checks.
type OutgoingOperation struct {
	ID, ConnectionID string
	Operation        Operation
	Target           BookingSource
	State            string
	Result           BookingSource
}

type BookingAudit struct {
	OperationID, EventID, Actor, Outcome string
	Source                               BookingSource
	At                                   time.Time
}

// ListingContent retains incomplete inputs verbatim until the Admin validates
// them for a particular channel. Photo IDs never refer to operational evidence.
// Source stays in the private revision so changes invalidate only the
// translated field that needs another review.
type ListingTranslation struct {
	Text   string `json:"text"`
	Source string `json:"source,omitempty"`
}

type ListingContent struct {
	Translations map[string]map[string]ListingTranslation `json:"translations,omitempty"`
	Fields       map[string]string                        `json:"fields"`
	Photos       []string                                 `json:"photos"`
}

type ListingRevision struct {
	Revision       int64          `json:"revision"`
	Content        ListingContent `json:"content"`
	Verified       string         `json:"verified"`
	Requested      string         `json:"requested"`
	Operation      string         `json:"operation"`
	ListingID      string         `json:"listingId"`
	ExternalUnitID string         `json:"externalUnitId"`
	UnitID         string         `json:"unitId"`
	Receipt        string         `json:"receipt"`
	// Source fields at the last explicit comparison, for conflict detection.
	Baseline map[string]string `json:"baseline"`
}
