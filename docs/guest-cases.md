# Guest complaints and host claims

Open **Guest cases** as the Admin who connected the account. Choose a confirmed property, unit and account. For an existing conversation, use **Guest inbox → Guest cases** on the thread. The case can start before a reservation exists. Only the connecting Admin with current property and unit access can read the case, its history and linked photos.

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
