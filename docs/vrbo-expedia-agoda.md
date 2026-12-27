# Vrbo, Expedia and Agoda pilot

Each adapter runs independently. All three passed synthetic checks on Casa
Maré and Villa Jacaranda. Live connectivity remains blocked for each property
and operation. No provider issued a grant, certified a transport or
confirmed a transaction in this rehearsal.

## Check an operation

As the connecting Admin, open **Booking accounts** and confirm the listing
and unit. In **Routing and costs**, select the property, then the read or
write operation. Check the effective method, **Pilot permissions** and
**Live access blocked**. Each row links the provider evidence, outstanding
approval and next action. See the [operation matrix](booking-providers.md#operation-matrix)
for the difference between documented API families and manual actions.

| Channel | Checks still required before live use | Permitted alternatives when separately authorized |
| --- | --- | --- |
| Vrbo | Confirm [software integration and linked listings](https://help.vrbo.com/articles/About-Vrbo-integration), [inbox permissions](https://help.vrbo.com/articles/How-do-I-use-the-Inbox) and [damage arrangements](https://help.vrbo.com/articles/How-do-damage-deposits-work) independently. | Use [calendar blocks](https://help.vrbo.com/articles/How-do-I-import-my-iCal-or-Google-calendar) for occupancy where supported. Reply manually in the inbox. Verify deposit terms and submission access for the specific stay. |
| Expedia | Complete [lodging partner onboarding](https://developers.expediagroup.com/supply/lodging). Verify the property, room type, rate plan, pricing model, reservation changes and traveler messaging separately. | Use approved notices for supported reads. Check inventory or an uncertain reply in Partner Central before making manual changes. |
| Agoda | Verify [Supply Connectivity](https://developer.agoda.com/supply/docs/introduction), [room and rate plan access](https://developer.agoda.com/supply/docs/availability-and-rates), [booking retrieval](https://developer.agoda.com/supply/docs/booking-retrieval) and [messaging entitlement](https://developer.agoda.com/supply/docs/messaging-introduction). | Keep authorized reservation reads active when messaging is unavailable. Use the partner portal manually. Sending requires a writable conversation and text. Check delivery after acceptance. |

For Vrbo damage deposits, record the eligible arrangement and limit in
**Prepare remedy or link stay**. The Admin verifies those terms manually. A linked stay alone
cannot establish a deposit. A recovery request also needs an inspection
photo, an open deadline and a submission route. The seven-day cutoff in
[guest cases](guest-cases.md) is a synthetic test rule. Check the applicable
provider deadline before any manual filing.

[Routing](booking-routing.md) allows a simulated API, a private calendar
and authorized email notices on the same account. [Browser actions](owner-browser.md)
require explicit platform permission for the operation, owner pairing and
current consent. Browser tests use the synthetic site only. A paid method
requires Admin approval of current terms on the specific property and
connection, followed by explicit selection. No automatic paid fallback
or real charge is enabled.

## Synthetic inputs

Use the [provider document request](channel-adapters.md#import-a-synthetic-fixture).
Send the chosen example as a string in `provider.payload`. Set the account,
listing and external unit to the confirmed mapping. Keep the original
position and event ID for retries. For changes, increment both the feed
position and source revision, and use a fresh event ID.

These local formats carry one booking. Expedia can include multiple room stays. Preserve
property-local dates and the exclusive departure. Gross amounts use integer
minor units in USD or DOP. No booking document establishes a settlement.

### Vrbo

```json
{
  "ownerAccount": "Casa Maré", "listingId": "listing", "rentalUnitId": "room",
  "reservationId": "ABC", "version": 1, "status": "BOOKED",
  "arrivalDate": "2027-05-01", "departureDate": "2027-05-05",
  "currency": "DOP", "rentalTotalMinor": 760021
}
```

Link the inquiry and calendar event using the same reservation reference.
A pre-approval cannot establish occupancy.

### Expedia

```json
{
  "partnerAccount": "Villa Jacaranda", "propertyId": "listing", "id": "ABC",
  "revision": 1, "status": "BOOKED",
  "roomStays": [{
    "roomTypeId": "room", "checkInDate": "2027-05-01",
    "checkOutDate": "2027-05-05", "currencyCode": "DOP", "totalMinor": 760021
  }]
}
```

Use `MODIFIED` for revised dates and `CANCELLED` for cancellation. Keep the
original ID and the latest dates on cancellation. This legacy fixture uses
the room type as its only allocation. For a multi-room fixture use the
following array for `roomStays`. Select the first allocation in the request.
The second room takes the next feed position. Send just the affected room
on a partial amendment or cancellation and keep its room stay ID.

```json
[
  {"roomStayId":"A","allocationId":"room","roomTypeId":"suite","ratePlanId":"standard",
   "pricingModel":"occupancy","occupancy":"single","checkInDate":"2027-05-01",
   "checkOutDate":"2027-05-05","currencyCode":"USD","totalMinor":24709},
  {"roomStayId":"B","allocationId":"second","roomTypeId":"suite","ratePlanId":"standard",
   "pricingModel":"occupancy","occupancy":"single","checkInDate":"2027-05-01",
   "checkOutDate":"2027-05-05","currencyCode":"USD","totalMinor":24709}
]
```

### Agoda

```xml
<bookings account="Casa Maré" revision="1">
  <booking property_id="listing" room_id="room" booking_id="ABC"
    status="ConfirmBooking" arrival="2027-05-01" departure="2027-05-05"
    currency="DOP" gross_minor="760021"/>
</bookings>
```

The fixture uses YCS-style booking attributes with pilot metadata for the
account, revision and gross. Use `AmendBooking` or `CancelBooking` for changes.

## Repeat the checks

Run the Go tests with `REVE_TEST_DATABASE_URL` pointing at a test PostgreSQL
database. Keep all financial providers simulated.

```sh
go test -count=1 ./server/integration/channel
go test -count=1 ./server -run 'TestBookingChannel(Vrbo|Expedia|Agoda)|TestGuestCaseCutoffsAndPropertyScope'
```

The shared suite exercises each reservation codec and the synthetic
transport for other operations. It checks mapping isolation, lost
responses, revocation and replay independently for both properties.

| Scenario | Observed pilot result |
| --- | --- |
| Vrbo at Casa Maré | One stay and one conversation across inquiry, calendar and reservation. One confirmed reply after receipt reconciliation. Zero deposit submissions without a route. |
| Expedia at Villa Jacaranda | One confirmed rate update. The revoked write left the observed value unchanged. One canceled stay after a stale amendment, one unit available and one reconciled traveler reply. |
| Agoda at Casa Maré | Two inventory echoes caused zero additional writes. Duplicate retrieval produced one stay and one thread. Messaging revocation blocked replies while the booking amendment applied. The other Owner could not open the conversation. |

Before live use, verify the partner schema and exact grants, test on the
provider's approved environment and require a receipt or status lookup
for each external action.

## Vrbo host guide

In **Properties → Booking accounts**, connect an authorized calendar or
signed relay using the [operator setup](booking-pilot.md#operator-setup).
Identify the rental locally and confirm the physical property and unit.
Before enabling a feed, verify the owner account and listing in the
[owner dashboard](https://www.vrbo.com/lp/b/owner-account). Add a
`vrbo` entry under the existing Admin and account in
`REVE_BOOKING_SOURCES`. Key it by the exact current mapping UUID.
Reassignment requires a new check. The following values are examples
only. Use actual permission records and the original reservation ID.

```json
{
  "emailScopes": ["message.read", "inquiry.read", "request.read", "conversation.read"],
  "vrbo": {
    "20000000-0000-4000-8000-000000000001": {
      "ownerAccount": "Casa Maré", "listingId": "listing", "rentalUnitId": "room",
      "calendar": true, "inbox": true,
      "manual": ["message.send", "claim.read", "claim.submit"],
      "manager": "approved-manager",
      "managerScopes": ["reservation.read", "event.changes", "event.receive"],
      "damage": {
        "ABC": {
          "arrangement": "Refundable deposit", "currency": "USD", "limitMinor": 50000,
          "checkout": "2027-05-05T11:00:00-04:00",
          "deadline": "2027-05-15T11:00:00-04:00", "filing": true
        }
      }
    }
  }
}
```

### Independent sources

- The owner must match the connected external account. Match both external
  IDs before importing. Set the account and rental calendar permissions
  independently. Configure the mapping’s private URL in
  `REVE_CALENDAR_SOURCES`. A feed runs every 15 minutes. A missing event
  stays protected until the Admin [verifies and reconciles](booking-pilot.md#investigate-and-recover-a-synchronization-incident).
- Test the signed forwarding route. Use the [Vrbo relay fields](api.md#production-relay-contract)
  on arrival. Inbox access and separate email scopes are required for
  traveler notices. Only include `attachment.read` if allowed. A listing
  or calendar match alone cannot identify a traveler.
- Leave `manager` and `managerScopes` absent without an approved integrated
  manager. The optional free reservation feed also requires the
  [mapping approval, URL and token](channel-adapters.md#airbnb-host-guide).
  Check both sets of permissions for `reservation.read` and `event.changes`.
  Enable `event.receive` only if every approved rental allows webhooks.
  Use the same normalized reservation ID, event, position and revision
  for webhook and five-minute recovery polls. The nightly comparison
  includes all active sources. Turning off this API leaves email and iCal
  independent. Paid activation and live financial routes remain unavailable.

### Human actions

Choose the mapped rental and inspect **Permissions for this listing**.
Record only verified manual operation names in `manual` for the owner’s
current authorization. For a decision, inventory change or sales change,
authorize the chosen operation separately. Other tasks require the listed
permissions together. The guide records preparations, manual checks and
verified results. It never sends a message, files a claim or automates
the provider’s website. When a route is unavailable, ask the authorized
owner to check the dashboard. Verify actual closures separately in Reve.

Use **Inquiries and pre-approvals** to check the original thread without
holding dates. Decide only an actual booking request. Keep a missing reply
receipt pending and inspect the sent conversation before retrying. Check
the original listing and thread IDs and record the receipt or observed
status. Use **Verified no change** only when the check proves no delivery.

For **Damage deposit claim**, verify the specific rental’s terms, inspection
evidence, eligible amount, currency and rights. Record the actual checkout
with the local UTC offset and the exact applicable deadline. The
[Vrbo filing window](https://help.vrbo.com/articles/How-do-I-file-a-damage-deposit-claim)
starts after checkout and ends within 14 days. Honor an earlier cutoff.
Open [Guest cases](guest-cases.md#production-channels) from the guide.
The case checks these facts against the current reservation and linked
inspection photo before filing. Record the outcome after checking Vrbo.
Open **Case follow-up → Guest cases** for decisions and escalation.
The seven-day synthetic Guest cases rule applies only to the simulator.

## Expedia host guide

Connect verified email and any independently authorized private calendar
under **Properties → Booking accounts**. Create one listing assignment
per physical allocation. Use the lodging property as the listing ID, the
allocation as the external unit ID and the actual Reve unit for that room.
Do not map a room type to a single unit when it covers several rooms.
Compare the IDs and plans in [Partner Central](https://www.expediapartnercentral.com/).

Under the connecting Admin and account in
[`REVE_BOOKING_SOURCES`](booking-pilot.md#operator-setup), key each
`expedia` entry by the confirmed mapping UUID. Example values follow.
Include only verified permissions. Replace the mapping UUID after remapping.

```json
{
  "emailScopes": ["message.read","conversation.read","inquiry.read"],
  "expedia": {
    "20000000-0000-4000-8000-000000000001": {
      "propertyId":"listing","allocationId":"room","roomTypeId":"suite",
      "ratePlans":[{"id":"standard","currency":"USD","pricingModel":"occupancy","occupancy":"single"}],
      "calendar":true,
      "email":["reservation.read","message.read","conversation.read","inquiry.read"],
      "manual":["message.send","rate.read","rate.update","availability.block"],
      "api":["reservation.read","event.changes","event.receive"],
      "changes":["confirmed","amended","cancelled"]
    }
  }
}
```

- Repeat the block with a distinct allocation and mapping for each room.
  Maintain the same itinerary and room stay IDs across methods. Use
  `ABC/A` as the calendar reference for room stay A of itinerary ABC.
  A single-room reference can remain bare across all methods.
- Use a private URL per approved mapping under `REVE_CALENDAR_SOURCES`.
  Compare 15-minute snapshots with [signed notices](api.md#production-relay-contract)
  on arrival. Verify missing events before recovery. Check traveler
  permissions on the account and each allocation. Add `attachment.read`
  separately when permitted.
- Leave API settings absent without a free approved bridge. Configure the
  [account approval, host consent, URL and token](channel-adapters.md#airbnb-host-guide)
  and authorize the API after verifying each mapping. Allow each inbound
  change separately. The bridge can also normalize active, completed and
  no_show states. Five-minute recovery polls respect quotas. Webhook
  delivery needs `event.receive` at both levels. Nightly reconciliation
  checks independent evidence. API revocation leaves free sources active.
- For an approved API write, add only the permitted `rate.update` or
  `message.send` plus `operation.status` to both the account approval
  scopes and the allocation API list. Reauthorize the API after expanding
  permissions. Check the [adapter contract](api.md#expedia-room-delivery)
  first. Verify occupancy, currency and model for the exact plan. The
  bridge accepts `occupancy` with its verified tier or `per-day` with
  occupancy `room`. Use Partner Central for unsupported pricing.
- **Nightly availability** compares 14 local nights for all verified
  allocations of this type. Check oversold or unassigned rooms directly.
  An unallocated confirmation guards candidate units until a higher
  revision from the same source identifies the allocation. Reconcile
  all linked accounts before reopening. Instant bookings remain possible
  until each external closure is verified.
- Save preparations locally. Use **Start manual check** only with the
  owner's permission for the selected operation. For a permitted write,
  choose the explicit API action or complete the change manually in
  Partner Central. Check an outstanding API receipt by ID. If the bridge
  is unavailable, verify the original property, allocation, traveler
  thread and observed result in Partner Central before recording a status.
  Never repeat an uncertain action. Keep financial work simulated.

## Agoda host guide

In **Properties → Booking accounts**, connect a signed email relay or
an authorized calendar. Compare the account, property and room in
[Agoda YCS](https://ycs.agoda.com/). Confirm one physical unit per
independently sellable room. Resolve ambiguous or pooled rooms with the
owner before mapping. Use the Agoda property for the listing ID and the
room for the external unit. A new assignment needs fresh verification.

Add `agoda` under the connecting Admin and account in
[`REVE_BOOKING_SOURCES`](booking-pilot.md#operator-setup). Key each room by
its current mapping UUID. Include only verified permissions. The following
example uses a private calendar, signed email, manual checks and one
eligible conversation. It works without an API.

```json
{
  "calendar": true,
  "emailScopes": ["message.read", "inquiry.read", "conversation.read", "attachment.read"],
  "agoda": {
    "20000000-0000-4000-8000-000000000001": {
      "propertyId": "listing", "roomId": "room",
      "ratePlans": [{"id":"standard","currency":"USD"}],
      "calendar": true,
      "email": ["reservation.read","message.read","inquiry.read","conversation.read","attachment.read"],
      "manual": ["availability.block","availability.release","rate.read","rate.update","message.send"],
      "messaging": true,
      "threads": {"guest-thread":{"state":"read_write","files":true}}
    }
  }
}
```

- Test [forwarding](api.md#production-relay-contract) and configure the
  room's private URL in `REVE_CALENDAR_SOURCES`. Keep both eligible methods
  active. Use the same Agoda booking ID on every revision and as the
  calendar reference when available. Compare notices on arrival against
  15-minute snapshots. Resolve missing events in YCS before reopening.
- Verify messaging enrollment and each thread with the authorized owner.
  Use `read_only` for a readable conversation without reply rights.
  Remove a thread to withhold it or set `messaging` to false for the room.
  Refresh both the guide and Booking email. This withholds conversations,
  associated preparations and downloads while booking notices continue.
  To withdraw files alone set `files` to false. Attachments need separate
  read access. Check file type, privacy, accompanying text and manual
  send rights before uploading in YCS. Review automation drafts manually.
- For a free approved adapter configure the
  [program, host consent, mapping, URL and token](channel-adapters.md#airbnb-host-guide).
  List each operation in both `approval.scopes` and the room's `api`.
  Use `reservation.read` with `event.changes` for five-minute recovery
  polls. Add `event.receive` for webhook delivery. Preserve event IDs and
  positions. The API checks the [plan and currency](api.md#agoda-room-delivery)
  on every change. Nightly reconciliation checks independent evidence.
- Authorize `availability.block`, `rate.update` and `message.send`
  individually as applicable. Each requires `operation.status`. Supply
  writes can run without booking retrieval. A reply requires a linked
  booking and a writable thread. Reauthorize the method after adding
  permissions. Keep paid, browser automation and live finance routes off.
- Compare the 14 local nights against YCS. Check each action's permissions.
  Save and review the preparation. Choose the explicit API action or
  **Start manual check**. Use YCS for releases and other unsupported
  actions. When permission is missing, ask the authorized owner to verify
  the result. Never repeat an uncertain change. Check the original receipt
  or verify the property, room and any guest thread in YCS before recording
  a status. Confirm each affected night separately in the property calendar.
  Instant bookings remain possible until a closure is verified. Investigate
  alerts and reconcile all linked accounts before restoring automatic acceptance.
