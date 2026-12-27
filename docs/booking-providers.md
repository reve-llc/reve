# Booking provider contract

Each adapter binds to one channel account and one connector. In
[`server/integration`](../server/integration/booking.go), discover its
`ConnectionAccess` from `BookingProvider.Capabilities`. Check permission for
the current profile, property and workflow, then use `Inspect(op)` to explain
effective access to an Admin. Recheck `Require(op)` at dispatch. It returns
`*CapabilityError` with the operation, method, required grant and reason.
Never take capability declarations or grants from a guest or a client request.

The Admin can inspect the pre-connection catalog through
`GET /api/v1/booking/capabilities`. Its operation keys are default Reve grant
names. A provider can declare a specific required grant for each operation.
Connect, disconnect and connection inspection require Admin authority even
when a remote session is unavailable. An adapter marks an operation available
only after checking method support and provider permission. Ordinary calls
additionally require a healthy, unrevoked connection and the matching grant.

See [Booking.com and Airbnb](channel-adapters.md) for the Admin permission checks, fixture formats and certification results.

## Operation matrix

All external operations start **disabled**. Each cell identifies evidence
to check before enabling that operation for a property. A dash means that
the listed sources establish no automated route. The codes mean the following.

- **API** indicates a documented API family to verify with the provider. Check the exact endpoint and scope for each operation.
- **Cal** indicates an owner-authorized iCal feed. Read occupied dates only. Exporting a block cannot confirm acceptance on another channel.
- **UI** indicates a documented human workflow. Keep automation disabled unless the provider grants separate permission.
- **Local** covers connection administration inside Reve. Access to the underlying method requires separate authorization.

| Go interface and method | Operation and default grant | Direction | Booking.com | Airbnb | Vrbo | Expedia | Agoda |
| --- | --- | --- | --- | --- | --- | --- | --- |
| BookingProvider.Connect | connection.connect | write | Local | Local | Local | Local | Local |
| BookingProvider.Disconnect | connection.disconnect | write | Local | Local | Local | Local | Local |
| BookingProvider.Health | connection.health | read | Local | Local | Local | Local | Local |
| BookingProvider.Capabilities | connection.capabilities | read | Local | Local | Local | Local | Local |
| BookingProvider.Sync | connection.sync | read | API | Cal | Cal | API | API |
| BookingProvider.OperationStatus | operation.status | read | — | — | — | — | — |
| ListingProvider.Listings | listing.read | read | API | — | — | — | API |
| ListingProvider.Mappings | mapping.read | read | Local | Local | Local | Local | Local |
| GuestProvider.Guests | guest.read | read | API | — | UI | API | API |
| GuestProvider.Participants | participant.read | read | API | — | UI | API | API |
| ReservationProvider.Requests | request.read | read | API | — | UI | — | — |
| ReservationProvider.Reservations | reservation.read | read | API | — | UI | API | API |
| ReservationProvider.CreateReservation | reservation.create | write | — | — | — | — | — |
| ReservationProvider.AcceptReservation | reservation.accept | write | API | — | UI | — | — |
| ReservationProvider.DeclineReservation | reservation.decline | write | API | — | UI | — | — |
| ReservationProvider.ModifyReservation | reservation.modify | write | — | — | — | API | — |
| ReservationProvider.CancelReservation | reservation.cancel | write | — | — | — | — | — |
| AvailabilityProvider.Availability | availability.read | read | API | Cal | Cal | API | API |
| AvailabilityProvider.Block | availability.block | write | API | Cal | Cal | API | API |
| AvailabilityProvider.Release | availability.release | write | API | Cal | Cal | API | API |
| PricingProvider.Pricing | rate.read | read | API | — | — | API | API |
| PricingProvider.UpdatePricing | rate.update | write | API | — | — | API | API |
| PricingProvider.Pricing | fee.read | read | — | — | — | — | — |
| PricingProvider.UpdatePricing | fee.update | write | — | — | — | — | — |
| PricingProvider.Pricing | minimum_stay.read | read | API | — | — | — | — |
| PricingProvider.UpdatePricing | minimum_stay.update | write | API | — | — | — | — |
| PricingProvider.Pricing | restriction.read | read | API | — | — | — | — |
| PricingProvider.UpdatePricing | restriction.update | write | API | — | — | — | — |
| ConversationProvider.Inquiries | inquiry.read | read | API | — | UI | — | — |
| ConversationProvider.Conversations | conversation.read | read | API | — | API | API | API |
| ConversationProvider.Messages | message.read | read | API | — | API | API | API |
| ConversationProvider.Attachment | attachment.read | read | API | — | UI | — | API |
| MessagingProvider.SendMessage | message.send | write | API | — | API | API | API |
| MessagingProvider.SendAttachment | attachment.send | write | API | — | UI | — | API |
| MessagingProvider.SendAutomatedMessage | message.automate | write | — | — | UI | — | — |
| ClaimProvider.Claims | claim.read | read | — | UI | UI | — | — |
| ClaimProvider.SubmitClaim | claim.submit | write | — | UI | UI | — | — |
| ClaimProvider.RespondToClaim | claim.respond | write | — | UI | — | — | — |
| ClaimProvider.EscalateClaim | claim.escalate | write | — | UI | — | — | — |
| ClaimProvider.ClaimStatus | claim.status | read | — | UI | UI | — | — |
| PayoutProvider.FinancialLines | financial_line.read | read | API | — | — | — | — |
| PayoutProvider.Payouts | payout.read | read | API | — | — | — | — |
| PayoutProvider.Settlements | settlement.read | read | API | — | — | — | — |
| ReviewProvider.Reviews | review.read | read | API | — | — | — | — |
| ReviewProvider.RespondToReview | review.respond | write | API | — | — | — | — |
| EventProvider.Notifications | event.receive | read | API | — | — | — | API |
| EventProvider.Changes | event.changes | read | API | Cal | Cal | API | API |
| EventProvider.Acknowledge | event.acknowledge | write | API | — | — | — | — |

