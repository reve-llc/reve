# Nightly inventory and pricing

Open **Properties → Reservation calendar** as an Admin. Select a mapped unit and a night. One physical unit has one slot per property-local night, regardless of how many listings advertise it. Property capacity counts distinct mapped units. Checkout leaves the night free unless another stay, calendar block, temporary hold or maintenance closure remains. Conflicts leave both records in the calendar. Review these before changing a booking.

**Add maintenance** and **Add temporary hold** affect only the selected night. End each independently. Private calendar exports include anonymous closures and their cancellations. **Change prices and restrictions** sets one field at a time for all listings of the unit. The current pilot supports a nightly rate, a fee, a minimum stay and separate arrival and departure closures. Existing reservation charges are unchanged.

## Channel access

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
