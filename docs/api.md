# Workspace API

Both clients use the same HTTPS API at `/api/v1`. Responses are JSON except for empty `204` responses and media bytes. JSON request bodies use `Content-Type: application/json`. Record IDs are UUIDs. Times are RFC 3339 timestamps.

## Sessions

[Direct guest sessions and trips](direct-bookings.md#guest-api) use their own browser cookie and a separate set of public and guest routes.

| Method and path | Request | Response |
| --- | --- | --- |
| `POST /session` | `{email, password}` | `201 {user}`. Sets the `reve_session` cookie with Secure, HttpOnly and SameSite=Strict. |
| `POST /native/session` | `{email, password}` | `201 {user, token}`. Send `Authorization: Bearer <token>` on subsequent requests. |
| `GET /session` | | `200 {user}` |
| `DELETE /session` | | `204`. Ends the server session and clears the browser cookie. |

A user is `{id, email, name, role, roles}`. The four profiles are `owner`, `worker`, `inspector` and `manager` (Admin). Reve remembers the last signed-in workspace by default. A password or Google session lasts 365 days and renews on authenticated use at most once per day. A still-valid older session renews on its next use. Browser sessions use a persistent HttpOnly cookie. Android encrypts its credential with an Android Keystore key. The server stores only a hash of the credential. Sign out on shared devices. Signing out, removing local data, revocation or expiry requires a new sign-in. A browser cannot read an authenticated response across origins.

## Combined workspace

After sign-in, fetch `GET /workspace`. The result includes `loginId`, ordered `favorites`, `sections`, a summary of `permissions`, a map of property IDs to authorized profile IDs and per-profile permissions and record IDs in `profiles`. A profile's `properties` lists memberships. Workers need a current assignment and Inspectors need an assigned check. The permission summary supports navigation only. Resolve each action within the selected record and property.

- `GET /workspace/properties`, `/workspace/jobs`, `/workspace/conversations` and `/workspace/spending-requests` return the corresponding list shapes once per ID. Prefer the assigned Worker for work and the Owner for decisions. Use the Admin projection for management actions. A linked Admin sees open claim counts even on their own Worker assignments. Across profiles, conversations show the latest activity first and pending spending requests precede decisions. Inspector discussions remain part of their inspections.
- Send the resulting profile ID in `X-Reve-Context` with the matching `X-Reve-Profile` for requests on existing routes. Media elements use the `workspaceProfile` query parameter. The API checks the link to this login and applies the ordinary role, membership, assignment and file checks. Other tabs and sessions keep their credentials. Refresh on changed access. Android stores the profile map with its encrypted session. Queued work stays keyed by the originating profile and sync checks the live link before sending.
- `PUT /workspace/favorites` accepts `{"favorites":["jobs","chat"]}` and returns the new workspace. Use zero to three distinct available section IDs. An empty list hides every shortcut. All and Settings stay visible. Web-only tools remain on web.
- Older clients can omit the context. Keep both legacy session role endpoints until those versions have been replaced. Monitor their use before removal. Guest cookies remain independent.

### Operator exceptions

Use a separate operator database identity. Grant the API database role read access to `review_policy_events` and reserve insert access for operators. Give neither role update or delete access to policy history. The application exposes no HTTP policy editor. The default requires independent review across every linked profile. For example, an operator can record a temporary change and revoke it with a second event.

```sh
go run ./server review-policy "$PROPERTY_ID" inspection allow "Pilot coverage, ticket 32"
go run ./server review-policy "$PROPERTY_ID" inspection deny "Second inspector assigned, ticket 32"
```

Use `approval` for spending, agreements and invoices, or `reimbursement` for receipt review and repayment. Each event records database identity, property, operation, reason, value, time and revision. The latest revision for that pair wins. Existing decision records retain their original actor.

## Properties and jobs

| Method and path | Response |
| --- | --- |
| `GET /properties` | An array of visible properties |
| `GET /properties/{id}` | One visible property |
| `GET /jobs` | An array of visible jobs. Optionally filter by `?propertyId=<id>`. |
| `GET /jobs/{id}` | One visible job |
| `GET /conversations/{id}` | Authorized conversation metadata `{id, propertyId, jobId?, subject}` |
| `GET /media/{id}` | Authorized image or video bytes, with single-range requests and HEAD supported |

A property is `{id, name, accessInstructions}`. A job is `{id, title, propertyId, propertyName, accessInstructions, workerName}`.

| Record | Owner | Worker | Manager |
| --- | --- | --- | --- |
| Property and job details | Own properties | Assigned jobs and the access instructions for their properties | Assigned properties |
| Property conversation | Own properties | | Assigned properties |
| Job conversation | | Assigned jobs | Assigned properties |
| Evidence media | Own properties | Assigned jobs | Assigned properties |

Job-linked conversations and media carry the same property ID as the job. The API applies permissions to every lookup, including direct links. An inaccessible record returns `404`, and list responses include only authorized records. Media responses use `Cache-Control: no-store` and carry the validated content type from the metadata. Storage keys, credentials and bucket URLs stay on the server.

## Booking accounting

Read simulated stay allocations with `GET /booking/finance`. Admin records revenue and matches bank receipts with `POST /finance`. See [booking accounting](booking-accounting.md) for commands, permissions and rounding.

### Stay earnings

Send the active profile UUID in `X-Reve-Profile` for both reads. `GET /booking/stays` accepts optional `q`, `propertyId` and `jobId` filters and returns `admin`, `simulated`, `stays` and any grouped `receipts`. Search checks only fields visible to that profile. Totals include only matching stays and permitted allocations. `GET /booking/stays/{id}` returns one stay and a `detail` object with revision history, jobs and any accessible conversations, case decisions, photos and financial stages. Both clients display the signed decimal amounts with currency exactly as returned. Each receipt line links to a journal entry. The corresponding `GET /finance` entry has a `booking_stay_id` link back.

Membership is checked again for direct links and downloads. Worker and Inspector profiles have no stay earnings access. Owners receive no guest identities, external references, conversation links or raw statement files. Owner photos use `GET /booking/cases/{case}/shared/{kind}/{photo}` and require a current explicit share. See [how to trace a deposit](booking-accounting.md#trace-a-deposit).

## Booking accounts and units

Open **Properties → Booking accounts** and send the current Admin profile ID as `X-Reve-Profile` for each request. Production intake requires an [operator-approved binding](booking-pilot.md#production-source-rehearsal). Keep credentials out of workspace requests.

`GET /booking/accounts` returns `{properties, connections}`. Each property includes its rentable units with a `production` flag. Each connection has an immutable `mode` of `synthetic` or `production`. Only units of the same mode can be mapped. Each connection includes the channel account, revision, methods with grants, health and effective capabilities, listing review states and counts of records awaiting review or replay. Only the connecting Admin can see a connection, and only while assigned to all its current and proposed properties.

`POST /booking/accounts` returns the updated directory. Include `action` and the fields below. Except for `connect`, send `connectionId` and the current `revision`. If the revision changed, reload and review the current mapping before retrying.

| Action | Fields | Result |
| --- | --- | --- |
| `connect` | `account: {channel, externalId}`, `method`, `mode` | Register one account per mode, channel and external ID. Omitted mode defaults to synthetic. Methods are `api`, `calendar` and `email`. |
| `authorize`, `revoke` | `method` | Enable or revoke just that method. Production checks the operator binding independently for each grant. |
| `disconnect` | | Revoke all methods and retain mappings. |
| `import`, `identify` | `method`, `listingId`, `externalUnitId`, `title`, `unitName`, `amenities` (array), proposed `propertyId` | Simulate discovery with the listing read grant or enter known IDs manually with `identify`. New units wait for confirmation. Conflicting property suggestions pause routing. |
| `discover` | `method` | Recheck [operator-verified identifiers](booking-pilot.md#verify-the-first-import) for authorized production calendar or email. This also runs when enabling the method. |
| `preview` | Listing `key`, `propertyId` and either `unitId` or `newUnit` (name) | Review a reassignment without advancing the revision. Returns `preview` with an ID, target and open date ranges. |
| `confirm` | Same target as preview. Include `previewId` when changing an assignment. | Confirm the assignment. Choose an existing unit to share inventory. Reassignment requires the latest preview within 15 minutes, unchanged revision, target and open dates. |
| `replay_mapping` | Listing `key`, `propertyId`, `unitId`, `method` | Retry up to 50 held deliveries and 50 waiting events for the exact confirmed mapping and method. Recheck grants, mail destination and retention. Refresh and inspect remaining reviews. |

For each guided account, `setup.available` lists supported methods and `setup.dashboard` is the human verification destination. Listings include `mappingId`, `matched` for verified automatic matches, optional `check` and `gaps` for unresolved assignments and room grants, plus `firstCalendar` and `firstEmail` for historical coverage. Compare those timestamps with current method health. Each `waiting` row gives the method, external IDs and count. The directory excludes raw deliveries and source credentials.

The importer calls `routeBookingRecord` in the import transaction. Only a confirmed mapping permits downstream work. Keep pending or conflicting references for review and retry them after confirmation. A previously routed record keeps its original assignment through disconnects and reassignments. Current method grants and membership still apply on replay.

### Booking synchronization

The optional [Beds24 V2 connector](beds24.md) uses a separate approval and webhook route. No pilot or general routing policy can grant access to it.

The scheduler polls simulated changes once a minute while the server runs. The regular schedule command and authenticated schedule trigger run the same sweep. The simulator uses separate reservation and availability feeds per account and method. Keep raw provider payloads, guest details and live credentials outside normalized event pages.

Production accepts independent calendar and verified email streams, plus an optional free reservation API adapter. Configure its private HTTPS `apiUrl` and `apiToken` on the operator binding. Use an account-specific endpoint authorized to return the normalized event format below. A poll sends a bearer-authenticated GET with `after` set to the committed position and `limit=50`. Return HTTP 200 and `{"events":[]}` when caught up. Return the same event keys, contents and positions by webhook and poll. The adapter must honor upstream quotas and report any additional delay via `Retry-After` (seconds or HTTP date). The scheduler checks up to three due accounts per sweep at five-minute intervals, preserves longer delays across restarts and rechecks access before importing. Inspect `connector`, `nextPollAt` and `pollFailures` on each stream. Calendar freshness is measured per mapping. Email waits for deliveries. Each UTC date gets a durable reconciliation request per active production connection, independent of polling.

[Airbnb](channel-adapters.md#airbnb-host-guide), [Booking.com](channel-adapters.md#bookingcom-host-guide), [Vrbo](vrbo-expedia-agoda.md#vrbo-host-guide), [Expedia](vrbo-expedia-agoda.md#expedia-host-guide) and [Agoda](vrbo-expedia-agoda.md#agoda-host-guide) require mapping-specific API approval in addition to the operator URL and token.

Production rejects `publish` and `provider`. Only the production API stream permits `rotate`. A production webhook stages its page and applies contiguous changes on arrival. A 202 confirms durable ingestion, including any events held for a missing position. The local acceptance receipt commits atomically with the applied event, queued domain effects and checkpoint. The adapter retains the provider delivery tokens. The [Booking.com OTA bridge](#bookingcom-room-delivery) accepts acknowledgment instructions after commit.

Use the connecting Admin session and current `X-Reve-Profile` for `GET` and `POST /booking/accounts/{id}/sync`. The account must remain within that Admin's assigned properties. Stream requests use `method`, `kind` and `action` except for production backfill, which selects an existing `streamId`. Account-wide reconciliation takes only `action`. Choose `reservation.read` for API or email and `availability.read` for API or calendar.

| Action | Behavior |
| --- | --- |
| `acknowledge` | Supply `propertyId`, `unitId` and `alertId` from the current monitor. Record responsibility once without releasing protection. |
| `retry_calendar` | Use the same three IDs to queue one enabled, authorized calendar for a fresh scheduled read. |
| `verify_calendar` | Supply the three IDs, reviewed `generation` and private confirmation reference in `evidence`. Requires the current complete snapshot, newer than each finding, less than 30 minutes old, covering the dates and containing the affected records. A mismatch returns 409. Reconciliation remains required. |
| `backfill` | For the simulator supply `events` beginning at the next position. On production send `streamId` for a due, approved API stream. Fetch one bounded page using the stored checkpoint and operator binding. Respect the existing quota delay. |
| `reconcile` | Compare this account’s saved observations, stays and receipts for all authorized properties. Resume an interrupted manual run. |
| `provider` | Stage one [channel-specific synthetic fixture](channel-adapters.md#import-a-synthetic-fixture) for the simulated API reservation stream. The Admin must select a confirmed mapping. |
| `publish` | Stage a page of 1–50 events for the next poll. Validation or conflicting event IDs reject the entire page. |
| `rotate` | Issue a webhook credential for one stream. Save the returned `webhookId` and one-time `bearer` privately. Rotation and method revocation invalidate older credentials. |
| `replay` | Poll now and recheck up to 50 waiting or disputed events after updating mappings or supplying missing changes. Schedule status checks for uncertain deliveries. |

For example, after mapping a Casa Maré listing and unit, publish a simulated API change.

```json
{
  "action": "publish",
  "method": "api",
  "kind": "reservation.read",
  "events": [{
    "position": 1,
    "eventId": "change-1",
    "recordId": "api-27",
    "reference": "stay-27",
    "revision": 1,
    "listingId": "casa-mare",
    "externalUnitId": "suite",
    "arrival": "2027-05-03",
    "departure": "2027-05-06",
    "state": "confirmed"
  }]
}
```

A webhook sends only `{"events":[…]}` to `POST /booking/webhooks/{webhookId}` with `Authorization: Bearer <bearer>`. A 202 response means the page was stored. This credential allows ingestion only. Both request paths accept JSON up to 128 KiB and check current method access.

Use positive sequential positions starting at 1 per stream. Retrying an identical event is safe. Use a new event ID and position for each change. Send the provider revision as an increasing positive integer per record, independent of arrival order. Supply property-local ISO dates and an exclusive departure. Reservations accept `confirmed`, `active`, `completed`, `no_show` or `cancelled`. Availability accepts `blocked` or `cancelled`. Supply a shared provider `reference` to link different record IDs across methods. An unreferenced calendar UID stays a separate block until corroborated. A calendar change cannot cancel a reservation.

The simulator and production scheduler compare each active account once per UTC date, including Direct Reve. After an outage, send `{"action":"reconcile"}` to the sync endpoint. GET and POST include the latest `reconciliation` when available. Inspect `requestedAt`, `manual`, `completedAt` and each property’s `checks` entry. A pending check has no `checkedAt`. Each completed check includes the current source record count and `findings` with unit, source, reason and affected local dates when known. Review missing records, ambiguous links, unlinked blocks, disagreements, calendar incidents, overlapping dates, disputed nights and missing receipts in [the pilot runbook](booking-pilot.md#reconcile-reservations-after-an-outage). A completed comparison can still contain findings.

In **Booking accounts → Synchronization**, refresh to see the last successful poll, checkpoint, lag in feed positions, pending acknowledgments and review counts for each stream. The GET response exposes the same fields under `streams`. A missing position holds later changes. Backfill with the original positions and event IDs. Receipt of the next missing position resumes polling immediately. A failed page rolls back its assignments, checkpoint and outgoing acknowledgments together.

The Admin workspace reads `GET /booking/alerts` with the current profile every 30 seconds. One notice per authorized unit links to the responsible account. Open counts and unacknowledged counts are separate. Recovered units stay visible for 24 hours. The account response includes `lastAttempt` per stream and `monitor.units` with the approval override, grouped alerts, affected dates, calendar checkpoints, per-listing closure status and last recovery. `monitor.history` shows up to 30 recent authorized actions with actor, transitions and internal references. Private feed URLs, guest details and operator evidence stay out of these responses. See the [incident runbook](booking-pilot.md#investigate-and-recover-a-synchronization-incident).

Each simulated stream includes `stale` after five minutes without a successful poll and `duplicates`, the cumulative count of identical feed redeliveries since migration 042. Redelivery requires the same position, event ID and normalized data. Links across methods do not increment the count. The response also includes an account-level `monitor` snapshot with `asOf`, `queueSeconds` for the oldest unresolved work, `uncertain` for unconfirmed writes, `unmatched` for outstanding allocation rows and `unsettled` for incomplete case settlements. Optional timestamps give paired browser expiry (`accessUntil`), the earliest active case cutoff (`claimDue`) and the next reservation request expiry (`requestDue`). Queue times for preexisting outbox items begin at migration. See [monitoring and recovery](booking-pilot.md#monitor-and-recover).

Check overlapping stays or conflicting references with the provider before publishing a corrected revision. Confirm unmapped listings, then replay. The scheduler retries failed polls with exponential backoff and pauses after five attempts. Acknowledgments run only after commit. A lost reply triggers a status lookup using the original operation ID. Only a verified `not_applied` for the same operation and target permits resubmission. An unavailable outcome or exhausted retry budget requires review. Replay requests another status lookup.

### Booking.com room delivery

Send one normalized event per room in a complete group of up to 50
consecutive positions. Use the same fields by webhook and poll. Include
`bookingCom` in each production API event. For example, the first room of
a two-room delivery contains the following additional data.

```json
{
  "bookingCom": {
    "format": "ota-xml", "deliveryId": "change-21", "roomCount": 2,
    "reservationId": "ABC", "roomReservationId": "A", "ratePlanId": "standard"
  }
}
```

Use `eventId` values `change-21`, `change-21/2` and so on. Keep the delivery
ID, room count, accommodation (`listingId`), reservation number, format and
revision identical. Use each room's own `externalUnitId`, rate plan and
dates. Both `recordId` and `reference` are `ABC/A` for this room and `ABC/B`
for the second. Use that same reference on any verified calendar link.
A single-room reservation without a room reservation ID can use `ABC`
consistently. Do not switch conventions mid-stay. Use letters, digits,
periods, hyphens or underscores for each component, up to 72 characters.
Omit amounts and personal details. An amendment can cover just one room.

After import the OTA adapter accepts a bearer-authenticated POST to
`apiUrl` with query `operation=event.acknowledge`, `operationId` and the
same UUID in `Idempotency-Key`. The body is the exact source target
(`account`, `method=api`, `connector=production`, `externalId` equal to
the delivery ID and string `revision`). A status check sends GET to the
same URL with `operation=operation.status` and the original `operationId`.
Both return HTTP 200 JSON with the same `ID`, `Operation` equal to
`event.acknowledge`, exact `Target` and authoritative `State` of
`confirmed`, `pending` or `not_applied`. Never acknowledge on a webhook
202 alone. B.XML has no outbound acknowledgment.

## Booking email

In **Booking accounts**, enable Email and confirm a unit mapping. For production, first complete [operator setup](booking-pilot.md#operator-setup). Reve issues the address under an operator-controlled receiving domain. The operator routes incoming mail to Reve through a trusted gateway. Reve has no mailbox login or outgoing email action.

Use the connecting Admin session and current `X-Reve-Profile` on `/booking/accounts/{id}/email`.

- `POST {"action":"rotate","sender":"notifications@example.test"}` creates or replaces the unique `address` and returns the private `bearer` once. Store that key only in the trusted relay. Production requires the configured `approvedSender`.
- `POST {"action":"revoke"}` retires the address and bearer. Replacement, revoking Email or disconnecting the account also retires them. Existing stays and checkpoints remain intact.
- `GET` shows the active address, sender, last successful test (`testedAt`), last new authenticated notification (`verifiedAt`) and relay `problem`. It lists outcomes, Message-IDs, parser versions, record references, revisions and file IDs. A verified sender can still have a notification awaiting review. Review items come first. Query `?offset=50` for the next 50 rows when `more` is true.
- `POST {"action":"retry","delivery":"<id>"}` reparses an original after a mapping correction, arrival of a missing reservation or parser update. Replay requires `retryable`, the current sender and address, and a retained original less than 30 days old. For corrected source content send a new Message-ID. Keep a stable provider record and advance its revision on a change.
- `GET /booking/accounts/{id}/email/files/{file}` downloads an untrusted file as a private binary attachment. The importing Admin must retain the original property's membership and attachment access. Reve never serves raw mail or review attachments.

### Relay delivery

Send one raw MIME message per `POST /booking/email/{id}` request with `Content-Type: message/rfc822`, `Authorization: Bearer <bearer>` and `X-Reve-Verified-From: notifications@example.test`. Use the connection ID. Sender verification must match the configured address and single From address exactly. A 202 means durable receipt, including review. Retry interrupted requests with the original Message-ID and payload. Reusing an ID for changed content returns 409. Copies with new IDs link to the same provider notice and deduplicate attachments by content.

#### Production relay contract

The operator must independently authenticate the original provider and account at the inbound gateway, for example through the authorized mailbox route and a validated aligned DKIM signature covering the complete original. Reject ambiguous forwarding chains. Ignore sender-supplied authentication results, subjects, display names and To headers. Never infer a revision or account from the destination alone. Remove attachments at the gateway. Route unsupported content for review without guessing missing fields.

Include three additional HTTP headers. Sign the SMTP envelope recipient in `X-Reve-Recipient` and the gateway decision in `X-Reve-Origin`. Use `verified` only for an authenticated original. Use `unverified` to alert the Admin without storing the payload or changing a stay. Use `test` for a single plain text body of `Reve forwarding test`. Test results only affect forwarding status. The operator can use [the test script](booking-pilot.md#test-the-forwarding-route).

Compute `X-Reve-Signature` as hex HMAC-SHA256 using the UTF-8 bytes of the operator's private `emailRelayKey`. Start with these seven UTF-8 values in order, each followed by one LF byte. Append the exact RFC 822 request bytes, with no further newline or encoding.

1. `reve-mail-v1`
2. Connection ID from the URL
3. Channel key
4. External account ID
5. Envelope recipient
6. Approved sender from `X-Reve-Verified-From`
7. Origin decision

A missing signature, wrong destination or changed payload returns 401. Check both keys, method access and the account binding. A malformed message returns 400 and an oversized request returns 413. Use a fresh Message-ID for a corrected delivery.

The versioned parsers accept the following plain text gateway formats. These are testable contracts for authorized relays. Real provider templates and their revisions still require validation on each account. Send exactly one field per line. Include `Template`, `Account` (external ID), `Notification` (`confirmation`, `amendment`, `change` or `cancellation`), `Listing`, `Unit`, positive integer `Revision` and the three fields in the selected row. Dates use property-local YYYY-MM-DD with exclusive departure.

| Template | Reference field | Arrival field | Departure field |
| --- | --- | --- | --- |
| airbnb/v1 | Confirmation code | Check-in | Check-out |
| booking.com/v1 | Reservation number | Arrival | Departure |
| vrbo/v1 | Reservation ID | Check-in | Check-out |
| expedia/v1 | Itinerary number | Arrival | Departure |
| agoda/v1 | Booking ID | Check-in | Check-out |

Booking.com accepts `Room reservation ID` alongside `Reservation number` on
`booking.com/v1`. Use both for each room of a multi-room booking. The
Booking.com, Airbnb, Vrbo, Expedia and Agoda templates also accept separately authorized guest notifications.
Keep Template, Account, Listing, Unit and Revision. Use Notification
`inquiry` without a reservation or `message` with the original reservation reference when known. Include Record, Thread, Author, Sent-At and Text. Supply
RFC 3339 timestamps for Sent-At and optional Reply-Until and Retain-Until.
Only the original trusted relay may assert the provider thread and code.
See [scope requirements](channel-adapters.md#airbnb-host-guide).

For `expedia/v1`, use the lodging property ID as Listing and the specific
physical allocation as Unit. Send `Itinerary number` and `Room stay ID`
separately for each room of a multi-room booking. Use the same pair on
traveler notices. A reservation can include `Room type ID`. If the
allocation is unknown, include that type and omit Unit. The relay keeps
the notice for review and protects candidate rooms. Send a corrected
notice with the same reference, a new Message-ID and a higher revision.

For `vrbo/v1`, use `inquiry`, `pre-approval` or `request` without a
reservation ID. These traveler notices require the rental inbox and
`message.read` plus `inquiry.read` for the first two or `request.read` for
a request. They create no booking or hold. A confirmation may include
`Thread` to link the original traveler conversation with
`conversation.read`. An optional manager API must use the same Vrbo
reservation ID for both `recordId` and `reference`. See the
[rental binding](vrbo-expedia-agoda.md#vrbo-host-guide).

#### Synthetic relay

The synthetic pilot retains the original bearer and verified sender contract for normalized test messages. Only the simulator allows omission of the signed envelope. The following example uses a synthetic reservation.

```text
From: notifications@example.test
Message-ID: <notice-1@example.test>
Content-Type: text/plain; charset=utf-8

Notification: confirmation
Reservation: ABC
Listing: listing
Unit: room
Revision: 1
Arrival: 2027-05-01
Departure: 2027-05-05
```

| Notification | Required fields beyond Listing, Unit and positive Revision |
| --- | --- |
| `confirmation`, `change`, `cancellation` | Reservation reference, Arrival and exclusive Departure in property-local dates |
| `message`, `claim` | Record ID and Text. A claim may include Amount and Currency |
| `payout` | Record ID, positive Amount and Currency. Text is optional |

Use the same Reservation reference across APIs, email and calendar feeds. Claims and payouts may omit it for a unit-level notice. Messages can precede a booking with a stable Thread ID. Include Author and Sent-At for the original guest and time. See the [guest inbox](guest-inbox.md) for reply windows, retention and file access. If supplied, the reference must match the same account and mapped unit. Use USD or DOP with up to two decimal places. Payout notices remain reconciliation inputs. No financial or guest actions result from email.

#### MIME limits and retention

The message limit is 4 MiB with 64 KiB of top-level headers, up to 24 MIME nodes and three levels of nesting. Use UTF-8 plain text up to 16 KiB, optionally inside multipart/mixed or multipart/alternative. HTML alternatives are ignored. Up to four PDF, JPEG or PNG attachments of at most 1 MiB each must match their declared media types. Unsupported content and ambiguous matches remain isolated for review. Production reservation notices discard supported files after validating MIME. Authorized guest messages can retain separate files with attachment access until the thread expires.

Successful and duplicate deliveries discard the original immediately. Raw review mail stays in private PostgreSQL storage until successful replay or the first scheduler sweep after 30 days. Limit database and backup access to authorized operators under the deployment retention policy. The API never serves originals. The connecting Admin needs current property access to view metadata and retry. Check the original in the authorized mailbox. After expiry or address replacement, request a new delivery with a new Message-ID. Delivery metadata and normalized records remain for audit.

## Mapped host actions

Use the connecting Admin and current `X-Reve-Profile` with GET and POST
`/booking/accounts/{id}/host?propertyId=…&unitId=…&listingKey=…`.
The listing key is the internal ID from Booking accounts. The response
contains `mapping`, `approval`, `features`, effective `methods` by operation,
mapped reservations, permitted threads and local action history. An absent
method means there is no remote route. A manual receipt is an Admin check.

Echo `mapping` on every POST. For `action: link` send the actual calendar
`uid`, `reference` (confirmation code), external `listing` and verification
`receipt`. For `prepare` send a stable UUID `id`, numeric `feature` and its
exact `fields` object of strings. Reuse that ID and feature for `start` or
`discarded`. Only an unstarted draft can be discarded. After starting, use
`verified` or `unchanged` with the external listing and receipt. A verified
acceptance also requires the resulting confirmation code as `reference`.
Read history after interrupted requests. See the [operator guide](channel-adapters.md#airbnb-host-guide).

On a production Vrbo mapping, inspect `rental` for verified owner, calendar,
inbox, manager and manual permissions. For task 18, send `requestChecked`
as `yes` for acceptance or decline. For creation supply the creation
reference in `request` and omit `requestChecked`. Use the exact `damage[reference]`
deadline for task 32 and supply the inspection record in `fields.evidence`.
The server rechecks authorization at `start`. For tasks 25–27 also supply
the original `thread` alongside the listing and receipt on both status
outcomes. See the [Vrbo guide](vrbo-expedia-agoda.md#human-actions).

### Expedia room delivery

The approved recovery adapter supplies one normalized event per room
stay. Use the lodging property for `listingId` and physical allocation for
`externalUnitId`. Use `ABC/A` for both `recordId` and `reference` on every
revision of this example. Supply the following `expedia` object alongside
the ordinary event fields. Omit financial and guest data.

```json
{
  "reservationId": "ABC", "roomStayId": "A", "roomTypeId": "suite",
  "change": "confirmed",
  "ratePlan": {"id":"standard","currency":"USD","pricingModel":"occupancy","occupancy":"single"}
}
```

An amendment uses `change: amended` with state `confirmed`. Other changes
use the normalized state name. A partial cancellation supplies just the
affected room stay with its latest dates. An unallocated confirmation
uses an empty externalUnitId. Resolve it by sending a higher revision with
the verified allocation. Use identical stream positions and event IDs for
repeat deliveries by poll and webhook.

The [Expedia guide](vrbo-expedia-agoda.md#expedia-host-guide) exposes
`lodging` and 14 local `nights` starting at optional `night=YYYY-MM-DD`.
For tasks 10, 15 and 17, include the exact `roomType`, `ratePlan`,
`pricingModel`, `occupancy` and `currency` from the selected allocation.
Manual outcomes require `allocation` plus `thread` for tasks 25–27.
Only tasks 15 and 25 offer `dispatch` with the existing preparation ID,
feature and mapping. Use `check` with the same identifiers after an
interruption. A missing or mismatched receipt leaves the action pending.

The approved free adapter accepts a POST with the [normalized request](../server/integration/channel/host_write.go)
and the action UUID as Idempotency-Key. Query parameters are
`operation=rate.update` or `operation=message.send` and `operationId`.
Rates use integer minor units. For a lookup, use GET with
`operation=operation.status` and the same operationId. Return HTTP 200
with exactly `operationId`, original `operation`, `requestHash` (lowercase
hex SHA-256 of the exact POST body), `state` set to `confirmed` and a
nonempty `receipt` only after verifying the outcome. Preserve the original
endpoint across checks. A response acknowledging a queue is insufficient.

### Agoda room delivery

Use the verified property and room as `listingId` and `externalUnitId`.
Use the original Agoda booking ID as both `recordId` and `reference`.
Each normalized production API event includes the room plan, for example
`"agoda":{"id":"standard","currency":"USD"}`. Preserve the booking ID,
room and plan for an amendment or cancellation. Increase the revision
and position and assign a new event ID. Send the latest dates with state
`confirmed` for an amendment or `cancelled` for a cancellation. Use the
same event for webhook and poll retries. Omit guest and financial details.
Calendar and signed email do not require API enrollment or plan metadata.

The [Agoda guide](vrbo-expedia-agoda.md#agoda-host-guide) returns
`agoda`, 14 local `nights` from optional `night=YYYY-MM-DD` and permitted
threads. For a manual outcome send the exact room ID in `allocation` and
the original `thread` for any thread action. An attachment preparation
requires accompanying text in `draft`. Files and scheduled sends stay
manual. Use `dispatch` for an authorized block (14), rate (15) or text
reply (25). Reuse the preparation ID, feature and mapping for `check`.

The approved free adapter uses the [same receipt checks](#expedia-room-delivery)
with `partnerAccount`, `propertyId` and `roomId`. For `availability.block`
send `quantity` zero and the local arrival and exclusive departure.
For `rate.update` send the dates, `agodaRatePlan` with ID and currency,
and `amountMinor`. For `message.send` supply `threadId`, booking
`reference` and `text`. Keep uncertain actions pending until a verified
lookup or an authorized manual check. A status lookup never resends a write.

## Invitations

### Account created by a manager

A manager can create a separate Worker or Owner account for one assigned property. It has a name and no email or password. Only the issuing manager can list its status, replace its invitation or revoke access while assigned to the property. A replacement keeps the same account and assignments.

| Method and path | Request | Response |
| --- | --- | --- |
| `POST /device-accounts` | `{name, role, propertyId}` | `201 {account, token, expiresAt}` |
| `GET /device-accounts` | | `200` array of `{id, name, role, propertyId, status}` with pending, expired, active or inactive status |
| `POST /device-accounts/{id}/invitation` | | `201` fresh invitation. Invalidates the previous invitation and session. |
| `DELETE /device-accounts/{id}/access` | | `204` cancels invitations and sessions for this account. |
| `POST /session/invitation` | `{token}` | `201 {user}` with a persistent browser cookie |
| `POST /native/session/invitation` | `{token}` | `201 {user, token}` with a separate Android session credential |

Share the invitation privately. The QR code and link carry the same random one-time value in the URL fragment at `/join#<token>`. Opening a page never consumes it. The first successful redemption within 48 hours creates a session without a server expiry. Android protects the session with its Keystore. Browsers refresh their 365-day cookie when restoring the session. Sign-out or manager revocation ends access. After losing local storage or changing devices, ask the issuing manager for a new invitation. The server stores hashes of both credentials. Revoking access cannot erase files already downloaded to an offline device.

### Email invitation

| Method and path | Request | Response |
| --- | --- | --- |
| `POST /invitations` | `{email, role, propertyId}` | `201 {token, expiresAt}`. A manager can invite an owner or worker to an assigned property. |
| `POST /invitations/accept` | `{token, name, password}` | `204`. A new account needs a name. The same limit of 160 UTF-16 code units applies to new device and email accounts. Existing accounts keep their name and earlier grants and use their current password. |

A code is bound to an email address, role and property. It expires after 48 hours and can be accepted once. Issue manager invitations with the operator CLI. The invitation issuer must share the code privately with the intended person. Accepting a worker invitation adds property membership. The worker sees jobs only after assignment.

Errors include `{error}` with a message ready to show. Other API statuses include `400` for invalid fields, `401` for required or invalid authentication, `403` for an unauthorized action, `415` for an unsupported content type and `429` for a temporarily busy authentication service.

## Job scheduling and checklists

Managers can reuse their checklist templates across assigned properties. A template has a title and service type. Creating a template publishes version 1. Each later publication adds an immutable version. The template list returns the latest version of each template. Each step is `{title, instructions?, position?, requiredEvidence, preEntry?}` and runs in the order it appears. Set `requiredEvidence` to exactly `["photo"]` or `["video"]`. Missing, empty, repeated and mixed types return `400`. Use two steps for a photo and a video. Only the first step of a template or property list may set `preEntry: true`, and that step must require a photo.

| Method and path | Request | Response |
| --- | --- | --- |
| `GET /checklist-templates` | | Latest version of each template authored by the signed-in manager |
| `POST /checklist-templates` | `{title, serviceType, steps}` | `201` with the first version |
| `POST /checklist-templates/{id}/versions` | `{previousVersion, steps}` | `201` with the new version. A stale previous version returns `409`. |
| `GET /properties/{id}/workers` | | An array of eligible property workers `{id, name}` |
| `GET /properties/{id}/checklist-settings/{service}` | | `{accessInstructions, fulfillment, instructions, problemSpots, evidenceSteps?, supplies?}` |
| `PUT /properties/{id}/checklist-settings/{service}` | `{instructions, problemSpots: [string], accessInstructions?, fulfillment?, evidenceSteps?: [step], supplies?: [supply]}` | `200` with the saved settings. Omit optional fields to keep their current values. An empty array clears `evidenceSteps` or `supplies`. |
| `POST /jobs` | `{title, propertyId, workerId, checklistVersionId, accessStart, accessEnd, scheduledAt}` or the same fields with `guestArrivalAt` and `leadMinutes` in place of `scheduledAt` | `201` with the assigned job |

Checklist versions are `{id, templateId, title, serviceType, version, steps}`. The service types `Guest checkout` and `Guest check-in` are stored as `guest_checkout` and `guest_checkin`. Property checklist instructions belong to the property and service type, and managers assigned to that property can update them. A configured supply is `{name, quantity, storageLocation}`, with a positive whole quantity and a storage location for each row.

A scheduled job adds `schedule` and `checklist` to the job response. A schedule contains `accessStart` and `accessEnd`. Manual schedules also contain `scheduledAt` within that window. Arrival-relative schedules contain `guestArrivalAt`, a positive `leadMinutes`, and a server-computed `dueAt`. Clients display those timestamps in the device time zone. The assigned checklist includes its exact template version plus the steps, `propertyInstructions` and `problemSpots` captured at assignment. The job's `pickList` contains the property and service supply rows captured at assignment. A configured property exterior step comes first, followed by the template steps and then any remaining property steps. Later property or template edits apply to new assignments. The job also preserves the property's access instructions from assignment. Jobs created before scheduling was introduced have no schedule or assigned checklist.

Managers can only schedule an eligible worker at an assigned property. A worker can see the scheduled job through the existing job list and details after assignment. Existing property, conversation, and media boundaries also apply to scheduled jobs.


## Automatic jobs

A scheduled job has `kind` set to `workflow` or `task`. Manual `POST /jobs` defaults to workflow. For a task, send `kind: "task"` and optional `instructions` instead of a checklist version. Keep the same property, worker, time and access fields. Tasks have no template, entry prerequisite, reference walkthrough or required evidence. For sync compatibility their work record exposes one completion action at step 0, with empty checklist IDs and version 0. Optional photos and videos use the existing evidence operation before completion.

Only managers can read and write the following configuration. Each manager owns their profiles and property settings. A property uses that manager’s **Default** profile until another is selected. The override replaces the full rule set. Saving Default also covers future properties. A profile with no rules creates no jobs. The clients use stable UUIDs for rules and stays and send the whole document on save. Start at revision 0, then send the last returned revision. Stale writes return `409`.

| Method and path | Contract |
| --- | --- |
| `GET /job-profiles` | Profiles with Default first, initially empty |
| `PUT /job-profiles` | Save one `{name, revision, zone, rules}`. Names identify profiles. Use an IANA time zone and up to 64 rules. |
| `GET /job-profiles/workers` | Eligible named workers across the manager’s properties |
| `GET` or `PUT /properties/{id}/automation` | Read or replace `{revision, profile, zone, assignments, stays}`. Empty profile inherits Default. Empty zone inherits the profile zone. |
| `PUT /jobs/{id}/assignment` | Assign an unassigned job with `{workerId}`. The worker must belong to the property. An unavailable job or worker returns `409`. |

Each rule has `id`, `title`, `kind`, `trigger`, `assignment` and `windowMinutes` (1–10080). The trigger sets both job time and access start. Workflow rules specify `templateId` and any required `checkinMode` or `checkoutAccessMethod`. Task rules accept `instructions`. Use the latest published workflow when generating a job. The property may override the workflow with another template of the same service type. The resulting job keeps its own version, instructions, evidence requirements and supplies. Scheduling alone creates no entry dependencies.

| Trigger | Settings |
| --- | --- |
| `checkin` or `checkout` | `offsetMinutes` from −525600 to 525600. Negative runs before the event, zero at the event, positive after it. Stays use `{id, checkin, checkout}` with RFC 3339 timestamps. |
| `daily` | Local `time` as `HH:MM` |
| `weekly` | Local `time` and `day` from 1 (Monday) to 7 (Sunday) |
| `monthly` | Local `time` and `day` from 1 to 31. Short months use their last day. |

Calendar rules skip a nonexistent local time and fire once for a repeated time. The property’s `assignments` maps each service type (or `@task` for tasks) to `{workerId, templateId?}`. A rule using `assignment: "property"` looks up that worker. Use `"worker"` with a rule-level `workerId` to name a worker or `"unassigned"` to defer assignment. Missing or ineligible workers produce an unassigned job. Generated jobs return `automatic: true`. Workers cannot open an `unassigned: true` job until assigned.

For jobs driven by confirmed channel stays, see [reservation job rules and decisions](reservation-jobs.md).

**Runtime.** After migration 019, `reve serve` checks at startup and every minute while running. `reve schedule` runs one sweep with the same database. For deployments that suspend CPU or scale to zero, schedule that command externally every minute or use the [pilot Cloud Scheduler trigger](gcp-pilot.md#automatic-job-dispatch) for on-time dispatch. Without a running scheduler, delayed events are processed on the next sweep. Configuration changes apply prospectively. Removing a stay or rule stops future triggers and leaves existing jobs intact. Each manager, property, profile and rule can generate at most one job per stay ID or local recurrence date. The server records the occurrence and job in the same transaction as the last checked time.

## Checklist work and evidence

| Method and path | Request | Response |
| --- | --- | --- |
| `GET /jobs/{id}/work` | | `200` with the current checklist progress, accepted evidence and review history for a visible job, including its pickup and claims |
| `POST /jobs/{id}/work` | `{operationId, attempt, kind, step?, note?, reportId?}` | `200` with updated work. The assigned worker may complete a step, report a blocker or flag a job. An assigned manager may resume, request rework or record an exception. |
| `PUT /jobs/{id}/work/evidence/{operationId}?attempt={attempt}&step={step}` | Raw JPEG, PNG, MP4 or WebM bytes, up to 32 MiB | `200` with current work after the evidence is stored and linked to the job. Only the assigned worker may upload. |

Work is `{attempt, state, completedSteps, completedAt?, checkinOutcome?, evidence, history, supplies, visit, entryGate?, reference?}`. Scheduled job records also include `workState`. Work starts at attempt 1 and step indexes start at 0. `completedSteps` counts the uninterrupted sequence of server-verified steps. Each evidence entry is `{mediaId, operationId, attempt, step, kind}`. Use the authenticated media endpoint to read the bytes. Each history entry is `{attempt, kind, actor, note, at, reportId?}`. Send the current block or flag’s `reportId` string with each manager decision. An outdated report returns `409`. Older clients may omit it only for the first report of an attempt.

A step’s optional `position` describes where to stand and what to frame. Both clients capture live media and send the resulting bytes. The API validates the format, scope and operation order. It cannot attest to the camera that produced a file.

| Method and path | Request | Result |
| --- | --- | --- |
| `PUT /jobs/{id}/work/reference` | `{positions: [string]}` with one nonblank direction per assigned step, each up to 300 characters | A property manager selects or replaces the reference using a completed job with checklist media. Returns updated work. |
| `GET /jobs/{id}/work/reference/{mediaId}` | Use the **destination** job ID. Byte ranges are supported. | The assigned worker or property manager may read a selected example. A mismatched job or media ID returns `404`. |

The reference belongs to a property and checklist version. Only the same ordered assigned steps match, including property and guest workflow additions. A visible match adds `reference: {isSource, positions, examples: [{step, kind, mediaId}]}` for workers and managers. The manager’s selection fixes one matching photo or video per step from the completed attempt. Receipts, claim photos and earlier attempts stay outside the guide. Access to an example confers no access to the original assignment.

A reference never adds a second capture. Each workflow step accepts one new file of the specified type for the current job and attempt. A wrong type or a second distinct submission returns `409`. Retake before saving. Online clients see a replacement on their next work refresh. Downloaded jobs use their saved snapshot until refreshed. The API checks current requirements when queued work syncs.

Android and web append `&advance=true` to the evidence request for workflow jobs. Saving a photo or video commits the capture and advances the workflow in one transaction. Retry with the same operation ID, bytes and advance setting. Android can queue this operation offline. A task still uses a separate Done action. Older clients may send a separate `step` operation for a capture already saved without automatic advancement.

Migration 020 keeps historical evidence and step indexes. An old step with no type becomes a photo step. A mixed step keeps the first type, except that exterior entry always requires a photo. Existing guides share only examples matching the chosen kind.

The API rejects attempts to work on a later step before an exterior step clears. The last valid step moves the job to `completed` and sets `completedAt`. Workers send `block` or `flag` with a note to pause work and bring the job to manager review. Managers can send `resume` to continue the current attempt or `rework` to start a fresh attempt with earlier evidence and review history retained. An `exception` records the manager's reason and resolves the review with no routine completion timestamp. Each manager action requires a note. A technician job with an open tracked repair needs completion, so the manager must resume it or request rework.

Generate a new UUID for each operation and persist it with the original payload. After an interruption, resend the same operation ID, original fields and original file bytes. Retry returns the current work snapshot for an accepted operation. Reusing the ID with changed content, sending steps out of order or submitting against an outdated attempt returns `409`. Evidence gets a private storage key tied to its reservation. The same bytes can be written again after a database failure, so one reservation creates at most one visible evidence record. Unsupported formats return `415`, oversized uploads return `413`, and transient failures can be retried with the same operation ID.

Workers can download an assigned job in the Android app before losing connectivity. Android persists progress and original files in app-private, account-scoped storage. Queued items display as pending until accepted by the server. The queue resumes when connectivity returns and after app restarts. If the session expires, sign back into the same account to resume its queue. A rejected operation pauses later changes in the same part of the job. Checklist actions, pickup and claim actions, and visit events sync separately. Open the affected job to review or discard the rejected changes. Browser checklist work requires connectivity.

## Guest checkout, cleaning, and check-in

Use a `guest_checkout` checklist version and set `checkoutAccessMethod` to `concierge` or `lockbox` when scheduling. The job preserves the planned exterior evidence first, then requires vacancy, access, damage, and left-item checks before the remaining configured steps. The access step records the concierge key return or confirmation of the gate, key, and secured lockbox. Workers can attach evidence and use `block` or `flag` to report a problem. Checkout jobs scheduled before this workflow retain their original steps.

When scheduling a `cleaning` job, `prerequisiteJobId` can identify a job using this checkout workflow at the same property. When scheduling a `guest_checkin` job, it can identify a `cleaning` job at the same property. The linked job and its work response include `entryGate: {state, requirement, releasedBy?, prerequisiteJobId?}`. The requirement is `checkout` for cleaning and `cleaning` for check-in. The server refuses checklist progress and evidence uploads while the gate is `blocked`. Downloaded jobs show the last server-confirmed state. Pickup, claims, and visit events remain available while entry is blocked.

Finishing checkout with all required evidence releases cleaning with `releasedBy: "verification"`. For checkout awaiting review, a manager can submit `exception_release` with a reason after confirming that cleaning can enter. It records an exception in the checkout history and sets `releasedBy: "exception"` for the dependent job. A regular exception leaves cleaning blocked. Manager actions and accepted evidence stay on the checkout record. The gate exposes the prerequisite ID and checkout lists `linkedCleaningJobs` only for linked records the viewer can open.

Cleaning uses the assigned checklist version, property instructions, and pick list. Standalone cleaning uses the scheduled access window and property access instructions. For linked turnover, only server-verified completion of the cleaning checklist and its required evidence releases check-in. A manager can resolve a cleaning review with an exception, which leaves check-in blocked. Cleaning lists `linkedCheckinJobs` for the check-in records the viewer can open.

Use a `guest_checkin` checklist version and set `checkinMode` to `staffed` or `self` when scheduling. A staffed job ends with the worker recording the key handoff according to the property's instructions. A self check-in job adds separate photo stops for the gate and lockbox after any planned exterior evidence, and ends with the worker confirming the guest can enter. Both modes keep the assigned property steps and evidence and require the worker to confirm property readiness.

The accepted final step sets `completedAt` and returns `checkinOutcome: "staffed_handoff"` or `"ready_for_self_checkin"`. Android shows the submission as pending until the server accepts it. Workers report failed access, readiness or handoff through the existing blocker and review flow. An exception carries the manager's decision without a successful check-in outcome. Check-in jobs already assigned before the mode was introduced retain their original checklist and progress.

## Arrival and departure

| Method and path | Request | Response |
| --- | --- | --- |
| `POST /jobs/{id}/visit` | `{operationId, kind: "arrival" or "departure", at}` | `200` with current job work. Only the assigned worker may record a visit event. |

The job work response includes `visit: {arrival?, departure?}` with the saved event timestamps. The client captures `at` when the worker records the event and sends it in RFC 3339 with up to millisecond precision. Use the same operation ID and timestamp on retries. An identical replay returns the current job work. Reusing an ID with different fields or submitting another operation for an already recorded event returns `409`.

Android saves both visit events and their captured timestamps in the job's offline queue. A downloaded job shows each event as **Pending sync** until the server accepts it. The server stores one time per event and the Android app then shows **Synced**. Web records events online. Departure records when the worker left. The checklist and required evidence still determine service completion.

## Supply fulfillment and repairs

Managers set `fulfillment` in the existing property checklist settings with `PUT /properties/{id}/checklist-settings/{service}`. The policy applies across the property. Omitting it preserves the current policy. The default is `{"mode":"storage_only"}`. Both modes accept `storage` as the designated location for supplies absent from the assigned pick list. `capped_purchase` also requires `eligibleItems` (item names), `cap` (a positive decimal string per claim) and `currency`. Managers can also set property-wide `accessInstructions` from these settings. Omit each unchanged property-wide field to preserve edits made through another service. Entry instructions, checklist steps and pick lists are pinned when jobs are scheduled. Purchase authorization and receipt acceptance use the current policy.

| Method and path | Request | Result |
| --- | --- | --- |
| `POST /jobs/{id}/supplies` | `{operationId, kind: "pickup", picked: [integer], blocksReadiness?}` | Record the quantities picked from storage in the job's pick-list order. Any shortage opens a supply claim. |
| `POST /jobs/{id}/supplies` | `{operationId, kind: "delivery", picked: [integer]}` | Record additional quantities delivered from the original pick list, up to the amounts picked. |
| `POST /jobs/{id}/supplies` | `{operationId, kind: "supplies", items: [{name, quantity}], note?, blocksReadiness?}` | Open an independent supply claim. |
| `POST /jobs/{id}/supplies` | `{operationId, kind: "repair", note, blocksReadiness?}` | Open a repair request without a photo. |
| `PUT /jobs/{id}/supplies/photo/{operationId}?kind=repair&blocksReadiness=true` | Raw JPEG or PNG, up to 32 MiB. Send the URI-encoded repair description in `X-Reve-Claim-Note`. | Open a repair request with a private photo. |
| `POST /jobs/{id}/supplies` | `{operationId, kind: "storage_short", claimId}` | A manager confirms that storage cannot cover an independently reported shortage. Pickup shortages already have this confirmation. |
| `POST /jobs` | Scheduling request plus `sourceClaimId` | Assign a storage replenishment or technician visit. Use a scheduled time for repairs. When a manager has requested repair spending, approval is required before scheduling. |
| `POST /jobs/{id}/supplies` | `{operationId, kind: "claim_pickup" or "claim_delivery", claimId, picked: [integer]}` | Confirm additional quantities in the claim's item order. Storage replenishment pickup uses the assigned follow-up job. Delivery cannot exceed the amounts picked or purchased. |
| `PUT /jobs/{id}/supplies/photo/{operationId}?kind=receipt&claimId=…&amount=…&currency=…&quantity=…` | Raw JPEG or PNG, up to 32 MiB. Repeat `quantity` in claim item order. | Submit one private receipt and open a reimbursement for an authorized worker purchase. Use zero for items outside the authorization. |
| `POST /jobs/{id}/supplies` | `{operationId, kind: "repair_complete", claimId}` | The assigned technician confirms the repair after completing the follow-up checklist. |
| `POST /jobs/{id}/supplies` | `{operationId, kind: "review_receipt" or "record_repayment", claimId}` | A manager records receipt review, then repayment made outside Reve. |
| `POST /jobs/{id}/supplies` | `{operationId, kind: "service", note}` or `{operationId, kind: "resolve", claimId, note}` | Submit an extra-service claim or resolve an older claim or extra-service claim. |

Supply actions and photo uploads return `200` with current work. `work.supplies` includes the policy mode, original pickup and delivery quantities, and claims. Tracked supply and repair claims stay open through approval and scheduling. A partially delivered supply claim closes only after all items reach the property. The assigned follow-up worker can see and confirm the linked work. Managers can view both the spending and follow-up links. Only the submitting worker and assigned property managers can read receipt media and reimbursement details. Readiness-blocking claims use the checklist blocker flow and hold linked guest check-in until fulfillment and cleaning are complete.

An open claim with `inventoryLinked: true` is handled in Supplies. It has no job-level fulfillment or spending actions. If the only remaining hold on check-in is its own supply claim, `deliveryAllowed: true` permits confirmation of that claim’s delivery while the gate stays blocked. Ordinary deliveries and checklist progress still require released entry.

Use a new UUID for each action. Retain the same UUID, fields, and photo bytes on retry. An identical retry returns current work. A reused ID with changed fields or bytes returns `409`. Android keeps the original photo and queued actions in account-scoped private storage. Receipt and delivery submissions resume on reconnect. A stale purchase cannot bypass current storage-only rules. Web actions require connectivity.

## Spending requests

| Method and path | Request | Response |
| --- | --- | --- |
| `GET /spending-requests` | | `200` with the spending requests for the owner or manager's assigned properties, with pending requests first. |
| `GET /spending-requests/{id}` | | `200` with a visible request and its history. |
| `POST /spending-requests` | `{operationId, propertyId, category, amount, currency, reason, quote?, jobId?, sourceClaimId?, workerPurchase?}` | `201` with the manager's new request. An identical retry returns `200` with the current record. |
| `POST /spending-requests/{id}/decision` | `{operationId, decision: "approved" or "declined", note?}` | `200` with the owner's recorded decision. An identical retry returns the current record. |

Send `amount` as a positive decimal string with up to 14 whole digits and the fractional precision of the ISO currency. For example, send `"380.00"` with `"DOP"`. The API preserves the exact amount and returns a string with the currency's fractional digits. `quote` can contain the quoted terms or a vendor reference. A related job must belong to the same property.

A request includes `id`, `propertyId`, `propertyName`, `category`, `amount`, `currency`, `reason`, `status`, and `history`. It can also include `quote`, `jobId`, and `jobTitle`. Status is `pending`, `approved`, or `declined`. A history event is `{kind, actorId, actor, at, note?}`. Submission adds a `submitted` event. The request can have one decision event: `approved`, `declined`, or `automatically_approved`. A change to the amount, currency, or scope requires a new spending request. An approval authorizes only the proposal on that record.

Use `sourceClaimId` to link a spending request to an open worker claim. The manager can open either record from the other. A tracked repair proposal requires a quote. Set `workerPurchase: true` for a worker to buy eligible supplies after a confirmed storage shortage. The server captures which items the proposal can cover, enforces the property's purchase cap, and waits for the applicable spending decision. A receipt must meet both the approved proposal and the current policy. A new proposal can replace a declined proposal on an open tracked claim while keeping the prior request in spending history. Extra-service and older claim conversions retain the existing resolution behavior. Owners see the related job without worker claim details.

Use the same operation ID and fields when retrying after an interrupted response. Reusing the ID for different fields returns `409`. Spending forms require connectivity on both clients.

### Automatic approvals

| Method and path | Request | Response |
| --- | --- | --- |
| `GET /properties/{id}/approval-rules` | | `200` with the property's rules, including an empty array before configuration. |
| `PUT /properties/{id}/approval-rules` | `{currency, category?, limit}` | `200` with the saved rule. Saving the same scope updates its limit and keeps its ID. |
| `DELETE /properties/{id}/approval-rules/{ruleId}` | | `204` when the rule is removed. |

Only an assigned property owner can read or change that property's rules. A rule is `{id, propertyId, currency, category?, limit}`. Omit the category for a general limit. Category matching ignores differences in case and extra whitespace. Limits use the same decimal string format as request amounts.

At submission, a matching category rule takes precedence over the general rule in the request's currency. An amount strictly below the selected limit is approved automatically and records `automatically_approved` with the owner who last saved the rule. An amount equal to or above the selected limit, or with no matching rule, awaits an owner decision.

When a rule matches, `approvalEvaluation` contains `{ruleId, category?, limit, outcome}` for comparison against the submitted currency and amount. The outcome is `automatic` or `manual`. Both the manager and owner see those recorded terms. Rule changes affect new submissions. Existing evaluations and history survive updates, deletion, and retries.

## Received income and property activity

| Method and path | Request | Response |
| --- | --- | --- |
| `GET /properties/{id}/activity` | | `200` with recorded receipts and completed services for the property, most recent activity first. |
| `POST /properties/{id}/income-receipts` | `{operationId, amount, currency, receivedDate, reference}` | `201` with the recorded receipt. |
| `GET /income-receipts/{id}` | | `200` with the current receipt and its revision history. |
| `POST /income-receipts/{id}/corrections` | `{operationId, expectedVersion, amount, currency, receivedDate, reference, reason}` | `201` with the corrected receipt. |

Owners and managers can read activity and receipts for their assigned properties. Managers can record and correct income. Amounts are exact decimal strings with the precision of their ISO currency. A received date is a calendar date in `YYYY-MM-DD` format.

A receipt includes `id`, `propertyId`, `propertyName`, `version`, `amount`, `currency`, `receivedDate`, `reference` and `history`. Each history entry retains the complete values, version, actor ID, actor name and recording time. Corrections append a new version and require a reason. A correction based on an outdated version returns `409`. An exact retry of a committed operation returns `200` with the current receipt. If an operation ID is reused with different data, the API returns `409`.

References are unique within each property after trimming and case normalization. A receipt keeps its earlier references reserved after a correction to prevent a duplicate record from reappearing.

An activity entry is either `{kind: "income_received", id, amount, currency, receivedDate, reference, version}` or `{kind: "service_completed", id, title, serviceType, completedAt}`. Receipt entries link to the receipt and use its current version. Service entries link to the job and require its saved work state to be completed. Booking projections do not create receipts or appear as received income.

## Owner notifications

| Method and path | Request | Response |
| --- | --- | --- |
| `GET /notifications` | | `200` with the signed-in owner's inbox, newest first. |
| `GET /notifications/{id}` | | `200` with one authorized inbox item. |
| `PUT /notifications/{id}/read` | | `204`. Marks an inbox item as read. Repeating the action preserves the first read time. |
| `GET /properties/{id}/notification-preferences` | | `200` with the owner's saved preferences or defaults. |
| `PUT /properties/{id}/notification-preferences` | `{incomeEnabled, serviceMode, serviceTypes}` | `200` with the saved preferences. |
| `PUT /push-device` | `{installationId}` | `204` with an Android session bearer credential. Returns `503` when Android push is unavailable on the server. |
| `DELETE /push-device` | | `204`. Revokes the current Android session's push registration and pending deliveries. |

An inbox item includes `id`, `kind`, `propertyId`, `propertyName`, `recordId`, `title`, `createdAt` and optional `readAt`. The `income_received` kind links to a receipt. The `service_completed` kind links to a job. Only the recipient can open the inbox item, and the linked record requires its normal authorization.

Preferences are saved separately for each owner and property. Defaults are `incomeEnabled: true`, `serviceMode: "none"` and an empty `serviceTypes` array. Use `all` or `none` with an empty array, or `selected` with one or more service keys. The response also includes `availableServiceTypes`. Preferences apply to future events. Pending spending requests appear under **Approvals** on the **Spending** screen independently of those settings.

The original income receipt and confirmed completion of required checklist work create notifications in the same transaction as the underlying change. A retry, receipt correction, incomplete service or manager exception does not create another item. Android push delivery is optional per device and uses the same inbox item. Sign-out, opt-out and notification access revocation remove queued deliveries. An expired session cannot receive a queued push. An Android client can retry sign-out with its original credential after it expires.

## Contextual chat

| Method and path | Request | Response |
| --- | --- | --- |
| `GET /conversations` | | `200` with accessible conversations, most recently active first. |
| `POST /conversations` | `{scope, propertyId?, reference?: {kind, id}}` | `200` with `{conversation, reference?}`. Finds or creates the thread and resolves the optional reference. |
| `GET /conversations/{id}` | | `200` with `{id, propertyId, propertyName, jobId?, subject, unreadCount}`. |
| `GET /conversations/{id}/messages` | Optional positive `before` sequence in the query string | `200` with `{messages, hasEarlier}`. Returns the newest 50 matching messages oldest first. |
| `POST /conversations/{id}/messages` | `{operationId, text, reference?: {kind, id}}` | `201` for a new message. An exact replay returns `200`, and changing the same operation returns `409`. |
| `PUT /conversations/{id}/read` | `{through}`, the sequence of a message in that thread | `204`. Advances the caller's read position without clearing newer messages. |

Property threads are for the property's managers and owners. Use `scope: "property"` with the property ID or a job, completed service, spending request, or income receipt reference. Job threads are for the assigned worker and the property's managers. Use `scope: "job"` with a job, completed service, or worker claim reference. Reference keys are `job`, `service`, `spending`, `income`, and `claim`. The API resolves the property and job itself. It rejects absent or unauthorized threads and references with `404`. An existing conversation ID continues to work.

A message includes `id`, `sequence`, `authorId`, `author`, `text`, `createdAt`, and an optional `reference` which includes a `label` and the source `jobId` when relevant. A reference is attached when the message is sent. Opening the thread alone leaves its history unchanged. Both clients use the same read position. The unread count excludes the viewer's own messages.

A new chat message and its eligible Android push deliveries commit together. Chat push uses the existing generic notification payload and resolves the authorized conversation when opened. A chat notification includes `kind: "chat_message"` and `conversationId`. Its detail and read endpoints also accept assigned recipients in the worker and manager workspaces.

## Calendar feeds

The [calendar guide](calendar-sync.md) describes supported iCalendar files, authorization, refresh behavior and private export links.

For the connecting Admin, `GET /api/v1/booking/accounts/{id}/calendars` returns `health` per mapping (`pending`, `paused`, `current`, `stale`, `incomplete` or `inconsistent`), `lastFetch`, `lastSuccess` (last valid import), `next`, `coverageStart` and exclusive `coverageEnd`. Times may be null before the first check. `review` lists outstanding reasons, messages and affected local arrival and checkout dates when known. A current feed can have open reviews. No raw UID, source URL or guest text is returned. See [feed integrity](calendar-sync.md#check-feed-integrity) for timing and recovery rules.

## Booking capability discovery

`GET /api/v1/booking/capabilities` returns the Admin-only pre-connection
catalog. `operations` maps each default grant to `read` or `write`. Each
entry in `methods` includes the method, its initial availability and the
authorization it requires. A connector must verify actual account and
property access before use. See the [booking provider matrix](booking-providers.md).

## Booking routes and costs

For [Beds24 approval](booking-routing.md#optional-production-routes), GET or POST `/api/v1/booking/accounts/{id}/beds24?propertyId={property}&mapping={mapping}` with the connecting Admin session and `X-Reve-Profile`. GET returns the offer if available, its opaque terms ID, eligible operations, decision version, status and the last 20 decisions. A mismatch with the operator binding withdraws a previous approval. Keep the terms ID private.

Each POST requires a fresh UUID `id`, the current `version` and one `action`.

| Action | Additional fields |
| --- | --- |
| `enable` | `accepted` copied from the exact offer, `terms` copied from the current response and `operations` selected from `available` |
| `disable` | None. Leaves free synchronization and existing evidence in place. |
| `review` | `review` object with `delivery`, `evidence`, `reference` and `receipt` for a stopped notification. Copy the two IDs from `status.stopped` and verify the reference and receipt on the channel. |

Refresh after a 409 and check the latest assignment before acting. The separate inbound endpoint `POST /api/v1/booking/beds24/{mapping}/webhook` requires the per-assignment bearer and JSON booking payload. A 202 only confirms durable receipt. Authoritative lookup uses the shared account quota.

See the [reservation calendar](reservations.md) for property-scoped reads, approvals, stay transitions and change events. Admins can also manage [nightly inventory and pricing](booking-inventory.md).

See [booking routing](booking-routing.md) for connection grants, mock pricing, per-property automation and the policy endpoint.

See [guest reviews](guest-reviews.md) for review imports, assignments, internal follow-up and verified response publication.

See [guest communication rules](guest-automation.md) for template approvals, scheduled replies and Admin escalation.

## Guest complaints and host claims

See [Guest cases](guest-cases.md) for the Admin case API, private inspection evidence, synthetic provider rules and settlement boundaries.

See [Case records](case-records.md) for linked evidence, photo approvals, repairs, spending and simulated settlement matches.

## Physical stock and pocket money

Use the existing session and linked profile headers. Each family accepts GET for a fresh list of permitted records and POST for an operation. The server reevaluates membership, eligible staff, workday, stock and assignments for every mutation. See [the rollout and reconciliation guide](stock.md).

A temporary workday hold returns `409` with `code` set to `workday_hold`. Keep queued changes and retry the same operations with their original timestamps after confirmation or review. Other conflicts may require intervention. **Restrict spending** allows discussion of a posted charge. **Suspend work** also blocks discussion.

| Family under /api/v1 | Scope | Operations |
| --- | --- | --- |
| /stock | Group Admin | setup, join, item, room, bin, receive, transferStock, loss, target, policy, enable, correct, except, link |
| /stock?job={jobId} | Assigned visit | count |
| /fulfillment | Eligible staff or group Admin | claim, assign, start, handoff, authorize, purchase, cancel, spending, match, collect, depart, deliver, place, return |
| /workday | Current person | confirm, declare |
| /pocket-money | Current person or group Admin | open, issue, transfer, adjust, returnCash, card, revoke, rule, removeRule, review |

GET returns an array of rows. Each has company, revision, section, subject, title, detail, an optional photo ID and actions. Each action supplies its name, label and fields. Use each field's key and initial value. A select accepts a listed ID, multi accepts comma-separated IDs, number accepts a nonnegative integer through max and photo accepts a base64 JPEG or PNG up to 8 MiB decoded. A count uses one field per target with the expected quantity as its initial value. Fetch evidence at GET /api/v1/stock/photos/{id} with the acting profile. Personal claims still use the job supply endpoints.

Submit to the same family with a fresh operation UUID. For example, when two units are available, a claim can take one.

```json
{
  "company": "10000000-0000-4000-8000-000000000001",
  "revision": 12,
  "subject": "20000000-0000-4000-8000-000000000003",
  "operationId": "30000000-0000-4000-8000-000000000004",
  "action": "claim",
  "values": {"quantity": "1"}
}
```

HTTP 200 returns the accepted operationId. Retry an uncertain submission unchanged, including the original actor, revision and body. A changed payload, stale revision or invalid transition returns 409. Reload the row and review quantities before starting another operation. The company revision also covers shared storage and pocket money. Only collect, depart, deliver and place can be saved for offline retry after Start work succeeds. A pending action has no effect on readiness, balances or custody until the server accepts it.
