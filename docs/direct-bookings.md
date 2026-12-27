# Direct booking pilot

Use synthetic details only. The public site can take demo requests for Casa Maré, Villa Jacaranda and additional homes explicitly published by an authorized Admin. No payment, email, external message or paid connector is required. Guest access is tied to the browser. Clearing cookies or choosing **End guest access** ends access to those demo trips without cancelling them.

## Enable a listing

Use [Property listings](roles/admin/FLOWS.md#manage-property-listings-on-web) to review content and publish a Direct demo on a simulated unit. A new draft never changes the public version. Pause or unlist the publication to stop new sales while keeping the account available for existing trips. Resume restores the last published content.

The original two pilot homes also support a shortcut with their bundled content.

1. As the connecting Admin, open **Properties → Booking accounts**. If you already have an account, choose **Connect another account**.
2. Expand **Direct stays** for the home. Choose the same physical unit used by the other channels and select **Enable direct demo requests**. A home with no units gets one whole-property unit. The direct account keeps that assignment. A listing cannot be published twice.
3. Configure property services and staffing under the new direct account. The existing guest and reservation rules apply. Reservation decisions and replies start in manual mode. Set automatic limits explicitly in **Routing and costs** if needed. Disabling the simulator on this account pauses new requests. Prior trips stay readable.
4. Set rates and restrictions in the property's reservation calendar. The catalog defaults are USD 325 per night for up to six guests at Casa Maré and USD 625 for up to ten at Villa Jacaranda. Nightly overrides and fees are in minor units. Every charged night must use one common currency. The pilot rejects mixed totals.

## Rehearse a booking

On **Stays**, choose dates within the next 60 days and a party size. Only published, available demo homes appear for dated searches. Check-in uses the property's local date. Checkout is exclusive. The minimum stay applies on each occupied night. Arrival and departure restrictions apply on the respective dates.

Open the home and ask a question. In **My trips**, request a 15-minute hold. You can also request dates directly from the listing. The server locks the shared unit, checks the current quote and availability, and creates a calendar block and an acceptance proposal in one transaction. Try the same dates in a second browser profile. The second request must fail.

In the Admin reservation calendar, confirm the acceptance decision or propose and confirm a decline. Discarding a proposal leaves the request open until expiry. The server rechecks rates, restrictions, competing blocks, expiry and approval rules at confirmation. A price change requires a new quote. Automatic decisions over their limit escalate. Approval converts the same block to one reservation and triggers normal service scheduling. Expiry or decline releases only that block. The scheduler handles channel changes under the rules of each mapped listing.

Open the trip in the original browser and refresh to see the decision. Send a message after checkout. The guest sees confirmed replies and their attachments. Report a missing amenity and optionally request a refund up to the quoted total. The Admin reviews it in **Guest cases**. Claims use the shared 30-day pilot cutoff from local checkout midnight. Guests see issue status and explicitly shared photos. Staff notes and accounting remain private. An Admin handles any approved simulated refund or direct income through the existing accounting workflow.

## Guest API

All paths below use the `/api/v1/direct` prefix. The separate `reve_guest` cookie is HttpOnly, SameSite Strict and Secure outside local HTTP. A new trip renews the session for 90 days. Each conversation retains its original 90-day limit. Dates that would exceed the remaining contact window require a new inquiry. No email recovery or cross-device transfer is available in this pilot.

| Method and path | Behavior |
| --- | --- |
| GET `/listings` | Public fields and ordered photos by slug. A null entry withdraws a bundled pilot home from Stays. |
| GET `/photos/{id}` | Rechecks the currently published listing and its assignment before returning the approved JPEG. |
| GET `/search?arrival=YYYY-MM-DD&departure=YYYY-MM-DD&guests=2` | Returns available catalog slugs and totals as `{amount,currency}`. |
| POST or DELETE `/session` | Start or end guest access before writing. Returns 204. |
| GET `/trips` or `/trips/{id}` | List this browser's trips or read a private trip with messages and cases. |
| POST `/trips` | Send `id` (operation UUID), `action` (`inquire` or `request`), `listing`, `guest`, `arrival`, `departure`, `guests`, `quote` and `body` (required for questions). |
| POST `/trips/{id}` | Send a new operation UUID as `id` with action `request`, `message` with `body`, or `case` with `body`, `category` and optional `refund` in minor units. |
| GET `/trips/{id}/files/{file}` or `/trips/{id}/cases/{case}/{kind}/{file}` | Recheck the original conversation and confirmed attachment or current guest disclosure. |

Retry the same operation with the original UUID and payload. A changed payload returns a conflict. Session access, trip identity and current membership are checked independently of the workspace session. For the Admin account action use `POST /api/v1/booking/accounts` with `action: publish_direct`, `propertyId` and the existing `unitId` when available.

## Verification

With a test PostgreSQL database configured, run `go test -count=1 -run '^TestDirect' ./server`. The suite covers competing holds, expiry, pricing changes, daily limits, the post-stay conversation, guest-only evidence and revocation, dropped reply acknowledgments and session renewal. The three-night fixture produces one stay, six service jobs and one closure per night on the mapped external simulator even after replay.

A stale feed or an unresolved [unit protection](booking-inventory.md#unit-protection-and-channel-closures) requires Admin review even when the normal rule is automatic. A request on an available date still gets the same 15-minute hold. Opening inventory does not invalidate that hold. The guest sees the pending request until a decision or expiry. Disputed dates remain unavailable.

## Trip terms and changes

The web form requests the nightly breakdown with `breakdown=1` and returns it with the selected total. The server rejects a stale breakdown even when its sum is unchanged. At first contact the server saves each occupied night, rate and fee alongside the dated total. Request and approval both check that breakdown. Even an equal total requires a fresh inquiry if the rate and fee changed. Older inquiries retain the comparison against their saved total. A move requires availability on the new dates and the same agreed total and currency. The original breakdown stays unchanged.

Open **Trip history** in My trips to check the dates and times of decisions without exposing internal notes or other guests. Expired holds stop consuming availability at the deadline, even between cleanup passes. The Admin can review simulated [changes to expected rent](booking-accounting.md#reservation-quote-changes) separately.
