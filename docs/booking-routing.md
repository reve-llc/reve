# Booking routes, costs and automation

In **Booking accounts**, confirm a unit mapping and choose the policy property under **Routing and costs**. Each property has separate rules for each connection and operation. Only the connecting Admin with current property access may edit these rules.

1. **Compare methods and permissions** shows method health, restrictions, fee basis and grants. An available grant describes permission to route an operation. The relevant domain adapter must also implement it. The simulator uses test records. Delegated API access needs a supported adapter and owner grant. A paired browser needs both documented permission and fresh owner authorization.
2. Routine reads select an authorized free method in order of official API, delegated API, browser, calendar and email. Only supported operations qualify. Select a specific method to pin a route. Losing that grant stops the pinned operation. Source notifications, calendar polling and acknowledgments stay on their original method so they can continue to corroborate each other.
3. The optional **mock channel manager** uses an illustrative price in minor units. No real billing, provider account or connector subscription is enabled. The operator maintains the offer in `booking_offer`. Changing the version, amount, currency or billing basis invalidates prior approval. Review the new terms, check the approval box and approve the exact offer for this property and connection. A paid method can only be selected explicitly. Revoke approval to stop its use. Disconnecting an account withdraws all its approvals.
4. Writes start unassigned. Choose an operation, authorized method and mode. **Manual** waits for an Admin decision. **Observation** only records the proposed outcome. **Assisted** holds the prepared action for explicit approval. **Automatic** requires a positive action limit per UTC day. Unclear inputs, missing grants and exhausted limits escalate without dispatch. A change to a policy invalidates outstanding decisions. Check pending writes against the original method before switching.
5. **Test a guest reply** uses a stable operation ID. The simulator and mock channel manager record local receipts only. The owner browser uses its paired synthetic thread and verifies delivery separately. Repeated status checks never resend. Recent decisions and accepted prices appear in the history.

## API

Use the current Admin session and `X-Reve-Profile` with `GET /api/v1/booking/accounts/{id}/policy?propertyId={property}`. The result includes the policy revision, offer, accepted terms, effective methods, reasons, proposals and recent audit events. POST to the same URL with the latest `revision` and an action. Successful requests return the refreshed view.

| Action | Additional fields |
| --- | --- |
| `enable_simulator`, `disable_simulator` | None |
| `accept` | Complete current `offer` echoed after explicit Admin consent |
| `revoke` | None |
| `rule` | `rule` object with `operation`, `method`, `mode` and `dailyLimit`. Empty method selects free reads or disables writes. Use zero for reads and nonautomatic modes. |
| `propose` | Stable UUID `id`, synthetic `body` and optional `ambiguous` flag |
| `decide`, `approve`, `decline`, `reconcile` | Existing pilot reply `id` |

## Domain integration

Use `loadBookingPolicy` inside the current transaction and consult `route` when choosing a read method. For writes, pass a trusted `bookingIntent` to `act` with a stable ID, a workflow discriminator, an operation and normalized JSON. The public reply endpoint accepts only the sample reply workflow. Each domain validates its own recipient, evidence, amounts, deadlines and narrower limits before dispatch. The dispatcher receives the persisted request and original method. Enqueue external work durably and return pending until a verified receipt exists. In check mode, inspect the original ID only.
