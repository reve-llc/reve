# Booking.com and Airbnb pilot

The pilot uses simulated provider traffic. [Booking.com](#bookingcom-host-guide) and [Airbnb](#airbnb-host-guide) also support operator-approved sources and guided host work. Site automation, paid subscriptions and bank transfers remain disabled in production.

## Check a property

Sign in as the connecting Admin. Under **Booking accounts**, confirm the
listing and unit. In **Routing and costs**, choose the property and operation.
The selector lists reads and writes separately. **Pilot permissions** shows
the required grant and status for each method. **Live access blocked** shows
the outstanding check, provider source and next step.

The policy response joins `routes[operation]` (direction, configured method,
effective method and blocking reason), `choices[].capabilities` (grant
and permission by method) and `provider.operations[operation]` (approval,
evidence URL and next step). Grant names are Reve operation names. A
provider agreement must establish the corresponding external scopes.

[Routing rules](booking-routing.md) allow a simulated API, private occupancy
calendar and verified email notices on one account. Use the [owner browser](owner-browser.md)
only on the synthetic test site, with separate provider permission, owner
pairing, current consent and a fresh heartbeat. The mock channel manager
requires Admin price approval for this connection and property, followed
by explicit route selection. It is never a fallback.

## Live checks still open

- **Booking.com** has [paused new provider integrations](https://connect.booking.com/).
  Check existing partner eligibility and [connection types](https://developers.booking.com/connectivity/docs/connections-api/mapping-connections)
  for each property. Verify [reservations and acknowledgments](https://developers.booking.com/connectivity/docs/reservations-api/reservations-overview)
  separately from [rates and availability](https://developers.booking.com/connectivity/docs/b_xml-availability).
  Verify the [messaging](https://developers.booking.com/connectivity/docs/messaging-api/understanding-the-messaging-api)
  connection and the extra `messaging_api_rtb_enabled` flag for pre-booking
  conversations. Confirm [payment and payout eligibility](https://developers.booking.com/connectivity/docs/payments-api/managing-payment-and-payout-details)
  separately.
- **Airbnb** requires [API program approval and operation scopes](https://www.airbnb.com/help/article/3418)
  alongside host consent. Respect the [platform terms](https://www.airbnb.com/help/article/2908).
  With no explicit automation permission, make zero automated site requests.
  A host can authorize [calendar sync](https://www.airbnb.com/help/article/99)
  independently. Prepare claims locally and use the [Resolution Center](https://www.airbnb.com/help/article/3591)
  manually unless separately approved.

The [operation matrix](booking-providers.md#operation-matrix) distinguishes
API families, human workflows and unsupported operations. Before adding
any live transport, validate its contract with the partner, confirm each
property and grant, and rerun certification for that channel. Always require
a provider receipt or status check before reporting external success.

## Import a synthetic fixture

Use the Admin [sync endpoint](api.md#booking-synchronization). Select the
simulated API as the effective reservation read route. Use only invented
data. Replace the IDs with the confirmed mapping from Booking accounts.
Send the fixture as a JSON string in `provider.payload`.

```json
{
  "action": "provider", "method": "api", "kind": "reservation.read",
  "provider": {
    "propertyId": "10000000-0000-4000-8000-000000000001",
    "unitId": "20000000-0000-4000-8000-000000000001",
    "listingId": "listing", "externalUnitId": "room",
    "position": 1, "eventId": "event-1",
    "payload": "<reservation account=\"Casa Maré\" revision=\"1\"><hotel_id>listing</hotel_id><id>ABC</id><status>new</status><room><id>room</id><arrival_date>2027-05-01</arrival_date><departure_date>2027-05-05</departure_date><currencycode>USD</currencycode><totalprice>247.09</totalprice></room></reservation>"
  }
}
```

Booking.com uses a synthetic subset inspired by [B.XML reservations](https://developers.booking.com/connectivity/docs/reservations-api/managing-reservations-bxml).
The account and revision attributes are pilot metadata. A `modified` event
keeps the same reservation ID and increments the revision. A `cancelled`
event includes the last dates and currency. For multiple rooms, repeat
`<room>` and supply `<roomreservation_id>A</roomreservation_id>` and
`<rate_id>standard</rate_id>` inside each room with its own reservation
reference and plan. Select the first confirmed unit. All rooms must map
to the same property and distinct units. Reserve one position per room.
A partial modification or cancellation supplies only the affected rooms
and keeps their room reservation IDs. The simulator issues one receipt
per complete document.

For an Airbnb account use the matching Villa Jacaranda mapping and serialize
this synthetic JSON object into the same payload field. This is a local test
format pending access to an approved Airbnb partner schema.

```json
{
  "host_account": "Villa Jacaranda", "listing_id": "listing",
  "unit_code": "room", "confirmation_code": "ABC", "revision": 1,
  "status": "accepted", "check_in": "2027-05-01", "check_out": "2027-05-05",
  "earnings": { "currency": "USD", "gross_minor": 30000 }
}
```

Use a new feed position and event ID for each new event. A retry reuses
the original position and event ID. The server checks the account and
pins the mapping before staging. It retains only the normalized event,
including property-local dates, exclusive departure and a USD or DOP gross
in minor units. The scheduler applies it on the next sweep. Conflicting
gross amounts or currencies at the same revision require review. Financial
lines, commissions, payouts and bank matching require separate simulated
operations.

## Certification record

Run `go test -count=1 ./server/integration/channel` for the shared
`bookingtest.Certify` suite. Both channels passed on Casa Maré and Villa
Jacaranda. The sandbox uses each channel's encoding and decoding for
reservations, and the shared synthetic transport for other operations.
Checks cover lost responses, duplicate and stale changes, independent
pricing and availability grants, cross-property denial and revoked access.

With `REVE_TEST_DATABASE_URL` pointing to a test PostgreSQL database, run
`go test -count=1 ./server -run TestBookingChannel`. The database checks
passed for the Casa Maré request, confirmation, date change and cancellation,
the Villa Jacaranda inquiry, checkout and calendar-only access, and a prepared
Airbnb claim with zero submissions. Both accounts kept one thread and one
confirmed reply after a dropped response. Simulated payout and commission
matching balanced independently for each property.

## Airbnb host guide

Use the [production source setup](booking-pilot.md#operator-setup) to bind
the connecting Admin to the authorized host. Confirm the listing ID, channel
unit and physical Reve unit before relying on occupancy. Configure the
mapping-specific private calendar and the signed forwarding route separately.
Keep both running when the optional API is off. The calendar checks every
15 minutes. Email applies on delivery. Nightly reconciliation checks all
available evidence.

For permitted guest notices add `emailScopes` to that account's operator
binding. Include `message.read` plus `inquiry.read` for inquiries or
`conversation.read` for messages with a confirmation code. Grant both for
the full thread. Include `attachment.read` separately only when authorized.
After changing grants, reauthorize the method and check the forwarding
route. See the [signed relay contract](api.md#production-relay-contract).
A thread with the same name and dates remains separate until the original
thread ID receives a verified confirmation code.

The optional reservation adapter needs an independently validated HTTPS
`apiUrl`, `apiToken` and an `approval` object in the operator binding.
Record the actual program and host consent references privately. Authorize
only a free adapter limited to the named assignment IDs from Calendar feeds.
An example of the shape follows.

```json
{
  "approval": {
    "program": "test-program-record",
    "hostConsent": "test-host-authorization",
    "free": true,
    "mappings": ["20000000-0000-4000-8000-000000000001"],
    "scopes": ["reservation.read", "event.changes", "event.receive"]
  }
}
```

Enable the API after confirming these mappings. Reassignment invalidates
the old scope. Reservation reads and change access support five-minute
quota-aware recovery. Webhook rotation and delivery require the additional
`event.receive` scope. Return the same normalized position, event ID,
record ID, confirmation code and revision by both methods. Omit gross
amounts. These routes cannot submit claims, change inventory, send
messages or activate billing. A paid route requires separate Admin price
approval and a supported connector. Production paid access stays disabled.

In **Properties → Booking accounts → Airbnb host guide**, choose the
property and listing, then the task. Check the method for each operation.
For an anonymous calendar event, verify its exact UID in the authorized
export and the confirmation code on the host reservation. Enter both
and the host verification reference. If either is missing keep the block.
Run **Reconcile now** after linking. A failed closure still requires the
[unit recovery checks](booking-pilot.md#investigate-and-recover-a-synchronization-incident).

Use **Save preparation** to keep a private local draft. **Start manual
check** records the outstanding action before showing the provider link.
Check existing activity first. After the human step, confirm the listing ID
and record the observed status and receipt reference. Leave an uncertain
action pending. Use **Verified no change** only after checking that the
channel did nothing. A booking acceptance, amendment or cancellation also
needs matching reservation evidence. Verify closure separately in the
property calendar. The guide never submits a site request. Local service
rules under **Reservation jobs** can schedule real workspace work, so
review them before enabling automatic scheduling.

For tasks 29–33, follow the assignment link to [Guest reviews](guest-reviews.md)
or [Guest cases](guest-cases.md#production-channels). Use those records for
the manual check and confirmed receipt. For tasks 34–37 check permission
to transcribe the statement in [Booking accounting](booking-accounting.md).
Settlement is simulated.

## Booking.com host guide

In **Booking accounts**, connect the account and map each accommodation ID
and room ID to one physical unit. Compare the actual room quantity in the
[Extranet](https://admin.booking.com/). Keep pooled inventory under human
review. Test the [signed email relay](api.md#production-relay-contract)
and, for each eligible room, enable its own authorized private calendar.
Keep both methods active without API access. A missing event or a calendar
export alone cannot confirm a cancellation or external closure.

Use the **Booking.com host guide** for the selected room. Check the listed
method for each individual operation, including the separate reservation,
request, message, review, commission and payout checks. Follow the manual
preparation and receipt steps above. Match the rate plan ID, occupancy
model and currency before a rate change. For inventory compare the resulting
quantity in the Extranet and verify each closure separately. Do not repeat
an action with uncertain status. No site automation runs.

### Optional Booking.com adapter

Use only an operator-approved, free HTTPS adapter that can validate the
authorized [reservation format](https://developers.booking.com/connectivity/docs/reservations-api/reservations-overview)
and retain the upstream delivery tokens. Verify partner certification,
machine account access, the accommodation and its approved [connection types](https://developers.booking.com/connectivity/docs/connections-api/mapping-connections).
Configure the same deployment-only `apiUrl`, `apiToken` and `approval` fields
as above. Add a `bookingCom` entry keyed by each approved mapping UUID.
Example for one independently rentable room with invented IDs follows.

```json
{
  "bookingCom": {
    "20000000-0000-4000-8000-000000000001": {
      "accommodationId": "hotel-1",
      "roomId": "suite-1",
      "capacity": 1,
      "connections": ["RESERVATIONS", "MESSAGING"],
      "reservationFormat": "ota-xml",
      "ratePlans": [{"id": "standard", "currency": "USD", "occupancy": "single"}],
      "messaging_api_rtb_enabled": false
    }
  }
}
```

Require `reservation.read` and `event.changes`. Add `event.receive` only for
authorized webhooks. For OTA XML independently authorize `event.acknowledge`
and `operation.status` before enabling receipt delivery. B.XML (`b-xml`)
permits retrieval only. Reauthorize after changing the operator grants.
The approved adapter must implement the [room and receipt contract](api.md#bookingcom-room-delivery).
Remapping requires fresh approval. In the absence of approval compare the
room, reservation and delivery state manually in the Extranet.

For authorized guest notices configure `emailScopes` as for Airbnb. Reading
a signed inquiry gives no send rights. Check [request-to-book messaging](https://developers.booking.com/connectivity/docs/messaging-api/understanding-the-messaging-api)
separately. Without both `MESSAGING` and `messaging_api_rtb_enabled`,
pre-booking responses stay in draft until a verified reservation links to
the exact room and thread. Use the Extranet for urgent contact. Even when
enabled, sending, attachments and request decisions require a human.
Keep commissions, payouts, bank matching and journals simulated.
