# Multi-channel booking rehearsal

**Decision for pilot v1** — Continue synthetic testing only. No channel has
confirmed a live read, write or receipt. The rehearsal sent no real guest
messages, activated no subscription and moved no money. A successful run
does not authorize deployment, production credentials or an external action.

## Repeat the Go checks

Use PostgreSQL with a dedicated local test database and a role that can
create schemas. Run from the repository root with no live connector settings.

```sh
createdb reve_booking_test
export REVE_TEST_DATABASE_URL=postgresql:///reve_booking_test
git rev-parse HEAD
go test -count=1 -v ./server/...
go test -race -count=1 -run 'TestChannelCertification|TestBookingPilot|TestDirect|TestCaseRecordsDamageAndRecovery|TestInventoryBookingEchoAndRelease' ./server/...
```

The tests create and remove separate schemas. A skipped PostgreSQL test
provides no evidence. The interactive client test below is opt-in. Record
the commit, fixture version, test names, environment, actual counts and
failed assertions on each run. Exclude credentials, raw imports and media.

### Recovery comparison

`TestBookingPilotRecovery` runs the same two-property scenario twice in
fresh schemas. Casa Maré receives inquiry ABC, an all-day calendar block,
a MIME confirmation and a Booking.com XML document. Three distinct source
events link to one stay and the original thread. Villa Jacaranda receives a
separate Airbnb reservation and conversation for guest XYZ. Both use the
same Admin and distinct Owners, Workers and Inspectors.

In the second run the simulator records acceptance but drops the API
acknowledgment. Reve reports one uncertain delivery. Revoking the method
stops recovery. After reauthorization, one status check confirms the receipt.
A reply and a complaint submission also lose their responses. Both remain
unconfirmed until their receipts match. Replay twice using the original
identifiers, then compare counts with the uninterrupted run.

| Result | Expected | Uninterrupted | Recovered |
| --- | ---: | ---: | ---: |
| Stays / threads | 2 / 2 | 2 / 2 | 2 / 2 |
| Reply / claim submission receipts | 1 / 1 | 1 / 1 | 1 / 1 |
| Reservation jobs | 14 | 14 | 14 |
| Event acknowledgments | 4 | 4 | 4 |
| Journal entries | 6 | 6 | 6 |
| Outstanding allocations / uncertain operations | 0 / 0 | 0 / 0 | 0 / 0 |
| Duplicate API deliveries ignored | 0 then 2 | 0 | 2 |

The [accounting](booking-accounting.md) fixture combines USD 200 less 20
commission and USD 150 less 15 commission and 25 refund. The first USD 100
receipt leaves USD 190 outstanding. The second clears it. Both runs balanced
to the minor unit. The two net Owner allocations were USD 160 and USD 80
after management fees. The grouped single-deposit control in
`TestBookingMoneyGrouped` posts five entries for one USD 290 receipt.

### Calendar integrity rehearsal

Run `go test -count=1 -v -run 'TestCalendar|TestBookingCalendar|TestProductionSources' ./server` with the test database selected above. These checks use isolated PostgreSQL schemas, local account bindings and injected calendar responses. No provider request, production credential or live availability check is involved.

- `TestCalendarIntegrity` removes one Airbnb event at Casa Maré, then sends an empty document and empty body. Both adjoining blocks remain. Villa Jacaranda receives an older Vrbo revision and conflicting range. Replaying after reopening the pool keeps two blocks, zero confirmed stays and the same two findings. The Booking.com control remains current. An interval of exactly 30 minutes passes. One second longer records a missed check even on a valid response. The three accounts retain five blocks and five source receipts. The Admin cannot pause another property's mapping or read Casa after losing access.
- `TestCalendarCoverageAndCancellations` exercises synthetic Expedia and Agoda calendars, a shortened coverage window, partial and malformed documents, independent UIDs sharing a reference and a range that disagrees with a confirmed stay. Verify one confirmed stay survives cancellation and the unrelated disputed night stays closed. The tests reject unapproved calendar access for all five external channels and Direct Reve as a calendar account.
- In a separate local Chrome run with an injected Booking.com response on Casa Maré, the Admin saw **Incomplete**, the previous last valid import and **Unit needs review** at 390 and 1280 CSS pixels wide. The missing May 1–5 event and the new May 12–15 range both stayed occupied. Villa Jacaranda's Airbnb account was unchanged. To repeat with the [interactive fixture](#repeat-on-web-and-android), inject this changed response on the next due Casa poll before starting its loopback server. The standard fixture keeps the scheduler stopped.

### Other acceptance checks

| Test group | Observed result |
| --- | --- |
| `TestBookingSyncAuthenticationAndGaps`, `TestBookingSyncRollbackAndMappingReplay` | Five failed polls paused a gap. Backfill restored progress. A transaction interrupted before commit left checkpoint, stays and outbox at zero. Confirming the second mapping and replaying twice yielded two stays and two acknowledgments. |
| `TestReservationOperations`, `TestReservationOperationsOfflineCancellation` | A schedule change preserved completed work and exposed a staffing conflict. Cancellation withdrew four future jobs. One offline photo synced and two completed jobs remained. |
| `TestReservationLifecycleAndRedelivery`, `TestInventoryBookingEchoAndRelease` | An independent overlapping block stayed visible. Two block echoes and two release echoes caused zero additional inventory writes. |
| `TestGuestInboxLifecycle`, `TestGuestInboxCancellationWindowAndAccess`, `TestGuestRules` | The inquiry thread retained contact after checkout. A separate cancellation kept history. Schedule changes and cancellations prevented stale automated replies. |
| `TestGuestCaseComplaintAndDispute`, `TestBookingMoneyClaimSettlement`, `TestCaseRecordsDamageAndRecovery` | The guest escalation recorded a USD 25 award. The refund posting control balanced once. The host submitted inspection evidence, disputed a denial and escalated. USD 60 plus USD 40 settled the damage case while the worker claim remained open with zero reimbursements. |
| `TestGuestReviewsEditedRatingAndUncertainPublication` | One assigned review retained two revisions. After approval and a lost response, two checks found exactly one simulated publication with no internal note. |
| `TestDirectHoldCompetition`, `TestDirectPricingAndDecisions`, `TestDirectGuestJourney`, `TestDirectSessionRenewal`, `TestDirectReplyFiles` | Two browsers competing for one unit yielded one hold, one conflict and no jobs. Expiry freed only that hold. Double confirmation yielded one stay, one thread, six jobs and three nightly blocks on the other channel. One post-stay USD 10 request created no journal entry. Cross-guest access and revoked photo links failed. |

## Repeat on web and Android

Build the web client and set `REVE_FIXTURE_PASSWORD` privately to a fresh
12–72 byte test password. Keep the local test database selected above.

```sh
npm --prefix web ci
npm --prefix web run build
REVE_BOOKING_PILOT_CLIENTS=1 go test -v -count=1 -timeout=35m -run '^TestBookingPilotClients$' ./server
```

Use the printed loopback URL in Chrome. For an Android emulator build
`./gradlew :app:assembleDebug -PreveDebugPort=PORT` in `android`, substituting
the printed port, and install the debug APK on the test emulator. The fixture
uses in-memory media and runs for 30 minutes or until interrupted. It leaves
the scheduler stopped to keep one delayed event available for inspection.
It adds one current **Entry review** per property to the 14 reservation jobs.
The seed also includes two unscheduled **Property readiness** jobs.

Use the following sign-ins with the suffix `@example.test`.

| Role | Casa Maré | Villa Jacaranda |
| --- | --- | --- |
| Admin | manager | manager |
| Owner | ines | elena |
| Worker | mateo | lucia |
| Inspector | inspect-casa | inspect-villa |

