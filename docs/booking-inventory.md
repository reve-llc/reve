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
