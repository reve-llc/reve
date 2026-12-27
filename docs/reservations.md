# Reservation calendar

Open **Properties → Reservation calendar** on a property. Choose a unit and select a night to see who holds it. The calendar uses property-local dates and an exclusive departure. A block holds inventory without creating a guest reservation. Independent overlapping records remain visible and both show a conflict. Cancelling one stay or marking it as a no-show leaves every other hold intact.

Owners assigned to a property can see occupancy, channels, dates and status history. Guest names, booking references, conversations and decisions are limited to the Admin who controls the connection and still has access to its properties. Changing workspace requires the current profile header. Workers and inspectors have no access.

## Try the synthetic workflow

1. In **Booking accounts**, confirm a listing and unit for the property. In **Routing and costs**, enable the booking simulator. For each required operation, select the simulator and save its [routing and approval rule](booking-routing.md).
2. Open **Add an inquiry or reservation**. Enter a fictional guest, a stable conversation ID and a booking reference. Record an incoming request with its expiry in your local time. An inquiry or request does not reserve nights.
3. Accept or decline the request. Alternatively, create a direct reservation. For manual or assisted rules, finish the saved proposal in **Reservation decisions**. Discarding a proposal leaves the underlying request unchanged. Expired requests are ineligible even before the next minute's scheduled expiry sweep.
4. Use **Manage stay** to change dates, cancel, check in, record a no-show or complete an active stay. The simulator supports advancing through those states without waiting for the stay dates. A future confirmed arrival shows as upcoming using the property's automation time zone, its selected profile or UTC.
5. Import the same booking through the API, calendar and email with the same account and reference. The original inquiry and reservation histories remain attached. A calendar UID without a corroborating reference remains a separate block. Distinct imports are never combined on dates alone.

