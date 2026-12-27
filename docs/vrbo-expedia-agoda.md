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

These are local test formats with one booking and one unit. Preserve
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
original ID and the latest dates on cancellation.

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
      "manual": ["message.send", "claim.submit"],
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
The guide rechecks these facts against the current reservation when the
Admin starts the manual check. Record the outcome after checking Vrbo.
Track decisions and escalation separately under **Case follow-up**.
The seven-day synthetic Guest cases rule applies only to the simulator.