1. As Admin, open **Properties → Booking accounts**, choose **Booking.com · Casa Maré** and find **Synchronization**. Verify the queue and poll alerts. Replay the API stream. Verify the checkpoint advances from 1 to 2 and both alerts clear. Only a running scheduler can finish the new acknowledgment.
2. Compare **Stay earnings** as Admin and each Owner. Look for USD 100 and 190 receipts. The Casa Owner sees USD 100 and 80. The Villa Owner sees only USD 110. Verify the other property disappears after switching and is unavailable through a saved link.
3. Complete **Entry review** on each property with one synthetic camera photo. On Android download first, interrupt the test connection, capture, stop and reopen the app offline, then reconnect. Verify one completion and one photo. As each Inspector, pass only the assigned inspection. Confirm each Owner sees the completed service and permitted photo. Try the same URL as the other Owner and Worker.
4. For competing requests use [the direct booking rehearsal](direct-bookings.md) with separate browser profiles. Use the automated tests above for scheduled expiry, jobs and channel updates.

### Recorded client checks

- The v1 fixture passed a Chrome check at 390 px for all seven sign-ins. A six-minute ingestion delay and stale poll triggered two alerts. Both cleared after replay. Each Owner saw only their own partial receipts. Each Worker and Inspector saw the assigned entry review.
- [The stay workspace checks](https://github.com/reve-llc/reve/pull/102) used a single grouped deposit. Chrome and native Android agreed on USD 290 and the separate USD 180 and USD 110 shares. Service Handover checks covered Android 11, Admin at 320 and 390 dp in light and dark appearance including 1.3× text, and both Owners at 320 dp in light appearance.
- A separate local run on `74bcd8d` used an Android 11 emulator at 320 dp in light appearance for Casa and Chrome at 390 px for Villa. Each Worker completed one photo checklist and each Inspector passed it once. Casa's offline photo survived a forced stop and synced once. The Admin and Casa Owner retrieved the Casa JPEG. The Villa Owner and Worker got HTTP 404. These checks used synthetic cameras and in-memory media. Physical devices, cloud storage and push delivery remain unverified here.
- The [direct flow](direct-bookings.md) passed in Chrome for Admin at 1280 px and a guest at 375 px. A second browser at 320 px got HTTP 404 for the private trip. No real payment or guest communication occurred.

## Monitor and recover

The connecting Admin should refresh **Synchronization** for each account
every minute during a rehearsal. The panel shows snapshots with a check
time. It does not send pages. Confirm that the scheduler is running before
interpreting age in a hosted environment. Check calendar fetch health
separately from the internal stream that consumes its results.

| Signal and threshold | Responsible role and action |
| --- | --- |
| No successful poll or oldest work age at least 5 minutes, lag increasing across two refreshes, or any feed gap | Operator checks scheduler and method access. Admin supplies missing positions with the original event IDs. After five failed polls restore access or data, then replay. Verify lag returns to zero. |
| Any overlap, conflicting revision or waiting mapping | Admin confirms property, unit, source identity and dates. Keep both records visible until a corrected revision arrives. Confirm the mapping and replay waiting work. |
| Ten or more duplicate deliveries in one minute | Operator compares consecutive cumulative counters, then checks producer retry policy and acknowledgments. Never reset the checkpoint to remove duplicates. |
| Browser grant expires within 24 hours, heartbeat absent for two minutes, or any revoked method | Operator checks documented authorization. The Owner renews consent and pairs again. Admin reconnects entitled methods, rotates invalidated webhook credentials and verifies a fresh successful read. |
| Any uncertain operation | Admin pauses new writes and checks the exact original operation, account, target and receipt. Use the original workflow for replies, claims and reviews. Never reissue an unknown result under another ID. |
| Any claim deadline within 24 hours or reservation request within 5 minutes of expiry | Admin opens Guest cases or the reservation calendar. Check current eligibility, any changed stay dates and earlier manual decisions. If overdue, record manual follow-up or run the expiry sweep. Do not extend the original cutoff. |
| Any incomplete settlement or unmatched allocation | Accounting Admin checks the case, currency, partial receipts, fees and signed offsets. Confirm the remainder before matching. Correct posted amounts by reversal. Keep worker reimbursements separate. |
| Enabled calendar has an error or no successful fetch for 30 minutes | Admin pauses that feed. Operator checks its approved source and fresh authorization. Keep blocks until explicit cancellation. |

For rollback, revoke the affected method and remove automatic write routes.
Preserve operation IDs, original assignments, receipts and history. Use
`TestBookingSyncRollbackAndMappingReplay` to verify that an interrupted
page leaves no partial changes. Reconcile uncertain outcomes before
re-enabling a route. For financial corrections use the
[accounting controls](booking-accounting.md). A software rollback follows
the [release workflow](gcp-pilot.md#automatic-deployments) through a PR.
Do not rewrite a production branch or remove audit records.

## Channel readiness and costs

`TestChannelCertification` passed all five profiles on both properties.
The reservation encoders and decoders use synthetic fixtures. Other
operations use the shared simulated transport. No provider-backed tests
ran. Each row below remains blocked for external execution until the
operator records the exact account, property, read or write grant, expiry,
evidence of acceptance and recovery check for that operation. See the
[operation matrix](booking-providers.md#operation-matrix) and the
per-operation **Routing and costs** panel.

| Channel | Synthetic evidence | Remaining decision |
| --- | --- | --- |
| [Booking.com](channel-adapters.md) | XML reservation lifecycle, commission, payout and one recovered reply | Verify partner access, property connections and request-to-book messaging before enabling each method. |
| [Airbnb](channel-adapters.md) | Local JSON inquiry conversion, post-stay contact, calendar fallback and zero unauthorized claim submissions | Confirm program scopes and host consent. Verify Resolution Center submission separately. |
| [Vrbo](vrbo-expedia-agoda.md) | Rental, inquiry, calendar linkage and documented deposit checks | Verify rental integration, inbox rights and the stay's deposit terms, cutoff and filing rights. |
| [Expedia](vrbo-expedia-agoda.md) | Lodging changes and cancellation, independent rate and message permissions | Confirm lodging account, property, room, rate plan and traveler messaging access. |
| [Agoda](vrbo-expedia-agoda.md) | Inventory echoes and reservation reads continued after messaging revocation | Verify supply credentials and messaging entitlement independently. |
| [Direct Reve](direct-bookings.md) | Native sales on approved units, independent demos, private transfers, competing holds and changes | See the [native rehearsal](#native-direct-rehearsal). Verify shared closures. Settlement remains simulated. |

All six paths ran without connector charges. Provider pricing and live
terms remain unverified. Official and delegated API grants require their
own approvals. [Calendar](calendar-sync.md) covers occupancy only.
[Verified email](api.md#booking-email) supplies supported notices only.
The [owner browser](owner-browser.md) uses a synthetic site and requires
documented permission for each action. A mock paid method requires
[explicit Admin approval](booking-routing.md) of current terms for that
property and connection, then explicit route selection.
`TestBookingPolicyCostAndAccess` and `TestBookingPolicyReconcileBeforeSwitch`
check that a missing grant cannot silently trigger paid service or bypass
a pending delivery. Keep financial providers simulated pending separate
production authorization.

## Production source rehearsal

Migration 045 keeps existing accounts, units, streams, cursors and history in
the synthetic namespace. Production is opt-in for inbound data. A production
connection cannot enable pilot policies, send messages, automate a provider
site or activate a paid adapter. The [Owner listing import](owner-browser.md)
reads one authorized offline report. Continue to verify external availability and
closures manually. A [nightly comparison](#reconcile-reservations-after-an-outage) stays pending until every property check has completed. Never infer reliable availability from an empty queue.

### Operator setup

1. Verify the connecting Admin's authority over the external account and
   the intended source. Store `REVE_BOOKING_SOURCES` privately on the API and
   scheduler as a JSON array. Omit unapproved methods. Missing or duplicate
   bindings disable access. A sample with calendar and reservation email is
   shown below. Replace all sample identifiers before deployment.
2. The Admin selects **Production** in **Booking accounts** and supplies
   the matching channel and account ID. Confirm the listing, external unit
   and a production unit. Use **Add Calendar** or **Add Email** for the
   second source. Revocation preserves cursors and retires the method's links
   and intake keys. Reconnect and configure its delivery again to resume.
3. Configure the [mapping-specific HTTPS feed](calendar-sync.md) and enable
   imports. For **Booking email**, configure your receiving domain and gateway
   first. Use a lowercase domain, one exact approved sender and a separate
   random signing key of at least 32 bytes for each approved account. Keep
   this key on the gateway and server. Replace the empty key below before
   enabling Email. Never put it in the browser, a forwarding rule or a log.
   Enable only validated [reservation formats](api.md#production-relay-contract).
4. Review the independent streams under **Synchronization**. Check individual
   feed status under **Calendar feeds** and quarantine under **Booking email**.
   The [optional adapter contract](api.md#booking-synchronization) covers
   webhook delivery and rate-limited recovery. Never supply paid credentials.

```json
[{
  "adminId": "10000000-0000-4000-8000-000000000009",
  "account": {"channel": "airbnb", "externalId": "approved-example"},
  "calendar": true,
  "emailSender": "notifications@example.test",
  "emailDomain": "relay.example.test",
  "emailRelayKey": ""
}]
```

### Verify the first import

Start with one approved free method. Under **Listings and units** enter
identifiers from the host dashboard or choose **Review discovered IDs** after
a verified reservation arrives. Check the channel, account, listing and
external unit independently. Similar names and addresses require review.
Choose the existing Reve unit for another listing of the same home.

For an operator-verified match, add an optional `verifiedListings` array to
that account's private source binding. Example for an existing production unit
at Casa Maré, using sample IDs only.

```json
{"verifiedListings": [{
  "method": "calendar",
  "listingId": "sample-listing",
  "externalUnitId": "sample-room",
  "propertyId": "10000000-0000-4000-8000-000000000001",
  "unitId": "10000000-0000-4000-8000-000000000042",
  "quantity": 1
}]}
```

Verify the identifiers independently before adding this record. Use
`calendar` or `email` according to the authorized source. Omit `unitId`
when the physical unit is unknown. Connecting or rechecking a method
reuses a confirmed unit only for a unique match under this Admin at the
specified property. It creates no additional capacity. Record each tuple
once. A duplicate, changed property or pooled quantity needs review.
For a pooled room, verify a single physical allocation with the channel and
correct the binding before confirming the unit. Validate room-specific
source rights separately against the new mapping ID. Never copy another
listing's calendar, API, browser or messaging grants.

Run the [forwarding test](#test-the-forwarding-route), validate each
calendar's coverage and choose **Refresh setup**. Check each first import
against the latest successful check and the original channel. Select
**Replay held evidence** for the confirmed unit. Repeat if more records
remain. Check sender, grants, route, dates and parser on a continuing
review. An expired or replaced address requires a fresh verified copy
with a new Message-ID. **Reconcile now** compares the restored sources.

For reassignment, finish outstanding host checks. Choose **Preview
reassignment**, verify both units and the date ranges, then confirm.
Original stays, messages and records stay pinned. The old calendar links,
browser pairing and webhook keys stop. Reconfigure the changed assignment
and recheck any affected grant. Free email and other listings' calendars
stay independent. Verify open dates on both units. Disputed occupancy
remains guarded through checkout or verified correction and reconciliation.

### Setup rehearsal

With the test database selected above, run the following checks.

```sh
go test -count=1 -run 'TestProviderSetup|TestSetupVerifiedMatch|TestSetupRemap|TestBookingAccounts|TestVerifiedBookingEmail' ./server
npm --prefix web run build
for channel in airbnb booking.com vrbo expedia agoda
do
  REVE_TEST_PROVIDER="$channel" go test -count=1 -run '^TestHostGuideClients$' ./server
done
```

Local PostgreSQL and Go tests reused one unit for Airbnb and Vrbo across
reconnects, rejected a different property's unit and denied unavailable
methods. Each channel held a conflicting reservation and replayed it twice
after verification. One linked reservation matched the uninterrupted
control's unit, dates, state and revision. Booking.com included a quantity
change to two. Remap tests rejected a changed target and intervening dates,
preserved old stays and protected the destination until cancellation.

The compiled React client ran in Chrome at 390 and 1280 CSS pixels on Casa
Maré and Villa Jacaranda for each channel. Both accounts used identical
external listing and unit IDs. Each showed a forwarding test, calendar and
email evidence, disabled API and an isolated guest thread. Each replayed one
held confirmation, then previewed the held dates on a different destination.
All inputs were local fixtures through production-mode handlers. No live
provider, credential, paid activation or external delivery was tested.

### Test the forwarding route

1. Under **Booking email** check the permitted sender, then select **Create forwarding address**. Give the trusted gateway the exact address, account, endpoint and one-time bearer securely. Configure the route using the SMTP envelope recipient. Migration 047 retires previous production keys. It preserves prior delivery history and quarantines old originals until expiry. Use a new Message-ID to submit a fresh verified copy.
2. Forward only the approved account's reservation notices. Complete any mailbox confirmation directly with the mailbox operator. Keep confirmation links and codes in the authorized mailbox. The operator must verify the provider and account independently before signing a notification.
3. On the gateway run `python3 scripts/test-booking-relay.py` and enter the approved Reve endpoint, channel key, external ID, alias, sender and both keys when prompted. The script posts a signed test directly to Reve. It cannot import a reservation. Select **Refresh notifications** and check **Test received**. A test validates gateway settings only. Separately check real mail routing through the authorized mailbox and verify a permitted delivery before relying on this source.
4. If no test arrives, check the domain, routing and current credentials. For **Needs review**, compare the authorized original and mapped listing, unit and local dates. Correct the mapping or parser before **Retry import**. Replacing or revoking the address stops that route immediately. Keep calendar sync active and verify disputed dates on the channel. [Access and retention](api.md#mime-limits-and-retention) apply even when access ends.

### Verified email rehearsal

Run `go test -count=1 ./server -run 'TestVerifiedBookingEmail|TestBookingEmail|TestProductionSources'` with test PostgreSQL. These local checks used synthetic gateways and provider-specific plain text fixtures. They establish no live mailbox, DNS or provider access.

- Airbnb, Booking.com, Vrbo, Expedia and Agoda each produced one stay and one email checkpoint for two Message-IDs. Replay after mapping and an uninterrupted import agreed on unit, dates, state and revision. A supported PDF did not prevent protection or leave a downloadable file.
- An amendment through May 8 survived a delayed original, a conflicting revision, an unknown template and an unverified cancellation. A signed later cancellation applied once. Invalid signatures, retired addresses, missing grants and lost property membership blocked access. Villa Jacaranda retained calendar occupancy before any email arrived.
- In local Chrome at 390 and 1280 pixels wide, the Admin created distinct addresses for Airbnb at Villa Jacaranda and Booking.com at Casa Maré. Signed tests and repeated confirmations produced one occupied range per account without iCal input.

### Local results

Run `go test -count=1 ./server -run 'TestProduction|TestBookingPilotRecovery'`
with the test database above. These are local fixtures. No external channel
was accessed or certified.

- In PostgreSQL, one interrupted page committed zero changes. Two webhook
  deliveries then produced one source event and one local receipt. One failed
  Airbnb feed left both email checkpoints at 1 while the Booking.com feed
  completed. Reopening the pool preserved the cursor. A quota delay deferred
  the recovery poll without blocking the daily registration. Reconnection
  preserved progress and rejected the old webhook key.
- In Chrome at 390 and 1280 pixels wide, the local React workspace connected
  Airbnb to Villa Jacaranda and Booking.com to Casa Maré with test operator
  bindings. The Admin confirmed mappings, checked the two streams and revoked
  and restored Email independently of Calendar. After reload each property's
  synthetic inventory still counted one available unit alongside its separate
  production-mode fixture.

## Reconcile reservations after an outage

1. In **Properties → Booking accounts**, select the account and check its mode and mappings. Recover missing positions, retry eligible email notices and refresh calendars first. Check uncertain writes against the original operation ID before retrying.
2. Choose **Synchronization → Reconcile now**. The comparison uses saved observations, native stays, calendar incidents and receipts. It does not fetch the channel, advance a cursor or send a write. The scheduler also runs it once per UTC date. After interruption, retry the action or let the scheduler resume. Each finished property retains its snapshot.
3. Check each property and unit. Verify missing records and conflicting dates with the provider. An absent calendar event cannot cancel a stay. Keep disputed nights closed. Check overlapping records independently, even when dates and guest names match. For a receipt warning, compare the exact operation, destination and result.
4. Import verified corrections, then compare again. Keep the prior run and source history for audit. Completion alone gives no assurance of external closure or permission to resume automatic acceptance.

### Synthetic evidence for issue 115

The isolated Go and PostgreSQL tests used Casa Maré and Villa Jacaranda. No provider calls, bookings, messages or paid operations ran against live accounts.

| Check | Result |
| --- | --- |
| `TestBookingComSourceOrders` | Six orders plus concurrent calendar, email and API delivery. Replay retained one stay, one linked conversation, six jobs, three source histories, three receipts and one inventory range. |
| `TestIndependentSourceRevisions`, `TestUncorroboratedRecordIDs` | Booking.com, Airbnb, Vrbo, Expedia and Agoda kept email revision 2 independent of API revision 785. Both date ranges stayed protected. A competing confirmation survived cancellation as a block. Stale mail left the unrelated hold intact. Revoking API access removed it from expected sources. Identical unverified record keys remained separate blocks. |
| `TestAirbnbReconciliationResume` | Two references with the same guest and dates remained separate. Removing one event from the iCal response generated a missing-record finding and preserved both stays. After a forced failure on Villa Jacaranda, a new pool resumed only that property. The completed evidence and findings matched a clean run. Removing membership denied both reads and retries. |
| `TestReconciliationDisputeRecovery` | Reused email revisions kept their disputed dates blocked. Two manual runs restored a missing block without additional reservation events. |
| `TestDirectReconciliation` | The nightly check included Direct Reve without an external method. Removing the synthetic acceptance receipt triggered review on demand and preserved the stay. |
| React in Chrome at 390 and 1280 pixels | Two manual runs per account showed three sources and a delayed receipt on Casa Maré’s Booking.com account, and one source with missing email and calendar records on Villa Jacaranda’s Airbnb account. Stream checkpoints stayed unchanged. |

Live account access, provider completeness and channel closure remain unverified.

### Synthetic evidence for issue 116

Run `go test -count=1 ./server -run 'TestUnitProtection|TestInventory|TestBookingChannelExpedia|TestDirect'` against isolated PostgreSQL. Follow the [nightly closure checks](booking-inventory.md#unit-protection-and-channel-closures) on the web client.

| Check | Local result |
| --- | --- |
| Direct Reve and Airbnb | A Direct request, a second local acceptance and an incoming Airbnb confirmation competed for the same dates. At most one local receipt was created. The external confirmation remained visible. A stale feed held the next request for Admin review. After verification and reconciliation of both accounts, automatic acceptance resumed. |
| Booking.com | A synthetic closure failure kept the date blocked at Casa Maré and required approval on another date. Villa Jacaranda continued to confirm automatically. A retry used the original operation ID. Removing its receipt and replaying twice issued no duplicate. A stale approval failed. |
| Airbnb, Booking.com, Vrbo, Expedia and Agoda | Each calendar-only fixture stayed unsupported after an export. A different property and a stale verification were denied. Manual confirmation changed the closure to verified. A comparison of just one account left approval in force. Reconciliation of both accounts cleared the restriction while the stay still occupied the night. |
| Replay and cancellation | The inventory pilot suppressed duplicate block and release echoes. The interrupted write converged to the same single verified closure as a successful write. A stale Expedia amendment did not undo cancellation. Reconciliation preceded reopening. |
| React in local Chrome at 390 and 1280 pixels | Casa Maré’s Booking.com listing and Villa Jacaranda’s Airbnb listing each shared inventory with an unsupported Vrbo listing. The Admin saw the external instant-booking warning, recorded the May 1 verification and saw approval remain required after closure was verified. |

All records and channel operations were synthetic. No provider login, live delivery or real external closure was verified.

## Investigate and recover a synchronization incident

1. Open the **Booking alert** in the Admin workspace. Notices refresh every 30 seconds across accounts. Check property, unit, channel and account mode. **Acknowledge** records who took responsibility. Approval remains required and disputed local nights stay protected. Other units keep their configured policy.
2. **Review nights and closures** opens the first affected night. Inspect each night up to checkout on every listing. External instant bookings remain possible until closure is confirmed. Check the original operation before retrying any write. When automatic closure is unavailable, close the night on the channel and [record the manual verification](booking-inventory.md#unit-protection-and-channel-closures).
3. Compare the last attempt, valid checkpoint, remaining positions and next run under **Synchronization**. Check **Listings and units** before remapping. Historical stays keep their original assignment. Reconnect only authorized sources. In the simulator supply missing changes as a JSON array starting at the first missing position. For an approved API choose **Backfill from API** when its quota permits. Use **Replay changes and check deliveries** for saved work and **Retry import** for eligible verified email.
4. For missing or incomplete iCal data, verify the reservation directly. Choose **Retry calendar** and wait for the scheduler. Refresh sync status and compare the new snapshot with all affected records. Enter a channel confirmation reference without names or private links. Choose **Verify calendar evidence**. A stale response, missing UID, uncovered night or unresolved disputed block keeps the review open. Never cancel a stay just because a feed omitted it.
5. Run **Reconcile now** on every account sharing the unit, including Direct Reve. Obtain corrected evidence for missing sources, disputes or unconfirmed receipts and repeat the comparisons. Escalate unresolved discrepancies to the channel operator and keep dates closed. Check **Recovery history** for the actor, transition and receipt or snapshot. **Booking sync recovered** appears for 24 hours after the final clean comparison restores the configured policy. Occupied nights stay unavailable.

### Synthetic evidence for issue 117

Run `go test -count=1 ./server -run 'TestRecovery|TestUnitProtection|TestInventory|TestProduction|TestBookingPilot|TestCalendarIntegrity|TestDirect|TestReconciliation|TestAirbnbReconciliation'` with isolated test PostgreSQL.

| Check | Local result |
| --- | --- |
| Airbnb and Vrbo | Dropping an Airbnb iCal booking and failing a Vrbo inventory write on Casa Maré showed both causes and no verified closure. Duplicate checks and a new PostgreSQL pool preserved the acknowledged group. Wrong account, wrong property, replaced snapshot and reduced coverage were rejected. Restoring iCal and reconnecting email kept approval required until email evidence arrived and both accounts reconciled. Replay and uninterrupted runs each retained one confirmed stay, one closed night and three acknowledgments. |
| Airbnb, Booking.com, Vrbo, Expedia and Agoda | Each isolated stream gap on Casa Maré or Villa Jacaranda held the affected unit. Backfill and replay reached position 2 without bypassing approval. Revoked access and lost property membership prevented replay. The other property stayed unaffected. |
| Direct Reve and unavailable methods | Direct acceptance honored the unit restriction. Calendar-only listings required verification on the channel. No export counted as a delivery receipt. |
| React in local Chrome at 390 and 1280 pixels | From Jobs and the Airbnb account the alert opened Casa Maré’s Booking.com unit. Its empty calendar showed an unconfirmed closure and external instant-booking risk. Acknowledgment, retry with the event restored and recorded verification kept approval required until reconciliation. Recovery history showed actor and snapshot without the private reference. The workspace showed recovery after refresh. Villa Jacaranda’s Airbnb unit stayed healthy. |

All checks were synthetic. No live mailbox, adapter endpoint, channel booking or external write was tested.

## Airbnb host guide rehearsal

Use the test PostgreSQL database and exported `REVE_TEST_DATABASE_URL` from
[Repeat the Go checks](#repeat-the-go-checks). Use Chrome and Node 22 or later.

```sh
npm --prefix scripts/owner-browser ci
npm --prefix web run build
go test -race -count=1 ./server/integration/...
go test -count=1 -v -run 'TestAirbnbHost|TestBookingChannel|TestProductionSources|TestRecoveryAirbnbAndVrbo|TestVerifiedBookingEmail' ./server
REVE_TEST_PROVIDER=airbnb go test -count=1 -run '^TestHostGuideClients$' ./server
```

**Local results for #118.** Both Casa Maré and Villa Jacaranda used disposable
PostgreSQL schemas and invented data through production-mode handlers.
The Chrome review covered 390 × 840 and 1280 × 840. It checked permissions
for all 37 tasks, saved and discarded all 21 preparation forms on each
property, and rejected a manual acceptance overlapping a confirmed stay.
Six attempts to cross account or property boundaries were denied. A signed
inquiry created zero stays. A later notice joined the same thread. Calendar
and duplicate email confirmations produced one stay, and the guide showed
only the selected account's messages. Starting a Resolution Center check
offered the manual destination with zero provider requests. A wrong listing
ID failed and the correct receipt survived refresh.

| Tasks | Method and observed outcome | Remaining check or fallback |
| --- | --- | --- |
| 1–6 | Calendar, signed relay and optional local API delivered independent evidence. Missing grants disabled reads. A disappearing UID retained occupancy. | Check forwarding and the private feed. Compare disputed nights and verify closures before reconciliation. |
| 7–12 | Local listing, translation, media, field change, publication and sales preparations kept their recorded outcomes. Unlisting retained history. | Verify content, rights and sales status manually in the host dashboard. |
| 13–17 | Inventory and price tasks kept dates, USD or DOP rates, fees and restrictions separate. Manual work awaiting a status check guarded affected nights. | Inspect uncovered dates and verify any export on the channel. |
| 18–22 | Two delivery orders, webhook repeats and poll replay yielded one reservation, one confirmation event and six jobs per property under the daily housekeeping fixture. Verified changes and cancellation required source evidence. | Keep anonymous blocks until the UID and confirmation code are corroborated. Send guests only the Trips link. |
| 23–28 | A matching name left the inquiry separate. A verified thread reference linked it through checkout. Expiry redacted drafts. No site actions ran. | Check the host inbox and upload only permitted files. Review staffing exceptions in Reservation jobs. |
| 29–33 | Review, complaint and claim preparations required their own fields and receipt checks. Claim submission and browser access remained unavailable. | Check deadlines and eligibility in Airbnb. Use the Resolution Center manually. |
| 34–37 | The simulated payout fixture reconciled USD 200.00 gross less USD 20.00 commission to USD 180.00 and checked journal balance. | Keep earnings, settlements and Owner posting in the simulator. |

The verbose action test logs the individual method and fallback for each
task and checks the disconnected state. The recovery test compares a failed
external closure and disappearing event against an uninterrupted run.
See [Airbnb operator setup](channel-adapters.md#airbnb-host-guide).
No live account, mail template, API contract, provider receipt, browser
automation permission or paid access was verified by these runs.

## Booking.com host guide rehearsal

Use the same isolated PostgreSQL, Chrome and Node setup as for Airbnb.
Run the following with invented data.

```sh
npm --prefix web run build
go test -count=1 ./server/integration/channel
go test -count=1 -v -run 'TestBookingCom|TestBookingChannel|TestUnitProtection|TestVerifiedBookingEmail' ./server
REVE_TEST_PROVIDER=booking.com go test -count=1 -run '^TestHostGuideClients$' ./server
```

Local results for #119 cover Casa Maré and Villa Jacaranda. The verbose
guide test records methods and fallback instructions for each of 37 tasks
and checks the disconnected state. Chrome at 390 × 840 and 1280 × 840
showed separate account threads and the Extranet handoff. The Admin saved
and discarded all 21 preparation forms for each property, checked a
receipt after refresh and could not accept overlapping dates. Additional
room checks rejected mixed identifiers, an incompatible rate currency
and a pooled inventory release.

| Tasks | Local evidence | Outstanding approval or human step |
| --- | --- | --- |
| 1–6 | Signed email, independent room calendar and the local HTTPS adapter fixture preserved one stay through replay. Missing mail left a block. A disappearing event kept the stay under review. Disabling paid access left both free methods available. | Verify the sender, export eligibility and original room assignment. Reconcile before resuming automation. |
| 7–12 | Local listing preparations and checked outcomes survived method revocation. | Confirm content, sales state and existing stays in the Extranet. |
| 13–17 | Repeated closure and release echoes created zero extra writes. A failed external closure held the unit for Admin review. | Check room quantities and rate restrictions in the Extranet. Verify closures on the calendar and reconcile linked accounts. |
| 18–22 | A forced pre-commit rollback left zero stays and receipts. Redelivery imported two rooms. An amendment changed only room A. Two committed OTA deliveries yielded two acknowledgments and one status lookup after a lost response. Synthetic XML cancellation preserved the other room. B.XML sent zero acknowledgments. | Verify reservation format and each delivery grant. Decide requests before expiry and direct guests to their original Booking.com reservation. |
| 23–28 | Removing request-to-book messaging held the draft while reservation reads continued. All six email, API and iCal arrival orders plus concurrent replay yielded one stay, one domain event and six scheduled jobs. | Verify messaging permissions, recipients and file rights. Check staffing in Reservation jobs. |
| 29–33 | Review, case and claim preparations required evidence and separate status checks. | Check publication rights, deadlines and support eligibility in the Extranet. |
| 34–37 | Production reservation access exposed no finance route. Simulated USD 200.00 gross and USD 20.00 commission matched a USD 180.00 payout with balanced journals. | Check statement and payout detail eligibility independently. Keep all posting simulated. |

These tests used local fixtures and mocked responses. They did not verify
a live mailbox, calendar, partner agreement, production bridge, vendor
receipt or paid route. See [operator setup](channel-adapters.md#bookingcom-host-guide).

## Vrbo host guide rehearsal

Use the [local PostgreSQL and Chrome setup](#airbnb-host-guide-rehearsal).
Run with disposable data and no live endpoints.

```sh
npm --prefix web run build
go test -count=1 ./server/integration/...
go test -count=1 -v -run 'TestVrbo|TestBookingChannel|TestRecoveryAirbnbAndVrbo|TestVerifiedBookingEmail|TestCalendarIntegrity|TestUnitProtection|TestBookingMoneyGrouped' ./server
REVE_TEST_PROVIDER=vrbo go test -count=1 -run '^TestHostGuideClients$' ./server
```

The local #120 rehearsal used Casa Maré and Villa Jacaranda. The verbose
guide test logs methods and fallback instructions for all 37 tasks,
withholds manual permission for each of the 21 preparations, checks
receipts with the grant restored and verifies disconnected routes.
Chrome checked all tasks, saved and discarded all forms on both properties,
rejected an overlapping request and retained a checked claim receipt after
refresh. Account data stayed separate with identical external IDs.
The layout checks used 390 × 840 and 1280 × 840 CSS pixels.

| Tasks | Local evidence | Live verification or fallback |
| --- | --- | --- |
| 1–6 | The signed relay, calendar, webhook and recovery poll converged in all six source orders. Calendar alone blocked dates. A disappeared event stayed under review. Owner, unit, manager and webhook mismatches failed. Both free methods worked after API revocation. | Verify the [rental binding](vrbo-expedia-agoda.md#vrbo-host-guide), sender and calendar with the owner. Reconcile before recovery. |
| 7–12 | Listing draft, media, edit, publication, sales and removal checks required local fields, current permissions and verified outcomes. Disconnection retained history. | Check content, existing bookings and current listing state in the owner dashboard. |
| 13–17 | A failed simulated Vrbo closure kept approval required. Recovery after an interruption matched an uninterrupted run. Nightly amount, fees and restrictions used separate preparations. | Verify actual dates, currency and restrictions in Vrbo. Instant bookings remain possible until closure is verified. |
| 18–22 | Inquiries and pre-approvals created no occupancy. A verified reservation linked the exact traveler thread even when confirmation arrived first. An incorrect property could not open the guide. | Verify requests and subsequent changes in the inbox. Give guests only the original channel link. |
| 23–28 | Lost synthetic reply receipt recovered once. An uncertain manual reply blocked another start. Wrong-thread verification failed. Each source order produced one stay, one thread and six jobs after two sweeps. | Check recipient, delivery, attachment and automation permissions separately. Review staffing exceptions. |
| 29–33 | Missing deposit, insufficient limit, wrong currency, missing rights, future checkout, expired or invalid deadline and a deadline over 14 days all blocked filing. Invalid timing left free sync available. | Verify inspection evidence and actual terms before filing manually. Check review and case rights separately. |
| 34–37 | A simulated USD 200.00 gross and USD 20.00 commission reconciled to USD 180.00 with balanced journals. No live financial route was enabled. | Verify statement and allocation rights per property. Keep unverified amounts outstanding. |

These results cover synthetic traffic and local fixtures at production
handlers. No live owner authorization, partner schema, private calendar,
mailbox, provider receipt, paid connector or financial transfer was tested.

## Expedia host guide rehearsal

Use the [local PostgreSQL and Chrome setup](#airbnb-host-guide-rehearsal)
with disposable data and the [allocation contract](vrbo-expedia-agoda.md#expedia-host-guide).

```sh
npm --prefix web run build
go test -count=1 ./server/integration/...
go test -count=1 -v -run 'TestExpedia|TestBookingChannel|TestProduction|TestVerifiedBookingEmail|TestCalendarIntegrity|TestUnitProtection|TestBookingMoneyGrouped|TestRecovery' ./server
REVE_TEST_PROVIDER=expedia go test -count=1 -run '^TestHostGuideClients$' ./server
```

The #121 rehearsal used Casa Maré and Villa Jacaranda. The verbose guide
test records the effective method and fallback per operation across all
37 tasks. It removes manual grants for all 21 preparations, restores
them to check receipts and confirms disconnected routes. Local React in
Chrome exercised both accounts at 390 and 1280 CSS pixels with identical
external IDs. It checked availability, saved and discarded every form,
rejected a conflicting acceptance and retained a checked claim on refresh.
A separate local Chrome check on each property sent a permitted rate
change and traveler reply to a test adapter. A mismatched reply receipt
stayed pending across refresh. One status lookup verified it without a
second send.

| Tasks | Local evidence | Outstanding verification and manual path |
| --- | --- | --- |
| 1–6 | All six orders of signed email, iCal and API evidence converged to one stay. Webhook and poll redelivery preserved the same checkpoint. Calendar alone protected dates. Removal opened a review. Paid access was denied. Both free sources worked after API revocation. | Verify the assigned account, relay and calendar. Check each bridge permission separately. |
| 7–12 | Local drafts and manual receipts required the selected property and allocation. Listing, media rights, edits, publication, sales and removal remained separate. Disconnection preserved the audit. | Review the existing listing, rights, changes and actual sales state in Partner Central. |
| 13–17 | The 14-night comparison flagged overlapping reservations. A failed closure kept Admin approval active until verification and reconciliation. Interrupted recovery matched the uninterrupted result. One rate change succeeded and revocation prevented another dispatch. Fees and restrictions stayed separate. | Compare actual room-type totals, model, occupancy, plan, currency and restrictions. Instant bookings remain possible until each closure is verified. |
| 18–22 | Villa Jacaranda had two allocations of one room type. Amending then cancelling A and replaying the amendment reopened only A after reconciliation. B retained its original nights. Cross-property delivery failed. Unassigned signed email and API confirmations guarded candidates without creating a stay. A higher assigned revision retired the provisional holds. | Check requests, exact room IDs and each allowed change. Resolve unassigned rooms in Partner Central. Share only the Expedia guest link. |
| 23–28 | Inquiry and traveler history stayed in the mapped guide. Missing and mismatched receipts required lookup. Two sweeps in each source order retained one set of six jobs. | Verify each recipient, attachment, sending and automation grant. Check delivery before any further action. Review staffing exceptions. |
| 29–33 | Reviews, response rights, complaints, claims and case decisions used local preparations and human verification. No claim was dispatched. | Check publication rights, deadlines, evidence and decisions with provider support. |
| 34–37 | A simulated USD 200.00 gross less USD 20.00 commission matched USD 180.00 and balanced journals. | Verify statement access, settlement terms and owner allocations. Leave unmatched amounts outstanding. |

All evidence above is synthetic, including the production-handler tests.
No live account, vendor format, grant, traveler, payment, calendar,
mailbox or external provider write was used or certified.

## Agoda host guide rehearsal

Use the [local PostgreSQL and Chrome setup](#airbnb-host-guide-rehearsal)
with disposable data and the [Agoda room contract](vrbo-expedia-agoda.md#agoda-host-guide).

```sh
npm --prefix web run build
go test -count=1 ./server/integration/...
go test -count=1 -v -run 'TestAgoda|TestBookingChannel|TestProduction|TestVerifiedBookingEmail|TestCalendar|TestUnitProtection|TestBookingMoneyGrouped|TestRecovery|TestIndependentSourceRevisions' ./server
REVE_TEST_PROVIDER=agoda go test -count=1 -run '^TestHostGuideClients$' ./server
```

In the #122 rehearsal, `TestAgodaHostActions` logged the method and human
fallback for all 37 tasks. Each of the 21 preparations was refused a
manual start without permission and checked again after restoration.
Disconnected methods were unavailable. Chrome checked two accounts with
the same external IDs, guest history, 14-night comparisons, all task
selectors and forms, conflicting acceptance and a verified claim after
refresh. Layout checks used widths of 390 and 1280 CSS pixels.

A separate local Chrome check used a test bridge with API booking
retrieval disabled. Casa Maré and Villa Jacaranda each sent one block,
one rate and one reply. A mismatched receipt required one status lookup
per account. After revoking Casa messaging, the thread and old PDF were
inaccessible. Two signed copies of an amendment updated the stay once.
Villa retained access.

| Tasks | Local evidence | Outstanding verification and human path |
| --- | --- | --- |
| 1–6 | All six email, calendar and webhook orders plus poll replay produced one stay. Calendar alone protected dates and disappearance opened a review. Paid access failed. Both free sources continued after API revocation. | Check the owner, mapped room, calendar and sender. Review gaps in Agoda YCS and reconcile before reopening. |
| 7–12 | Drafts, media rights, edits, publication, sales and unlisting used separate local preparations and verified manual outcomes. | Check existing content, rights and actual sales state in YCS. Keep the mapping for existing stays. |
| 13–17 | A supply-only bridge verified a rate with no reservation poll. Wrong plan, currency, duplicates and missing rights were denied. Two inventory echoes triggered zero additional writes. A failed closure held approval through recovery. Interrupted and uninterrupted results matched. | Verify local counts against YCS. Check closure by night. Instant bookings remain possible until verified. Release rooms manually and check fees and restrictions separately. |
| 18–22 | A queued change required its original grant on replay. Cross-property booking reuse failed. Cancellation survived a stale amendment. | Verify request, original booking ID and changed dates in YCS. Share only the guest link. |
| 23–28 | Duplicate retrieval retained one thread. Messaging revocation withheld replies, files, private history and downloads during an amendment and a room block. Another Owner was denied. A pending reply held its own conversation only. The six source orders each produced six jobs across two sweeps. | Check enrollment, writable state, files, text and automation permissions. Look up an uncertain reply before sending again. Review staffing conflicts. |
| 29–33 | Review, response, complaint, claim and case preparations required permission to begin a manual check. No external filing occurred. | Check publication rights, deadlines, case evidence and decisions in YCS or with support. |
| 34–37 | A simulated USD 200.00 charge and USD 20.00 commission matched USD 180.00 and balanced journals. | Verify statement access and property allocations. Keep unmatched amounts outstanding. |

These tests used synthetic fixtures, including the production handlers.
No live grant, provider format, calendar, mailbox, traveler, external write
or financial transfer was certified.

## Property listing rehearsal

Use the dedicated PostgreSQL database above, local Chrome and the dependencies in `scripts/owner-browser`. Run from the repository root.

```sh
go test -race -count=1 -run '^TestPropertyListing|^TestDirectPublication|^Test.*HostActions$' ./server
npm --prefix web run build
REVE_TEST_PROVIDER=airbnb go test -count=1 -run '^TestHostGuideClients$' ./server
```

These checks passed with synthetic data, local provider bindings and the Go API. No vendor received a request. No live listing, paid connector or real booking was activated.

| Check | Observed result |
| --- | --- |
| React in local Chrome at 390 and 1280 CSS pixels | On Casa Maré and Villa Jacaranda the Admin previewed details, saved a shared draft and published its own Direct version. Both public pages showed the edited title and policies. The Airbnb manual publication on each property stayed unverified after refresh. |
| `TestPropertyListingCreationRecovery` | For each property, uninterrupted completion and a lost handoff response followed by lookup produced identical content, one creation start, one external draft and one mapping on the selected unit. Redelivery, a second start and competing reassignment could not create another listing. |
| `TestPropertyListingChannels` | Airbnb, Booking.com, Vrbo, Expedia and Agoda each completed manual publication, pause, resume and unlist with separate readbacks. Each retained one published Direct listing. Wrong room, wrong property, stale revision, missing permission and disconnection failed closed. The Vrbo calendar and confirmation protected one future stay. The guest thread remained readable throughout. New acceptance was blocked after pause and unlisting. A resumed acceptance used separate dates from the prior disputed request. |
| `TestPropertyListingMediaAndConflicts`, `TestPropertyListingGuideRevision` | Invalid media and another property's photo failed. Withdrawal stopped public photo access. The imported title was accepted without replacing the description or photo. Matching channel changes during verification succeeded. Competing guide starts and stale edits after pause and resume failed. |
| `TestPropertyListingExistingGuest` | The simulator refused a new reservation after unlisting, accepted a change and cancellation on the existing stay and left the other property unchanged. |
| `TestDirectPublication` group | A new home received a public handle and a simulated request. Published capacity, price and currency controlled search. Withdrawal blocked a new request and inquiry conversion while retaining messages and the original request decision. A concurrent pause beat a stale sales attempt. |

For a separately authorized live check, follow the [Admin flow](roles/admin/FLOWS.md#manage-property-listings-on-web). Compare the host dashboard against the exact account, assignment and saved revision. Check existing bookings and guest access after a change. Record the observed outcome and receipt privately. If the result is uncertain, keep the check open and look up the original action. Synthetic results confer no provider access.

## Nightly inventory and reservation rehearsal

For #125 use disposable PostgreSQL via `REVE_TEST_DATABASE_URL`, the local Chrome setup above and synthetic provider bindings only.

```sh
go test -count=1 -run '^Test(Inventory|Reservation|UnitProtection|.*HostActions|AirbnbHostPending|Expedia|BookingCom|DirectAirbnbRaceAndExpiry|DirectQuotedTerms|BookingMoneySourceQuoteReplay|CalendarIntegrity|AgodaDispatch|PropertyListingChannels)' ./server
npm --prefix web run build
REVE_TEST_PROVIDER=airbnb go test -count=1 -run '^TestHostGuideClients$' ./server
```

| Local check | Result |
| --- | --- |
| Compiled React, local Go API and Chrome at 390 and 1280 CSS pixels | On Casa Maré and Villa Jacaranda, added independent maintenance and temporary holds, ended each separately and recorded USD 178.25 on the selected night. A reload retained the pending operation. The exact listing and room readback confirmed one rate per property. The Admin reviewed a separate request, checked its quote and recorded a verified no-change outcome. |
| `TestDirectAirbnbRaceAndExpiry`, `TestDirectQuotedTerms` | A competing Direct request lost to staged Airbnb evidence. Another maintenance closure survived. Adjacent checkout was available after its own closure ended. An expired hold was excluded before the sweep. A different fee and rate with an unchanged total required a fresh quote. Replay preserved one trip history and the original quote. |
| `TestInventoryBookingComSupply` | A test bridge lost the response to one USD 125.25 room rate write. The first status lookup returned a mismatched hash. The second confirmed the original operation. The USD 100.00 observation, unavailable fee and independent DOP plan stayed separate. Wrong model and currency failed. |
| `TestInventoryProductionGrants`, `TestInventoryProductionClosures`, `TestInventoryProductionSharedPlan` | Airbnb, Booking.com, Vrbo, Expedia and Agoda each denied cross-property access, duplicate starts, incorrect room IDs and revoked readback. Calendar-only access could not start a price change. An exact closure echo was ignored. An unrelated UID and an independent closure survived a failed release. Two Expedia allocations could not write the same plan concurrently. A removed plan left a visible warning. |
| `TestReservationProviderExpedia`, `TestReservationProviderLifecycle` | Casa Maré with uninterrupted delivery and Villa Jacaranda with redelivery each recorded a confirmation, amendment and cancellation once. Six scheduled visits became eight, then eight were withdrawn. The Airbnb test required an incoming confirmation before recording creation, followed by one arrival and one checkout despite repeated readback. |
| `TestBookingMoneySourceQuoteReplay` | Repeated amounts produced one adjustment per source revision. A changed currency required comparison and cancellation reversed the last quoted value. No financial posting occurred. |

All production-handler evidence used local fixtures. No live account, grant, partner payload, traveler, financial transaction or external write was verified. For separately authorized live work, follow [production nightly changes](booking-inventory.md#production-nightly-changes) and [provider stay checks](reservations.md#manage-provider-stays). Verify the exact listing and operation in the original dashboard before relying on any result. Do not reopen disputed nights until the affected accounts reconcile.

## Unified guest inbox rehearsal

For #126 use a disposable PostgreSQL database via `REVE_TEST_DATABASE_URL`, the local Chrome setup above and synthetic guest details only.

```sh
go test -count=1 -run '^Test(Guest|Direct|.*HostActions|Vrbo|Expedia|BookingCom|Agoda|Airbnb|PropertyListing)' ./server
npm --prefix web run build
REVE_TEST_PROVIDER=airbnb go test -count=1 -run '^TestHostGuideClients$' ./server
```

| Local check | Observed result |
| --- | --- |
| Compiled React, local Go API, PostgreSQL and Chrome at 390 and 1280 CSS pixels | Casa Maré and Villa Jacaranda reused the same external thread ID on separate accounts. The Admin opened the correct history from each guide, marked two messages read, saved a private draft, started a manual check, reloaded, recorded a matching receipt and searched the inbox. No channel request was needed. |
| Supplemental local browser check with an API fixture | Casa used assisted approval. Villa used automatic delivery with a one-reply limit. Both read a message and private file, recovered a lost acknowledgment after reload and verified one dispatch per property. |
| `TestDirectGuestJourney`, `TestGuestProductionContinuity` | Direct, Vrbo and Airbnb questions created no stays or guarded dates. Direct and Vrbo retained one conversation through confirmation and checkout. Airbnb and Vrbo accepted a new message and a private reply draft after verified unlisting. |
| `TestGuestSourceProviderPermissions`, `TestGuestProductionFallback` | All five external channels merged verified mail with authorized reads and rejected conflicting or out-of-scope records. Access loss hid the affected messages and files. Booking.com pre-booking replies and read-only Agoda replies stayed local. Reservation intake continued. Expedia observation produced no send. |
| `TestGuestProductionDelivery` | With uninterrupted assisted delivery and replay after lost automatic delivery, each Airbnb operation produced one verified receipt and one outbound request. The one-reply limit, changed participant, changed endpoint, incomplete read and mismatched receipt prevented an extra send. A lookup succeeded after write permission was removed. Retention cleanup erased the participant and draft. |

These results cover synthetic sources and test adapters. No live account, credentials, recipient, paid service or provider delivery were certified. For separately authorized work, follow the [Admin steps](roles/admin/FLOWS.md#reply-to-a-guest-on-web), verify [read permissions](guest-sources.md) and check the original partner inbox before relying on a delivery result.

## Native Direct rehearsal

For #127 run with isolated PostgreSQL in `REVE_TEST_DATABASE_URL`, the local Chrome dependencies above and fictional guests. The tests set temporary operator grants and use local email and calendar fixtures. Leave deployed settings unchanged.

```sh
npm --prefix web run build
REVE_DIRECT_CLIENTS=1 go test -count=1 -run '^TestDirect' ./server
go test -count=1 -run '^Test(Guest|Inventory|UnitProtection|Reservation|PropertyListing|BookingPolicy)' ./server
```

| Local check | Observed result |
| --- | --- |
| `TestDirectNativeClients` with compiled React, local Go API and Chrome at 390 and 1280 CSS pixels | Casa Maré and Villa Jacaranda each published an approved draft. Two isolated guest browsers asked questions and raced to hold the same three nights at USD 541.50. Each race produced one success and one conflict. The Admin confirmed the winner, unlisted, replied, then approved a date change and cancellation. Each property recorded three stay events and one native reply receipt. A recovery code moved the selected trip and the old browser lost access. |
| Supplemental local Chrome check at both widths | Both homes used units shared with test Airbnb mappings. A guest transferred access after unlisting, failed to reuse the code, then obtained approval for new dates and cancellation. |
| `TestDirectNativeAirbnbBeforeDecision` | A verified Airbnb notice arrived twice before the Direct decision. One external stay blocked confirmation and survived hold expiry. Villa remained available. The next free dates needed Admin approval. Matching iCal evidence and clean comparisons on both accounts restored automatic acceptance. No paid connector participated. |
| `TestDirectNativeTerms`, `TestDirectNativeRace`, `TestDirectNativeRates` | Unapproved publication, cross-property assignments, unsupported methods, altered party size, stale quotes, a mixed-currency fee and a closed arrival failed. Expiry preserved maintenance. Demo availability stayed independent. |
| `TestDirectRecovery`, `TestDirectGuestChanges` | Wrong browsers and reused, revoked or expired codes failed. A simultaneous recovery had one winner. A different rate and fee with the same total blocked a replacement. Replayed decisions preserved the original quote and recorded one change and one cancellation. |
| `TestDirectNativeServiceHandoff`, `TestDirectNativeInboxAndCheckout` | No job started for a hold. Both the first confirmation and replay left one reservation event and six jobs. An approved template produced one native receipt. The guest saw only the confirmed reply. A private upload rejected another browser. Repeated requests for USD 15 after checkout left one case and zero journal entries. |

No real guests, live provider evidence, payment, external write or deployment activation were tested. For separately authorized work, check the exact [Direct sales grant and shared unit](direct-bookings.md#configure-native-direct-sales), verify external closures and review each source before opening dates. External instant bookings remain possible until closures are verified. Follow [private guest access](direct-access.md) for a transfer. Keep codes out of support records.

## Post-stay service and accounting

For #128, use the isolated PostgreSQL database in `REVE_TEST_DATABASE_URL`, local Chrome and the browser test dependencies above. The tests use synthetic data with temporary account bindings. The host guide now opens the full service records for tasks 29–33. Earlier guide results above describe the original pilot forms.

```sh
npm --prefix web run build
go test -count=1 -run '^Test(BookingComOperational|ReservationOperat|GuestService|GuestCase|GuestReview|CaseRecord|DirectNativeInbox)' ./server
for provider in airbnb booking.com vrbo expedia agoda
do
  REVE_TEST_PROVIDER="$provider" go test -count=1 -run '^TestHostGuideClients$' ./server
done
REVE_DIRECT_CLIENTS=1 go test -count=1 -run '^TestDirectNativeClients$' ./server
```

| Local check | Observed result |
| --- | --- |
| Booking.com operations | Casa Maré received verified email, a calendar event and an API fixture for one stay. Both single delivery and replay produced seven initial occurrences. Extending the stay moved the three turnover jobs, added one visit and flagged a competing assignment on an unchanged future visit. Cancellation withdrew six untouched future jobs. The original Worker uploaded a delayed visit and photo twice after cancellation. One completion, one evidence record and three reservation decisions remained. |
| External channel permissions | Each of the five accounts denied missing read permission, cross-property intake, unapproved actions and revoked writes before confirmation. The original assignment remained usable after unlisting. Replayed responses and review revisions left one receipt per action. A received Airbnb complaint accepted a linked stay, refund, escalation and subsequent decision. A new Airbnb filing without submission rights and a Vrbo filing without verified deposit terms both failed. |
| Compiled React in Chrome | For each channel the Admin opened the mapped review and complaint from the host guide on Casa Maré and Villa Jacaranda. Both accounts reused source IDs. A wrong listing failed verification. Matching manual receipts survived reload independently. The guide checked both 390 and 1280 CSS pixels. |
| Direct Reve | For each property the Admin completed a second stay before unlisting. The guest submitted one review in My trips and saw the approved response. Both properties retained the cancellation and recovery checks from #127. Each now recorded six reservation events, one native message receipt and one review receipt. The Go checks rejected early feedback, another browser, Admin import, a duplicate response and Owner access to a private attachment. |

No live channel, Android device or real guest participated. The offline test replays work through the Go upload endpoints. For separately authorized checks, verify the exact [manual grants](guest-cases.md#production-channels), rental terms, original review and response windows with the account owner. Check the original channel before acting on any uncertain result.

### Booking statements and Owner allocations

Follow [Booking accounting](booking-accounting.md#reconcile-an-authorized-stay). With the disposable database, local Chrome and React build described above, run the accounting checks.

```sh
REVE_STATEMENT_CLIENTS=1 go test -count=1 -run '^Test(Statement|BookingMoney|StayWorkspace)' ./server
```

| Local check | Observed result |
| --- | --- |
| Statement permissions | Airbnb, Booking.com, Vrbo, Expedia and Agoda each rejected missing statement permission, the wrong mapping, stale revision and premature payout or matching. Restoring all permissions allowed one gross charge, one channel fee and one commission to reconcile. Removing access hid the statement. |
| Case receipts | A Direct complaint and an imported Airbnb complaint each supported a single earned refund. The external match required a separate settlement grant. No case match alone posted a journal. |
| Grouped receipts | Two unlisted Direct stays at USD 975 each, less a USD 25 commission and a USD 25 refund, gave USD 1,900. After the first USD 500 receipt, USD 1,400 remained. Replaying both receipts left five balanced journal entries, no outstanding balance and no payment dispatch. |
| React in Chrome | An Admin at 1280 pixels entered the four components and matched the full group at once. Four journal entries gave the same totals as partial receipts. At 390 pixels each Owner saw only their own share after management fees, USD 852.50 for Casa Maré and USD 755.00 for Villa Jacaranda. The API denied access to the other property and denied Worker access to booking finance. |

The checks used fictional statement references and simulated receipts. No channel ledger, bank account or payment service was contacted.

## Optional Beds24 verification

For #129 use a disposable PostgreSQL database in `REVE_TEST_DATABASE_URL` and local Chrome with the browser dependencies above. The tests supply their own account settings, webhooks, API replies and provider receipts. No live account or paid activation is required.

```sh
npm --prefix web run build
REVE_BEDS_CLIENTS=1 go test -count=1 -run '^TestBeds' ./server
REVE_DIRECT_CLIENTS=1 go test -count=1 -run '^TestDirectNativeClients$' ./server
```

| Local check | Observed result |
| --- | --- |
| Booking.com, Casa Maré | A repeated notification left one pending delivery and protected the dates before lookup. Authoritative lookup, verified email and iCal produced three sources, one confirmed stay, one reservation event and seven jobs. Restart and replay gave the same counts. A missing record in the next completed nightly scan opened a discrepancy and retained the stay. |
| Airbnb, Villa Jacaranda | An interrupted two-page window resumed at page two with its original upper bound. The next incremental scan recovered the missed checkout amendment. A rate limit held both scans and a subsequent access denial disabled the route. |
| Vrbo, Expedia and Agoda | Each denied missing manager permission before dispatch. After a mapping-specific grant, a matching API record and email produced one stay with two sources. Changing terms stopped calls. Direct Reve remained outside the eligible routes. |
| Quota and isolation | A timed-out request consumed one credit against the local three-request cap. Another mapping on that account observed the backoff. A separate account retained its allowance. A mismatched owner prevented booking retrieval. Invalid pages retained their checkpoint and protected the affected unit. |
| Closure checks | A failed readback and a verified manager receipt each left one pending channel check after a single write. Disabling stopped paid calls. Free calendar and mail intake continued. An authorized manual readback after disable cleared the outstanding receipt and closure checks. An independent blackout on the first night remained intact while the second night closed. |
| React in Chrome, both properties | At 390 and 1280 CSS pixels the Admin reviewed different test prices and chose different operations. Separate channel checks resolved two stopped notifications against independent evidence. Eight decisions including fixture setup left both routes off, four free methods active, two stays and zero paid calls. Another property, stale decisions, invalid operations and a mismatched reference were rejected in Go. |

For authorized live checks, follow [operator setup](beds24.md) and [Admin approval](booking-routing.md#optional-production-routes). Verify the account price, scope, source references, actual webhook shape, read permission, room quantity and every linked channel separately. Check quota limits before enabling scans. External instant bookings remain possible until the channel confirms closure. No real provider read, write, billing, notification delivery or device test was performed in this rehearsal.
