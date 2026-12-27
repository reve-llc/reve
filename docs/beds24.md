# Optional Beds24 connector

An Admin can add Beds24 to a confirmed production assignment in Booking accounts.
Email and iCal keep their own permissions, checkpoints and recovery actions. Direct
Reve uses native inventory. The simulated channel manager remains in the pilot.

## Operator setup

Use a server secret for `REVE_BEDS24`. Leave it unset to offer no paid routes.
Each entry in the JSON array binds **one current assignment** to the verified
upstream account and a Beds24 room. Check ownership, the offer-to-rate-plan
mapping, the room quantity and all linked channels in Beds24 before configuring
it. The operator supplies the actual subscription terms, including any variable
fees, limitations and billing unit. Never infer the price from a quota or demo.

| Fields | Meaning |
| --- | --- |
| `Admin`, `Connection`, `Property`, `Mapping`, `Unit` | Reve UUIDs for the connecting Admin, production account, property, active mapping and physical unit |
| `Account`, `Listing`, `Room` | Original account object with `channel` and `externalId`, external listing ID and external unit ID |
| `BedsAccount`, `BedsProperty`, `BedsRoom`, `BedsUnit`, `BedsOffer` | Positive integers matching token owner, property, room, unit and offer |
| `RatePlan`, `SingleUnit` | Verified upstream plan ID and whether the room contains exactly one physical unit |
| `Offer` | Object with `version`, `currency`, `amount` in minor units, `basis` and `limitations` |
| `HourlyLimit` | Positive rolling request cap shared by all bindings of this Beds24 account, including authentication, scans and readbacks |
| `Token` or `RefreshToken` | Exactly one server credential. A long-life token only supports reads. Writes need a refresh token. |
| `WebhookSecret` | Separate random bearer value unique to this assignment, at least 32 characters |
| `Scopes` | Array of eligible Reve operations. Admin selection is separately required. |

The [V2 reference](https://api.beds24.com/v2/) defines the [wire schema](https://api.beds24.com/v2/apiV2.yaml).
Use [scoped credentials](https://wiki.beds24.com/index.php/API_V2.0) restricted
to the mapped property. Reve checks the owner, property restriction and granted
methods through `GET /authentication/details`. A refresh credential obtains an
access token via `GET /authentication/token`. Access tokens stay in process memory.
Never include tokens in URLs, browser settings, fixtures, support logs or SQL.

| Reve operation | Provider access and effect |
| --- | --- |
| `reservation.read` | Required. `read:bookings` for authoritative reads, recovery and nightly comparison |
| `event.receive` | Optional [booking webhook](https://wiki.beds24.com/index.php/Booking_Webhooks) with a separate secret, followed by the authorized booking read |
| `availability.block` and `operation.status` | Select together. `read:inventory` and `write:inventory` for a one-night room blackout and readback on a verified single-unit room with unit ID 1 |

Airbnb and Booking.com bookings must identify their source as `airbnb` and
`booking` respectively. Vrbo, Expedia and Agoda additionally require an explicit
`manager` of `beds24` and matching `managerScopes` in their per-mapping
`REVE_BOOKING_SOURCES` permissions. Check the Vrbo owner or the Expedia or
Agoda room and rate plan. Verify that the upstream `apiReference` matches the
identifier used for verified mail and calendar links. Anonymous calendar UIDs
remain separate occupancy evidence. Grouped or unallocated rooms, mismatched
identifiers and ambiguous rate plans need operator review.

## Delivery and recovery

In [Property Access](https://wiki.beds24.com/index.php/Property_Access), set a
JSON booking POST to `/api/v1/booking/beds24/{mapping}/webhook` over HTTPS
with the custom header `Authorization: Bearer <WebhookSecret>`. Use only a
delivery covering the configured assignment. If one property-wide endpoint
cannot isolate that room and channel, omit `event.receive` and use polling
for those assignments. Reve validates the secret and
the booking's channel, property, room, unit, quantity and offer. A 202 means
the delivery was durably accepted. A repeated delivery shares its fingerprint.
The ledger retains booking ID, reference, revision, dates and digest without guest content.
An unmatched delivery cannot authorize another mapping.

The next sweep looks up the booking by ID. Until then, its dates are protected.
Only an authoritative booking read can change the stay. The connector includes
new, confirmed and cancelled reservations explicitly. It polls changes on
five-minute windows with a one-minute overlap and a fixed upper bound through
the last page. Each mapping has separate incremental and full-scan cursors.
The full scan covers current and future stays with a departure-date buffer at
the UTC day boundary. The first scan runs on activation and repeats each UTC
night. A completed scan is compared against retained email, calendar and
reservation history. A missing booking opens a discrepancy and keeps its nights
protected. A partial or invalid result cannot establish absence.

The worker requests pages by number from a fixed HTTPS destination. It honors
shared credit exhaustion, reset headers, Retry-After and exponential backoff.
It stores no provider-supplied next-page URL. A rejected token or permission
withdraws approval. Review the latest offer and authorize the mapping again
after correcting access. Changing credentials, terms, assignment or permissions
also requires a fresh decision.

## Emergency closures

A blackout affects **every channel linked to that Beds24 room**. Approve this
operation only if all those channels are in scope. The worker handles a pending
external closure on a future occupied night within the next 365 local days. It
checks the property, room, date and neutral override before dispatch. A durable
intent permits one POST. A lost reply permits only readback. Existing independent
restrictions remain in place.

A verified Beds24 blackout stops repeated writes. External instant bookings
remain possible until the channel confirms the closure. Check the channel dashboard, close the
night there if necessary, and record the original action's readback in Reve
inventory. The connecting Admin needs the separate manual
`availability.block` permission on this assignment. Use
`nightly[mapping].manual` for Airbnb and Booking.com or the corresponding
Vrbo, Expedia or Agoda mapping's `manual` list in `REVE_BOOKING_SOURCES`.
Record the exact listing, room, night, remaining quantity and channel receipt.
Keep the unit under Admin approval until every affected channel is verified
and reconciliation succeeds. Reopening sales is manual. There is no automatic paid fallback.

Disable stops polling, webhook lookups, writes and status checks for the old
approval. Pending actions, prior receipts and disputed dates remain visible.
Check unresolved closures on the original channel even after disabling.
Review a stopped webhook against an independent verified source and record
the original channel receipt. A new approval cannot resolve an old delivery
by reusing its booking ID.
Disabling in Reve does not cancel a provider subscription or delete prior data.

## Local verification

Run `go test ./server -run '^TestBeds' -count=1` with the test PostgreSQL
database configured. The tests use a local HTTP transport and synthetic tokens.
They cover replay, independent free sources, missed amendments, quota delays,
access denial, mapping validation, nightly absence and uncertain receipts.
No production webhook, token, subscription, read, write or charge was tested.
