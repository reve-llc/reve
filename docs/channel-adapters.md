# Booking.com and Airbnb pilot

All provider traffic is simulated. No live API credentials, site automation,
paid subscriptions or bank transfers are enabled.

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

Booking.com uses a single-room subset inspired by [B.XML reservations](https://developers.booking.com/connectivity/docs/reservations-api/managing-reservations-bxml).
The account and revision attributes are pilot metadata. A `modified` event
keeps the same reservation ID and increments the revision. A `cancelled`
event includes the last dates and currency.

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