## Access and evidence

See [Vrbo, Expedia and Agoda](vrbo-expedia-agoda.md) for provider-specific permissions, fixture formats and certification results.

- **Booking.com** lists [connection permissions](https://developers.booking.com/connectivity/docs/connections-api/mapping-connections) by endpoint. Confirm partner onboarding at the [connectivity portal](https://connect.booking.com/), property approval and the additional [request-to-book messaging flag](https://developers.booking.com/connectivity/docs/messaging-api/understanding-the-messaging-api). Check [inventory restrictions](https://developers.booking.com/connectivity/docs/con-faq-rates-availability) and [reservation acknowledgments](https://developers.booking.com/connectivity/docs/reservations-api/reservations-overview) separately.
- **Airbnb** requires checking [program access and scopes](https://www.airbnb.com/help/article/3418). The [calendar](https://www.airbnb.com/help/article/99) and [Resolution Center](https://www.airbnb.com/help/article/3591) describe different workflows. Keep browser automation off unless specifically permitted under the [applicable terms](https://www.airbnb.com/help/article/2908).
- **Vrbo** documents [calendar sync](https://help.vrbo.com/articles/How-do-I-import-my-iCal-or-Google-calendar), [inbox and messaging options](https://help.vrbo.com/articles/How-do-I-use-the-Inbox) and [damage deposits](https://help.vrbo.com/articles/How-do-damage-deposits-work). Check integrated manager access and deposit eligibility separately.
- **Expedia** describes [lodging partner onboarding and capabilities](https://developers.expediagroup.com/supply/lodging). Confirm partner certification, property access and permitted change types.
- **Agoda** distinguishes [supply access](https://developer.agoda.com/supply/docs/introduction) from [reservation messaging](https://developer.agoda.com/supply/docs/messaging-introduction). Check messaging entitlement, conversation state and file eligibility on each operation.

Across all five channels, treat delegated API grants and channel manager
access as separate from direct API access. Require explicit Admin consent
before paid activation. An authorized mailbox can supply only supported
notification reads. Never infer permission to send or evidence of settlement.
A browser requires explicit provider permission for the operation and owner
authorization. Synthetic profiles can model each operation without live
traffic. Direct Reve bookings use the native method and the same checks.

## Adapter rules and migration

1. Keep bank, payment and accounting consumers on their current interfaces.
   Existing transaction callers can use `BookingTransactionProvider.Bookings`
   with `Simulator`. Its rows contain financial facts only. Never synthesize
   reservations from a transaction or mark a payout as a bank receipt.
2. For new work, implement `BookingProvider` and the relevant domain ports.
   Preserve the account, connector, external ID and revision in each source.
   Keep raw provider formats inside adapters. Link sources by corroborated
   identity and retain original revisions across imports.
3. Check every requested price field independently. Run `RequirePricing`
   before writing a patch. Omitted fields stay unchanged. A non-nil empty
   fee list requests fee removal. A reply requires the same channel and
   external account as the target thread, even if another connector imports
   that thread. File sends target the conversation in
   `BookingWrite.Target` and require a separate file grant. Automated messages
   need automation permission in addition to grants for their content.
4. Reuse an operation ID across retries. After an uncertain response check
   provider status or reconcile the observed change. If confirmation is
   unavailable, leave the operation unresolved. Acknowledge incoming events
   only after storing their changes durably.

## Synthetic certification

Run `go test -race -count=1 ./server/integration/...` from the repository root.
This exercises Booking.com, Airbnb, Vrbo, Expedia and Agoda independently on
Casa Maré and Villa Jacaranda. Each fixture owns a private in-memory account.
It never connects to a provider, posts money or reads credentials. The grants,
review windows, default USD 120 nightly rate and 10% commission are test assumptions.

Use `synthetic.New(integration.Airbnb, synthetic.Casa)` for a connected fixture.
It starts on May 1, 2027 at noon UTC with an inquiry, a pending May 3–6 request
and two overlapping June stays. The request expires after a day. Accept it
before advancing the clock to check-in and checkout. Checkout produces a
review, charge, commission and simulated settlement.

- `Reset` restores the original IDs, clock, permission set and delivery history.
- `SetSupported` changes method support. `ExpireGrant` removes an account grant.
- `Advance`, `DelayNextEvent` and `Inject` control timing and redelivery.
  `Notifications` returns a finite snapshot of unacknowledged events.
  `Sync` and `Changes` retain the history in delivery order, one event per page.
- `SetOffline` simulates downtime. `LoseNextResponse` commits one write and
  returns an uncertain result. Check `OperationStatus` before any retry.
  If status is unavailable, leave the result unresolved. `Effects` exposes
  the fixture's independent record of completed operations for assertions.

For a new adapter, implement [bookingtest.Fixture](../server/integration/bookingtest/certify.go)
in a test harness with a simulated transport and the same starting data.
Call `bookingtest.Certify(t, fixture)` to apply the shared assertions.
[The synthetic profiles](../server/integration/synthetic/provider_test.go)
show the setup. Passing this suite establishes no live provider permissions.

With `REVE_TEST_DATABASE_URL` set to a test PostgreSQL database, run
`go test -count=1 ./server -run TestSyntheticBookingSync` to exercise the
Admin mapping, durable event import and delivery queue after a lost response.

To exercise the owner-controlled browser with Chrome, follow the
[synthetic browser setup](owner-browser.md).

## Property listing revisions

The Admin editor uses GET and POST `/api/v1/booking/listings?propertyId=…&target=…`. The target is `shared`, `direct`, an active mapping UUID or `new.<connection UUID>.<unit UUID>` for an unmapped rental. Each save includes the current revision. A conflict requires a fresh comparison. The immutable history records the Admin, target, operation, request, checked state, content and receipt. Upload JPEG or PNG files through POST `/api/v1/booking/listings/photos?propertyId=…`. Each listing supports eight ordered images. The server re-encodes them as JPEG and verifies the property and Admin on reuse.

External changes use the existing human host dashboards. The calendar, relay, API recovery scopes and offline listing report cannot write listings. For a new listing the operator must explicitly bind the physical unit UUID to its property UUID in the account's `listingCreation` object in `REVE_BOOKING_SOURCES`. This authorizes recording a manual creation only. The Admin must search for existing records first, verify the exact draft and bind the returned IDs. Continue through the confirmed mapping. Check the current Booking.com room and plan, Vrbo owner and manual operations, Expedia allocation and plan or Agoda room and plan before proceeding. An outstanding checklist blocks competing starts and reassignment.

Use **Add or update a listing** under Listings and units for a changed title or amenities verified on the channel. **Refresh listing** compares those fields with the saved baseline. Resolve each difference explicitly and verify other fields directly with the host before applying changes. Never infer publication from a confirmed mapping, successful import, submitted form or missing response.