The web calendar labels production and synthetic units separately. Owners see production occupancy read only. The connecting Admin can [manage provider stays](#manage-provider-stays) on the production unit. Use synthetic information only for simulator actions. This pilot keeps the normalized histories after cancellation and checkout. Simulator actions send no live reservation writes.

## Calendar API

Use the current session and `X-Reve-Profile` with `GET /api/v1/properties/{id}/reservations`. The response includes `name`, `units`, `stays` and `admin`. Admins also receive their eligible accounts and routing rules, inquiries and decisions. Match `inquiry.stayId` to `stay.id` to retrieve the original conversation.

Send a POST to the same path with a fresh operation UUID. Retry the same logical action with its original ID and command. A saved proposal can still require a decision or be unavailable. Read the calendar again to check its outcome.

```json
{
  "action": "propose",
  "id": "71000000-0000-4000-8000-000000000001",
  "connectionId": "71000000-0000-4000-8000-000000000002",
  "command": {
    "kind": "inquire",
    "unitId": "71000000-0000-4000-8000-000000000003",
    "reference": "ABC",
    "thread": "conversation-ABC",
    "guest": "Example Guest",
    "arrival": "2027-05-01",
    "departure": "2027-05-05"
  }
}
```

| Command kind | Fields in addition to kind and unitId | Rule |
| --- | --- | --- |
| `inquire` | reference, thread, guest, arrival, departure | Incoming simulation |
| `request` | target inquiry ID, revision, expiresAt (RFC 3339) | Incoming simulation |
| `create` | reference, thread, guest, arrival, departure | reservation.create |
| `accept`, `decline` | target request ID, revision | reservation.accept, reservation.decline |
| `modify` | target stay ID, revision, arrival, departure | reservation.modify |
| `check_in`, `no_show`, `complete` | target stay ID, revision | reservation.modify |
| `cancel` | target stay ID, revision | reservation.cancel |

For an existing decision, reuse the proposal ID, connection and command kind with action `decide` for manual decisions, `approve` for assisted approval, `decline` to discard or `reconcile` to inspect a pending receipt. The server uses the saved proposal and rechecks routing, unit mapping, state and revision at dispatch. A status check cannot send a second operation.

## Events and verification

The shared ingestion and command paths update `booking_sync_stays`. A transaction records each effective stay change in `booking_reservation_events`. Deduplicate by event UUID or by `(stay_id, revision)`. Each row carries property, unit, connection, state and dates as of that change. Kinds are `confirmed`, `modified`, `active`, `cancelled`, `no_show` and `completed`. Earlier stays get one baseline on migration. A higher source revision with unchanged dates and state can advance the source history without creating a stay event. Blocks, unverified operations and inquiry activity never emit stay events.

Migration 048 keeps the original source assignments, including listings that later moved. `booking_source_links` joins each event to its account, connector, method, listing, mapping, unit, source record, reference, provider revision, receipt time and reservation. `booking_current_sources` selects the most recent accepted revision per stream and source record. For calendar sequence and modification evidence, use the mapping’s calendar history. A method may reuse another method’s identifier without linking their records.

For a shared reference on a mapped unit, the reservation replaces a provisional block. When reservation dates disagree, the API itinerary takes precedence over email for scheduling. Additional credible dates stay blocked separately without generating another job set. An external cancellation leaves blocks for other active sources until they also supply verified changes. A newer observation from its own source can retire a disputed block. A local Admin cancellation covers the known itinerary. Neither action releases unrelated blocks, maintenance or temporary holds.

Run the acceptance tests with PostgreSQL and an isolated test database.

```sh
REVE_TEST_DATABASE_URL=postgres:///reve_test go test -count=1 ./server -run TestReservation
```

## When a unit needs Admin approval

A delayed source, disputed record, competing confirmation, missing receipt or unresolved channel closure suspends automatic acceptance for the affected physical unit. Requests on other units keep their configured rules. Review the [closure status and recovery steps](booking-inventory.md#unit-protection-and-channel-closures) before deciding. An Admin can approve other available dates. Approval cannot override occupied or disputed dates.

Migration 049 stores each reason, affected unit, optional mapping and local date range in `booking_unit_protections`. Booking proposals keep the mapping IDs and active protections visible when the proposal was made. A change requires a fresh decision. The transaction locks the unit, checks current evidence and occupancy, and applies the existing limits and permissions. Inbound confirmations remain visible even on conflicting dates. Resolve the conflict with the providers before changing either stay.

## Manage provider stays

Choose a production unit and expand **Manage reservations** for its listing. The same preparations appear in the account's host guide. Check the original room, stay and source before acting. The provider dashboard remains the place to make these manual changes.

1. For **Request or new reservation**, enter the source request or creation reference, local dates, decision, deadline and total with currency. A decline requires a current request deadline. For acceptance or creation, check open sales and enter the channel total again just before starting. Unavailable or disputed nights block the action. The Admin must approve each start.
2. For **Change a stay**, select the exact reservation and verify the new quote, currency, dates and deadline. Only departure can move after check-in. If another allocation on the same listing changes rates or restrictions during review, prepare again. A pending change protects both date ranges.
3. In **Check-in, no-show or checkout**, choose active for arrival, completed for checkout, or no-show for a missed arrival. Check the provider record and supply the original confirmation code. An Admin can confirm arrival or checkout against the unchanged stay revision. A no-show requires a matching channel update before release.
4. For **Cancel a stay**, select the exact room and give the reason. Check the provider outcome and receipt. A cancellation, amendment, new booking or accepted request needs matching verified evidence before confirmation. A manual status entry alone cannot release dates or create a reservation. If no change occurred, record that outcome separately.
5. Refresh the calendar, compare [property work](reservation-jobs.md) and check [rental projections](booking-accounting.md). Verify remaining closures and reconcile. A stale draft, revoked method or changed assignment requires review. A pending start prevents a duplicate decision or reassignment.

The guide uses the same scoped host endpoint. For a production create, accept or change preparation, include `amount`, `currency` and `deadline`. On start submit the current `quote` as a decimal string and the same `currency`. Status checks use feature 19 with the original `reference` and a `status` of `active`, `no_show` or `completed`. External stay changes and imported revisions share the canonical event history. A production check never authorizes a charge, refund or automatic provider send.
