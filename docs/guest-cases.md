# Guest complaints and host claims

Open **Guest cases** as the Admin who connected the account. Choose a confirmed property, unit and account. For an existing conversation, use **Guest inbox → Guest cases** on the thread. The case can start before a reservation exists. Only the connecting Admin with current property and unit access can read the case, its history and linked photos.

## Production channels

Use the original Airbnb, Booking.com, Vrbo, Expedia or Agoda account with an active source on the confirmed assignment. Unlisting stops sales and leaves service history in place. A Worker uses their own job to report work or request reimbursement. A Worker report never files a claim against a guest.

An operator verifies manual permissions under `REVE_BOOKING_SOURCES`. On Airbnb and Booking.com use `guestService` keyed by mapping UUID. For example, `{"guestService":{"<mapping UUID>":["claim.read","claim.status","review.read"]}}` allows transcription and status checks only. For Vrbo, Expedia and Agoda use the existing assignment’s `manual` list. Grant only operations verified for that rental or room. These Reve permissions enable no channel API, browser automation or paid method.

1. From host tasks 31–33 open **Guest cases**, or open it on a conversation in **Guest inbox**. With `claim.read`, enter the permitted summary and category. For a complaint already received enter its channel ID and any verified response deadline. It opens as submitted. Use **Prepare remedy or link stay** before a decision to add an amount without resubmitting. Leave the reference empty for local intake.
2. For a new claim, select the exact reservation, record eligibility and the channel’s submission cutoff, and check the currency and minor units. A revised stay needs a new check. Link inspection evidence for damage. Check [Vrbo’s deposit requirements](vrbo-expedia-agoda.md#human-actions) before proposing recovery. Missing terms, excess amount, wrong currency, unverified checkout, expired filing window or missing permission block the action.
3. **Prepare manual action** checks `claim.submit`, `claim.respond` or `claim.escalate` separately. Check existing activity in the original channel first. Act manually only if authorized. Leave an uncertain result outstanding. Discard only after confirming nothing was sent. Use **Record channel receipt** with the listing, room or rental ID, case reference and unique receipt. If the cutoff passed or the stay changed after you acted, verify the original result and record the receipt. Do not repeat the action.
4. With `claim.status`, record the provider decision, amount and receipt. Supply any verified escalation cutoff. Dispute, escalate and record the subsequent decision separately. A missing reply or escalation deadline leaves that action unavailable. Local follow-up and **Record final local outcome** create no channel receipt. Match an approved amount separately in [Booking accounting](booking-accounting.md).

The API below uses `mappingId` for production channel intake, `externalId` for a received complaint and `deadline` for an applicable RFC 3339 cutoff. Supply `basis`, `stayId` and `deadline` on preparation of an open channel claim. For a pending manual action send `decide` with `proposalId`, `listing`, `room`, `externalId` and `receipt`. Include the same verification fields on `decision`. The deadline on a submitted claim receipt is for responses. The deadline on a provider decision is for escalation.

Direct Reve guests report issues in their private trip. Resolve these cases locally. Link the exact stay before preparing or awarding a refund or recovery. Send guest-facing explanations in the original conversation and keep [case records](case-records.md) private unless explicitly approved for sharing.

## Synthetic accounts

1. Choose the guest complaint or host claim category, severity and responsible party. Record a fictional summary. Intake creates a local case only.
2. Choose **Prepare remedy or link stay**. Select the reservation once it exists. Cases opened from a thread can link only its matching stay. Enter USD or DOP cents. A positive refund or recovery requires a stay or a documented financial basis. Cancelled stays and no-shows require a separate basis. For [Vrbo deposits](vrbo-expedia-agoda.md), document the eligible arrangement and limit even when the stay is linked.
3. Choose **Link evidence or worker claim** to reference a property inspection photo or an existing reimbursement record. Damage and deposit cases require a linked inspection photo before submission. These references stay private. No file is sent and no worker claim is created.
4. In **Booking accounts → Routing and costs**, enable the simulator and configure `claim.submit`, `claim.respond` and `claim.escalate` independently. Read and status grants cannot authorize these actions. Each proposed action records the statement and its routing outcome. Manual mode needs confirmation. Assisted mode needs approval. Observation records the proposal only. Automatic mode honors the per-operation daily limit.
5. Submit, respond and record the simulated provider decision. A disputed decision can be escalated. Missing access, changed rules and late actions leave an explanation in history. Record a manual follow-up to document action outside this workflow. A pending acknowledgment requires **Check receipt** before another operation.
6. Record the final amount within the original request. A positive final decision leaves settlement pending. An unsubmitted local award rechecks eligibility. A local decision never creates a channel reference. This pilot makes no real submissions, charges, refunds or payouts.

## Synthetic deadline fixtures

These values are invented for pilot tests. Verify actual terms, eligibility, cutoffs, delegated authority and property grants separately before enabling any provider operation.

| Frozen rule version | Applies to | Submission window |
| --- | --- | --- |
| airbnb-resolution-pilot-1 | Airbnb host claims | 14 days |
| vrbo-deposit-pilot-1 | Vrbo damage deposits | 7 days |
| general-pilot-1 | Other pilot cases | 30 days |

The window starts at midnight on the departure date in the property automation zone, selected profile zone or UTC. Without a stay it starts at intake in UTC. Prepare again after a departure change. The simulator allows responses for 48 hours after its submission receipt and escalations for 72 hours after the recorded decision. All cutoff instants are exclusive.

## API and retries

Use the active Admin session and `X-Reve-Profile` with `GET /api/v1/booking/cases` for the category catalog and list. POST to the same endpoint with `action` set to `open`, a fresh UUID in `id`, `propertyId`, `connectionId`, `unitId`, optional `threadId`, `kind` (guest or host), `category`, `severity`, `responsible` and `note`. The operation ID becomes the case ID.

Use GET or POST on `/api/v1/booking/cases/{id}` for detail and changes. Each change supplies `action`, a fresh operation UUID in `id` and the current `revision`. Retry the identical command with the original UUID and revision. Reusing an ID with different data or changing a stale revision returns 409.

| Action | Additional fields |
| --- | --- |
| prepare | Optional stayId and basis, remedy (service, partial_refund, full_refund or recovery), currency, amount in minor units |
| evidence | inspectionEvent or workerClaimId |
| submit, respond, escalate | note, optional lost=true to simulate a dropped acknowledgment |
| decide, approve, decline, reconcile | proposalId from pending.id |
| decision, resolve | note and amount in minor units |
| manual, dispute | note |

Use `GET /api/v1/booking/cases/{id}/photos/{photo}` for a linked inspection event. The endpoint checks the current session, case access, original inspection and property before returning a JPEG.

Run `go test -count=1 ./server -run TestGuestCase` with `REVE_TEST_DATABASE_URL` pointing to an isolated PostgreSQL database.
