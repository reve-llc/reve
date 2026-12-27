# Nightly inventory and pricing

Open **Properties → Reservation calendar** as an Admin. Select a mapped unit and a night. One physical unit has one slot per property-local night, regardless of how many listings advertise it. Property capacity counts distinct mapped units. Checkout leaves the night free unless another stay, calendar block, temporary hold or maintenance closure remains. Conflicts leave both records in the calendar. Review these before changing a booking.

**Add maintenance** and **Add temporary hold** affect only the selected night. End each independently. Private calendar exports include anonymous closures and their cancellations. For synthetic units **Change prices and restrictions** sets one field at a time for all listings of the unit. For production, choose the [mapped plan](#production-nightly-changes) first. The current pilot supports a nightly rate, a fee, a minimum stay and separate arrival and departure closures. Existing reservation charges are unchanged.

## Synthetic channel access

Under **Booking accounts → Routing and costs**, enable the free simulator for the property and connection. Set the simulator as the method for each required operation. Use synthetic records only. Real provider writes remain disabled.

| Field | Read permission | Write permission |
| --- | --- | --- |
| Availability | `availability.read` | `availability.block`, `availability.release` |
| Rate and currency | `rate.read` | `rate.update` |
| Fee and currency | `fee.read` | `fee.update` |
| Minimum stay | `minimum_stay.read` | `minimum_stay.update` |
| Closed to arrivals or departures | `restriction.read` | `restriction.update` |

A read rule exposes the mock channel value and revision. A write rule controls dispatch independently. Automatic writes share the configured per-operation UTC daily limit. Manual and assisted changes wait for a decision in the selected night. Observation mode records a proposal. Unavailable fields show the missing route. Calendar-only listings never receive pricing or restrictions. A calendar subscription gives no proof of delivery.

The scheduler checks up to 90 touched nights per listing per pass, continuing from a saved cursor. New ranges are expanded in batches. **Sync differences** checks the selected night immediately. Only unresolved changes are proposed. If a write fails, other fields keep their receipts, and the failed field shows a retry notice. Restore access or fix the adapter and retry. Review escalated limits under **Routing and costs**.

A reservation already holds its source listing. Other listings close separately. If the source account is known but no listing is verified, the Admin sees a warning and eligible listings share the closure. The synthetic adapter recognizes echoed availability records named `reve-inventory-{operation UUID}` only after matching the confirmed origin, listing, dates and action. A later cancellation releases only a closure previously recorded by Reve.

## API

Use the Admin session and `X-Reve-Profile` with `GET /api/v1/properties/{id}/inventory?unitId={unit}&night=2027-05-01`. The response includes local settings, revision, counts, remaining capacity, conflicts and per-listing fields. An unset local value can still have a channel observation. Channel money strings use currency and integer minor units.

POST to the same URL to update the selected night. Supply the current local revision. Omitted fields keep their previous values. A zero fee clears the charge. Set the minimum to one to remove a longer minimum.

```json
{
  "action": "edit",
  "revision": 0,
  "settings": {
    "rate": {"currency": "USD", "amount": 12000},
    "minimum": 3
  }
}
```

Additional settings are `fee` (same format as rate) and boolean `closedToArrival`, `closedToDeparture`, `maintenance` and `hold`. Currency can be USD or DOP. Rates must be positive, amounts at most 12 digits and minimum stays between 1 and 365 nights. Use action `sync` to reconcile. Send the current `decision` UUID with `decide`, `approve` or `decline` for a held proposal. The server rechecks mapping, policy and current difference before dispatch.

Run `go test -count=1 ./server -run TestInventory` with `REVE_TEST_DATABASE_URL` set to an isolated PostgreSQL database.

## Unit protection and channel closures

In the web **Reservation calendar**, choose the unit and affected night. Each listing shows a closure state. An originating listing can already hold the night. Direct Reve reads the shared inventory directly. On other listings, external instant bookings remain possible until closure is verified.

| Closure | Admin action |
| --- | --- |
| Pending | Check the existing decision or operation. For an uncertain result, check the original receipt before any retry. |
| Failed | Restore the permitted route and sync. A rolled-back attempt keeps its operation ID. A missing receipt stops automatic retries. |
| Unsupported | Close the date on the channel. Downloading a calendar export cannot prove that the channel imported it. |
| Verified | Check the source, channel receipt or recorded Admin verification. This confirms one listing and one local night. |

For an unconfirmed night, check the listing directly, close it if necessary and confirm that it is unavailable. Choose **Verify a manual closure**, enter the channel confirmation reference without personal details and select **Record verified closure**. Repeat for every affected listing and date. Production allows recording this check without changing channel inventory. The simulator sends no live writes.

The inventory API returns the active unit reasons in `protection`. When a check is available, send `action: "verify_closure"` with the channel’s `mappingId`, the current `remaining` field’s `verification` token and the reference in `evidence` to the same unit and night. Refresh on conflict. Reassignment, changed occupancy or an intervening decision invalidates a stale check.

Resolve the source or receipt problem. Run **Synchronization → Reconcile now** on each linked account, including Direct Reve. Wait for every property check to finish. A finding on this unit, a missing verification or an older check keeps approval in place. After recovery, the next sync can release a Reve closure only where no other stay, block, temporary hold or maintenance remains. Reopen a manually closed listing directly on the channel after checking those holds.


## Production nightly changes

Select the production unit and night on the reservation calendar. Maintenance and temporary holds are local changes shared by all listings. A manual closure requires a separate check for every affected listing. A verified closure can be reopened manually only after the night is free, sales are open and the original verification belongs to that listing. Resolve discrepancies and reconcile all linked accounts first. Independent channel blocks keep their own source and cannot be released through this workflow.

For each listing, compare its external IDs, plan, occupancy, model and currency with the dashboard. Expand one field. The last proposal, independent observation and last confirmed value can differ. **Record an observation only** saves a comparison without requesting a change. **Start manual change** records the intended value before opening the dashboard. Read back the actual value, IDs and provider reference. A mismatch leaves the previous confirmation intact. **Send nightly rate via API** and **Send available units via API** are explicit actions only where granted. An uncertain response requires **Check API receipt** or an authorized manual comparison. Restore missing permission or the original plan if requested. Do not repeat the send.

### Operator setup

Configure only verified access in the server's `REVE_BOOKING_SOURCES` entry for that Admin and account. Use the mapping UUID as the key. An active method, an exact assignment and a current grant for each operation are required. The simulator, feed and email do not supply price permissions.

| Provider | Manual checks | Optional free adapter |
| --- | --- | --- |
| Airbnb | `nightly[mapping].currency` and `.manual` list the single plan currency and separate operations | None |
| Vrbo | Use the same currency setting and the verified rental's `manual` list | None |
| Booking.com | Use the verified room's `ratePlans` and `nightly[mapping].manual` | For OTA XML only, require the `RATES_AVAILABILITY` connection and both `rate.update` and `operation.status` in the mapping's `nightly[mapping].api` and account approval. Reauthorize after changes. Send the exact room and `bookingRatePlan` with currency and occupancy. |
| Expedia | Use the allocation's `manual` and `ratePlans` with room type, model and occupancy | Rate with status access on the same approved allocation |
| Agoda | Use the room's `manual` and `ratePlans` | Rate or closure with status access on the same approved room |

Use the [permission table](#synthetic-channel-access) for operation names. Each POST to the inventory URL selects one `mappingId`, exact `plan` from the response, `field`, local `revision`, field's `latest` ID if present, and fresh operation UUID `id`. Send `action` of `observe`, `manual` or `dispatch`. A `value` is a string such as `USD 12525` in minor units, `0` or `1` for remaining capacity, `3` for minimum stay, or `true` or `false` for an arrival or departure restriction. Keep the original plan currency. An explicit zero fee clears it. A readback or observation also takes the exact `listing`, `room` and `evidence`. Use the existing operation ID for `readback` and `check`.

The adapter uses the existing free host bridge and exact request hash. Only a verified receipt updates the confirmation. No scheduled production sends occur. If an adapter returns an iCal UID of `reve-inventory-{operation UUID}`, Reve ignores only a previously verified matching listing, assignment, action and single-night range without a reservation reference. An unmatched block remains protected.
